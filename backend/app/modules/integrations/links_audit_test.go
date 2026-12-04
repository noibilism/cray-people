package integrations_test

// Regression tests for the account linking audit findings (F1 to F7 and the minor items).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/integrations"
	"crayhr/app/testkit"
)

func countResults(rows []any) map[string]int {
	m := map[string]int{}
	for _, x := range rows {
		m[x.(map[string]any)["result"].(string)]++
	}
	return m
}

// ---------- F1: the batch budget stays under the request timeout and the response is resumable ----------

func TestLinkBudgetStaysUnderRequestTimeout(t *testing.T) {
	testkit.Boot(t)
	b := integrations.LinkBudget()
	require.LessOrEqual(t, b, 20*time.Second)
	require.LessOrEqual(t, float64(b), 0.6*float64(core.AppConfig().RequestTimeout)+1)
	require.Greater(t, b, time.Duration(0))
}

func TestLinkExistingBudgetIsResumableAndNeverReportsUnstoredRows(t *testing.T) {
	findCalls.Store(0)
	liveJira(t, func(op string, n int) error {
		if op == "find" {
			time.Sleep(120 * time.Millisecond) // a slow directory
		}
		return nil
	})
	defer integrations.SetLinkBudget(300 * time.Millisecond)()
	e := env(t, "acme")
	u := login(t)
	var ids []string
	for i := 0; i < 8; i++ {
		id, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
		ids = append(ids, id.String())
	}
	inDB := func() int {
		return e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND provider='jira' AND employee_id = ANY($2::uuid[])`, e.id, "{"+strings.Join(ids, ",")+"}")
	}
	body := map[string]any{"employee_ids": ids, "providers": []string{"jira"}}

	r := call(t, "POST", "/admin/integrations/link-existing", u.acme, body)
	require.Equal(t, 200, r.Status, string(r.Body))
	sum := r.JSON()["summary"].(map[string]any)
	require.Equal(t, true, sum["truncated"], string(r.Body))
	remaining := int(sum["remaining"].(float64))
	require.Greater(t, remaining, 0)
	require.NotEmpty(t, sum["next_after"])
	res := countResults(r.List())
	require.Equal(t, len(r.List())+remaining, 8, "listed rows plus what is left is every pair")
	require.Equal(t, res["linked"], inDB(), "every row reported as linked is stored, and nothing else is")
	require.Equal(t, 0, res["error"])

	// continue from the cursor until nothing is left; each pass only does new work
	cursor := sum["next_after"]
	for i := 0; i < 10 && cursor != nil; i++ {
		before := inDB()
		b2 := map[string]any{"employee_ids": ids, "providers": []string{"jira"}, "after": cursor}
		r = call(t, "POST", "/admin/integrations/link-existing", u.acme, b2)
		require.Equal(t, 200, r.Status, string(r.Body))
		sum = r.JSON()["summary"].(map[string]any)
		require.Equal(t, countResults(r.List())["linked"], inDB()-before)
		cursor = sum["next_after"]
	}
	require.Equal(t, 8, inDB())
	// running it plainly again skips what is linked and finds nothing to do
	r = call(t, "POST", "/admin/integrations/link-existing", u.acme, body)
	require.Equal(t, 8, countResults(r.List())["already"]+int(r.JSON()["summary"].(map[string]any)["remaining"].(float64)), string(r.Body))
	require.Equal(t, 0, countResults(r.List())["linked"])
	require.Equal(t, 422, call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"after": "nope"}).Status)
}

func TestLinkExistingSkipsTerminatedEvenWithIdsAndAuditsWhatWasLinked(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "google_workspace")
	gone, _ := e.newEmployee(t, "Engineering", midnight(-200), "terminated")
	live, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	r := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": []string{gone.String(), live.String()}, "providers": []string{"google_workspace"}})
	require.Equal(t, 200, r.Status, string(r.Body))
	res := map[string]string{}
	for _, x := range r.List() {
		m := x.(map[string]any)
		res[m["employee_id"].(string)] = m["result"].(string)
	}
	require.Equal(t, "skipped", res[gone.String()])
	require.Equal(t, "linked", res[live.String()])
	require.EqualValues(t, 1, r.JSON()["summary"].(map[string]any)["skipped"])
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2`, e.id, gone), "a leaver is never linked")
	// the audit entry names who was linked in which app
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='integrations.account.link_existing' AND payload LIKE '%'||$2||'%' AND payload LIKE '%google_workspace%'`, e.id, live.String()))
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='integrations.account.link_existing' AND payload LIKE '%'||$2||'%'`, e.id, gone.String()))
}

// ---------- F2: confirmation proves what the admin saw ----------

func TestHandleConfirmationIsBoundToTheReviewedHandleAndUnique(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "gitlab")
	h := "dev-" + strings.ToLower(testkit.Unique())
	a, atok := employeeWithLogin(t, e, "")
	b, btok := employeeWithLogin(t, e, "")

	require.Equal(t, 200, call(t, "POST", "/me/apps/gitlab/link", atok, map[string]any{"handle": h}).Status)
	acctA := e.scalar(t, `SELECT id::text FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='gitlab'`, e.id, a)
	// B submits the same name while it is only pending: allowed (HR decides), shown as pending
	require.Equal(t, 200, call(t, "POST", "/me/apps/gitlab/link", btok, map[string]any{"handle": strings.ToUpper(h)}).Status)
	acctB := e.scalar(t, `SELECT id::text FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='gitlab'`, e.id, b)

	// the account row says what it holds; confirming a different value is refused and changes nothing
	cf := call(t, "POST", "/admin/integrations/accounts/"+acctA+"/confirm", u.acme, map[string]any{"handle": h + "x"})
	require.Equal(t, 409, cf.Status, string(cf.Body))
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_accounts WHERE id=$1 AND NOT verified AND state='pending'`, uuid.MustParse(acctA)))
	// a handle changed in the database between review and confirm (TOCTOU) is caught by the guarded update
	e.exec(t, `UPDATE integration_accounts SET handle=$2 WHERE id=$1`, uuid.MustParse(acctA), h+"-swapped")
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/accounts/"+acctA+"/confirm", u.acme, map[string]any{"handle": h}).Status)
	e.exec(t, `UPDATE integration_accounts SET handle=$2 WHERE id=$1`, uuid.MustParse(acctA), h)

	require.Equal(t, 200, call(t, "POST", "/admin/integrations/accounts/"+acctA+"/confirm", u.acme, map[string]any{"handle": h}).Status)
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='integrations.account.confirm' AND payload LIKE '%'||$2||'%'`, e.id, h))

	// the name is now A's: B's pending row cannot be confirmed (case differences do not matter) ...
	dup := call(t, "POST", "/admin/integrations/accounts/"+acctB+"/confirm", u.acme, map[string]any{"handle": strings.ToUpper(h)})
	require.Equal(t, 409, dup.Status, string(dup.Body))
	require.Equal(t, "handle_in_use", dup.ErrCode())
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_accounts WHERE id=$1 AND NOT verified AND state='pending'`, uuid.MustParse(acctB)), "the rejected confirm left no trace")
	// ... and nobody else can submit it any more
	c, ctok := employeeWithLogin(t, e, "")
	taken := call(t, "POST", "/me/apps/gitlab/link", ctok, map[string]any{"handle": h})
	require.Equal(t, 409, taken.Status, string(taken.Body))
	require.Equal(t, "handle_in_use", taken.ErrCode())
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2`, e.id, c))
	// once A's account is gone the name is free again
	e.exec(t, `UPDATE integration_accounts SET state='deleted' WHERE id=$1`, uuid.MustParse(acctA))
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/accounts/"+acctB+"/confirm", u.acme, map[string]any{"handle": strings.ToUpper(h)}).Status)
}

// The migration keeps one owner per handle and sends later duplicates back to "pending, unverified" without deleting them.
func TestHandleUniquenessMigrationDemotesDuplicatesSafely(t *testing.T) {
	e := env(t, "acme")
	owner, err := core.OwnerPool()
	require.NoError(t, err)
	_, thisFile, _, _ := runtime.Caller(0)
	sqlText, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "migrations", "791_integrations_handle_unique.sql"))
	require.NoError(t, err)
	a, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	b, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	c, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	h := "mig-" + strings.ToLower(testkit.Unique())

	ctx := context.Background()
	tx, err := owner.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `SELECT set_config('app.tenant_id',$1,true)`, e.id.String())
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `DROP INDEX integration_accounts_verified_handle_uq`)
	require.NoError(t, err)
	ins := func(emp uuid.UUID, handle, state string, at string) {
		_, err := tx.ExecContext(ctx, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, state, link_source, handle, verified, linked_at)
			VALUES ($1,$2,'github',$3,'linked_handle',$4,true,$5::timestamptz)`, e.id, emp, state, handle, at)
		require.NoError(t, err)
	}
	ins(a, h, "active", "2026-01-01T00:00:00Z")
	ins(b, strings.ToUpper(h), "active", "2026-02-01T00:00:00Z") // same name, later
	ins(c, h, "deleted", "2026-03-01T00:00:00Z")                 // deleted rows do not count
	_, err = tx.ExecContext(ctx, string(sqlText))
	require.NoError(t, err)
	state := func(emp uuid.UUID) string {
		var s string
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT state||'/'||verified::text FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='github'`, e.id, emp).Scan(&s))
		return s
	}
	require.Equal(t, "active/true", state(a), "the first confirmed owner keeps it")
	require.Equal(t, "pending/false", state(b), "the later duplicate is sent back for review, not deleted")
	require.Equal(t, "deleted/true", state(c))
	var forced bool
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT relforcerowsecurity FROM pg_class WHERE relname='integration_accounts'`).Scan(&forced))
	require.True(t, forced, "row level security is forced again")
	// the index now refuses a second confirmed owner
	_, err = tx.ExecContext(ctx, `SAVEPOINT s`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE integration_accounts SET verified=true, state='active' WHERE tenant_id=$1 AND employee_id=$2 AND provider='github'`, e.id, b)
	require.Error(t, err)
	require.True(t, core.IsUniqueViolation(err), fmt.Sprint(err))
	require.NoError(t, tx.Rollback()) // leave the shared schema exactly as it was (index included)
}

// ---------- F3: disabling an account is guarded ----------

func adminEmployee(t *testing.T, e tenantEnv) uuid.UUID {
	t.Helper()
	id, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	e.exec(t, `UPDATE employees SET user_id=NULL WHERE tenant_id=$1 AND user_id=(SELECT id FROM users WHERE tenant_id=$1 AND lower(email)='admin@acme.test')`, e.id)
	e.exec(t, `UPDATE employees SET user_id=(SELECT id FROM users WHERE tenant_id=$1 AND lower(email)='admin@acme.test') WHERE tenant_id=$1 AND id=$2`, e.id, id)
	t.Cleanup(func() { e.exec(t, `UPDATE employees SET user_id=NULL WHERE tenant_id=$1 AND id=$2`, e.id, id) })
	return id
}

func TestDisableRefusesSelfAdminIdentityAndWeakRequests(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "slack")
	path := func(id uuid.UUID, prov string) string {
		return "/admin/people/" + id.String() + "/accounts/" + prov + "/disable"
	}
	ok := map[string]any{"confirm": true, "reason": "Account shared outside the company"}

	// the acting admin's own record
	me := adminEmployee(t, e)
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'slack','UME','active')`, e.id, me)
	r := call(t, "POST", path(me, "slack"), u.acme, ok)
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "cannot_disable_self", r.ErrCode())
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2`, e.id, me))

	// the account the connector itself runs as
	svc, svcEmail := e.newEmployee(t, "Engineering", midnight(-30), "active")
	reconnect := call(t, "POST", "/admin/integrations/apps/google_workspace/connect", u.acme, map[string]any{"token": "tok-" + testkit.Unique(), "config": map[string]string{"admin_email": strings.ToUpper(svcEmail)}})
	require.Equal(t, 200, reconnect.Status, string(reconnect.Body))
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'google_workspace','GSVC','active')`, e.id, svc)
	r = call(t, "POST", path(svc, "google_workspace"), u.acme, ok)
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "cannot_disable_admin_identity", r.ErrCode())
	// an ordinary account in the same app is fine
	other, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'google_workspace','GOTHER','active')`, e.id, other)
	require.Equal(t, 200, call(t, "POST", path(other, "google_workspace"), u.acme, ok).Status)

	// a person who is leaving needs no confirmation or reason, a reason is still recorded when given
	for _, status := range []string{"notice", "terminated"} {
		l, _ := e.newEmployee(t, "Engineering", midnight(-90), status)
		e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'slack','ULEAVE','active')`, e.id, l)
		require.Equal(t, 200, call(t, "POST", path(l, "slack"), u.acme, nil).Status, status)
	}
	// a person who is staying needs both, and the refusal says which
	stay, _ := e.newEmployee(t, "Engineering", midnight(-90), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'slack','USTAY','active')`, e.id, stay)
	r = call(t, "POST", path(stay, "slack"), u.acme, map[string]any{"reason": "no confirmation"})
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), "confirm")
	r = call(t, "POST", path(stay, "slack"), u.acme, map[string]any{"confirm": true, "reason": " 1234 "})
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), "reason")

	// integrations:manage without people:read is not enough (the IT admin of the demo tenant), and the permission is stated
	cray := env(t, "cray")
	ce, _ := cray.newEmployee(t, "Engineering", midnight(-30), "active")
	require.Equal(t, 403, call(t, "POST", path(ce, "slack"), u.it, ok).Status)
}

// A request that failed or was cancelled never blocks issuing a new one, an open one is returned as is.
func TestDisableCanBeReissuedAfterCancel(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "slack")
	emp, _ := e.newEmployee(t, "Engineering", midnight(-90), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'slack','UREISSUE','active')`, e.id, emp)
	p := "/admin/people/" + emp.String() + "/accounts/slack/disable"
	body := map[string]any{"confirm": true, "reason": "Left the project early"}

	d1 := call(t, "POST", p, u.acme, body)
	require.Equal(t, 200, d1.Status, string(d1.Body))
	require.Equal(t, d1.Data()["id"], call(t, "POST", p, u.acme, body).Data()["id"], "open request: same action")
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/activity/"+d1.Data()["id"].(string)+"/cancel", u.acme, nil).Status)
	d2 := call(t, "POST", p, u.acme, body)
	require.Equal(t, 200, d2.Status, string(d2.Body))
	require.NotEqual(t, d1.Data()["id"], d2.Data()["id"], "a cancelled request does not block the next one")
	require.Equal(t, "queued", d2.Data()["status"])
	require.Equal(t, 2, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND kind='suspend'`, e.id, emp))
	// failed actions behave the same
	e.exec(t, `UPDATE integration_actions SET status='failed' WHERE tenant_id=$1 AND id=$2`, e.id, uuid.MustParse(d2.Data()["id"].(string)))
	d3 := call(t, "POST", p, u.acme, body)
	require.Equal(t, 200, d3.Status, string(d3.Body))
	require.NotEqual(t, d2.Data()["id"], d3.Data()["id"])
}

// ---------- F4: employees never see provider error text ----------

func TestSelfLinkHidesProviderErrorText(t *testing.T) {
	findCalls.Store(0)
	liveJira(t, func(op string, n int) error {
		if op == "find" {
			return errors.New("upstream said: bearer abc123 rejected by internal-host-9.corp")
		}
		return nil
	})
	e := env(t, "acme")
	u := login(t)
	_, tok := employeeWithLogin(t, e, "")
	r := call(t, "POST", "/me/apps/jira/link", tok, nil)
	require.Equal(t, 502, r.Status, string(r.Body))
	require.Equal(t, "app_unavailable", r.ErrCode())
	require.NotContains(t, string(r.Body), "internal-host")
	require.NotContains(t, string(r.Body), "abc123")
	// the admin path may show the detail: it is for people who run the connector
	emp, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	a := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": []string{emp.String()}, "providers": []string{"jira"}})
	require.Equal(t, 200, a.Status, string(a.Body))
	require.Equal(t, "error", a.List()[0].(map[string]any)["result"])
}

// ---------- F5: access the provisioner creates replaces an unconfirmed link ----------

func TestProvisionedAccessOnAnUnconfirmedLinkBecomesVisibleToTheLeaverPlan(t *testing.T) {
	liveJira(t, nil)
	engPack(t)
	e := env(t, "acme")
	start := midnight(3)
	emp, _ := e.newEmployee(t, "Engineering", start, "onboarding")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, state, link_source, handle, verified, linked_at) VALUES ($1,$2,'jira','pending','linked_handle','typed-by-hand',false,now())`, e.id, emp)
	e.emit(t, "employee.hired", map[string]any{"employee_id": emp.String(), "start_date": day(start)})

	runDue(t, e, start.Add(48*time.Hour))
	runDue(t, e, start.Add(72*time.Hour))
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND verified AND link_source='provisioned' AND handle='' AND state='active'`, e.id, emp),
		fmt.Sprint(statuses(t, e, emp)))
	// the leaver plan now covers it
	e.exec(t, `UPDATE employees SET status='active' WHERE tenant_id=$1 AND id=$2`, e.id, emp)
	e.emit(t, "employee.terminated", map[string]any{"employee_id": emp.String(), "last_day": day(midnight(-1))})
	require.GreaterOrEqual(t, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND kind='suspend'`, e.id, emp), 1)
}

// A confirmed link keeps its source when the provisioner touches the same account.
func TestProvisionerKeepsAConfirmedLinkSource(t *testing.T) {
	liveJira(t, nil)
	engPack(t)
	e := env(t, "acme")
	start := midnight(3)
	emp, _ := e.newEmployee(t, "Engineering", start, "onboarding")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state, link_source, verified, linked_at) VALUES ($1,$2,'jira','JIRA-EXISTING','active','linked_email',true,now())`, e.id, emp)
	e.emit(t, "employee.hired", map[string]any{"employee_id": emp.String(), "start_date": day(start)})
	runDue(t, e, start.Add(72*time.Hour))
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND verified AND link_source='linked_email'`, e.id, emp))
}

// ---------- F7: concurrency ----------

func TestSelfLinkLookupsAreLimitedPerTenant(t *testing.T) {
	findCalls.Store(0)
	liveJira(t, func(op string, n int) error {
		if op == "find" {
			time.Sleep(700 * time.Millisecond)
		}
		return nil
	})
	defer integrations.SetLookupSlots(1)()
	defer integrations.SetLookupWait(150 * time.Millisecond)()
	e := env(t, "acme")
	_, t1 := employeeWithLogin(t, e, "")
	_, t2 := employeeWithLogin(t, e, "")
	var wg sync.WaitGroup
	var first *testkit.Resp
	wg.Add(1)
	go func() {
		defer wg.Done()
		first = call(t, "POST", "/me/apps/jira/link", t1, nil)
	}()
	time.Sleep(250 * time.Millisecond) // the first lookup holds the only slot
	busy := call(t, "POST", "/me/apps/jira/link", t2, nil)
	require.Equal(t, 429, busy.Status, string(busy.Body))
	wg.Wait()
	require.Equal(t, 200, first.Status, string(first.Body))
	// the slot is free again
	require.Equal(t, 200, call(t, "POST", "/me/apps/jira/link", t2, nil).Status)
}

func TestConcurrentInviteRequestsInviteOnceAndMailAfterCommit(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "google_workspace")
	id, _ := employeeWithLogin(t, e, "")
	email := e.scalar(t, `SELECT work_email FROM employees WHERE tenant_id=$1 AND id=$2`, e.id, id)
	body := map[string]any{"employee_ids": []string{id.String()}}
	var wg sync.WaitGroup
	var mu sync.Mutex
	invited := 0
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := call(t, "POST", "/admin/integrations/link-invites", u.acme, body)
			mu.Lock()
			invited += int(r.Data()["invited"].(float64))
			mu.Unlock()
		}()
	}
	wg.Wait()
	require.Equal(t, 1, invited, "the cooldown cannot be bypassed by racing requests")
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_link_invites WHERE tenant_id=$1 AND employee_id=$2`, e.id, id))
	lm := core.Mail().(*core.LogMailer)
	count := func() int {
		n := 0
		for _, m := range lm.Outbox() {
			if strings.EqualFold(m.To, email) {
				n++
			}
		}
		return n
	}
	require.Eventually(t, func() bool { return count() >= 1 }, 5*time.Second, 20*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	require.Equal(t, 1, count(), "exactly one mail")
	// a leaver passed by id is skipped, not invited
	gone, _ := e.newEmployee(t, "Engineering", midnight(-200), "terminated")
	r := call(t, "POST", "/admin/integrations/link-invites", u.acme, map[string]any{"employee_ids": []string{gone.String()}})
	require.EqualValues(t, 0, r.Data()["invited"])
	require.EqualValues(t, 1, r.Data()["skipped"])
}

// A rolled back request never mails: the hook runs only when the transaction committed.
func TestAfterCommitRunsOnlyOnCommit(t *testing.T) {
	testkit.Boot(t)
	e := env(t, "acme")
	ran := make(chan string, 2)
	err := core.WithTenantTx(context.Background(), e.id, func(ctx context.Context, db core.DBTX) error {
		_, _ = db.ExecContext(ctx, `SELECT 1`)
		core.AfterCommit(ctx, func() { ran <- "rolled back" })
		return errors.New("boom")
	})
	require.Error(t, err)
	require.NoError(t, core.WithTenantTx(context.Background(), e.id, func(ctx context.Context, db core.DBTX) error {
		_, _ = db.ExecContext(ctx, `SELECT 1`)
		core.AfterCommit(ctx, func() { ran <- "committed" })
		return nil
	}))
	select {
	case got := <-ran:
		require.Equal(t, "committed", got)
	case <-time.After(3 * time.Second):
		t.Fatal("the hook never ran")
	}
	select {
	case got := <-ran:
		t.Fatalf("unexpected hook run: %s", got)
	case <-time.After(150 * time.Millisecond):
	}
}
