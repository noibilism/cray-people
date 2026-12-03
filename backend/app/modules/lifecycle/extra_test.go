package lifecycle_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/modules/lifecycle"
)

func TestProvisioningBadgesAndItemStatuses(t *testing.T) {
	u := login(t)
	e := env(t, "acme")
	emp, id := e.hire(t, midnight(3))
	// one action in each interesting state, next to the planner's own
	for i, st := range []string{"failed", "manual", "awaiting_approval", "done"} {
		e.exec(t, `INSERT INTO integration_actions (tenant_id, idempotency_key, employee_id, provider, kind, event_kind, title, status, user_spec, run_at, next_attempt_at, last_error)
			VALUES ($1, $2, $3, 'zoom', 'create', 'joiner', 'Create account in Zoom', $4, '{"email":"x@y.test"}', now(), now(), $5)`,
			e.id, "lc-test-"+st+"-"+emp.String(), emp, st, map[bool]string{true: "upstream said no", false: ""}[st == "failed"])
		_ = i
	}
	l := call(t, "GET", "/admin/onboarding?limit=100", u.acme, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	var badges []any
	for _, raw := range l.List() {
		if m := raw.(map[string]any); m["id"] == id {
			badges = m["badges"].([]any)
		}
	}
	require.ElementsMatch(t, []any{"Provisioning failed", "Manual task", "Approval needed"}, badges)
	d := call(t, "GET", "/admin/onboarding/"+id, u.acme, nil)
	seen := map[string]map[string]any{}
	for _, raw := range d.Data()["provisioning"].([]any) {
		m := raw.(map[string]any)
		seen[m["status"].(string)] = m
	}
	require.Equal(t, true, seen["failed"]["retryable"])
	require.Equal(t, "upstream said no", seen["failed"]["error"])
	require.Contains(t, seen, "manual_task")
	require.Contains(t, seen, "awaiting_approval")
	require.Contains(t, seen, "created")
	require.Contains(t, seen, "scheduled")
	require.NotEmpty(t, seen["failed"]["activity_id"])
}

func TestRetentionJobAcrossTenants(t *testing.T) {
	// far in the past nothing has expired, so the all tenants runner is a no op that touches no demo data
	n, err := lifecycle.RunAllTenants(context.Background(), time.Now().AddDate(-5, 0, 0))
	require.NoError(t, err)
	require.Equal(t, 0, n)
}
