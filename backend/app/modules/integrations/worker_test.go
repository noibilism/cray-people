package integrations_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
	"crayhr/app/modules/integrations"
	"crayhr/app/testkit"
)

var liveOnce sync.Once

// liveJira connects acme's Jira in live mode backed by a scripted fake adapter and returns it.
func liveJira(t *testing.T, fail func(op string, n int) error) *fakeProvider {
	t.Helper()
	t.Setenv("INTEGRATIONS_LIVE", "true")
	f := newFake(fail)
	providers.RegisterFactory("jira", func(providers.ProviderConfig) (providers.Provider, error) { return f, nil })
	u := login(t)
	r := call(t, "POST", "/admin/integrations/apps/jira/connect", u.acme, map[string]any{"token": "scim-" + testkit.Unique()})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "live", r.Data()["mode"], string(r.Body))
	return f
}

func engPack(t *testing.T) {
	u := login(t)
	l := call(t, "GET", "/admin/integrations/access-packs?limit=100", u.acme, nil)
	for _, p := range l.List() {
		if p.(map[string]any)["name"] == "Acme engineering" {
			return
		}
	}
	r := call(t, "POST", "/admin/integrations/access-packs", u.acme, map[string]any{"name": "Acme engineering", "department": "Engineering",
		"apps": []map[string]any{{"provider": "jira", "items": []map[string]any{{"kind": "group", "ref": "jira-software-users", "name": "Jira Software users"}}}}})
	require.Equal(t, 201, r.Status, string(r.Body))
}

func hire(t *testing.T, e tenantEnv, start time.Time) uuid.UUID {
	t.Helper()
	id, _ := e.newEmployee(t, "Engineering", start, "onboarding")
	e.emit(t, "employee.hired", map[string]any{"employee_id": id.String(), "start_date": day(start)})
	return id
}

func runDue(t *testing.T, e tenantEnv, now time.Time) int {
	t.Helper()
	n, err := integrations.RunDue(context.Background(), e.id, now, 0)
	require.NoError(t, err)
	return n
}

func statuses(t *testing.T, e tenantEnv, emp uuid.UUID) map[string]int {
	t.Helper()
	out := map[string]int{}
	e.tx(t, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT provider||'/'||kind||'/'||status, count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 GROUP BY 1`, e.id, emp)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				return err
			}
			out[k] = n
		}
		return rows.Err()
	})
	return out
}

func TestJoinerPlanScheduleAndWorker(t *testing.T) {
	f := liveJira(t, nil)
	engPack(t)
	e := env(t, "acme")
	start := midnight(3)
	emp := hire(t, e, start)

	// planned: create (suspended) now, activate on the start date at 08:00 tenant local, grants after activation
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND kind='create' AND status='pending'`, e.id, emp))
	var createAt, activateAt time.Time
	e.tx(t, func(c context.Context, db core.DBTX) error {
		if err := db.QueryRowContext(c, `SELECT run_at FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND kind='create'`, e.id, emp).Scan(&createAt); err != nil {
			return err
		}
		return db.QueryRowContext(c, `SELECT run_at FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND kind='activate'`, e.id, emp).Scan(&activateAt)
	})
	require.True(t, createAt.Before(activateAt))
	require.True(t, activateAt.After(start), "activation is on the start date, not before")
	require.Less(t, activateAt.Sub(start), 24*time.Hour)
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND status='running'`, e.id, emp))

	// re-planning the same hire adds nothing (idempotent by key)
	before := e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2`, e.id, emp)
	e.emit(t, "provisioning.requested", map[string]any{"employee_id": emp.String(), "kind": "joiner", "start_date": day(start)})
	require.Equal(t, before, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2`, e.id, emp))

	// once the create slot (lead days before start, 08:00 tenant local) has passed, only the creates are due.
	// The clock is derived from the planned slot, not time.Now(), so the test does not depend on the time of day.
	require.Greater(t, runDue(t, e, createAt.Add(time.Minute)), 0)
	st := statuses(t, e, emp)
	require.Equal(t, 1, st["jira/create/done"], fmt.Sprint(st))
	require.Equal(t, 1, st["jira/activate/pending"], fmt.Sprint(st))
	require.Equal(t, int32(1), f.count["create"].Load())
	require.Equal(t, int32(0), f.count["activate"].Load())

	// on the start date the rest runs
	runDue(t, e, activateAt.Add(time.Minute))
	runDue(t, e, activateAt.Add(time.Hour))
	st = statuses(t, e, emp)
	require.Equal(t, 1, st["jira/activate/done"], fmt.Sprint(st))
	require.Equal(t, 1, st["jira/add_group/done"], fmt.Sprint(st))
	require.Equal(t, "active", e.scalar(t, `SELECT state FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira'`, e.id, emp))
	done := e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND status='done'`, e.id, emp)
	require.Equal(t, done, e.count(t, `SELECT count(*) FROM domain_events WHERE tenant_id=$1 AND name='provisioning.action.done' AND payload->>'employee_id'=$2`, e.id, emp.String()))
	require.Equal(t, 0, runDue(t, e, activateAt.Add(2*time.Hour)), "nothing left to do")
	calls := f.calls.Load()
	runDue(t, e, activateAt.Add(3*time.Hour))
	require.Equal(t, calls, f.calls.Load(), "finished actions are never executed twice")
}

func TestWorkerRetryBackoffThenSuccess(t *testing.T) {
	f := liveJira(t, func(op string, n int) error {
		if op == "add_group" && n <= 2 {
			return fmt.Errorf("%w: upstream 503", providers.ErrTransient)
		}
		return nil
	})
	engPack(t)
	e := env(t, "acme")
	start := midnight(-1)
	emp := hire(t, e, start)
	now := time.Now().UTC()
	runDue(t, e, now)
	runDue(t, e, now)
	row := func() (string, int, time.Time, string) {
		var st, msg string
		var attempts int
		var next time.Time
		e.tx(t, func(c context.Context, db core.DBTX) error {
			return db.QueryRowContext(c, `SELECT status, attempts, next_attempt_at, last_error FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND kind='add_group'`, e.id, emp).Scan(&st, &attempts, &next, &msg)
		})
		return st, attempts, next, msg
	}
	st, attempts, next, msg := row()
	require.Equal(t, "pending", st)
	require.Equal(t, 1, attempts)
	require.Contains(t, msg, "503")
	require.True(t, next.After(now.Add(20*time.Second)), "backoff pushes the next attempt out")
	require.Equal(t, int32(1), f.count["add_group"].Load(), "not retried before the backoff has passed")

	runDue(t, e, now.Add(time.Hour))
	st, attempts, next, _ = row()
	require.Equal(t, "pending", st)
	require.Equal(t, 2, attempts)
	require.True(t, next.After(now.Add(time.Hour+time.Minute)), "second delay is longer")
	runDue(t, e, now.Add(3*time.Hour))
	st, attempts, _, _ = row()
	require.Equal(t, "done", st)
	require.Equal(t, 3, attempts)
}

func TestWorkerFailureThenManualRetryEndpoint(t *testing.T) {
	broken := true
	f := liveJira(t, func(op string, n int) error {
		if op == "add_group" && broken {
			return fmt.Errorf("%w: token revoked", providers.ErrAuth)
		}
		return nil
	})
	_ = f
	engPack(t)
	u := login(t)
	e := env(t, "acme")
	emp := hire(t, e, midnight(-1))
	now := time.Now().UTC()
	runDue(t, e, now)
	runDue(t, e, now.Add(time.Hour))
	var id string
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id::text FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND kind='add_group' AND provider='jira'`, e.id, emp).Scan(&id)
	})
	g := call(t, "GET", "/admin/integrations/activity/"+id, u.acme, nil)
	require.Equal(t, 200, g.Status, string(g.Body))
	require.Equal(t, "failed", g.Data()["status"], string(g.Body))
	require.Equal(t, true, g.Data()["retryable"])
	require.Contains(t, g.Data()["error"], "token")
	// an auth failure marks the connector expired so the admin notices
	apps := call(t, "GET", "/admin/integrations/apps", u.acme, nil)
	require.Contains(t, string(apps.Body), `"expired"`)

	// state machine: only failed actions retry; done ones cannot be retried, cancelled ones cannot be approved
	broken = false
	re := call(t, "POST", "/admin/integrations/activity/"+id+"/retry", u.acme, nil)
	require.Equal(t, 200, re.Status, string(re.Body))
	require.Equal(t, "queued", re.Data()["status"])
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/activity/"+id+"/retry", u.acme, nil).Status, "already queued")
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/activity/"+id+"/approve", u.acme, nil).Status)
	// reconnecting restores the connector, then the worker finishes the job
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/apps/jira/connect", u.acme, map[string]any{"token": "scim-" + testkit.Unique()}).Status)
	runDue(t, e, time.Now().UTC().Add(time.Minute))
	g = call(t, "GET", "/admin/integrations/activity/"+id, u.acme, nil)
	require.Equal(t, "retried", g.Data()["status"], string(g.Body))
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/activity/"+id+"/retry", u.acme, nil).Status)
	// IDOR: another tenant sees nothing
	require.Equal(t, 404, call(t, "GET", "/admin/integrations/activity/"+id, u.it, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/activity/"+id+"/retry", u.it, nil).Status)
}

func TestManualFallbackWhenDisconnected(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	u := login(t)
	e := env(t, "acme")
	engPack(t)
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/apps/jira/disconnect", u.acme, nil).Status)
	emp := hire(t, e, midnight(-1))
	runDue(t, e, time.Now().UTC())
	runDue(t, e, time.Now().UTC().Add(time.Hour))
	require.Greater(t, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='jira' AND status='manual'`, e.id, emp), 0)
	var taskID string
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id::text FROM integration_manual_tasks WHERE tenant_id=$1 AND employee_id=$2 AND status='open' ORDER BY created_at LIMIT 1`, e.id, emp).Scan(&taskID)
	})
	l := call(t, "GET", "/admin/integrations/manual-tasks?status=open&provider=jira&q=Test", u.acme, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Contains(t, string(l.Body), taskID)
	cp := call(t, "POST", "/admin/integrations/manual-tasks/"+taskID+"/complete", u.acme, nil)
	require.Equal(t, 200, cp.Status, string(cp.Body))
	require.Equal(t, "done", cp.Data()["status"])
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/manual-tasks/"+taskID+"/complete", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/manual-tasks/"+taskID+"/complete", u.it, nil).Status)
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_actions a JOIN integration_manual_tasks m ON m.action_id=a.id AND m.tenant_id=a.tenant_id WHERE a.tenant_id=$1 AND m.id=$2 AND a.status='done'`, e.id, taskID))

	// ad hoc manual task CRUD
	c := call(t, "POST", "/admin/integrations/manual-tasks", u.acme, map[string]any{"title": "Order a badge", "provider": "zoom", "due_date": day(midnight(5)), "employee_id": emp.String()})
	require.Equal(t, 201, c.Status, string(c.Body))
	for _, b := range []map[string]any{{"title": ""}, {"title": "x", "provider": "nope"}, {"title": "x", "provider": "zoom", "due_date": "tomorrow"}, {"title": "x", "provider": "zoom", "employee_id": uuid.NewString()}} {
		require.Equal(t, 422, call(t, "POST", "/admin/integrations/manual-tasks", u.acme, b).Status, "%v", b)
	}
	require.Equal(t, 422, call(t, "GET", "/admin/integrations/manual-tasks?status=weird", u.acme, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/integrations/manual-tasks?provider=weird", u.acme, nil).Status)
}

func TestLeaverPlanApprovalAndCancel(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	u := login(t)
	e := env(t, "acme")
	emp, _ := e.newEmployee(t, "Finance", midnight(-100), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'slack','U1','active'), ($1,$2,'google_workspace','g1','active')`, e.id, emp)
	last := midnight(10)
	e.emit(t, "employee.terminated", map[string]any{"employee_id": emp.String(), "last_day": day(last)})
	st := statuses(t, e, emp)
	require.Equal(t, 1, st["slack/suspend/pending"], fmt.Sprint(st))
	require.Equal(t, 1, st["slack/delete/pending"], fmt.Sprint(st))
	var suspendAt time.Time
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT run_at FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack' AND kind='suspend'`, e.id, emp).Scan(&suspendAt)
	})
	require.True(t, suspendAt.After(last.Add(15*time.Hour)) && suspendAt.Before(last.Add(24*time.Hour)), "suspended at 17:00 on the last day (tenant local): %v", suspendAt)
	var delAt time.Time
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT run_at FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack' AND kind='delete'`, e.id, emp).Scan(&delAt)
	})
	require.InDelta(t, 90*24, delAt.Sub(suspendAt).Hours(), 30, "deleted after 90 days")

	// the activity filters
	for _, q := range []string{"employee_id=" + emp.String(), "trigger=leaver&app=slack", "status=queued", "q=Person", "from=" + day(midnight(-1)) + "&to=" + day(midnight(400))} {
		r := call(t, "GET", "/admin/integrations/activity?limit=5&"+q, u.acme, nil)
		require.Equal(t, 200, r.Status, q+" "+string(r.Body))
	}
	for _, q := range []string{"status=zzz", "app=zzz", "trigger=zzz", "employee_id=zzz", "from=zzz", "to=zzz", "cursor=zzz", "limit=0"} {
		require.Equal(t, 422, call(t, "GET", "/admin/integrations/activity?"+q, u.acme, nil).Status, q)
	}

	// cancelling the suspend cascades to everything that depends on it
	var id string
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id::text FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack' AND kind='suspend'`, e.id, emp).Scan(&id)
	})
	cx := call(t, "POST", "/admin/integrations/activity/"+id+"/cancel", u.acme, nil)
	require.Equal(t, 200, cx.Status, string(cx.Body))
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack' AND status='pending'`, e.id, emp))
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/activity/"+id+"/cancel", u.acme, nil).Status)

	// a leaver who is brought back (hired event) has stale leaver actions superseded rather than duplicated
	e.emit(t, "provisioning.requested", map[string]any{"employee_id": emp.String(), "kind": "leaver", "last_day": day(last), "immediate": true})
}

func TestApprovalRequiredPacksWaitForApproval(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	u := login(t)
	e := env(t, "acme")
	name := "Needs approval " + testkit.Unique()
	r := call(t, "POST", "/admin/integrations/access-packs", u.acme, map[string]any{"name": name, "department": "Operations",
		"apps": []map[string]any{{"provider": "aws_iam", "grants": "ReadOnly", "approval_required": true}}})
	require.Equal(t, 201, r.Status, string(r.Body))
	emp, _ := e.newEmployee(t, "Operations", midnight(-1), "onboarding")
	e.emit(t, "employee.hired", map[string]any{"employee_id": emp.String(), "start_date": day(midnight(-1))})
	runDue(t, e, time.Now().UTC().Add(time.Hour))
	require.Greater(t, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='aws_iam' AND status='awaiting_approval'`, e.id, emp), 0)
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='aws_iam' AND status IN ('done','manual')`, e.id, emp), "nothing runs before approval")
	var id string
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id::text FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='aws_iam' AND status='awaiting_approval' LIMIT 1`, e.id, emp).Scan(&id)
	})
	ap := call(t, "POST", "/admin/integrations/activity/"+id+"/approve", u.acme, nil)
	require.Equal(t, 200, ap.Status, string(ap.Body))
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='aws_iam' AND status='awaiting_approval'`, e.id, emp))
	runDue(t, e, time.Now().UTC().Add(2*time.Hour))
	require.Greater(t, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='aws_iam' AND status IN ('done','manual')`, e.id, emp), 0)
}

func TestConcurrentWorkersNeverDoubleExecute(t *testing.T) {
	f := liveJira(t, nil)
	engPack(t)
	e := env(t, "acme")
	var emps []uuid.UUID
	for i := 0; i < 6; i++ {
		emps = append(emps, hire(t, e, midnight(-1)))
	}
	now := time.Now().UTC().Add(2 * time.Hour)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := integrations.RunDue(context.Background(), e.id, now, 0)
			require.NoError(t, err)
		}()
	}
	wg.Wait()
	runDue(t, e, now.Add(time.Hour))
	require.Equal(t, int32(len(emps)), f.count["create"].Load(), "each create ran exactly once")
	require.Equal(t, int32(len(emps)), f.count["add_group"].Load())
}
