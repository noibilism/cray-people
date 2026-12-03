package lifecycle_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/integrations"
	"crayhr/app/modules/lifecycle"
	"crayhr/app/testkit"
)

func TestHireCreatesOnboardingCaseWithDatedTasks(t *testing.T) {
	u := login(t)
	e := env(t, "cray")
	start := midnight(9)
	emp, id := e.hire(t, start)
	require.NotEmpty(t, id)
	// replaying the event does not duplicate the case or its tasks
	e.emit(t, "employee.hired", map[string]any{"employee_id": emp.String(), "start_date": day(start)})
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM lifecycle_cases WHERE tenant_id=$1 AND employee_id=$2 AND kind='onboarding'`, e.id, emp))
	require.Equal(t, 10, e.count(t, `SELECT count(*) FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2`, e.id, id))
	// provisioning was requested for the joiner
	require.Positive(t, e.count(t, `SELECT count(*) FROM domain_events WHERE tenant_id=$1 AND name='provisioning.requested' AND payload->>'employee_id'=$2 AND payload->>'kind'='joiner'`, e.id, emp.String()))
	require.Positive(t, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND kind='create'`, e.id, emp))

	d := call(t, "GET", "/admin/onboarding/"+id, u.hr, nil)
	require.Equal(t, 200, d.Status, string(d.Body))
	require.Equal(t, "preboarding", d.Data()["status"])
	require.Equal(t, day(start), d.Data()["start_date"])
	require.Equal(t, float64(10), d.Data()["tasks_total"])
	require.NotEmpty(t, d.Data()["provisioning"])
	require.NotNil(t, d.Data()["activation_at"])
	require.NotNil(t, d.Data()["create_accounts_at"])
	require.NotNil(t, d.Data()["pack"])
	tasks := d.Data()["tasks"].([]any)
	first := tasks[0].(map[string]any)
	require.Equal(t, "Sign employment contract", first["title"])
	require.Equal(t, day(start.AddDate(0, 0, -7)), first["due_at"], "due date is the offset from the start date")
	require.Equal(t, "Employee", first["owner"])
	for _, raw := range tasks {
		m := raw.(map[string]any)
		if m["key"] == "payroll" {
			require.Equal(t, true, m["blocked"])
			require.Equal(t, []any{"Add bank and tax details"}, m["blocked_by"])
		}
	}

	l := call(t, "GET", "/admin/onboarding?q=Person&limit=100", u.hr, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Contains(t, string(l.Body), id)
	require.NotNil(t, l.JSON()["page"])
	require.Equal(t, 422, call(t, "GET", "/admin/onboarding?status=weird", u.hr, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/onboarding?limit=abc", u.hr, nil).Status)
	require.Equal(t, 200, call(t, "GET", "/admin/onboarding?status=all&q=%25_", u.hr, nil).Status)
	// IDOR
	require.Equal(t, 404, call(t, "GET", "/admin/onboarding/"+id, u.acme, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/onboarding/nope", u.hr, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/offboarding/"+id, u.hr, nil).Status, "an onboarding case is not an offboarding case")
}

func TestTaskCompletionRulesByOwnerRoleAndDependencies(t *testing.T) {
	u := login(t)
	e := env(t, "cray")
	_, id := e.hire(t, midnight(5))
	path := func(key string) string {
		return "/admin/onboarding/" + id + "/tasks/" + taskID(t, e, id, key) + "/complete"
	}
	// HR holds lifecycle:manage but neither assets nor payroll permissions
	require.Equal(t, 403, call(t, "POST", path("laptop"), u.hr, nil).Status, "device tasks belong to IT")
	require.Equal(t, 403, call(t, "POST", path("payroll"), u.hr, nil).Status, "payroll tasks belong to finance")
	require.Equal(t, 200, call(t, "POST", path("desk"), u.hr, nil).Status)
	require.Equal(t, 409, call(t, "POST", path("desk"), u.hr, nil).Status, "already complete")
	// IT can do device tasks
	lap := call(t, "POST", path("laptop"), u.it, nil)
	require.Equal(t, 200, lap.Status, string(lap.Body))
	require.Equal(t, true, lap.Data()["done"])
	// finance cannot reach the admin route at all, the owner can, but only after the dependency is done
	require.Equal(t, 403, call(t, "POST", path("payroll"), u.finance, nil).Status)
	blocked := call(t, "POST", path("payroll"), u.owner, nil)
	require.Equal(t, 409, blocked.Status, string(blocked.Body))
	require.Contains(t, string(blocked.Body), "Waiting for")
	require.Equal(t, 200, call(t, "POST", path("bank"), u.owner, nil).Status)
	require.Equal(t, 200, call(t, "POST", path("payroll"), u.owner, nil).Status)
	// unknown task, other tenant
	require.Equal(t, 404, call(t, "POST", "/admin/onboarding/"+id+"/tasks/"+uuid.NewString()+"/complete", u.hr, nil).Status)
	require.Equal(t, 404, call(t, "POST", path("welcome"), u.acme, nil).Status)
	// finish everything: the case closes itself
	for _, k := range []string{"contract", "accounts", "welcome", "handbook", "security", "checkin"} {
		r := call(t, "POST", path(k), u.owner, nil)
		require.Equal(t, 200, r.Status, k+" "+string(r.Body))
	}
	require.Equal(t, "completed", e.scalar(t, `SELECT status FROM lifecycle_cases WHERE tenant_id=$1 AND id=$2`, e.id, id))
	require.Equal(t, 409, call(t, "POST", path("welcome"), u.owner, nil).Status)
	require.Equal(t, "completed", call(t, "GET", "/admin/onboarding/"+id, u.hr, nil).Data()["status"])
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM domain_events WHERE tenant_id=$1 AND name='lifecycle.case.completed' AND payload->>'case_id'=$2`, e.id, id))
}

func TestEmployeeAndManagerTaskRoutes(t *testing.T) {
	u := login(t)
	e := env(t, "acme")
	// make the acme admin the employee of a fresh case, and put the seeded link back afterwards
	var userID uuid.UUID
	var original uuid.NullUUID
	e.tx(t, func(c context.Context, db core.DBTX) error {
		if err := db.QueryRowContext(c, `SELECT id FROM users WHERE tenant_id=$1 AND lower(email)='admin@acme.test'`, e.id).Scan(&userID); err != nil {
			return err
		}
		err := db.QueryRowContext(c, `UPDATE employees SET user_id=NULL WHERE tenant_id=$1 AND user_id=$2 RETURNING id`, e.id, userID).Scan(&original)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	emp, id := e.hire(t, midnight(4))
	e.exec(t, `UPDATE employees SET user_id=$3 WHERE tenant_id=$1 AND id=$2`, e.id, emp, userID)
	t.Cleanup(func() {
		e.exec(t, `UPDATE employees SET user_id=NULL WHERE tenant_id=$1 AND id=$2`, e.id, emp)
		if original.Valid {
			e.exec(t, `UPDATE employees SET user_id=$3 WHERE tenant_id=$1 AND id=$2`, e.id, original.UUID, userID)
		}
	})

	me := call(t, "GET", "/me/onboarding", u.acme, nil)
	require.Equal(t, 200, me.Status, string(me.Body))
	require.Equal(t, id, me.Data()["case_id"])
	mine := me.Data()["tasks"].([]any)
	require.NotEmpty(t, mine)
	for _, raw := range mine {
		m := raw.(map[string]any)
		require.Equal(t, "employee", m["owner_role"], "employees only see their own tasks")
		require.Contains(t, m, "complete")
		require.Contains(t, m, "due_date")
	}
	contract := taskID(t, e, id, "contract")
	r := call(t, "POST", "/me/onboarding/tasks/"+contract+"/complete", u.acme, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, 409, call(t, "POST", "/me/onboarding/tasks/"+contract+"/complete", u.acme, nil).Status)
	// a task owned by someone else is not theirs to complete, a task of another case does not exist for them
	require.Equal(t, 403, call(t, "POST", "/me/onboarding/tasks/"+taskID(t, e, id, "laptop")+"/complete", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/me/onboarding/tasks/"+uuid.NewString()+"/complete", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/me/onboarding/tasks/nope/complete", u.acme, nil).Status)
	// the dependency (work accounts) is not done yet
	hb := call(t, "POST", "/me/onboarding/tasks/"+taskID(t, e, id, "handbook")+"/complete", u.acme, nil)
	require.Equal(t, 409, hb.Status, string(hb.Body))
	// a user with no employee record gets an empty checklist, and cannot complete anyone's task
	require.Empty(t, call(t, "GET", "/me/onboarding", u.owner, nil).Data()["tasks"])
	require.Equal(t, 404, call(t, "POST", "/me/onboarding/tasks/"+contract+"/complete", u.owner, nil).Status)

	// manager route (cray): the line manager sees the report's case and completes manager owned tasks only
	c := env(t, "cray")
	cemp, cid := c.hire(t, midnight(6))
	c.exec(t, `UPDATE employees SET manager_id=(SELECT id FROM employees WHERE tenant_id=$1 AND lower(work_email)='kwame.mensah@cray.test') WHERE tenant_id=$1 AND id=$2`, c.id, cemp)
	tl := call(t, "GET", "/team/onboarding?limit=100", u.mgr, nil)
	require.Equal(t, 200, tl.Status, string(tl.Body))
	require.Contains(t, string(tl.Body), cid)
	td := call(t, "GET", "/team/onboarding/"+cid, u.mgr, nil)
	require.Equal(t, 200, td.Status, string(td.Body))
	welcome := taskID(t, c, cid, "welcome")
	require.Equal(t, 200, call(t, "POST", "/team/onboarding/"+cid+"/tasks/"+welcome+"/complete", u.mgr, nil).Status)
	require.Equal(t, 403, call(t, "POST", "/team/onboarding/"+cid+"/tasks/"+taskID(t, c, cid, "desk")+"/complete", u.mgr, nil).Status)
	// HR is not this person's manager: the case does not exist on the team routes
	other := c.scalar(t, `SELECT c.id::text FROM lifecycle_cases c JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.employee_id
		WHERE c.tenant_id=$1 AND c.kind='onboarding' AND e.manager_id IS DISTINCT FROM (SELECT id FROM employees WHERE tenant_id=$1 AND lower(work_email)='kwame.mensah@cray.test') LIMIT 1`, c.id)
	require.Equal(t, 404, call(t, "GET", "/team/onboarding/"+other, u.mgr, nil).Status, "not their report")
	require.Equal(t, 404, call(t, "POST", "/team/onboarding/"+other+"/tasks/"+taskID(t, c, other, "welcome")+"/complete", u.mgr, nil).Status)
	require.NotContains(t, string(call(t, "GET", "/team/onboarding?limit=100", u.mgr, nil).Body), other)
	require.Equal(t, 404, call(t, "POST", "/team/onboarding/"+uuid.NewString()+"/tasks/"+welcome+"/complete", u.mgr, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/team/onboarding/nope", u.mgr, nil).Status)
}

func TestAssetAndProvisioningEventsCompleteTasks(t *testing.T) {
	e := env(t, "acme")
	emp, id := e.hire(t, midnight(-1))
	laptop := uuid.New()
	e.emit(t, "asset.assigned", map[string]any{"asset_id": laptop.String(), "employee_id": emp.String(), "name": "MacBook Pro", "tag": "MBP-1"})
	require.Equal(t, "done", e.scalar(t, `SELECT status FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='laptop'`, e.id, id))
	require.Equal(t, "true", e.scalar(t, `SELECT auto::text FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='laptop'`, e.id, id))
	// bad payloads and unknown people are ignored, never an error
	e.emit(t, "asset.assigned", map[string]any{"asset_id": "x", "employee_id": emp.String()})
	e.emit(t, "asset.assigned", map[string]any{"asset_id": uuid.NewString(), "employee_id": uuid.NewString()})
	e.emit(t, "asset.returned", map[string]any{"employee_id": "x"})

	// the planner scheduled the accounts; once they are active the provisioning task completes by itself
	n, err := integrations.RunDue(context.Background(), e.id, time.Now().UTC().Add(48*time.Hour), 0)
	require.NoError(t, err)
	require.Positive(t, n)
	require.Equal(t, "done", e.scalar(t, `SELECT status FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='accounts'`, e.id, id))
}

func TestOffboardingFullFlow(t *testing.T) {
	u := login(t)
	e := env(t, "acme")
	emp, _ := e.newEmployee(t, "Finance", midnight(-200), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'slack','U-off','active')`, e.id, emp)
	last := midnight(7)

	// validation
	for _, b := range []map[string]any{
		{"employee_id": emp.String(), "last_day": "soon", "reason": "resignation"},
		{"employee_id": emp.String(), "last_day": day(last), "reason": "vibes"},
		{"employee_id": "nope", "last_day": day(last), "reason": "resignation"},
		{"employee_id": uuid.NewString(), "last_day": day(last), "reason": "resignation"},
		{"employee_id": emp.String(), "last_day": day(midnight(900)), "reason": "resignation"},
		{"employee_id": emp.String(), "last_day": day(last), "reason": "resignation", "extra": 1},
	} {
		require.Equal(t, 422, call(t, "POST", "/admin/offboarding", u.acme, b).Status, "%v", b)
	}
	s := call(t, "POST", "/admin/offboarding", u.acme, map[string]any{"employee_id": emp.String(), "last_day": day(last), "reason": "resignation"})
	require.Equal(t, 201, s.Status, string(s.Body))
	id := s.Data()["id"].(string)
	require.Equal(t, "scheduled", s.Data()["status"])
	require.Equal(t, "scheduled", s.Data()["access_status"])
	require.Len(t, s.Data()["tasks"], 7)
	require.Equal(t, 409, call(t, "POST", "/admin/offboarding", u.acme, map[string]any{"employee_id": emp.String(), "last_day": day(last), "reason": "resignation"}).Status)
	// leaver plan exists (suspend at 17:00 on the last day, delete after 90 days)
	require.Equal(t, 2, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack' AND event_kind='leaver' AND status='pending'`, e.id, emp))
	require.Positive(t, e.count(t, `SELECT count(*) FROM domain_events WHERE tenant_id=$1 AND name='offboarding.started' AND payload->>'case_id'=$2`, e.id, id))

	l := call(t, "GET", "/admin/offboarding?q=Person", u.acme, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Contains(t, string(l.Body), id)
	require.Equal(t, 422, call(t, "GET", "/admin/offboarding?status=weird", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/offboarding/"+id, u.hr, nil).Status, "other tenant")
	require.Equal(t, 404, call(t, "POST", "/admin/offboarding/"+id+"/revoke-access", u.hr, nil).Status)

	// handover, exit interview, final pay
	h := call(t, "POST", "/admin/offboarding/"+id+"/handover", u.acme, map[string]any{"items": []map[string]any{{"label": "Files", "value": "To manager"}}})
	require.Equal(t, 200, h.Status, string(h.Body))
	require.Len(t, h.Data()["handover"], 1)
	require.Equal(t, 422, call(t, "POST", "/admin/offboarding/"+id+"/handover", u.acme, map[string]any{"items": []map[string]any{{"label": "", "value": "x"}}}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/offboarding/"+id+"/exit-interview", u.acme, map[string]any{"status": "scheduled"}).Status, "needs a time")
	require.Equal(t, 422, call(t, "POST", "/admin/offboarding/"+id+"/exit-interview", u.acme, map[string]any{"status": "scheduled", "scheduled_at": day(midnight(3)), "notes": "early"}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/offboarding/"+id+"/exit-interview", u.acme, map[string]any{"status": "scheduled", "scheduled_at": "tomorrow"}).Status)
	sc := call(t, "POST", "/admin/offboarding/"+id+"/exit-interview", u.acme, map[string]any{"status": "scheduled", "scheduled_at": midnight(3).Add(10 * time.Hour).Format(time.RFC3339)})
	require.Equal(t, 200, sc.Status, string(sc.Body))
	require.Equal(t, "scheduled", sc.Data()["exit_interview"].(map[string]any)["status"])
	dn := call(t, "POST", "/admin/offboarding/"+id+"/exit-interview", u.acme, map[string]any{"status": "done", "notes": "Wants a bigger challenge."})
	require.Equal(t, 200, dn.Status, string(dn.Body))
	require.Equal(t, "done", e.scalar(t, `SELECT status FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='exit_interview'`, e.id, id), "finishing the interview ticks the checklist")
	fp := call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.acme, map[string]any{"status": "ready", "currency": "GBP", "amount_minor": 123456, "notes": "Includes 9 days leave"})
	require.Equal(t, 200, fp.Status, string(fp.Body))
	require.Equal(t, float64(123456), fp.Data()["final_pay"].(map[string]any)["amount"])
	require.Positive(t, e.count(t, `SELECT count(*) FROM domain_events WHERE tenant_id=$1 AND name='offboarding.final_pay.flagged' AND payload->>'case_id'=$2`, e.id, id))
	require.Equal(t, 422, call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.acme, map[string]any{"amount_minor": 5}).Status, "amount needs a currency")
	require.Equal(t, 422, call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.acme, map[string]any{"status": "weird"}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.acme, map[string]any{"currency": "gbp", "amount_minor": 1}).Status)

	// devices come back
	a1, a2 := uuid.New(), uuid.New()
	e.emit(t, "asset.assigned", map[string]any{"asset_id": a1.String(), "employee_id": emp.String(), "name": "Laptop"})
	e.emit(t, "asset.assigned", map[string]any{"asset_id": a2.String(), "employee_id": emp.String(), "name": "Phone"})
	require.Equal(t, "open", e.scalar(t, `SELECT status FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='assets'`, e.id, id))
	e.emit(t, "asset.returned", map[string]any{"asset_id": a1.String(), "employee_id": emp.String()})
	require.Equal(t, "open", e.scalar(t, `SELECT status FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='assets'`, e.id, id), "one device is still out")
	e.emit(t, "asset.returned", map[string]any{"asset_id": a2.String(), "employee_id": emp.String()})
	require.Equal(t, "done", e.scalar(t, `SELECT status FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='assets'`, e.id, id))
	d := call(t, "GET", "/admin/offboarding/"+id, u.acme, nil)
	require.Len(t, d.Data()["assets"], 2)

	// revoke access now: plan brought forward, then the worker finishes it and the checklist follows
	rv := call(t, "POST", "/admin/offboarding/"+id+"/revoke-access", u.acme, nil)
	require.Equal(t, 200, rv.Status, string(rv.Body))
	require.Equal(t, "revoked", rv.Data()["access_status"])
	require.Equal(t, 409, call(t, "POST", "/admin/offboarding/"+id+"/revoke-access", u.acme, nil).Status)
	n, err := integrations.RunDue(context.Background(), e.id, time.Now().UTC().Add(time.Minute), 0)
	require.NoError(t, err)
	require.Positive(t, n)
	require.Equal(t, "done", e.scalar(t, `SELECT status FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key='access'`, e.id, id))
	require.Equal(t, "suspended", e.scalar(t, `SELECT state FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack'`, e.id, emp))

	// remaining tasks by their owners; the case closes
	for _, k := range []string{"notice", "handover", "final_pay", "clearance"} {
		r := call(t, "POST", "/admin/offboarding/"+id+"/tasks/"+taskID(t, e, id, k)+"/complete", u.acme, nil)
		require.Equal(t, 200, r.Status, k+" "+string(r.Body))
	}
	require.Equal(t, "completed", call(t, "GET", "/admin/offboarding/"+id, u.acme, nil).Data()["status"])
	require.Equal(t, 409, call(t, "POST", "/admin/offboarding/"+id+"/revoke-access", u.acme, nil).Status)

	// retention: 90 days after the last day the personal notes are erased, once
	require.Equal(t, 0, mustRetention(t, e, time.Now().UTC()))
	e.exec(t, `UPDATE lifecycle_cases SET retention_until=current_date - 1 WHERE tenant_id=$1 AND id=$2`, e.id, id)
	require.Equal(t, 1, mustRetention(t, e, time.Now().UTC()))
	require.Equal(t, 0, mustRetention(t, e, time.Now().UTC()))
	z := call(t, "GET", "/admin/offboarding/"+id, u.acme, nil)
	require.Equal(t, "archived", z.Data()["status"])
	require.Empty(t, z.Data()["handover"])
	require.Empty(t, z.Data()["exit_interview"].(map[string]any)["notes"])
	require.Equal(t, 409, call(t, "POST", "/admin/offboarding/"+id+"/handover", u.acme, map[string]any{"items": []map[string]any{}}).Status)
	require.Equal(t, 409, call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.acme, nil).Status)
	require.Positive(t, e.count(t, `SELECT count(*) FROM domain_events WHERE tenant_id=$1 AND name='offboarding.retention.purged' AND payload->>'case_id'=$2`, e.id, id))
}

func mustRetention(t *testing.T, e tenantEnv, now time.Time) int {
	t.Helper()
	n, err := lifecycle.RunRetention(context.Background(), e.id, now)
	require.NoError(t, err)
	return n
}

func TestFinalPayAmountNeedsPayrollAccess(t *testing.T) {
	u := login(t)
	e := env(t, "cray")
	emp, _ := e.newEmployee(t, "Finance", midnight(-90), "active")
	s := call(t, "POST", "/admin/offboarding", u.hr, map[string]any{"employee_id": emp.String(), "last_day": day(midnight(20)), "reason": "other"})
	require.Equal(t, 201, s.Status, string(s.Body))
	id := s.Data()["id"].(string)
	require.Equal(t, 403, call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.hr, map[string]any{"currency": "NGN", "amount_minor": 100}).Status)
	flag := call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.hr, map[string]any{"notes": "check leave balance"})
	require.Equal(t, 200, flag.Status, string(flag.Body))
	require.Equal(t, "flagged", flag.Data()["final_pay"].(map[string]any)["status"])
	require.Equal(t, 200, call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.owner, map[string]any{"status": "paid", "currency": "NGN", "amount_minor": 100}).Status)
	require.Equal(t, 409, call(t, "POST", "/admin/offboarding/"+id+"/final-pay", u.owner, map[string]any{"status": "ready"}).Status, "paid is final")
	// starting offboarding moves the employee to notice (people subscribes to offboarding.started) but never terminates
	require.Equal(t, "notice", e.scalar(t, `SELECT status FROM employees WHERE tenant_id=$1 AND id=$2`, e.id, emp))
	// leaving employees already offboarded cannot be started twice, and terminated ones are refused
	e.exec(t, `UPDATE employees SET status='terminated' WHERE tenant_id=$1 AND id=$2`, e.id, emp)
	require.Equal(t, 409, call(t, "POST", "/admin/offboarding", u.hr, map[string]any{"employee_id": emp.String(), "last_day": day(midnight(2)), "reason": "other"}).Status)
}

func TestTerminatedEventOpensOffboardingAndCancelsOnboarding(t *testing.T) {
	e := env(t, "acme")
	emp, id := e.hire(t, midnight(30))
	e.emit(t, "employee.terminated", map[string]any{"employee_id": emp.String(), "last_day": day(midnight(5)), "reason": "dismissal"})
	require.Equal(t, "cancelled", e.scalar(t, `SELECT status FROM lifecycle_cases WHERE tenant_id=$1 AND id=$2`, e.id, id))
	require.Equal(t, "dismissal", e.scalar(t, `SELECT reason FROM lifecycle_cases WHERE tenant_id=$1 AND employee_id=$2 AND kind='offboarding'`, e.id, emp))
	e.emit(t, "employee.terminated", map[string]any{"employee_id": emp.String(), "last_day": day(midnight(5)), "reason": "bogus"})
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM lifecycle_cases WHERE tenant_id=$1 AND employee_id=$2 AND kind='offboarding'`, e.id, emp))
	// events about unknown people or with garbage are ignored and never roll back the emitter
	e.emit(t, "employee.terminated", map[string]any{"employee_id": uuid.NewString()})
	e.emit(t, "employee.terminated", map[string]any{"employee_id": "x"})
	e.emit(t, "employee.hired", map[string]any{"employee_id": uuid.NewString(), "start_date": day(midnight(1))})
	e.emit(t, "provisioning.action.done", map[string]any{"employee_id": "x"})
}

func TestSeededCases(t *testing.T) {
	e := env(t, "cray")
	require.GreaterOrEqual(t, e.count(t, `SELECT count(*) FROM lifecycle_cases WHERE tenant_id=$1 AND kind='onboarding'`, e.id), 6)
	require.GreaterOrEqual(t, e.count(t, `SELECT count(*) FROM lifecycle_cases WHERE tenant_id=$1 AND kind='offboarding'`, e.id), 2)
	u := login(t)
	l := call(t, "GET", "/admin/offboarding?status=all&limit=100", u.hr, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.GreaterOrEqual(t, len(l.List()), 2)
	// Tunde's own checklist is seeded for the employee screen
	me := call(t, "GET", "/me/onboarding", u.emp, nil)
	require.Equal(t, 200, me.Status, string(me.Body))
	require.NotEmpty(t, me.Data()["tasks"])
}

func TestListQueryCountDoesNotGrowWithRows(t *testing.T) {
	// The list endpoints batch their lookups (one tally query for any number of rows). Prove it for the shared
	// helper with a counting connection, and prove the endpoint cost is flat in the page size.
	e := env(t, "cray")
	var ids []uuid.UUID
	e.tx(t, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT id FROM employees WHERE tenant_id=$1 LIMIT 60`, e.id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	cdb := &countingDB{}
	e.tx(t, func(c context.Context, db core.DBTX) error {
		cdb.DBTX = db
		for _, n := range []int{1, 10, 60} {
			cdb.n = 0
			_, err := integrations.ActionCountsFor(c, cdb, e.id, ids[:n], "joiner")
			require.NoError(t, err)
			require.Equal(t, 1, cdb.n, "one query for %d employees", n)
		}
		return nil
	})
	u := login(t)
	small := medianMs(t, "/admin/onboarding?limit=1", u.hr)
	big := medianMs(t, "/admin/onboarding?limit=100", u.hr)
	require.Less(t, big, small*15+30, "list latency must not scale per row (small %vms, big %vms)", small, big)
}

type countingDB struct {
	core.DBTX
	n int
}

func (c *countingDB) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	c.n++
	return c.DBTX.QueryContext(ctx, q, a...)
}

func medianMs(t *testing.T, path string, tok testkit.Tokens) float64 {
	t.Helper()
	var ds []float64
	for i := 0; i < 7; i++ {
		s := time.Now()
		require.Equal(t, 200, call(t, "GET", path, tok, nil).Status)
		ds = append(ds, float64(time.Since(s).Microseconds())/1000)
	}
	for i := range ds {
		for j := i + 1; j < len(ds); j++ {
			if ds[j] < ds[i] {
				ds[i], ds[j] = ds[j], ds[i]
			}
		}
	}
	return ds[len(ds)/2]
}

func BenchmarkListOnboarding(b *testing.B) {
	testkit.Boot(b)
	tok := testkit.Demo(b, "cray", "amina.okafor@cray.test")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: "/admin/onboarding?limit=100", Token: tok.Access})
		if r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkOffboardingDetail(b *testing.B) {
	testkit.Boot(b)
	tok := testkit.Demo(b, "cray", "amina.okafor@cray.test")
	l := testkit.Do(b, testkit.Req{Path: "/admin/offboarding", Token: tok.Access})
	id := l.List()[0].(map[string]any)["id"].(string)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if r := testkit.Do(b, testkit.Req{Path: "/admin/offboarding/" + id, Token: tok.Access}); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}
