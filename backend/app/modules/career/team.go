package career

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// Managers reach the people below them in the reporting line (direct reports and everyone under them). Any
// other employee id is a 404, exactly like an unknown one.

// readiness is an advisory indicator for a career conversation. It never changes pay or title, and it is only
// ever returned to managers: no /me response carries it.
type readiness struct {
	State   string   `json:"state"` // not_enough_data | building | ready_to_discuss
	Reasons []string `json:"reasons"`
}

// signals are the facts readiness is computed from.
type signals struct {
	Mapped          bool
	HasNext         bool
	NextCompetency  bool // the next level's family and grade has competencies defined
	HasReview       bool // a completed review with a final rating exists (only that it exists, never the rating)
	GoalsTotal      int
	GoalsAgreed     int
	GoalsDone       int
	GoalsAgreedDone int
}

// computeReadiness is a pure function so the rules can be tested without a database.
func computeReadiness(s signals) readiness {
	var missing []string
	if !s.Mapped {
		missing = append(missing, "Not mapped to a job family and level yet")
	} else {
		if !s.HasNext {
			missing = append(missing, "No next level on the ladder")
		} else if !s.NextCompetency {
			missing = append(missing, "No competencies defined for the next level")
		}
	}
	if s.GoalsAgreed == 0 {
		missing = append(missing, "No agreed development goals yet")
	}
	if !s.HasReview {
		missing = append(missing, "No completed review rating on file")
	}
	if len(missing) > 0 {
		return readiness{State: "not_enough_data", Reasons: missing}
	}
	share := float64(s.GoalsAgreedDone) / float64(s.GoalsAgreed)
	reasons := []string{
		fmt.Sprintf("%d of %d agreed goals done", s.GoalsAgreedDone, s.GoalsAgreed),
		"Next level competencies are defined",
		"A completed review rating is on file",
	}
	if share >= readyShare {
		return readiness{State: "ready_to_discuss", Reasons: reasons}
	}
	return readiness{State: "building", Reasons: append(reasons, fmt.Sprintf("At least %d percent of agreed goals done is the bar for a conversation", int(readyShare*100)))}
}

// signalCols selects, for each employee row e, the facts readiness needs and the plan counters.
const signalCols = `(el.employee_id IS NOT NULL) AS mapped, el.family_id, el.level_id, lv.title, lv.rank, f.name,
	nl.id IS NOT NULL AS has_next,
	(nl.id IS NOT NULL AND EXISTS (SELECT 1 FROM career_competencies cc WHERE cc.tenant_id=e.tenant_id AND cc.family_id=el.family_id AND cc.grade_id=nl.grade_id AND (cc.entity_id IS NULL OR cc.entity_id=e.entity_id))) AS next_comp,
	EXISTS (SELECT 1 FROM perf_reviews r WHERE r.tenant_id=e.tenant_id AND r.employee_id=e.id AND r.status IN ('calibrated','completed') AND r.final_rating IS NOT NULL) AS has_review,
	p.id, p.status, coalesce(gs.total,0), coalesce(gs.agreed,0), coalesce(gs.done,0), coalesce(gs.agreed_done,0),
	` + planDueSQL + `, ` + planOverdueSQL

const signalFrom = ` LEFT JOIN career_employee_levels el ON el.tenant_id=e.tenant_id AND el.employee_id=e.id
	LEFT JOIN career_levels lv ON lv.tenant_id=el.tenant_id AND lv.id=el.level_id
	LEFT JOIN career_families f ON f.tenant_id=el.tenant_id AND f.id=el.family_id
	LEFT JOIN LATERAL (SELECT n.id, n.grade_id FROM career_levels n WHERE n.tenant_id=e.tenant_id AND n.active AND n.rank > lv.rank ORDER BY n.rank LIMIT 1) nl ON true
	LEFT JOIN career_plans p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id AND p.status<>'archived'
	LEFT JOIN LATERAL (SELECT count(*)::int AS total, count(*) FILTER (WHERE agreed)::int AS agreed, count(*) FILTER (WHERE status='done')::int AS done,
		count(*) FILTER (WHERE agreed AND status='done')::int AS agreed_done FROM career_goals cg WHERE cg.tenant_id=e.tenant_id AND cg.plan_id=p.id) gs ON true`

type goalCounts struct {
	Total  int `json:"total"`
	Agreed int `json:"agreed"`
	Done   int `json:"done"`
}

type teamRow struct {
	EmployeeID  uuid.UUID  `json:"employee_id"`
	Name        string     `json:"name"`
	JobTitle    string     `json:"job_title"`
	Family      *familyBit `json:"family"`
	Level       *levelBit  `json:"level"`
	PlanStatus  *string    `json:"plan_status"`
	PlanDue     *string    `json:"plan_due"`
	PlanOverdue bool       `json:"plan_overdue"`
	// CheckinStatus is the current quarter's check-in status of an ACTIVE plan (open, waiting_for_employee,
	// waiting_for_manager, confirmed); null when the person has no active plan.
	CheckinStatus *string    `json:"checkin_status"`
	Goals         goalCounts `json:"goals"`
	Readiness     readiness  `json:"readiness"`
	planID        uuid.UUID
	sortLast      string
	sortFirst     string
}

type familyBit struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type levelBit struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
	Rank  int       `json:"rank"`
}

// scanTeamRow scans personCols-less team rows: id, name, title, last, first, then the signal columns.
func scanTeamRow(r rowScanner) (*teamRow, error) {
	var t teamRow
	var famID, lvID uuid.NullUUID
	var lvTitle, famName, planStatus *string
	var lvRank *int
	var planID uuid.NullUUID
	var planDue *time.Time
	var s signals
	if err := r.Scan(&t.EmployeeID, &t.Name, &t.JobTitle, &t.sortLast, &t.sortFirst,
		&s.Mapped, &famID, &lvID, &lvTitle, &lvRank, &famName, &s.HasNext, &s.NextCompetency, &s.HasReview,
		&planID, &planStatus, &s.GoalsTotal, &s.GoalsAgreed, &s.GoalsDone, &s.GoalsAgreedDone, &planDue, &t.PlanOverdue); err != nil {
		return nil, err
	}
	if s.Mapped && famID.Valid && lvID.Valid && lvTitle != nil && famName != nil && lvRank != nil {
		t.Family = &familyBit{ID: famID.UUID, Name: *famName}
		t.Level = &levelBit{ID: lvID.UUID, Title: *lvTitle, Rank: *lvRank}
	}
	t.PlanStatus = planStatus
	if planID.Valid {
		t.planID = planID.UUID
	}
	t.PlanDue = dateOut(planDue)
	t.Goals = goalCounts{Total: s.GoalsTotal, Agreed: s.GoalsAgreed, Done: s.GoalsDone}
	t.Readiness = computeReadiness(s)
	return &t, nil
}

// TeamCareer handles GET /team/career?q=&limit=&cursor=: the people below me with their level, plan and readiness.
func TeamCareer(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	last, first, cid, hasCur, err := nameCursor(pq)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{args: []any{core.TenantID(ctx), me.ID}}
	b.add("e.tenant_id = $1")
	b.add("e.id IN (SELECT id FROM down)")
	b.add("e.status <> 'terminated'")
	if q := trim(ctx.Request().Query("q")); q != "" {
		if len([]rune(q)) > 100 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "is too long"}))
		}
		b.add("(e.first_name || ' ' || e.last_name ILIKE ? ESCAPE '\\' OR e.employee_number ILIKE ? ESCAPE '\\')", talent.Like(q), talent.Like(q))
	}
	base := b.where()
	var total *int64
	if !hasCur {
		var n int64
		if err := core.DBFor(ctx).QueryRowContext(ctx, downlineCTE+` SELECT count(*) FROM employees e WHERE `+base, b.args...).Scan(&n); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		total = core.Total(n)
	}
	if hasCur {
		b.add("(lower(e.last_name), lower(e.first_name), e.id) > (?, ?, ?)", last, first, cid)
	}
	args := append(b.args, pq.Limit+1)
	q := downlineCTE + ` SELECT e.id, e.first_name || ' ' || e.last_name, e.job_title, lower(e.last_name), lower(e.first_name), ` + signalCols + ` FROM employees e` + signalFrom +
		` WHERE ` + b.where() + ` ORDER BY lower(e.last_name), lower(e.first_name), e.id LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out := []*teamRow{}
	for rows.Next() {
		t, err := scanTeamRow(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	more := len(out) > pq.Limit
	if more {
		out = out[:pq.Limit]
	}
	if err := fillCheckinStatus(ctx, core.DBFor(ctx), core.TenantID(ctx), out, time.Now()); err != nil {
		return core.Fail(ctx, err)
	}
	info := core.PageInfo{Limit: pq.Limit, Total: total}
	if more {
		l := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(l.sortLast, l.sortFirst, l.EmployeeID.String())
	}
	return core.PageReply(ctx, out, info)
}

type teamDetailOut struct {
	Employee struct {
		ID       uuid.UUID `json:"id"`
		Name     string    `json:"name"`
		JobTitle string    `json:"job_title"`
		Grade    string    `json:"grade"`
	} `json:"employee"`
	*ladderOut
	Plan      *planOut  `json:"plan"`
	Readiness readiness `json:"readiness"`
}

// teamTarget resolves {employee_id} to someone below the caller.
func teamTarget(ctx contractshttp.Context) (*person, uuid.UUID, error) {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	id, err := talent.ParamUUID(ctx, "employee_id", "Employee")
	if err != nil {
		return nil, uuid.Nil, err
	}
	p, err := reportPerson(ctx, me.ID, id)
	if err != nil {
		return nil, uuid.Nil, err
	}
	return p, core.PrincipalFrom(ctx).UserID, nil
}

// readinessFor computes readiness for one employee.
func readinessFor(ctx contractshttp.Context, tenant, emp uuid.UUID) (readiness, error) {
	row := core.DBFor(ctx).QueryRowContext(ctx, `SELECT e.id, e.first_name || ' ' || e.last_name, e.job_title, lower(e.last_name), lower(e.first_name), `+signalCols+` FROM employees e`+signalFrom+` WHERE e.tenant_id=$1 AND e.id=$2`, tenant, emp)
	t, err := scanTeamRow(row)
	if err != nil {
		return readiness{}, core.ErrInternal(err)
	}
	return t.Readiness, nil
}

// TeamEmployeeCareer handles GET /team/career/{employee_id}: ladder, plan and readiness of one report. Audited as a view.
func TeamEmployeeCareer(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := teamTarget(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	l, err := loadLadder(ctx, db, tenant, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	plan, err := loadPlan(ctx, db, tenant, p.ID, uid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	rd, err := readinessFor(ctx, tenant, p.ID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	auditView(ctx, p, "manager")
	out := teamDetailOut{ladderOut: l, Plan: plan, Readiness: rd}
	out.Employee.ID, out.Employee.Name, out.Employee.JobTitle, out.Employee.Grade = p.ID, p.Name, p.JobTitle, p.GradeName
	return core.OK(ctx, out)
}

// TeamCreatePlan handles POST /team/career/{employee_id}/plan: a manager opens a plan for a report who has none.
func TeamCreatePlan(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := teamTarget(ctx)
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

// TeamAddGoal handles POST /team/career/{employee_id}/plan/goals: the manager proposes a goal; it is agreed at once and
// visible to the employee.
func TeamAddGoal(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := teamTarget(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req goalCreateReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	g, err := createGoal(ctx, core.DBFor(ctx), core.TenantID(ctx), p, uid, req, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, g)
}

// teamGoal locks the report's open plan and checks the goal is on it.
func teamGoal(ctx contractshttp.Context, p *person) (*planRow, uuid.UUID, error) {
	gid, err := talent.ParamUUID(ctx, "goal_id", "Goal")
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

// TeamAgreeGoal handles POST /team/career/{employee_id}/plan/goals/{goal_id}/agree. Agreeing twice is a no-op.
func TeamAgreeGoal(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := teamTarget(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pr, gid, err := teamGoal(ctx, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !planOpen(pr.Status) {
		return core.Fail(ctx, core.ErrConflict("This plan is "+pr.Status+" and can no longer be changed").WithDetail("reason", "plan_closed"))
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	res, err := db.ExecContext(ctx, `UPDATE career_goals SET agreed=true, agreed_by=$4, agreed_at=now(), updated_at=now() WHERE tenant_id=$1 AND plan_id=$2 AND id=$3 AND NOT agreed`, tenant, pr.ID, gid, uid)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 1 {
		ent := p.EntityID
		recordEvent(ctx, "career.goal.agree", "career_goal", gid, &ent, map[string]any{"agreed": false}, map[string]any{"agreed": true}, map[string]any{"employee_id": p.ID.String(), "plan_id": pr.ID.String()})
	}
	g, err := loadGoal(ctx, db, tenant, pr.ID, gid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, g)
}

// TeamGoalComment handles POST /team/career/{employee_id}/plan/goals/{goal_id}/comments.
func TeamGoalComment(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := teamTarget(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req commentReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	pr, gid, err := teamGoal(ctx, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	c, err := createComment(ctx, core.DBFor(ctx), core.TenantID(ctx), pr, &gid, uid, req.Body)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, c)
}

// TeamPlanComment handles POST /team/career/{employee_id}/plan/comments.
func TeamPlanComment(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := teamTarget(ctx)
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

// fillCheckinStatus sets checkin_status on the rows that have an ACTIVE plan: the status of the current quarter's
// check-in, "open" when nobody confirmed or no row exists yet. One query for the whole page.
func fillCheckinStatus(ctx context.Context, db core.DBTX, tenant uuid.UUID, rows []*teamRow, now time.Time) error {
	label, _, _ := periodOf(now)
	byPlan := map[uuid.UUID][]*teamRow{}
	args := []any{tenant, label}
	ph := ""
	for _, r := range rows {
		if r.PlanStatus == nil || *r.PlanStatus != "active" || r.planID == uuid.Nil {
			continue
		}
		open := "open"
		r.CheckinStatus = &open
		if _, seen := byPlan[r.planID]; !seen {
			args = append(args, r.planID)
			if ph != "" {
				ph += ","
			}
			ph += "$" + strconv.Itoa(len(args))
		}
		byPlan[r.planID] = append(byPlan[r.planID], r)
	}
	if ph == "" {
		return nil
	}
	cr, err := db.QueryContext(ctx, `SELECT plan_id, employee_confirmed_at IS NOT NULL, manager_confirmed_at IS NOT NULL FROM career_checkins
		WHERE tenant_id=$1 AND period=$2 AND plan_id IN (`+ph+`)`, args...)
	if err != nil {
		return core.ErrInternal(err)
	}
	defer cr.Close()
	for cr.Next() {
		var id uuid.UUID
		var e, m bool
		if err := cr.Scan(&id, &e, &m); err != nil {
			return core.ErrInternal(err)
		}
		st := checkinStatus(e, m)
		for _, r := range byPlan[id] {
			r.CheckinStatus = &st
		}
	}
	if err := cr.Err(); err != nil {
		return core.ErrInternal(err)
	}
	return nil
}
