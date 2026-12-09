package career

import (
	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// Employee self service. Everything here is the caller's own record, resolved from the principal; no id of a
// person is ever read from the request. Nothing under /me carries the manager's readiness view.

// meContext resolves the caller to their employee record.
func meContext(ctx contractshttp.Context) (*person, uuid.UUID, error) {
	e, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	p, err := scanPerson(core.DBFor(ctx).QueryRowContext(ctx, `SELECT `+personCols+personFrom+` WHERE e.tenant_id=$1 AND e.id=$2`, core.TenantID(ctx), e.ID))
	if err != nil {
		return nil, uuid.Nil, core.ErrInternal(err)
	}
	return p, core.PrincipalFrom(ctx).UserID, nil
}

type meCareerOut struct {
	*ladderOut
	Plan        *planOut `json:"plan"`
	PlanDue     *string  `json:"plan_due"`
	PlanOverdue bool     `json:"plan_overdue"`
}

// MyCareer handles GET /me/career.
func MyCareer(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	l, err := loadLadder(ctx, db, core.TenantID(ctx), p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	plan, err := loadPlan(ctx, db, core.TenantID(ctx), p.ID, uid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	due, err := loadPlanDue(ctx, db, core.TenantID(ctx))
	if err != nil {
		return core.Fail(ctx, err)
	}
	overdue, err := planOverdueFor(ctx, db, core.TenantID(ctx), p.ID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, meCareerOut{ladderOut: l, Plan: plan, PlanDue: dateOut(due), PlanOverdue: overdue})
}

// MyCreatePlan handles POST /me/career/plan.
func MyCreatePlan(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req planReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	pr, err := createPlan(ctx, db, core.TenantID(ctx), p, uid, req)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out, err := planView(ctx, db, core.TenantID(ctx), pr, uid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, out)
}

type planPatchReq struct {
	Status          *string `json:"status" validate:"omitempty,oneof=draft active completed archived"`
	ReviewCycleNote *string `json:"review_cycle_note" validate:"omitempty,max=600"`
}

// allowedMove lists the plan status changes a person can make.
var allowedMove = map[string]map[string]bool{
	"draft":     {"active": true, "archived": true},
	"active":    {"completed": true, "archived": true},
	"completed": {"archived": true},
}

// MyPatchPlan handles PATCH /me/career/plan: move the plan along (draft, active, completed, archived) or edit the review note.
func MyPatchPlan(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req planPatchReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	setNote, note := fe.optText("review_cycle_note", req.ReviewCycleNote, 300)
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Status == nil && !setNote {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "send a status or a review_cycle_note"}))
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	pr, err := openPlan(ctx, db, tenant, p.ID, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pr == nil {
		return core.Fail(ctx, core.ErrNotFound("Development plan"))
	}
	newStatus := pr.Status
	if req.Status != nil && *req.Status != pr.Status {
		if !allowedMove[pr.Status][*req.Status] {
			return core.Fail(ctx, core.ErrConflict("A "+pr.Status+" plan cannot become "+*req.Status).WithDetail("reason", "bad_transition"))
		}
		newStatus = *req.Status
	}
	if _, err := db.ExecContext(ctx, `UPDATE career_plans SET status=$3, review_cycle_note = CASE WHEN $4 THEN $5 ELSE review_cycle_note END, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, pr.ID, newStatus, setNote, note); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if newStatus != pr.Status {
		ent := p.EntityID
		recordEvent(ctx, "career.plan.update", "career_plan", pr.ID, &ent, map[string]any{"status": pr.Status}, map[string]any{"status": newStatus}, map[string]any{"employee_id": p.ID.String()})
	}
	out, err := loadPlan(ctx, db, tenant, p.ID, uid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if out == nil { // archived: nothing open any more
		return core.OK(ctx, map[string]any{"id": pr.ID, "status": newStatus})
	}
	return core.OK(ctx, out)
}

// MyAddGoal handles POST /me/career/plan/goals: the employee proposes a goal (agreed=false until the manager agrees).
func MyAddGoal(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req goalCreateReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	g, err := createGoal(ctx, core.DBFor(ctx), core.TenantID(ctx), p, uid, req, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, g)
}

// myGoal locks the caller's open plan and checks the goal is on it.
func myGoal(ctx contractshttp.Context, p *person) (*planRow, uuid.UUID, error) {
	gid, err := talent.ParamUUID(ctx, "id", "Goal")
	if err != nil {
		return nil, uuid.Nil, err
	}
	pr, err := openPlan(ctx, core.DBFor(ctx), core.TenantID(ctx), p.ID, true)
	if err != nil {
		return nil, uuid.Nil, err
	}
	if pr == nil {
		return nil, uuid.Nil, core.ErrNotFound("Goal")
	}
	if err := goalOfPlan(ctx, core.DBFor(ctx), core.TenantID(ctx), pr.ID, gid); err != nil {
		return nil, uuid.Nil, err
	}
	return pr, gid, nil
}

// MyPatchGoal handles PATCH /me/career/plan/goals/{id}. While the goal is not agreed the employee can change everything;
// once agreed only the status can move.
func MyPatchGoal(ctx contractshttp.Context) contractshttp.Response {
	p, _, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req goalPatchReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	pr, gid, err := myGoal(ctx, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !planOpen(pr.Status) {
		return core.Fail(ctx, core.ErrConflict("This plan is "+pr.Status+" and can no longer be changed").WithDetail("reason", "plan_closed"))
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	cur, err := loadGoal(ctx, db, tenant, pr.ID, gid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	var title *string
	if req.Title != nil {
		t := fe.text("title", *req.Title, 3, 160)
		title = &t
	}
	setDesc, desc := fe.optText("description", req.Description, 1000)
	setDue, due := fe.optDate("target_date", req.TargetDate)
	setCourse, course := fe.optUUID("course_id", req.CourseID)
	setPerf, perf := fe.optUUID("perf_goal_id", req.PerfGoalID)
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	touchesContent := title != nil || setDesc || setDue || setCourse || setPerf
	if cur.Agreed && touchesContent {
		return core.Fail(ctx, core.ErrConflict("An agreed goal can only change its status").WithDetail("reason", "goal_agreed"))
	}
	if req.Title == nil && !setDesc && !setDue && !setCourse && !setPerf && req.Status == nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"title": "send at least one field to change"}))
	}
	if setCourse || setPerf {
		if err := checkLinks(ctx, db, tenant, p.ID, course, perf); err != nil {
			return core.Fail(ctx, err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE career_goals SET
		title = COALESCE($4, title),
		description = CASE WHEN $5 THEN $6 ELSE description END,
		target_date = CASE WHEN $7 THEN $8 ELSE target_date END,
		status = COALESCE($9, status),
		course_id = CASE WHEN $10 THEN $11::uuid ELSE course_id END,
		perf_goal_id = CASE WHEN $12 THEN $13::uuid ELSE perf_goal_id END,
		updated_at = now()
		WHERE tenant_id=$1 AND plan_id=$2 AND id=$3`,
		tenant, pr.ID, gid, title, setDesc, desc, setDue, due, req.Status, setCourse, course, setPerf, perf); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE career_plans SET updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, pr.ID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out, err := loadGoal(ctx, db, tenant, pr.ID, gid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, out)
}

// MyDeleteGoal handles DELETE /me/career/plan/goals/{id}: only a goal the employee proposed and nobody agreed yet.
func MyDeleteGoal(ctx contractshttp.Context) contractshttp.Response {
	p, _, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pr, gid, err := myGoal(ctx, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	cur, err := loadGoal(ctx, db, tenant, pr.ID, gid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if cur.ProposedBy != "employee" || cur.Agreed {
		return core.Fail(ctx, core.ErrConflict("Only a goal you proposed that is not agreed yet can be deleted").WithDetail("reason", "goal_agreed"))
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM career_goals WHERE tenant_id=$1 AND plan_id=$2 AND id=$3`, tenant, pr.ID, gid); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ent := p.EntityID
	recordEvent(ctx, "career.goal.delete", "career_goal", gid, &ent, map[string]any{"status": cur.Status}, nil, map[string]any{"employee_id": p.ID.String()})
	return core.NoContent(ctx)
}

// MyGoalComment handles POST /me/career/plan/goals/{id}/comments.
func MyGoalComment(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req commentReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	pr, gid, err := myGoal(ctx, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	c, err := createComment(ctx, core.DBFor(ctx), core.TenantID(ctx), pr, &gid, uid, req.Body)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, c)
}

// MyPlanComment handles POST /me/career/plan/comments (a comment on the plan as a whole).
func MyPlanComment(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req commentReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	pr, err := openPlan(ctx, core.DBFor(ctx), core.TenantID(ctx), p.ID, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pr == nil {
		return core.Fail(ctx, core.ErrNotFound("Development plan"))
	}
	c, err := createComment(ctx, core.DBFor(ctx), core.TenantID(ctx), pr, nil, uid, req.Body)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, c)
}
