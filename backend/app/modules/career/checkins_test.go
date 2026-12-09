package career_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/career"
	"crayhr/app/testkit"
)

const secretNote = "SECRETNOTE-zq81"

func quarterLabel(t time.Time) string { return fmt.Sprintf("%d-Q%d", t.Year(), (int(t.Month())-1)/3+1) }

func currentPeriod() string { return quarterLabel(time.Now().UTC()) }

func previousPeriod() string { return quarterLabel(time.Now().UTC().AddDate(0, -3, 0)) }

func nextPeriod() string { return quarterLabel(time.Now().UTC().AddDate(0, 3, 0)) }

// cleanJobs removes reminders and career notifications before and after a test so keys from another run never hide a send.
func cleanJobs(t *testing.T) {
	t.Helper()
	clean := func() {
		sqlExec(t, tenant, `DELETE FROM career_reminders`)
		sqlExec(t, tenant, `DELETE FROM notifications WHERE kind LIKE 'career.%'`)
		sqlExec(t, tenant, `DELETE FROM career_settings`)
	}
	clean()
	t.Cleanup(clean)
}

// activePlan maps tunde, opens an active plan for him and returns tokens.
func activePlan(t *testing.T) (tunde, emp, mgr, hr string, f *fixture) {
	t.Helper()
	f = newFixture(t)
	tunde, emp = tundeSetup(t)
	mapEmp(t, f, f.l1, tunde)
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "active"}), 201)
	return tunde, emp, tok(t, tenant, mgrEmail), f.hr, f
}

func listRows(t *testing.T, r *testkit.Resp) []map[string]any {
	out := []map[string]any{}
	for _, x := range r.List() {
		out = append(out, x.(map[string]any))
	}
	return out
}

func side(row map[string]any, who string) map[string]any { return row[who].(map[string]any) }

func TestCheckinConfirmFlowAndStatus(t *testing.T) {
	tunde, emp, mgr, hr, _ := activePlan(t)
	cur := currentPeriod()

	// the list never writes: the current period is a virtual row with no id
	rows := listRows(t, must(t, do(t, "GET", "/me/career/checkins", emp, nil), 200))
	require.Len(t, rows, 1)
	require.Nil(t, rows[0]["id"])
	require.Equal(t, cur, rows[0]["period"])
	require.Equal(t, "open", rows[0]["status"])
	require.Len(t, rows[0]["period_start"], 10)
	for _, w := range []string{"employee", "manager", "hr"} {
		s := side(rows[0], w)
		require.Equal(t, false, s["confirmed"])
		require.Nil(t, s["confirmed_at"])
		require.Nil(t, s["by_name"])
		require.Nil(t, s["note"])
	}
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM career_checkins`))
	must(t, do(t, "GET", "/team/career/"+tunde+"/checkins", mgr, nil), 200)
	must(t, do(t, "GET", "/admin/career/employees/"+tunde+"/checkins", hr, nil), 200)
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM career_checkins`), "no read creates a check-in")

	// the employee confirms with a note: waiting for the manager
	r := must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, map[string]any{"note": "  " + secretNote + "  "}), 200)
	d := r.Data()
	require.NotNil(t, d["id"])
	require.Equal(t, "waiting_for_manager", d["status"])
	e := side(d, "employee")
	require.Equal(t, true, e["confirmed"])
	require.NotNil(t, e["confirmed_at"])
	require.NotNil(t, e["by_name"])
	require.Equal(t, secretNote, e["note"])
	require.Equal(t, false, side(d, "manager")["confirmed"])
	id := d["id"]

	// confirming again is a 200 and changes nothing, not even with another note
	r = must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, map[string]any{"note": "different"}), 200)
	require.Equal(t, id, r.Data()["id"])
	require.Equal(t, secretNote, side(r.Data(), "employee")["note"])
	require.Equal(t, e["confirmed_at"], side(r.Data(), "employee")["confirmed_at"])
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_checkins`))

	// the manager sees the employee note, confirms, and the check-in is confirmed
	l := listRows(t, must(t, do(t, "GET", "/team/career/"+tunde+"/checkins", mgr, nil), 200))
	require.Equal(t, secretNote, side(l[0], "employee")["note"])
	require.Equal(t, id, l[0]["id"])
	r = must(t, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+cur+"/confirm", mgr, map[string]any{"note": "Agreed"}), 200)
	require.Equal(t, "confirmed", r.Data()["status"])
	require.Equal(t, "Agreed", side(r.Data(), "manager")["note"])
	r = must(t, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+cur+"/confirm", mgr, nil), 200)
	require.Equal(t, "Agreed", side(r.Data(), "manager")["note"])

	// HR confirmation is separate, optional and changes nothing about the status
	h := listRows(t, must(t, do(t, "GET", "/admin/career/employees/"+tunde+"/checkins", hr, nil), 200))
	require.Equal(t, "Agreed", side(h[0], "manager")["note"])
	require.Equal(t, "confirmed", h[0]["status"])
	require.Equal(t, false, side(h[0], "hr")["confirmed"])
	r = must(t, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+cur+"/hr-confirm", hr, map[string]any{"note": "Mapping reviewed"}), 200)
	require.Equal(t, true, side(r.Data(), "hr")["confirmed"])
	require.Equal(t, "Mapping reviewed", side(r.Data(), "hr")["note"])
	require.Equal(t, "confirmed", r.Data()["status"])
	must(t, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+cur+"/hr-confirm", hr, nil), 200)
	require.Equal(t, 3, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.checkin.confirm' AND object_id=$1`, id))

	// HR alone never makes it confirmed: past period, HR first
	sqlExec(t, tenant, `UPDATE career_plans SET created_at = now() - interval '200 days' WHERE employee_id=$1`, tunde)
	prev := previousPeriod()
	r = must(t, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+prev+"/hr-confirm", hr, nil), 200)
	require.Equal(t, "open", r.Data()["status"])
	// manager first: waiting for the employee
	r = must(t, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+prev+"/confirm", mgr, nil), 200)
	require.Equal(t, "waiting_for_employee", r.Data()["status"])
	r = must(t, do(t, "POST", "/me/career/plan/checkins/"+prev+"/confirm", emp, nil), 200)
	require.Equal(t, "confirmed", r.Data()["status"])
	require.Nil(t, side(r.Data(), "employee")["note"])

	// history: newest first, current period once
	rows = listRows(t, must(t, do(t, "GET", "/me/career/checkins", emp, nil), 200))
	require.Len(t, rows, 2)
	require.Equal(t, cur, rows[0]["period"])
	require.Equal(t, prev, rows[1]["period"])

	// a note is limited to 1000 characters and a bad period is a validation error
	long := strings.Repeat("x", 1001)
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, map[string]any{"note": long}).Status)
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/checkins/2026-Q5/confirm", emp, nil).Status)
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/checkins/nonsense/confirm", emp, nil).Status)
	// before the plan existed
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/checkins/2015-Q1/confirm", emp, nil).Status)
}

func TestCheckinFutureAndPlanState(t *testing.T) {
	tunde, emp := tundeSetup(t)
	f := newFixture(t)
	mapEmp(t, f, f.l1, tunde)
	cur := currentPeriod()

	// no plan, then a draft plan: a check-in needs an active plan
	r := must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, nil), 409)
	require.Contains(t, string(r.Body), "no_plan")
	require.Empty(t, listRows(t, must(t, do(t, "GET", "/me/career/checkins", emp, nil), 200)))
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "draft"}), 201)
	r = must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, nil), 409)
	require.Contains(t, string(r.Body), "plan_not_active")
	require.Empty(t, listRows(t, must(t, do(t, "GET", "/me/career/checkins", emp, nil), 200)), "a draft plan has no check-in")
	must(t, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "active"}), 200)

	// a future period is refused for every role
	mgr, hr := tok(t, tenant, mgrEmail), f.hr
	for _, p := range []string{nextPeriod(), "2099-Q1"} {
		require.Equal(t, 422, do(t, "POST", "/me/career/plan/checkins/"+p+"/confirm", emp, nil).Status, p)
		require.Equal(t, 422, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+p+"/confirm", mgr, nil).Status, p)
		require.Equal(t, 422, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+p+"/hr-confirm", hr, nil).Status, p)
	}
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM career_checkins`))
	must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, nil), 200)
}

func TestCheckinAccessScope(t *testing.T) {
	tunde, emp, mgr, hr, _ := activePlan(t)
	cur := currentPeriod()
	must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, map[string]any{"note": secretNote}), 200)

	// a manager of another line, and an employee, never reach it
	peerEmail, pw := testkit.NewUser(t, tenant)
	peerEmp := outsider(t, 0)
	sqlExec(t, tenant, `UPDATE employees SET user_id=(SELECT id FROM users WHERE email=$2) WHERE id=$1`, peerEmp, peerEmail)
	sqlExec(t, tenant, `INSERT INTO user_roles (tenant_id, user_id, role_id) SELECT app_tenant_id(), u.id, r.id FROM users u, roles r WHERE u.email=$1 AND r.key='manager'`, peerEmail)
	t.Cleanup(func() { sqlExec(t, tenant, `UPDATE employees SET user_id=NULL WHERE id=$1`, peerEmp) })
	peer := testkit.Login(t, tenant, peerEmail, pw).Access
	require.Equal(t, 404, do(t, "GET", "/team/career/"+tunde+"/checkins", peer, nil).Status)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+cur+"/confirm", peer, nil).Status)
	require.Equal(t, 403, do(t, "GET", "/team/career/"+tunde+"/checkins", emp, nil).Status)
	require.Equal(t, 403, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+cur+"/confirm", emp, nil).Status)
	require.Equal(t, 403, do(t, "GET", "/admin/career/employees/"+tunde+"/checkins", emp, nil).Status)
	require.Equal(t, 403, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+cur+"/hr-confirm", mgr, nil).Status)
	require.Equal(t, 401, do(t, "GET", "/me/career/checkins", "", nil).Status)
	// the manager's own record and unknown ids are 404
	require.Equal(t, 404, do(t, "GET", "/team/career/"+empID(t, mgrEmail)+"/checkins", mgr, nil).Status)
	require.Equal(t, 404, do(t, "GET", "/team/career/not-an-id/checkins", mgr, nil).Status)
	require.Equal(t, 404, do(t, "GET", "/admin/career/employees/00000000-0000-4000-8000-000000000001/checkins", hr, nil).Status)

	// a report who left is hidden from the manager
	sqlExec(t, tenant, `UPDATE employees SET status='terminated' WHERE id=$1`, tunde)
	require.Equal(t, 404, do(t, "GET", "/team/career/"+tunde+"/checkins", mgr, nil).Status)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+cur+"/confirm", mgr, nil).Status)
	sqlExec(t, tenant, `UPDATE employees SET status='active' WHERE id=$1`, tunde)
	must(t, do(t, "GET", "/team/career/"+tunde+"/checkins", mgr, nil), 200)

	// an HR admin limited to another entity gets 404, one limited to the employee's entity gets through
	var other string
	sqlRow(t, tenant, `SELECT id::text FROM entities WHERE id <> $1 ORDER BY code LIMIT 1`, []any{entityOf(t, tunde)}, &other)
	out := scopedHR(t, other)
	require.Equal(t, 404, do(t, "GET", "/admin/career/employees/"+tunde+"/checkins", out, nil).Status)
	require.Equal(t, 404, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+cur+"/hr-confirm", out, nil).Status)
	in := scopedHR(t, entityOf(t, tunde))
	must(t, do(t, "GET", "/admin/career/employees/"+tunde+"/checkins", in, nil), 200)
	must(t, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+cur+"/hr-confirm", in, nil), 200)
}

func TestCheckinCrossTenantAndAudit(t *testing.T) {
	tunde, emp, mgr, hr, _ := activePlan(t)
	cur := currentPeriod()
	acme := tok(t, "acme", "admin@acme.test")
	must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, map[string]any{"note": secretNote}), 200)
	must(t, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+cur+"/confirm", mgr, map[string]any{"note": secretNote + "-m"}), 200)
	must(t, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+cur+"/hr-confirm", hr, map[string]any{"note": secretNote + "-h"}), 200)

	require.Equal(t, 404, do(t, "GET", "/admin/career/employees/"+tunde+"/checkins", acme, nil).Status)
	require.Equal(t, 404, do(t, "POST", "/admin/career/employees/"+tunde+"/checkins/"+cur+"/hr-confirm", acme, nil).Status)
	require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM career_checkins`))
	var planID string
	sqlRow(t, tenant, `SELECT id::text FROM career_plans WHERE employee_id=$1 AND status='active'`, []any{tunde}, &planID)
	err := core.WithTenantTx(context.Background(), testkit.TenantID(t, "acme"), func(ctx context.Context, db core.DBTX) error {
		_, e := db.ExecContext(ctx, `INSERT INTO career_checkins (tenant_id, plan_id, period, period_start, period_end) VALUES ($1,$2,'2026-Q1','2026-01-01','2026-03-31')`, testkit.TenantID(t, tenant), planID)
		return e
	})
	require.Error(t, err, "RLS refuses a check-in for another tenant")
	require.Error(t, core.WithTenantTx(context.Background(), testkit.TenantID(t, "acme"), func(ctx context.Context, db core.DBTX) error {
		_, e := db.ExecContext(ctx, `INSERT INTO career_checkins (tenant_id, plan_id, period, period_start, period_end) VALUES ($1,$2,'2026-Q1','2026-01-01','2026-03-31')`, testkit.TenantID(t, "acme"), planID)
		return e
	}), "a composite tenant key refuses a plan of another tenant")
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_checkins WHERE plan_id=$1`, planID))
	require.Error(t, core.WithTenantTx(context.Background(), testkit.TenantID(t, tenant), func(ctx context.Context, db core.DBTX) error {
		_, e := db.ExecContext(ctx, `UPDATE career_checkins SET manager_note='x', manager_confirmed_at=NULL, manager_confirmed_by=NULL`)
		return e
	}), "a note needs its confirmation")

	// the audit trail has one row per confirmation, with ids and period, and never the note text
	require.Equal(t, 3, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.checkin.confirm' AND object_id IN (SELECT id::text FROM career_checkins WHERE plan_id=$1)`, planID))
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM audit_log a WHERE to_jsonb(a)::text LIKE '%SECRETNOTE%'`))
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.checkin.confirm' AND object_id IN (SELECT id::text FROM career_checkins WHERE plan_id=$1) AND (payload::jsonb)->'meta'->>'period' <> $2`, planID, cur))
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.checkin.confirm' AND sensitive`))
}

func tenantID(t *testing.T) uuid.UUID { return uuid.UUID(testkit.TenantID(t, tenant)) }

func notes(t *testing.T, emp, kind string) int {
	return count(t, tenant, `SELECT count(*) FROM notifications n JOIN employees e ON e.tenant_id=n.tenant_id AND e.user_id=n.user_id WHERE e.id=$1 AND n.kind=$2`, emp, kind)
}

func mailsTo(addr string) int {
	n := 0
	for _, m := range core.Mail().(*core.LogMailer).Outbox() {
		if strings.EqualFold(m.To, addr) {
			n++
		}
	}
	return n
}

func TestJobCreatesCheckinsOnceAndRemindersOnce(t *testing.T) {
	cleanJobs(t)
	tunde, emp, _, _, _ := activePlan(t)
	ctx := context.Background()
	now := time.Now().UTC()
	_, _, end := func() (string, time.Time, time.Time) { return periodBounds(now) }()

	// the daily job creates the check-in once; a second run changes nothing
	before := mailsTo(empEmail)
	r1, err := career.RunTenantJobs(ctx, tenantID(t), now)
	require.NoError(t, err)
	require.GreaterOrEqual(t, r1.CheckinsCreated, 1)
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_checkins c JOIN career_plans p ON p.id=c.plan_id WHERE p.employee_id=$1 AND c.period=$2`, tunde, currentPeriod()))
	require.Equal(t, 1, notes(t, tunde, "career.checkin.reminder"))
	require.Equal(t, before+1, mailsTo(empEmail))
	r2, err := career.RunTenantJobs(ctx, tenantID(t), now)
	require.NoError(t, err)
	require.Equal(t, 0, r2.CheckinsCreated)
	require.Equal(t, 0, r2.Reminders)
	require.Equal(t, 1, notes(t, tunde, "career.checkin.reminder"))
	require.Equal(t, before+1, mailsTo(empEmail))
	// the lazy path finds the row the job made
	must(t, do(t, "POST", "/me/career/plan/checkins/"+currentPeriod()+"/confirm", emp, map[string]any{"note": secretNote}), 200)
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_checkins c JOIN career_plans p ON p.id=c.plan_id WHERE p.employee_id=$1`, tunde))

	// the reminder text never carries a note
	var body string
	sqlRow(t, tenant, `SELECT string_agg(title || ' ' || body, ' ') FROM notifications WHERE kind LIKE 'career.%'`, nil, &body)
	require.NotContains(t, body, "SECRETNOTE")
	require.NotContains(t, body, "—")
	if m, ok := core.Mail().(*core.LogMailer).LastTo(empEmail); ok {
		require.NotContains(t, m.Body, "SECRETNOTE")
		require.NotContains(t, m.Body, "—")
	}

	// the manager gets one digest of reports who confirmed and wait for the manager; not twice in the same week
	var mgrEmp string
	sqlRow(t, tenant, `SELECT manager_id::text FROM employees WHERE id=$1`, []any{tunde}, &mgrEmp)
	require.Equal(t, 0, notes(t, mgrEmp, "career.checkin.manager_digest"))
	_, err = career.RunTenantJobs(ctx, tenantID(t), now)
	require.NoError(t, err)
	require.Equal(t, 1, notes(t, mgrEmp, "career.checkin.manager_digest"))
	_, err = career.RunTenantJobs(ctx, tenantID(t), now)
	require.NoError(t, err)
	require.Equal(t, 1, notes(t, mgrEmp, "career.checkin.manager_digest"))
	// once the manager confirmed, the next week brings no digest
	must(t, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+currentPeriod()+"/confirm", tok(t, tenant, mgrEmail), nil), 200)
	_, err = career.RunTenantJobs(ctx, tenantID(t), now.AddDate(0, 0, 7))
	require.NoError(t, err)
	require.Equal(t, 1, notes(t, mgrEmp, "career.checkin.manager_digest"))
	// and a confirmed employee gets no period end reminder
	_, err = career.RunTenantJobs(ctx, tenantID(t), end)
	require.NoError(t, err)
	require.Equal(t, 1, notes(t, tunde, "career.checkin.reminder"))
}

// periodBounds mirrors the quarter rules of the module for the tests.
func periodBounds(t time.Time) (string, time.Time, time.Time) {
	q := (int(t.Month()) - 1) / 3
	start := time.Date(t.Year(), time.Month(q*3+1), 1, 0, 0, 0, 0, time.UTC)
	return quarterLabel(t), start, start.AddDate(0, 3, -1)
}

func TestCheckinReminderStages(t *testing.T) {
	cleanJobs(t)
	tunde, _, _, _, _ := activePlan(t)
	ctx := context.Background()
	now := time.Now().UTC()
	_, _, end := periodBounds(now)
	run := func(at time.Time) {
		_, err := career.RunTenantJobs(ctx, tenantID(t), at)
		require.NoError(t, err)
	}
	run(now)
	n := notes(t, tunde, "career.checkin.reminder")
	require.Equal(t, 1, n, "open")
	// 14 days before the end (or today when closer): one more, once
	t14 := end.AddDate(0, 0, -14)
	if t14.Before(now) {
		t14 = now
	}
	run(t14)
	run(t14)
	if t14.Equal(now) {
		require.Equal(t, 1, notes(t, tunde, "career.checkin.reminder"), "already inside the last 14 days: the open reminder is the t14 one")
	} else {
		require.Equal(t, 2, notes(t, tunde, "career.checkin.reminder"))
	}
	// at the period end, still unconfirmed: one more, once
	before := notes(t, tunde, "career.checkin.reminder")
	run(end)
	run(end)
	require.Equal(t, before+1, notes(t, tunde, "career.checkin.reminder"))
	// the day after: the old period gets nothing more; the next quarter's check-in opens with its own single reminder
	run(end.AddDate(0, 0, 1))
	run(end.AddDate(0, 0, 1))
	require.Equal(t, before+2, notes(t, tunde, "career.checkin.reminder"))
}

func TestJobSkipsDraftTerminatedAndDisabledModule(t *testing.T) {
	cleanJobs(t)
	tunde, emp := tundeSetup(t)
	f := newFixture(t)
	mapEmp(t, f, f.l1, tunde)
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "draft"}), 201)
	ctx := context.Background()
	_, err := career.RunTenantJobs(ctx, tenantID(t), time.Now())
	require.NoError(t, err)
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM career_checkins c JOIN career_plans p ON p.id=c.plan_id WHERE p.employee_id=$1`, tunde), "draft plans get none")
	must(t, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "active"}), 200)
	sqlExec(t, tenant, `UPDATE employees SET status='terminated' WHERE id=$1`, tunde)
	_, err = career.RunTenantJobs(ctx, tenantID(t), time.Now())
	require.NoError(t, err)
	sqlExec(t, tenant, `UPDATE employees SET status='active' WHERE id=$1`, tunde)
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM career_checkins c JOIN career_plans p ON p.id=c.plan_id WHERE p.employee_id=$1`, tunde), "people who left get none")

	// module switched off: nothing is created or sent
	err = core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `UPDATE tenants SET modules=array_remove(modules,'career') WHERE id=$1`, tenantID(t))
		return e
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
			_, e := db.ExecContext(c, `UPDATE tenants SET modules=array_append(array_remove(modules,'career'),'career') WHERE id=$1`, tenantID(t))
			return e
		})
	})
	res, err := career.RunTenantJobs(ctx, tenantID(t), time.Now())
	require.NoError(t, err)
	require.Equal(t, career.JobResult{}, res)
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM career_checkins`))
	require.Equal(t, 0, notes(t, tunde, "career.checkin.reminder"))
}

func dateIn(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02") }

func TestPlanDueDateAndOverdueFlags(t *testing.T) {
	cleanJobs(t)
	f := newFixture(t)
	tunde, emp := tundeSetup(t)
	hr, mgr := f.hr, tok(t, tenant, mgrEmail)
	ent := entityOf(t, tunde)

	// settings: empty at first; group wide HR sets it; validation
	s := must(t, do(t, "GET", "/admin/career/settings", hr, nil), 200).Data()
	require.Nil(t, s["plan_due_date"])
	require.Equal(t, 422, do(t, "PUT", "/admin/career/settings", hr, map[string]any{}).Status, "the key must be present")
	require.Equal(t, 422, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": "tomorrow"}).Status)
	require.Equal(t, 422, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": 5}).Status)
	require.Equal(t, 403, do(t, "GET", "/admin/career/settings", emp, nil).Status)
	require.Equal(t, 403, do(t, "PUT", "/admin/career/settings", mgr, map[string]any{"plan_due_date": dateIn(5)}).Status)
	scoped := scopedHR(t, ent)
	require.Equal(t, 403, do(t, "PUT", "/admin/career/settings", scoped, map[string]any{"plan_due_date": dateIn(5)}).Status, "group scope only")
	must(t, do(t, "GET", "/admin/career/settings", scoped, nil), 200)

	// nothing mapped yet: never overdue, even with a due date in the past
	past := dateIn(-10)
	r := must(t, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": past}), 200)
	require.Equal(t, past, r.Data()["plan_due_date"])
	require.Equal(t, past, must(t, do(t, "GET", "/admin/career/settings", hr, nil), 200).Data()["plan_due_date"])
	d := must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()
	require.Equal(t, past, d["plan_due"])
	require.Equal(t, false, d["plan_overdue"], "not mapped")

	// mapped, no plan: overdue
	mapEmp(t, f, f.l1, tunde)
	d = must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()
	require.Equal(t, true, d["plan_overdue"])
	row := teamRow(t, must(t, do(t, "GET", "/team/career?limit=100", mgr, nil), 200), tunde)
	require.Equal(t, true, row["plan_overdue"])
	require.Equal(t, past, row["plan_due"])
	findAdmin := func() map[string]any {
		for _, x := range must(t, do(t, "GET", "/admin/career/people?limit=200&q=tunde", hr, nil), 200).List() {
			if x.(map[string]any)["employee_id"] == tunde {
				return x.(map[string]any)
			}
		}
		return nil
	}
	ar := findAdmin()
	require.NotNil(t, ar)
	require.Equal(t, true, ar["plan_overdue"])
	require.Equal(t, past, ar["plan_due"])
	coverage := func() int {
		for _, x := range must(t, do(t, "GET", "/admin/career/coverage", hr, nil), 200).List() {
			if x.(map[string]any)["entity_id"] == ent {
				return int(x.(map[string]any)["with_plan_overdue"].(float64))
			}
		}
		return -1
	}
	c1 := coverage()
	require.GreaterOrEqual(t, c1, 1)

	// a plan without a goal is still overdue; one goal ends it; an archived plan does not count
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "draft"}), 201)
	require.Equal(t, true, must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan_overdue"])
	must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("A first goal for the year", nil)), 201)
	require.Equal(t, false, must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan_overdue"])
	require.Equal(t, false, teamRow(t, must(t, do(t, "GET", "/team/career?limit=100", mgr, nil), 200), tunde)["plan_overdue"])
	require.Equal(t, false, findAdmin()["plan_overdue"])
	require.Equal(t, c1-1, coverage())
	must(t, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "archived"}), 200)
	require.Equal(t, true, must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan_overdue"])

	// a due date in the future: informational only, not overdue; and clearing it
	must(t, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": dateIn(20)}), 200)
	d = must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()
	require.Equal(t, dateIn(20), d["plan_due"])
	require.Equal(t, false, d["plan_overdue"])
	must(t, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": nil}), 200)
	d = must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()
	require.Nil(t, d["plan_due"])
	require.Equal(t, false, d["plan_overdue"])
	// overdue never blocks anything: the person can still create a plan
	auditBefore := count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.settings.update'`)
	must(t, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": past}), 200)
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "active"}), 201)
	require.Equal(t, auditBefore+1, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.settings.update'`))
}

func TestPlanDueReminders(t *testing.T) {
	cleanJobs(t)
	f := newFixture(t)
	tunde, emp := tundeSetup(t)
	mapEmp(t, f, f.l1, tunde)
	hr := f.hr
	ctx := context.Background()
	run := func(at time.Time) {
		_, err := career.RunTenantJobs(ctx, tenantID(t), at)
		require.NoError(t, err)
	}
	now := time.Now().UTC()
	day := func(n int) time.Time { return now.AddDate(0, 0, n) }
	must(t, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": dateIn(40)}), 200)

	run(now) // 40 days out: nothing yet
	require.Equal(t, 0, notes(t, tunde, "career.plan.due"))
	run(day(10)) // 30 days out
	run(day(10))
	require.Equal(t, 1, notes(t, tunde, "career.plan.due"))
	run(day(20)) // inside 30 and outside 7: the same stage, no repeat
	require.Equal(t, 1, notes(t, tunde, "career.plan.due"))
	run(day(33)) // 7 days out
	run(day(33))
	require.Equal(t, 2, notes(t, tunde, "career.plan.due"))
	// after the date: weekly, at most 8 times
	for w := 0; w < 12; w++ {
		run(day(41 + 7*w))
		run(day(41 + 7*w))
	}
	require.Equal(t, 2+8, notes(t, tunde, "career.plan.due"))
	var mailBody string
	m, ok := core.Mail().(*core.LogMailer).LastTo(empEmail)
	require.True(t, ok)
	mailBody = m.Body
	require.NotContains(t, mailBody, "—")
	require.Contains(t, mailBody, "development plan")

	// somebody with a plan and a goal is left alone, and so is an unmapped person
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "draft"}), 201)
	must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("My goal text must stay out of mail", nil)), 201)
	must(t, do(t, "PUT", "/admin/career/settings", hr, map[string]any{"plan_due_date": dateIn(5)}), 200)
	run(now)
	require.Equal(t, 10, notes(t, tunde, "career.plan.due"))
	var all string
	sqlRow(t, tenant, `SELECT coalesce(string_agg(title || ' ' || body, ' '), '') FROM notifications WHERE kind LIKE 'career.%'`, nil, &all)
	require.NotContains(t, all, "My goal text")
	sqlExec(t, tenant, `DELETE FROM career_employee_levels WHERE employee_id=$1`, tunde)
	sqlExec(t, tenant, `DELETE FROM career_goals WHERE plan_id IN (SELECT id FROM career_plans WHERE employee_id=$1)`, tunde)
	run(now)
	require.Equal(t, 10, notes(t, tunde, "career.plan.due"), "unmapped people are not reminded")
}
