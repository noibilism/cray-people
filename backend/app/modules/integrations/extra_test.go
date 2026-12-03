package integrations_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
	"crayhr/app/modules/integrations"
	"crayhr/app/testkit"
)

func TestCrossModuleExports(t *testing.T) {
	e := env(t, "cray")
	require.Equal(t, "Jira and Confluence", integrations.ProviderLabel("jira"))
	require.Equal(t, "mystery", integrations.ProviderLabel("mystery"))
	var emp uuid.UUID
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT employee_id FROM integration_actions WHERE tenant_id=$1 AND status='failed' AND idempotency_key LIKE 'seed-story-jira%' LIMIT 1`, e.id).Scan(&emp)
	})
	e.tx(t, func(c context.Context, db core.DBTX) error {
		acts, err := integrations.ActionsForEmployee(c, db, e.id, emp, "")
		require.NoError(t, err)
		require.NotEmpty(t, acts)
		require.Equal(t, "Jira and Confluence", func() string {
			for _, a := range acts {
				if a.Provider == "jira" {
					return a.App
				}
			}
			return ""
		}())
		none, err := integrations.ActionsForEmployee(c, db, e.id, emp, "leaver")
		require.NoError(t, err)
		require.Empty(t, none)
		packs, err := integrations.PackNamesForEmployee(c, db, e.id, emp)
		require.NoError(t, err)
		require.Contains(t, packs, "Everyone (baseline)")
		missing, err := integrations.PackNamesForEmployee(c, db, e.id, uuid.New())
		require.NoError(t, err)
		require.Empty(t, missing)
		h, err := integrations.ProvisioningHealth(c, db, e.id)
		require.NoError(t, err)
		require.GreaterOrEqual(t, h.Failed, 2)
		require.GreaterOrEqual(t, h.OpenManualTasks, 3)
		counts, err := integrations.ActionCountsFor(c, db, e.id, []uuid.UUID{emp, uuid.New()}, "")
		require.NoError(t, err)
		require.Positive(t, counts[emp]["failed"])
		empty, err := integrations.ActionCountsFor(c, db, e.id, nil, "")
		require.NoError(t, err)
		require.Empty(t, empty)
		return nil
	})
}

func TestSeedStory(t *testing.T) {
	e := env(t, "cray")
	require.GreaterOrEqual(t, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1`, e.id), 600)
	require.Equal(t, 2, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND status='failed' AND provider='jira'`, e.id))
	require.Equal(t, 3, e.count(t, `SELECT count(*) FROM integration_manual_tasks WHERE tenant_id=$1 AND status='open' AND action_id IS NOT NULL`, e.id))
	require.Equal(t, 6, e.count(t, `SELECT count(*) FROM integration_access_packs WHERE tenant_id=$1 AND name IN ('Everyone (baseline)','Engineering','Product and Design','Finance','Customer Success','Compliance and Risk')`, e.id))
	require.Equal(t, 11, e.count(t, `SELECT count(*) FROM integration_connectors WHERE tenant_id=$1 AND mode='simulated' AND status<>'disconnected'`, e.id)+e.count(t, `SELECT count(*) FROM integration_connectors WHERE tenant_id=$1 AND status='disconnected'`, e.id))
	// the dashboard story is visible through the API
	u := login(t)
	l := call(t, "GET", "/admin/integrations/activity?status=failed&app=jira", u.it, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.GreaterOrEqual(t, len(l.List()), 2)
}

func TestEventsIgnoreBadPayloadsAndUnknownEmployees(t *testing.T) {
	e := env(t, "acme")
	e.emit(t, "employee.hired", map[string]any{"employee_id": "not-a-uuid"})
	e.emit(t, "employee.moved", map[string]any{})
	e.emit(t, "provisioning.requested", map[string]any{"employee_id": uuid.NewString(), "kind": "weird"})
	// an unknown employee must not roll back the emitting transaction: it becomes a manual task instead
	ghost := uuid.New()
	e.emit(t, "employee.terminated", map[string]any{"employee_id": ghost.String(), "last_day": day(midnight(1))})
	e.emit(t, "employee.hired", map[string]any{"employee_id": ghost.String()})
}

func TestMoverPlansGroupChanges(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	emp, _ := e.newEmployee(t, "Finance", midnight(-50), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state, items) VALUES ($1,$2,'slack','U9','active','[{"kind":"channel","ref":"old","name":"#old"}]')`, e.id, emp)
	e.emit(t, "employee.moved", map[string]any{"employee_id": emp.String(), "effective_date": day(midnight(2))})
	require.Greater(t, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND event_kind='mover'`, e.id, emp), 0)
}

func TestConnectLiveFailuresAndOperatorAllowlist(t *testing.T) {
	u := login(t)
	t.Setenv("INTEGRATIONS_LIVE", "true")
	providers.RegisterFactory("jira", func(providers.ProviderConfig) (providers.Provider, error) {
		return newFake(func(op string, n int) error {
			if op == "test" {
				return fmt.Errorf("%w: bad token", providers.ErrAuth)
			}
			return nil
		}), nil
	})
	r := call(t, "POST", "/admin/integrations/apps/jira/connect", u.acme, map[string]any{"token": "scim-" + testkit.Unique(), "secrets": map[string]string{"admin_token": "adm-" + testkit.Unique()}})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "expired", r.Data()["status"])
	require.Equal(t, false, r.Data()["test"].(map[string]any)["ok"])
	tr := call(t, "POST", "/admin/integrations/apps/jira/test", u.acme, nil)
	require.Equal(t, 200, tr.Status, string(tr.Body))
	require.Equal(t, false, tr.Data()["ok"])
	providers.RegisterFactory("jira", func(providers.ProviderConfig) (providers.Provider, error) {
		return newFake(func(op string, n int) error {
			if op == "test" {
				return fmt.Errorf("%w: 503", providers.ErrTransient)
			}
			return nil
		}), nil
	})
	r = call(t, "POST", "/admin/integrations/apps/jira/connect", u.acme, map[string]any{"token": "scim-" + testkit.Unique()})
	require.Equal(t, "failing", r.Data()["status"], string(r.Body))
	// secrets must be known credentials and not blank
	require.Equal(t, 422, call(t, "POST", "/admin/integrations/apps/jira/connect", u.acme, map[string]any{"secrets": map[string]string{"nope": "x"}}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/integrations/apps/jira/connect", u.acme, map[string]any{"secrets": map[string]string{"admin_token": " "}}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/integrations/apps/jira/connect", u.acme, map[string]any{"token": "  "}).Status)

	// self managed hosts: only what the operator allowlisted
	t.Setenv("INTEGRATIONS_EXTRA_HOSTS", "gitlab.corp.example")
	ok := call(t, "POST", "/admin/integrations/apps/gitlab/connect", u.acme, map[string]any{"config": map[string]string{"base_url": "https://gitlab.corp.example"}})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	no := call(t, "POST", "/admin/integrations/apps/gitlab/connect", u.acme, map[string]any{"config": map[string]string{"base_url": "https://gitlab.evil.example"}})
	require.Equal(t, 422, no.Status, string(no.Body))
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/apps/gitlab/disconnect", u.acme, nil).Status)
	t.Setenv("INTEGRATIONS_LIVE", "")
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/apps/jira/disconnect", u.acme, nil).Status)
}

func TestManualAppAndBackgroundJobs(t *testing.T) {
	u := login(t)
	l := call(t, "GET", "/admin/integrations/apps", u.it, nil)
	manual := ""
	for _, a := range l.List() {
		m := a.(map[string]any)
		if m["manual"] == true {
			manual = m["provider"].(string)
		}
	}
	if manual != "" {
		tr := call(t, "POST", "/admin/integrations/apps/"+manual+"/test", u.it, nil)
		require.Less(t, tr.Status, 500, string(tr.Body))
	}
	require.Equal(t, 404, call(t, "DELETE", "/admin/integrations/apps/nope/webhook", u.it, nil).Status)
	// nothing is due far in the past: the all tenants runner and the prune job are no ops
	n, err := integrations.RunAllTenants(context.Background(), time.Now().AddDate(-5, 0, 0))
	require.NoError(t, err)
	require.Equal(t, 0, n)
	require.NoError(t, integrations.PruneWebhookEvents(context.Background()))
}
