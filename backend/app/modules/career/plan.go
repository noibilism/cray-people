package career

import (
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

type courseEvidence struct {
	ID          uuid.UUID  `json:"id"`
	Title       string     `json:"title"`
	Status      string     `json:"status"` // not_enrolled | enrolled | in_progress | completed
	ProgressPct int        `json:"progress_pct"`
	CompletedAt *time.Time `json:"completed_at"`
}

type perfEvidence struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Status      string    `json:"status"`
	ProgressPct int       `json:"progress_pct"`
}

type commentOut struct {
	ID         uuid.UUID  `json:"id"`
	PlanID     uuid.UUID  `json:"plan_id"`
	GoalID     *uuid.UUID `json:"goal_id"`
	AuthorID   uuid.UUID  `json:"author_user_id"`
	AuthorName string     `json:"author_name"`
	Mine       bool       `json:"mine"`
	Body       string     `json:"body"`
	CreatedAt  time.Time  `json:"created_at"`
}

type goalOut struct {
	ID          uuid.UUID       `json:"id"`
	PlanID      uuid.UUID       `json:"plan_id"`
	Title       string          `json:"title"`
	Description *string         `json:"description"`
	TargetDate  *string         `json:"target_date"`
	Status      string          `json:"status"`
	CourseID    *uuid.UUID      `json:"course_id"`
	Course      *courseEvidence `json:"course"`
	PerfGoalID  *uuid.UUID      `json:"perf_goal_id"`
	PerfGoal    *perfEvidence   `json:"perf_goal"`
	// EvidenceDone is true when the goal has linked evidence, all of it is done and the goal is still open.
	// It never closes the goal: the person decides.
	EvidenceDone bool         `json:"evidence_done"`
	ProposedBy   string       `json:"proposed_by"`
	Agreed       bool         `json:"agreed"`
	AgreedByName *string      `json:"agreed_by_name"`
	AgreedAt     *time.Time   `json:"agreed_at"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Comments     []commentOut `json:"comments"`
}

type planOut struct {
	ID              uuid.UUID    `json:"id"`
	EmployeeID      uuid.UUID    `json:"employee_id"`
	Status          string       `json:"status"`
	ReviewCycleNote *string      `json:"review_cycle_note"`
	GoalLimit       int          `json:"goal_limit"`
	CanAddGoal      bool         `json:"can_add_goal"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
	Goals           []goalOut    `json:"goals"`
	Comments        []commentOut `json:"comments"`
}

const goalSelect = `SELECT g.id, g.plan_id, g.title, g.description, g.target_date, g.status, g.course_id, g.perf_goal_id, g.proposed_by, g.agreed, au.name, g.agreed_at, g.created_at, g.updated_at,
	c.title, x.status, coalesce(x.progress_pct,0), x.completed_at,
	pg.title, pg.status, CASE WHEN pg.id IS NULL THEN 0 WHEN pg.target IS NOT NULL THEN least(100, pg.progress/pg.target*100)::int ELSE least(100, pg.progress)::int END
	FROM career_goals g
	JOIN career_plans p ON p.tenant_id=g.tenant_id AND p.id=g.plan_id
	LEFT JOIN users au ON au.tenant_id=g.tenant_id AND au.id=g.agreed_by
	LEFT JOIN learn_courses c ON c.tenant_id=g.tenant_id AND c.id=g.course_id
	LEFT JOIN learn_enrolments x ON x.tenant_id=g.tenant_id AND x.course_id=g.course_id AND x.employee_id=p.employee_id
	LEFT JOIN perf_goals pg ON pg.tenant_id=g.tenant_id AND pg.id=g.perf_goal_id AND pg.employee_id=p.employee_id`

func scanGoal(r rowScanner) (goalOut, error) {
	var g goalOut
	var due sql.NullTime
	var cTitle, cStatus, pTitle, pStatus sql.NullString
	var cPct, pPct int
	var cDone sql.NullTime
	if err := r.Scan(&g.ID, &g.PlanID, &g.Title, &g.Description, &due, &g.Status, &g.CourseID, &g.PerfGoalID, &g.ProposedBy, &g.Agreed, &g.AgreedByName, &g.AgreedAt, &g.CreatedAt, &g.UpdatedAt,
		&cTitle, &cStatus, &cPct, &cDone, &pTitle, &pStatus, &pPct); err != nil {
		return g, err
	}
	if due.Valid {
		s := due.Time.UTC().Format(dateFmt)
		g.TargetDate = &s
	}
	g.Comments = []commentOut{}
	done, evidence := true, false
	if g.CourseID != nil && cTitle.Valid {
		evidence = true
		ce := &courseEvidence{ID: *g.CourseID, Title: cTitle.String, Status: "not_enrolled", ProgressPct: cPct}
		if cStatus.Valid {
			ce.Status = cStatus.String
			if cDone.Valid {
				t := cDone.Time
				ce.CompletedAt = &t
			}
			if ce.Status == "completed" {
				ce.ProgressPct = 100
			}
		}
		g.Course = ce
		done = done && ce.Status == "completed"
	}
	if g.PerfGoalID != nil && pTitle.Valid {
		evidence = true
		g.PerfGoal = &perfEvidence{ID: *g.PerfGoalID, Title: pTitle.String, Status: pStatus.String, ProgressPct: pPct}
		done = done && pStatus.String == "done"
	}
	g.EvidenceDone = evidence && done && g.Status != "done"
	return g, nil
}

// planRow is the stored plan.
type planRow struct {
	ID         uuid.UUID
	EmployeeID uuid.UUID
	Status     string
	Note       *string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// openPlan returns the employee's plan that is not archived, or nil.
func openPlan(ctx contractshttp.Context, db core.DBTX, tenant, emp uuid.UUID, lock bool) (*planRow, error) {
	q := `SELECT id, employee_id, status, review_cycle_note, created_at, updated_at FROM career_plans WHERE tenant_id=$1 AND employee_id=$2 AND status<>'archived'`
	if lock {
		q += ` FOR UPDATE`
	}
	var p planRow
	err := db.QueryRowContext(ctx, q, tenant, emp).Scan(&p.ID, &p.EmployeeID, &p.Status, &p.Note, &p.CreatedAt, &p.UpdatedAt)
	if talent.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &p, nil
}

// loadPlan returns the full plan view of an employee (nil when there is none). viewer is the login user reading it.
func loadPlan(ctx contractshttp.Context, db core.DBTX, tenant, emp, viewer uuid.UUID) (*planOut, error) {
	pr, err := openPlan(ctx, db, tenant, emp, false)
	if err != nil || pr == nil {
		return nil, err
	}
	return planView(ctx, db, tenant, pr, viewer)
}

func planView(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, pr *planRow, viewer uuid.UUID) (*planOut, error) {
	out := &planOut{ID: pr.ID, EmployeeID: pr.EmployeeID, Status: pr.Status, ReviewCycleNote: pr.Note, GoalLimit: maxGoals, CreatedAt: pr.CreatedAt, UpdatedAt: pr.UpdatedAt,
		Goals: []goalOut{}, Comments: []commentOut{}}
	rows, err := db.QueryContext(ctx, goalSelect+` WHERE g.tenant_id=$1 AND g.plan_id=$2 ORDER BY g.created_at, g.id`, tenant, pr.ID)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	for rows.Next() {
		g, err := scanGoal(rows)
		if err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		out.Goals = append(out.Goals, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	crows, err := db.QueryContext(ctx, `SELECT c.id, c.plan_id, c.goal_id, c.author_user_id, coalesce(u.name,''), c.body, c.created_at FROM career_comments c
		LEFT JOIN users u ON u.tenant_id=c.tenant_id AND u.id=c.author_user_id WHERE c.tenant_id=$1 AND c.plan_id=$2 ORDER BY c.created_at, c.id`, tenant, pr.ID)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer crows.Close()
	byGoal := map[uuid.UUID]int{}
	for i, g := range out.Goals {
		byGoal[g.ID] = i
	}
	for crows.Next() {
		var c commentOut
		if err := crows.Scan(&c.ID, &c.PlanID, &c.GoalID, &c.AuthorID, &c.AuthorName, &c.Body, &c.CreatedAt); err != nil {
			return nil, core.ErrInternal(err)
		}
		c.Mine = c.AuthorID == viewer
		if c.GoalID == nil {
			out.Comments = append(out.Comments, c)
		} else if i, ok := byGoal[*c.GoalID]; ok {
			out.Goals[i].Comments = append(out.Goals[i].Comments, c)
		}
	}
	if err := crows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	out.CanAddGoal = planOpen(pr.Status) && len(out.Goals) < maxGoals
	return out, nil
}

// planOpen says goals can still be added or changed.
func planOpen(status string) bool { return status == "draft" || status == "active" }

// loadGoal reads one goal of a plan.
func loadGoal(ctx contractshttp.Context, db core.DBTX, tenant, planID, goalID uuid.UUID) (*goalOut, error) {
	g, err := scanGoal(db.QueryRowContext(ctx, goalSelect+` WHERE g.tenant_id=$1 AND g.plan_id=$2 AND g.id=$3`, tenant, planID, goalID))
	if talent.IsNoRows(err) {
		return nil, core.ErrNotFound("Goal")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	crows, err := db.QueryContext(ctx, `SELECT c.id, c.plan_id, c.goal_id, c.author_user_id, coalesce(u.name,''), c.body, c.created_at FROM career_comments c
		LEFT JOIN users u ON u.tenant_id=c.tenant_id AND u.id=c.author_user_id WHERE c.tenant_id=$1 AND c.goal_id=$2 ORDER BY c.created_at, c.id`, tenant, goalID)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer crows.Close()
	viewer := uuid.Nil
	if p := core.PrincipalFrom(ctx); p != nil {
		viewer = p.UserID
	}
	for crows.Next() {
		var c commentOut
		if err := crows.Scan(&c.ID, &c.PlanID, &c.GoalID, &c.AuthorID, &c.AuthorName, &c.Body, &c.CreatedAt); err != nil {
			return nil, core.ErrInternal(err)
		}
		c.Mine = c.AuthorID == viewer
		g.Comments = append(g.Comments, c)
	}
	return &g, crows.Err()
}

// ---------- writes shared by /me, /team ----------

type planReq struct {
	Status          string  `json:"status" validate:"omitempty,oneof=draft active"`
	ReviewCycleNote *string `json:"review_cycle_note" validate:"omitempty,max=600"`
}

// createPlan inserts the one open plan of an employee. A second open plan is a 409.
func createPlan(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, p *person, actor uuid.UUID, req planReq) (*planRow, error) {
	fe := fieldErrs{}
	_, note := fe.optText("review_cycle_note", req.ReviewCycleNote, 300)
	if err := fe.err(); err != nil {
		return nil, err
	}
	status := req.Status
	if status == "" {
		status = "draft"
	}
	cur, err := openPlan(ctx, db, tenant, p.ID, true)
	if err != nil {
		return nil, err
	}
	if cur != nil {
		return nil, core.ErrConflict("A development plan already exists for this person").WithDetail("reason", "plan_exists")
	}
	var pr planRow
	err = db.QueryRowContext(ctx, `INSERT INTO career_plans (tenant_id, employee_id, status, review_cycle_note, created_by) VALUES ($1,$2,$3,$4,$5)
		RETURNING id, employee_id, status, review_cycle_note, created_at, updated_at`, tenant, p.ID, status, note, actor).Scan(&pr.ID, &pr.EmployeeID, &pr.Status, &pr.Note, &pr.CreatedAt, &pr.UpdatedAt)
	if core.IsUniqueViolation(err) {
		return nil, core.ErrConflict("A development plan already exists for this person").WithDetail("reason", "plan_exists")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	ent := p.EntityID
	recordEvent(ctx, "career.plan.create", "career_plan", pr.ID, &ent, nil, map[string]any{"status": status}, map[string]any{"employee_id": p.ID.String()})
	return &pr, nil
}

type goalCreateReq struct {
	Title       string  `json:"title" validate:"required,notblank,max=400"`
	Description *string `json:"description" validate:"omitempty,max=4000"`
	TargetDate  *string `json:"target_date" validate:"omitempty,max=10"`
	Status      string  `json:"status" validate:"omitempty,oneof=not_started in_progress done"`
	CourseID    *string `json:"course_id" validate:"omitempty,max=64"`
	PerfGoalID  *string `json:"perf_goal_id" validate:"omitempty,max=64"`
}

type goalPatchReq struct {
	Title       *string `json:"title" validate:"omitempty,max=400"`
	Description *string `json:"description" validate:"omitempty,max=4000"`
	TargetDate  *string `json:"target_date" validate:"omitempty,max=10"`
	Status      *string `json:"status" validate:"omitempty,oneof=not_started in_progress done"`
	CourseID    *string `json:"course_id" validate:"omitempty,max=64"`
	PerfGoalID  *string `json:"perf_goal_id" validate:"omitempty,max=64"`
}

// checkLinks validates the evidence a goal points at: a published course, and a performance goal of the same employee.
func checkLinks(ctx contractshttp.Context, db core.DBTX, tenant, emp uuid.UUID, course, perf *uuid.UUID) error {
	fe := fieldErrs{}
	if course != nil {
		var ok bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM learn_courses WHERE tenant_id=$1 AND id=$2 AND status='published')`, tenant, *course).Scan(&ok); err != nil {
			return core.ErrInternal(err)
		}
		if !ok {
			fe["course_id"] = "must be a published course"
		}
	}
	if perf != nil {
		var ok bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM perf_goals WHERE tenant_id=$1 AND id=$2 AND employee_id=$3 AND status<>'cancelled')`, tenant, *perf, emp).Scan(&ok); err != nil {
			return core.ErrInternal(err)
		}
		if !ok {
			fe["perf_goal_id"] = "must be one of this person's own performance goals"
		}
	}
	return fe.err()
}

// createGoal adds a goal to the employee's open plan. The plan row is locked so the cap of four holds under concurrency.
// A manager proposal (byManager) is agreed at once.
func createGoal(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, p *person, actor uuid.UUID, req goalCreateReq, byManager bool) (*goalOut, error) {
	fe := fieldErrs{}
	title := fe.text("title", req.Title, 3, 160)
	_, desc := fe.optText("description", req.Description, 1000)
	_, due := fe.optDate("target_date", req.TargetDate)
	_, course := fe.optUUID("course_id", req.CourseID)
	_, perf := fe.optUUID("perf_goal_id", req.PerfGoalID)
	if err := fe.err(); err != nil {
		return nil, err
	}
	pr, err := openPlan(ctx, db, tenant, p.ID, true)
	if err != nil {
		return nil, err
	}
	if pr == nil {
		return nil, core.ErrConflict("Create a development plan first").WithDetail("reason", "no_plan")
	}
	if !planOpen(pr.Status) {
		return nil, core.ErrConflict("This plan is "+pr.Status+" and can no longer take goals").WithDetail("reason", "plan_closed")
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM career_goals WHERE tenant_id=$1 AND plan_id=$2`, tenant, pr.ID).Scan(&n); err != nil {
		return nil, core.ErrInternal(err)
	}
	if n >= maxGoals {
		return nil, core.ErrConflict("A plan can hold at most 4 goals").WithDetail("reason", "goal_limit")
	}
	if err := checkLinks(ctx, db, tenant, p.ID, course, perf); err != nil {
		return nil, err
	}
	status := req.Status
	if status == "" {
		status = "not_started"
	}
	proposer := "employee"
	if byManager {
		proposer = "manager"
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO career_goals (tenant_id, plan_id, title, description, target_date, status, course_id, perf_goal_id, proposed_by, agreed, agreed_by, agreed_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10, CASE WHEN $10 THEN $11::uuid END, CASE WHEN $10 THEN now() END, $11) RETURNING id`,
		tenant, pr.ID, title, desc, due, status, course, perf, proposer, byManager, actor).Scan(&id)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE career_plans SET updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, pr.ID); err != nil {
		return nil, core.ErrInternal(err)
	}
	ent := p.EntityID
	recordEvent(ctx, "career.goal.create", "career_goal", id, &ent, nil, map[string]any{"proposed_by": proposer, "agreed": byManager},
		map[string]any{"employee_id": p.ID.String(), "plan_id": pr.ID.String()})
	return loadGoal(ctx, db, tenant, pr.ID, id)
}

// createComment adds a comment to the plan (goalID nil) or to one of its goals.
func createComment(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, pr *planRow, goalID *uuid.UUID, author uuid.UUID, body string) (*commentOut, error) {
	fe := fieldErrs{}
	b := fe.text("body", body, 1, 1000)
	if err := fe.err(); err != nil {
		return nil, err
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM career_comments WHERE tenant_id=$1 AND plan_id=$2`, tenant, pr.ID).Scan(&n); err != nil {
		return nil, core.ErrInternal(err)
	}
	if n >= maxPlanComments {
		return nil, core.ErrConflict("This plan has reached its comment limit").WithDetail("reason", "comment_limit")
	}
	var c commentOut
	err := db.QueryRowContext(ctx, `INSERT INTO career_comments (tenant_id, plan_id, goal_id, author_user_id, body) VALUES ($1,$2,$3,$4,$5)
		RETURNING id, plan_id, goal_id, author_user_id, body, created_at`, tenant, pr.ID, goalID, author, b).Scan(&c.ID, &c.PlanID, &c.GoalID, &c.AuthorID, &c.Body, &c.CreatedAt)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	c.Mine = true
	if p := core.PrincipalFrom(ctx); p != nil {
		c.AuthorName = p.Name
	}
	return &c, nil
}

// goalOfPlan checks the goal belongs to the plan (a foreign or unknown id is a 404).
func goalOfPlan(ctx contractshttp.Context, db core.DBTX, tenant, planID, goalID uuid.UUID) error {
	var ok bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM career_goals WHERE tenant_id=$1 AND plan_id=$2 AND id=$3)`, tenant, planID, goalID).Scan(&ok); err != nil {
		return core.ErrInternal(err)
	}
	if !ok {
		return core.ErrNotFound("Goal")
	}
	return nil
}

type commentReq struct {
	Body string `json:"body" validate:"required,notblank,max=4000"`
}

func trim(s string) string { return strings.TrimSpace(s) }
