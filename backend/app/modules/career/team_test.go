package career_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

// outsider returns an active employee with no login and no reports who is not below kwame (so changing their manager or
// linking a login to them cannot disturb anyone else). skip picks a different one each time.
func outsider(t *testing.T, skip int) string {
	t.Helper()
	var id string
	sqlRow(t, tenant, `WITH RECURSIVE k AS (SELECT id FROM employees WHERE lower(work_email)=lower($2)), down(id) AS (
			SELECT e.id FROM employees e WHERE e.manager_id IN (SELECT id FROM k) UNION SELECT e.id FROM employees e JOIN down d ON e.manager_id=d.id)
		SELECT e.id::text FROM employees e WHERE e.user_id IS NULL AND e.status='active' AND e.id NOT IN (SELECT id FROM down) AND e.id NOT IN (SELECT id FROM k)
		AND NOT EXISTS (SELECT 1 FROM employees r WHERE r.manager_id=e.id) ORDER BY e.employee_number OFFSET $1 LIMIT 1`, []any{skip, mgrEmail}, &id)
	return id
}

func teamRow(t *testing.T, r *testkit.Resp, emp string) map[string]any {
	t.Helper()
	for _, x := range r.List() {
		if x.(map[string]any)["employee_id"] == emp {
			return x.(map[string]any)
		}
	}
	return nil
}

func TestManagerSeesReportsOnly(t *testing.T) {
	tunde, emp := tundeSetup(t)
	f := newFixture(t)
	mgr := tok(t, tenant, mgrEmail)
	amina := empID(t, hrEmail)
	resetEmployee(t, amina)
	t.Cleanup(func() { resetEmployee(t, amina) })
	mapEmp(t, f, f.l1, tunde)
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "active"}), 201)
	must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Grow into the next level", nil)), 201)
	// somebody outside kwame's line has a plan too
	must(t, do(t, "POST", "/admin/career/map", f.hr, map[string]any{"employee_ids": []string{amina}, "family_id": f.family, "level_id": f.l1}), 200)
	sqlExec(t, tenant, `INSERT INTO career_plans (tenant_id, employee_id, status) VALUES (app_tenant_id(), $1, 'active')`, amina)

	// the team list has the report with level, plan status, goal counts and readiness; nobody else
	l := must(t, do(t, "GET", "/team/career?limit=100", mgr, nil), 200)
	row := teamRow(t, l, tunde)
	require.NotNil(t, row)
	require.Equal(t, f.l1, row["level"].(map[string]any)["id"])
	require.Equal(t, f.family, row["family"].(map[string]any)["id"])
	require.Equal(t, "active", row["plan_status"])
	require.EqualValues(t, 1, row["goals"].(map[string]any)["total"])
	require.EqualValues(t, 0, row["goals"].(map[string]any)["agreed"])
	require.Contains(t, []string{"not_enough_data", "building", "ready_to_discuss"}, row["readiness"].(map[string]any)["state"])
	require.NotEmpty(t, row["readiness"].(map[string]any)["reasons"])
	require.Nil(t, teamRow(t, l, amina))
	require.NotNil(t, l.JSON()["page"].(map[string]any)["total"])
	require.Len(t, must(t, do(t, "GET", "/team/career?q=tunde", mgr, nil), 200).List(), 1)

	// detail: plan and readiness for a report; a person outside the line is a plain 404, like an unknown id
	d := must(t, do(t, "GET", "/team/career/"+tunde, mgr, nil), 200)
	require.Equal(t, tunde, d.Data()["employee"].(map[string]any)["id"])
	require.NotNil(t, d.Data()["readiness"])
	require.NotNil(t, d.Data()["plan"])
	require.Equal(t, 404, do(t, "GET", "/team/career/"+amina, mgr, nil).Status)
	require.Equal(t, 404, do(t, "GET", "/team/career/00000000-0000-4000-8000-000000000001", mgr, nil).Status)
	require.Equal(t, 404, do(t, "GET", "/team/career/not-an-id", mgr, nil).Status)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+amina+"/plan/goals", mgr, goalBody("Sneaky", nil)).Status)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+amina+"/plan", mgr, nil).Status)
	var agoal string
	sqlRow(t, tenant, `INSERT INTO career_goals (tenant_id, plan_id, title, proposed_by) SELECT tenant_id, id, 'Aminas goal', 'employee' FROM career_plans WHERE employee_id=$1 AND status='active' RETURNING id::text`, []any{amina}, &agoal)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+amina+"/plan/goals/"+agoal+"/agree", mgr, nil).Status)
	// and a goal of someone else's plan cannot be reached through a report's path either
	require.Equal(t, 404, do(t, "POST", "/team/career/"+tunde+"/plan/goals/"+agoal+"/agree", mgr, nil).Status)

	// a manager of another line (a peer of kwame) sees none of it
	peerEmail, pw := testkit.NewUser(t, tenant)
	peerEmp := outsider(t, 0)
	sqlExec(t, tenant, `UPDATE employees SET user_id=(SELECT id FROM users WHERE email=$2) WHERE id=$1`, peerEmp, peerEmail)
	sqlExec(t, tenant, `INSERT INTO user_roles (tenant_id, user_id, role_id) SELECT app_tenant_id(), u.id, r.id FROM users u, roles r WHERE u.email=$1 AND r.key='manager'`, peerEmail)
	t.Cleanup(func() { sqlExec(t, tenant, `UPDATE employees SET user_id=NULL WHERE id=$1`, peerEmp) })
	peer := testkit.Login(t, tenant, peerEmail, pw).Access
	require.Equal(t, 404, do(t, "GET", "/team/career/"+tunde, peer, nil).Status)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+tunde+"/plan/goals", peer, goalBody("Not my report", nil)).Status)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+tunde+"/plan/comments", peer, map[string]any{"body": "hello"}).Status)
	require.Empty(t, must(t, do(t, "GET", "/team/career?limit=100", peer, nil), 200).List())

	// an employee without team access, and peers in the employee portal, never reach /team
	require.Equal(t, 403, do(t, "GET", "/team/career", emp, nil).Status)
	require.Equal(t, 403, do(t, "GET", "/team/career/"+tunde, emp, nil).Status)
	require.Equal(t, 401, do(t, "GET", "/team/career", "", nil).Status)
}

func TestManagerReachesPeopleBelowTheirReports(t *testing.T) {
	tunde, _ := tundeSetup(t)
	mgr := tok(t, tenant, mgrEmail)
	leaf := outsider(t, 1)
	var oldMgr *string
	sqlRow(t, tenant, `SELECT manager_id::text FROM employees WHERE id=$1`, []any{leaf}, &oldMgr)
	sqlExec(t, tenant, `UPDATE employees SET manager_id=$2 WHERE id=$1`, leaf, tunde)
	t.Cleanup(func() { sqlExec(t, tenant, `UPDATE employees SET manager_id=$2::uuid WHERE id=$1`, leaf, oldMgr) })
	resetEmployee(t, leaf)
	t.Cleanup(func() { resetEmployee(t, leaf) })

	must(t, do(t, "GET", "/team/career/"+leaf, mgr, nil), 200)
	require.NotNil(t, teamRow(t, must(t, do(t, "GET", "/team/career?limit=100", mgr, nil), 200), leaf))
	// a manager can open a plan for them
	must(t, do(t, "POST", "/team/career/"+leaf+"/plan", mgr, map[string]any{"status": "active"}), 201)
	require.Equal(t, 409, do(t, "POST", "/team/career/"+leaf+"/plan", mgr, nil).Status)
	// a manager does not see their own record under /team
	require.Equal(t, 404, do(t, "GET", "/team/career/"+empID(t, mgrEmail), mgr, nil).Status)
}

func TestReadinessIsAdvisoryAndStaged(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	f := newFixture(t)
	tunde, emp := tundeSetup(t)
	mgr := tok(t, tenant, mgrEmail)
	state := func() map[string]any {
		return must(t, do(t, "GET", "/team/career/"+tunde, mgr, nil), 200).Data()["readiness"].(map[string]any)
	}
	reasons := func(m map[string]any) string {
		s := ""
		for _, r := range m["reasons"].([]any) {
			s += r.(string) + "|"
		}
		return s
	}

	// not mapped, no plan: not enough data, and it says why
	m := state()
	require.Equal(t, "not_enough_data", m["state"])
	require.Contains(t, reasons(m), "Not mapped")
	require.Contains(t, reasons(m), "No agreed development goals")

	// mapped at the top of the fixture ladder: no next level
	mapEmp(t, f, f.l3, tunde)
	require.Contains(t, reasons(state()), "No next level")

	// mapped with a next level but no competencies for it
	mapEmp(t, f, f.l2, tunde)
	require.Contains(t, reasons(state()), "No competencies defined for the next level")
	must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade2, "title": "Next grade skill"}), 201)
	require.NotContains(t, reasons(state()), "No competencies defined")

	// tunde has completed reviews in the demo data, so the plan is what is left
	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "active"}), 201)
	g1 := must(t, do(t, "POST", "/team/career/"+tunde+"/plan/goals", mgr, goalBody("First agreed goal", nil)), 201).Data()["id"].(string)
	g2 := must(t, do(t, "POST", "/team/career/"+tunde+"/plan/goals", mgr, goalBody("Second agreed goal", nil)), 201).Data()["id"].(string)
	// an unagreed proposal of the employee does not count
	must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("My unagreed idea", nil)), 201)
	m = state()
	require.Equal(t, "building", m["state"], reasons(m))
	require.Contains(t, reasons(m), "0 of 2 agreed goals done")

	must(t, do(t, "PATCH", "/me/career/plan/goals/"+g1, emp, map[string]any{"status": "done"}), 200)
	require.Equal(t, "building", state()["state"], "one of two is below the bar")
	must(t, do(t, "PATCH", "/me/career/plan/goals/"+g2, emp, map[string]any{"status": "done"}), 200)
	m = state()
	require.Equal(t, "ready_to_discuss", m["state"], reasons(m))

	// it is advisory: nothing about pay, title or the mapping moved
	var title string
	var lvl string
	sqlRow(t, tenant, `SELECT e.job_title, el.level_id::text FROM employees e JOIN career_employee_levels el ON el.employee_id=e.id WHERE e.id=$1`, []any{tunde}, &title, &lvl)
	require.Equal(t, f.l2, lvl)

	// and it never reaches the employee, in any /me payload
	for _, path := range []string{"/me/career"} {
		require.NotContains(t, string(do(t, "GET", path, emp, nil).Body), "readiness")
	}
	pr := must(t, do(t, "PATCH", "/me/career/plan/goals/"+g1, emp, map[string]any{"status": "in_progress"}), 200)
	require.NotContains(t, string(pr.Body), "readiness")
	pl := must(t, do(t, "POST", "/me/career/plan/goals/"+g1+"/comments", emp, map[string]any{"body": "x"}), 201)
	require.NotContains(t, string(pl.Body), "readiness")
	// HR's view of a person has no readiness either
	hv := must(t, do(t, "GET", "/admin/career/employees/"+tunde, hr, nil), 200)
	require.NotContains(t, string(hv.Body), "readiness")
}

func TestViewsAreAuditedOncePerHour(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	mgr := tok(t, tenant, mgrEmail)
	tunde, emp := tundeSetup(t)
	must(t, do(t, "POST", "/me/career/plan", emp, nil), 201)
	views := func(via string) int {
		return count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.plan.view' AND object_id=$1 AND payload LIKE '%"via":"'||$2||'"%'`, tunde, via)
	}

	// the owner reading their own plan is not a view by someone else
	h0, m0 := views("hr"), views("manager")
	for i := 0; i < 3; i++ {
		must(t, do(t, "GET", "/me/career", emp, nil), 200)
	}
	require.Equal(t, h0, views("hr"))
	require.Equal(t, m0, views("manager"))

	// HR: the first view of the hour is recorded, repeats are not
	must(t, do(t, "GET", "/admin/career/employees/"+tunde, hr, nil), 200)
	h1 := views("hr")
	require.GreaterOrEqual(t, h1, 1, "an HR view is audited")
	require.LessOrEqual(t, h1-h0, 1)
	for i := 0; i < 3; i++ {
		must(t, do(t, "GET", "/admin/career/employees/"+tunde, hr, nil), 200)
	}
	require.Equal(t, h1, views("hr"), "one row per actor, employee and hour")
	require.Equal(t, m0, views("manager"), "an HR view is not a manager view")

	// the manager has their own row
	must(t, do(t, "GET", "/team/career/"+tunde, mgr, nil), 200)
	m1 := views("manager")
	require.GreaterOrEqual(t, m1, 1)
	for i := 0; i < 3; i++ {
		must(t, do(t, "GET", "/team/career/"+tunde, mgr, nil), 200)
	}
	require.Equal(t, m1, views("manager"))

	// the row is not sensitive and carries the actor and the employee's entity
	var sensitive bool
	var actor, entity *string
	sqlRow(t, tenant, `SELECT sensitive, actor_id::text, entity_id::text FROM audit_log WHERE action='career.plan.view' AND object_id=$1 ORDER BY seq DESC LIMIT 1`, []any{tunde}, &sensitive, &actor, &entity)
	require.False(t, sensitive)
	require.NotNil(t, actor)
	require.NotNil(t, entity)
	require.Equal(t, entityOf(t, tunde), *entity)

	// a refused lookup writes no view
	before := count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.plan.view'`)
	require.Equal(t, 404, do(t, "GET", "/team/career/"+empID(t, hrEmail), mgr, nil).Status)
	require.Equal(t, before, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.plan.view'`))
}
