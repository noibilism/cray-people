package career_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// freshPlan resets tunde's career data, maps him to the fixture and registers cleanup.
func tundeSetup(t *testing.T) (tunde string, emp string) {
	t.Helper()
	tunde = empID(t, empEmail)
	resetEmployee(t, tunde)
	t.Cleanup(func() { resetEmployee(t, tunde) })
	return tunde, tok(t, tenant, empEmail)
}

func goalBody(title string, extra map[string]any) map[string]any {
	b := map[string]any{"title": title}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func TestMeCareerShape(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	f := newFixture(t)
	tunde, emp := tundeSetup(t)

	// not mapped yet: an empty ladder, no plan, never an error
	r := must(t, do(t, "GET", "/me/career", emp, nil), 200)
	require.Nil(t, r.Data()["family"])
	require.Nil(t, r.Data()["level"])
	require.Nil(t, r.Data()["next_level"])
	require.Nil(t, r.Data()["plan"])
	require.Empty(t, r.Data()["competencies_current"])

	// content for the ladder: competencies for the two grades and a level note for each title
	must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Current comp", "example_behaviour": "does it"}), 201)
	must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade2, "title": "Next comp"}), 201)
	for lv, note := range map[string]string{f.l1: "Starting title", f.l2: "Middle title", f.l3: "Top title"} {
		must(t, do(t, "PUT", "/admin/career/level-notes", hr, map[string]any{"family_id": f.family, "level_id": lv, "note": note}), 200)
	}

	mapEmp(t, f, f.l2, tunde)
	r = must(t, do(t, "GET", "/me/career", emp, nil), 200)
	d := r.Data()
	require.Equal(t, f.family, d["family"].(map[string]any)["id"])
	lvl := d["level"].(map[string]any)
	require.Equal(t, f.l2, lvl["id"])
	require.Equal(t, "Middle title", lvl["note"])
	require.Equal(t, f.grade1, d["grade"].(map[string]any)["id"])
	next := d["next_level"].(map[string]any)
	require.Equal(t, f.l3, next["id"], "the next level is the next rank of the ladder")
	require.Equal(t, "Top title", next["note"])
	require.Equal(t, false, next["same_grade"])
	require.Len(t, d["competencies_current"], 1)
	require.Equal(t, "Current comp", d["competencies_current"].([]any)[0].(map[string]any)["title"])
	require.Len(t, d["competencies_next"], 1)
	require.Equal(t, "Next comp", d["competencies_next"].([]any)[0].(map[string]any)["title"])

	// at the end of the ladder there is no next level
	mapEmp(t, f, f.l3, tunde)
	d = must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()
	require.Nil(t, d["next_level"])
	require.Empty(t, d["competencies_next"])

	// an archived next level is skipped
	mapEmp(t, f, f.l1, tunde)
	must(t, do(t, "PATCH", "/admin/career/levels/"+f.l2, hr, map[string]any{"active": false}), 200)
	d = must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()
	require.Equal(t, f.l3, d["next_level"].(map[string]any)["id"])

	// readiness is for managers: it is nowhere in the employee payload
	body := string(do(t, "GET", "/me/career", emp, nil).Body)
	require.NotContains(t, strings.ToLower(body), "readiness")
	require.NotContains(t, strings.ToLower(body), "ready_to_discuss")

	// a login without an employee record gets 403
	bare, pw := testkit.NewUser(t, tenant)
	nobody := testkit.Login(t, tenant, bare, pw)
	require.Equal(t, 403, do(t, "GET", "/me/career", nobody.Access, nil).Status)
	require.Equal(t, 401, do(t, "GET", "/me/career", "", nil).Status)
}

func TestPlanLifecycleAndGoalCap(t *testing.T) {
	tunde, emp := tundeSetup(t)

	// goals need a plan first
	require.Equal(t, 409, do(t, "POST", "/me/career/plan/goals", emp, goalBody("A first goal", nil)).Status)
	require.Equal(t, 404, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "active"}).Status)

	// validation
	require.Equal(t, 422, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "completed"}).Status)
	require.Equal(t, 422, do(t, "POST", "/me/career/plan", emp, map[string]any{"review_cycle_note": strings.Repeat("n", 301)}).Status)
	require.Equal(t, 422, do(t, "POST", "/me/career/plan", emp, map[string]any{"employee_id": tunde}).Status, "no employee id is ever read from the body")

	p := must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "active", "review_cycle_note": "H1 2027 review"}), 201)
	require.Equal(t, "active", p.Data()["status"])
	require.Equal(t, "H1 2027 review", p.Data()["review_cycle_note"])
	require.EqualValues(t, 4, p.Data()["goal_limit"])
	// one non-archived plan per employee, in the API and in the database
	require.Equal(t, 409, do(t, "POST", "/me/career/plan", emp, nil).Status)
	require.Error(t, core.WithTenantTx(context.Background(), testkit.TenantID(t, tenant), func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `INSERT INTO career_plans (tenant_id, employee_id, status) SELECT tenant_id, employee_id, 'draft' FROM career_plans WHERE employee_id=$1`, tunde)
		return err
	}), "the partial unique index refuses a second open plan")
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_plans WHERE employee_id=$1 AND status<>'archived'`, tunde))

	// goal validation
	for name, body := range map[string]map[string]any{
		"blank":       goalBody("   ", nil),
		"short":       goalBody("ab", nil),
		"long":        goalBody(strings.Repeat("g", 161), nil),
		"long desc":   goalBody("A fine goal", map[string]any{"description": strings.Repeat("d", 1001)}),
		"bad date":    goalBody("A fine goal", map[string]any{"target_date": "31/12/2027"}),
		"bad status":  goalBody("A fine goal", map[string]any{"status": "agreed"}),
		"bad course":  goalBody("A fine goal", map[string]any{"course_id": "nope"}),
		"unknown":     goalBody("A fine goal", map[string]any{"agreed": true}),
		"unknown too": goalBody("A fine goal", map[string]any{"proposed_by": "manager"}),
	} {
		require.Equal(t, 422, do(t, "POST", "/me/career/plan/goals", emp, body).Status, name)
	}

	// four goals fit, the fifth is a 409 whatever their status
	var ids []string
	for i := 0; i < 4; i++ {
		g := must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Goal number "+string(rune('A'+i)), map[string]any{"target_date": "2027-06-30", "description": "why"})), 201)
		require.Equal(t, false, g.Data()["agreed"])
		require.Equal(t, "employee", g.Data()["proposed_by"])
		require.Equal(t, "not_started", g.Data()["status"])
		require.Equal(t, "2027-06-30", g.Data()["target_date"])
		ids = append(ids, g.Data()["id"].(string))
	}
	over := must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Goal number E", nil)), 409)
	require.Contains(t, string(over.Body), "goal_limit")
	must(t, do(t, "PATCH", "/me/career/plan/goals/"+ids[0], emp, map[string]any{"status": "done"}), 200)
	require.Equal(t, 409, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Goal number E", nil)).Status, "a done goal still counts")
	require.Equal(t, 4, count(t, tenant, `SELECT count(*) FROM career_goals g JOIN career_plans p ON p.id=g.plan_id WHERE p.employee_id=$1`, tunde))
	pv := must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan"].(map[string]any)
	require.Equal(t, false, pv["can_add_goal"])
	require.Len(t, pv["goals"], 4)
	// removing one frees a place
	require.Equal(t, 204, do(t, "DELETE", "/me/career/plan/goals/"+ids[1], emp, nil).Status)
	must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Goal number E", nil)), 201)

	// editing goals while not agreed, including clearing optional fields
	e := must(t, do(t, "PATCH", "/me/career/plan/goals/"+ids[2], emp, map[string]any{"title": "Renamed goal", "description": "", "target_date": "", "status": "in_progress"}), 200)
	require.Equal(t, "Renamed goal", e.Data()["title"])
	require.Nil(t, e.Data()["description"])
	require.Nil(t, e.Data()["target_date"])
	require.Equal(t, "in_progress", e.Data()["status"])
	require.Equal(t, 422, do(t, "PATCH", "/me/career/plan/goals/"+ids[2], emp, map[string]any{}).Status)
	require.Equal(t, 422, do(t, "PATCH", "/me/career/plan/goals/"+ids[2], emp, map[string]any{"title": " "}).Status)
	require.Equal(t, 404, do(t, "PATCH", "/me/career/plan/goals/"+uuid.NewString(), emp, map[string]any{"title": "Nothing here"}).Status)
	require.Equal(t, 404, do(t, "DELETE", "/me/career/plan/goals/not-an-id", emp, nil).Status)

	// plan status moves along; a completed plan takes no new goals and cannot be reopened
	require.Equal(t, 409, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "draft"}).Status)
	require.Equal(t, 422, do(t, "PATCH", "/me/career/plan", emp, map[string]any{}).Status)
	must(t, do(t, "DELETE", "/me/career/plan/goals/"+ids[3], emp, nil), 204)
	must(t, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "completed"}), 200)
	require.Equal(t, 409, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Too late", nil)).Status)
	require.Equal(t, 409, do(t, "PATCH", "/me/career/plan/goals/"+ids[2], emp, map[string]any{"title": "Too late"}).Status)
	require.Equal(t, 409, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "active"}).Status)
	require.Equal(t, 409, do(t, "POST", "/me/career/plan", emp, nil).Status, "a completed plan still holds the one open slot")
	// archiving frees it
	must(t, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "archived"}), 200)
	require.Nil(t, must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan"])
	must(t, do(t, "POST", "/me/career/plan", emp, nil), 201)
}

func TestAgreedGoalRules(t *testing.T) {
	tunde, emp := tundeSetup(t)
	mgr := tok(t, tenant, mgrEmail)
	must(t, do(t, "POST", "/me/career/plan", emp, nil), 201)

	mine := must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("My own idea", nil)), 201).Data()["id"].(string)
	theirs := must(t, do(t, "POST", "/team/career/"+tunde+"/plan/goals", mgr, goalBody("Manager idea", nil)), 201)
	require.Equal(t, true, theirs.Data()["agreed"], "a manager proposal is agreed at once")
	require.Equal(t, "manager", theirs.Data()["proposed_by"])
	require.NotNil(t, theirs.Data()["agreed_at"])
	tid := theirs.Data()["id"].(string)

	// the employee sees the manager's goal, and can only move its status
	pv := must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan"].(map[string]any)
	require.Len(t, pv["goals"], 2)
	require.Equal(t, 409, do(t, "PATCH", "/me/career/plan/goals/"+tid, emp, map[string]any{"title": "Mine now"}).Status)
	must(t, do(t, "PATCH", "/me/career/plan/goals/"+tid, emp, map[string]any{"status": "in_progress"}), 200)
	require.Equal(t, 409, do(t, "DELETE", "/me/career/plan/goals/"+tid, emp, nil).Status)

	// the manager agrees the employee's goal; afterwards content is locked, status is not
	ag := must(t, do(t, "POST", "/team/career/"+tunde+"/plan/goals/"+mine+"/agree", mgr, nil), 200)
	require.Equal(t, true, ag.Data()["agreed"])
	require.NotNil(t, ag.Data()["agreed_by_name"])
	must(t, do(t, "POST", "/team/career/"+tunde+"/plan/goals/"+mine+"/agree", mgr, nil), 200) // again: no change, no error
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.goal.agree' AND object_id=$1`, mine))
	require.Equal(t, 409, do(t, "PATCH", "/me/career/plan/goals/"+mine, emp, map[string]any{"title": "Changed my mind"}).Status)
	require.Equal(t, 409, do(t, "PATCH", "/me/career/plan/goals/"+mine, emp, map[string]any{"course_id": ""}).Status)
	must(t, do(t, "PATCH", "/me/career/plan/goals/"+mine, emp, map[string]any{"status": "done"}), 200)
	require.Equal(t, 409, do(t, "DELETE", "/me/career/plan/goals/"+mine, emp, nil).Status)
	// the employee cannot agree their own goal: there is no such route under /me
	require.Equal(t, 404, do(t, "POST", "/me/career/plan/goals/"+mine+"/agree", emp, nil).Status)
}

func TestGoalEvidenceCourseAndPerformanceGoal(t *testing.T) {
	tunde, emp := tundeSetup(t)
	mgr := tok(t, tenant, mgrEmail)
	must(t, do(t, "POST", "/me/career/plan", emp, nil), 201)

	// a published course, a draft one, and tunde's enrolment in the first
	var pub, draft string
	sqlRow(t, tenant, `INSERT INTO learn_courses (tenant_id, title, status) VALUES (app_tenant_id(), 'Career QA course '||$1, 'published') RETURNING id::text`, []any{testkit.Unique()}, &pub)
	sqlRow(t, tenant, `INSERT INTO learn_courses (tenant_id, title, status) VALUES (app_tenant_id(), 'Career QA draft '||$1, 'draft') RETURNING id::text`, []any{testkit.Unique()}, &draft)
	t.Cleanup(func() {
		sqlExec(t, tenant, `DELETE FROM career_goals WHERE course_id IN ($1,$2)`, pub, draft)
		sqlExec(t, tenant, `DELETE FROM learn_courses WHERE id IN ($1,$2)`, pub, draft)
	})
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Learn it", map[string]any{"course_id": draft})).Status, "only published courses")
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Learn it", map[string]any{"course_id": uuid.NewString()})).Status)

	// perf goals: only the employee's own. tunde's own, and one that belongs to the manager
	own := must(t, do(t, "POST", "/me/goals", emp, map[string]any{"title": "Career QA performance goal"}), 201).Data()["id"].(string)
	mgrGoal := must(t, do(t, "POST", "/me/goals", tok(t, tenant, mgrEmail), map[string]any{"title": "Manager's own goal"}), 201).Data()["id"].(string)
	t.Cleanup(func() {
		sqlExec(t, tenant, `DELETE FROM career_goals WHERE perf_goal_id IN ($1,$2)`, own, mgrGoal)
		sqlExec(t, tenant, `DELETE FROM perf_goals WHERE id IN ($1,$2)`, own, mgrGoal)
	})
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Borrowed", map[string]any{"perf_goal_id": mgrGoal})).Status, "somebody else's performance goal")
	require.Equal(t, 422, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Borrowed", map[string]any{"perf_goal_id": uuid.NewString()})).Status)
	require.Equal(t, 422, do(t, "POST", "/team/career/"+tunde+"/plan/goals", mgr, goalBody("Borrowed", map[string]any{"perf_goal_id": mgrGoal})).Status, "a manager cannot link their own goal either")

	g := must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Learn and deliver", map[string]any{"course_id": pub, "perf_goal_id": own})), 201)
	gid := g.Data()["id"].(string)
	c := g.Data()["course"].(map[string]any)
	require.Equal(t, "not_enrolled", c["status"])
	require.EqualValues(t, 0, c["progress_pct"])
	require.Equal(t, false, g.Data()["evidence_done"])
	require.Equal(t, own, g.Data()["perf_goal"].(map[string]any)["id"])

	// progress is computed on read from the enrolment, never stored on the goal
	sqlExec(t, tenant, `INSERT INTO learn_enrolments (tenant_id, course_id, employee_id, status, progress_pct) VALUES (app_tenant_id(), $1, $2, 'in_progress', 40)`, pub, tunde)
	goal := func() map[string]any {
		for _, x := range must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan"].(map[string]any)["goals"].([]any) {
			if x.(map[string]any)["id"] == gid {
				return x.(map[string]any)
			}
		}
		t.Fatal("goal missing")
		return nil
	}
	require.EqualValues(t, 40, goal()["course"].(map[string]any)["progress_pct"])
	require.Equal(t, "in_progress", goal()["course"].(map[string]any)["status"])
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM information_schema.columns WHERE table_name='career_goals' AND column_name LIKE '%progress%'`))

	// all the evidence done: shown, but the goal is not closed for the person
	sqlExec(t, tenant, `UPDATE learn_enrolments SET status='completed', progress_pct=100, completed_at=now() WHERE course_id=$1 AND employee_id=$2`, pub, tunde)
	require.Equal(t, false, goal()["evidence_done"], "the performance goal is still open")
	sqlExec(t, tenant, `UPDATE perf_goals SET status='done' WHERE id=$1`, own)
	g2 := goal()
	require.Equal(t, true, g2["evidence_done"])
	require.Equal(t, "not_started", g2["status"], "never closed automatically")
	require.EqualValues(t, 100, g2["course"].(map[string]any)["progress_pct"])
	require.NotNil(t, g2["course"].(map[string]any)["completed_at"])
	must(t, do(t, "PATCH", "/me/career/plan/goals/"+gid, emp, map[string]any{"status": "done"}), 200)
	require.Equal(t, false, goal()["evidence_done"], "nothing left to prompt once the person closed it")

	// links can be changed (while not agreed) and cleared
	must(t, do(t, "PATCH", "/me/career/plan/goals/"+gid, emp, map[string]any{"course_id": "", "perf_goal_id": ""}), 200)
	require.Nil(t, goal()["course"])
	require.Equal(t, 422, do(t, "PATCH", "/me/career/plan/goals/"+gid, emp, map[string]any{"perf_goal_id": mgrGoal}).Status)

	// coverage counts goals with a course and the courses completed from plans
	must(t, do(t, "PATCH", "/me/career/plan/goals/"+gid, emp, map[string]any{"course_id": pub}), 200)
	var ent string
	ent = entityOf(t, tunde)
	cov := must(t, do(t, "GET", "/admin/career/coverage?entity="+ent, tok(t, tenant, hrEmail), nil), 200)
	require.Len(t, cov.List(), 1)
	row := cov.List()[0].(map[string]any)
	require.GreaterOrEqual(t, row["goals_total"].(float64), 1.0)
	require.GreaterOrEqual(t, row["goals_with_course"].(float64), 1.0)
	require.GreaterOrEqual(t, row["goals_done"].(float64), 1.0)
	require.GreaterOrEqual(t, row["courses_completed_from_plans"].(float64), 1.0)
	require.GreaterOrEqual(t, row["employees"].(float64), row["mapped"].(float64))
	require.GreaterOrEqual(t, row["employees"].(float64), row["with_active_plan"].(float64))
}

func TestComments(t *testing.T) {
	tunde, emp := tundeSetup(t)
	mgr := tok(t, tenant, mgrEmail)
	must(t, do(t, "POST", "/me/career/plan", emp, nil), 201)
	gid := must(t, do(t, "POST", "/me/career/plan/goals", emp, goalBody("Talk about it", nil)), 201).Data()["id"].(string)

	c := must(t, do(t, "POST", "/me/career/plan/goals/"+gid+"/comments", emp, map[string]any{"body": " I started "}), 201)
	require.Equal(t, "I started", c.Data()["body"])
	require.Equal(t, gid, c.Data()["goal_id"])
	require.Equal(t, true, c.Data()["mine"])
	must(t, do(t, "POST", "/team/career/"+tunde+"/plan/goals/"+gid+"/comments", mgr, map[string]any{"body": "Good, keep going"}), 201)
	must(t, do(t, "POST", "/team/career/"+tunde+"/plan/comments", mgr, map[string]any{"body": "Plan looks balanced"}), 201)
	must(t, do(t, "POST", "/me/career/plan/comments", emp, map[string]any{"body": "Thanks"}), 201)

	pv := must(t, do(t, "GET", "/me/career", emp, nil), 200).Data()["plan"].(map[string]any)
	cm := pv["goals"].([]any)[0].(map[string]any)["comments"].([]any)
	require.Len(t, cm, 2)
	require.Equal(t, true, cm[0].(map[string]any)["mine"])
	require.Equal(t, false, cm[1].(map[string]any)["mine"])
	require.NotEmpty(t, cm[1].(map[string]any)["author_name"])
	require.Len(t, pv["comments"], 2)

	for name, body := range map[string]map[string]any{"blank": {"body": "  "}, "missing": {}, "long": {"body": strings.Repeat("c", 1001)}, "extra": {"body": "ok", "goal_id": gid}} {
		require.Equal(t, 422, do(t, "POST", "/me/career/plan/goals/"+gid+"/comments", emp, body).Status, name)
	}
	require.Equal(t, 404, do(t, "POST", "/me/career/plan/goals/"+uuid.NewString()+"/comments", emp, map[string]any{"body": "x"}).Status)
	// the one thousand character limit is inclusive
	must(t, do(t, "POST", "/me/career/plan/goals/"+gid+"/comments", emp, map[string]any{"body": strings.Repeat("é", 1000)}), 201)
	// a comment on a goal of somebody else's plan is a 404, even for a manager
	other := empID(t, hrEmail)
	require.Equal(t, 404, do(t, "POST", "/team/career/"+other+"/plan/goals/"+gid+"/comments", mgr, map[string]any{"body": "x"}).Status)
}
