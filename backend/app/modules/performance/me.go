package performance

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// ---------- goals ----------

type goalOut struct {
	ID          uuid.UUID  `json:"id"`
	Title       string     `json:"title"`
	Description *string    `json:"description"`
	Kind        string     `json:"kind"`
	Target      *float64   `json:"target"`
	Progress    float64    `json:"progress"`
	ProgressPct int        `json:"progress_pct"`
	Unit        *string    `json:"unit"`
	Status      string     `json:"status"`
	DueDate     *string    `json:"due_date"`
	ParentID    *uuid.UUID `json:"parent_id"`
	LinkedTo    *string    `json:"linked_to"`
	CycleID     *uuid.UUID `json:"cycle_id"`
	KeyResults  int        `json:"key_results"`
	CreatedAt   time.Time  `json:"created_at"`
	EmployeeID  uuid.UUID  `json:"employee_id,omitempty"`
}

const goalCols = `g.id, g.title, g.description, g.kind, g.target::float8, g.progress::float8, g.unit, g.status, g.due_date, g.parent_id, p.title, g.cycle_id,
	coalesce(k.n,0), k.pct, g.created_at, g.employee_id`
const goalFrom = ` FROM perf_goals g LEFT JOIN perf_goals p ON p.tenant_id=g.tenant_id AND p.id=g.parent_id
	LEFT JOIN LATERAL (SELECT count(*)::int AS n, avg(CASE WHEN c.target IS NOT NULL THEN least(100, c.progress/c.target*100) ELSE least(100, c.progress) END)::float8 AS pct
		FROM perf_goals c WHERE c.tenant_id=g.tenant_id AND c.parent_id=g.id AND c.status<>'cancelled') k ON true`

func scanGoal(r rowScanner) (goalOut, error) {
	var g goalOut
	var due *time.Time
	var rollup *float64
	if err := r.Scan(&g.ID, &g.Title, &g.Description, &g.Kind, &g.Target, &g.Progress, &g.Unit, &g.Status, &due, &g.ParentID, &g.LinkedTo, &g.CycleID, &g.KeyResults, &rollup, &g.CreatedAt, &g.EmployeeID); err != nil {
		return g, err
	}
	if due != nil {
		s := due.Format(dateFmt)
		g.DueDate = &s
	}
	g.ProgressPct = GoalPercent(g.Target, g.Progress)
	if g.KeyResults > 0 && rollup != nil {
		g.ProgressPct = clampInt(int(*rollup + 0.5))
	}
	return g, nil
}

func clampInt(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// queryGoals returns goals for one employee (or a set of employees through `extra`), newest first.
func queryGoals(ctx contractshttp.Context, extra string, args []any, limit int, cursor []string) ([]goalOut, string, error) {
	q := `SELECT ` + goalCols + goalFrom + ` WHERE g.tenant_id=$1 AND g.status<>'cancelled' AND ` + extra
	if len(cursor) != 0 {
		if len(cursor) != 2 {
			return nil, "", core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		ts, e1 := time.Parse(time.RFC3339Nano, cursor[0])
		id, e2 := uuid.Parse(cursor[1])
		if e1 != nil || e2 != nil {
			return nil, "", core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		args = append(args, ts, id)
		q += fmt.Sprintf(` AND (g.created_at, g.id) < ($%d,$%d)`, len(args)-1, len(args))
	}
	args = append(args, limit+1)
	q += ` ORDER BY g.created_at DESC, g.id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", core.ErrInternal(err)
	}
	defer rows.Close()
	out := []goalOut{}
	for rows.Next() {
		g, err := scanGoal(rows)
		if err != nil {
			return nil, "", core.ErrInternal(err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, "", core.ErrInternal(err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return out, next, nil
}

// MyGoals handles GET /me/goals.
func MyGoals(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	goals, next, err := queryGoals(ctx, `g.employee_id=$2`, []any{core.TenantID(ctx), me.ID}, pq.Limit, pq.Cursor)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.PageReply(ctx, goals, core.PageInfo{Limit: pq.Limit, NextCursor: next})
}

type goalReq struct {
	Title       string   `json:"title" validate:"required,notblank,min=3,max=160"`
	Description *string  `json:"description" validate:"omitempty,max=2000"`
	Kind        string   `json:"kind" validate:"omitempty,oneof=objective key_result"`
	Target      *float64 `json:"target" validate:"omitempty,gt=0,lte=1000000000"`
	Progress    *float64 `json:"progress" validate:"omitempty,gte=0,lte=1000000000"`
	Unit        *string  `json:"unit" validate:"omitempty,max=30"`
	Status      string   `json:"status" validate:"omitempty,max=20"`
	DueDate     *string  `json:"due_date" validate:"omitempty,datetime=2006-01-02"`
	ParentID    *string  `json:"parent_id" validate:"omitempty,uuid"`
	CycleID     *string  `json:"cycle_id" validate:"omitempty,uuid"`
}

// alignable reports whether `parent` may be used as the alignment target of employee `me`:
// it must be one of my own goals or a goal of someone in my reporting line (manager chain).
func alignable(ctx contractshttp.Context, me uuid.UUID, parent uuid.UUID) (bool, error) {
	var ok bool
	err := core.DBFor(ctx).QueryRowContext(ctx, `WITH RECURSIVE chain(id, depth) AS (
		SELECT $2::uuid, 0
		UNION ALL SELECT e.manager_id, c.depth+1 FROM chain c JOIN employees e ON e.tenant_id=$1 AND e.id=c.id WHERE e.manager_id IS NOT NULL AND c.depth < 12)
		SELECT EXISTS (SELECT 1 FROM perf_goals g WHERE g.tenant_id=$1 AND g.id=$3 AND g.status<>'cancelled' AND g.employee_id IN (SELECT id FROM chain))`,
		core.TenantID(ctx), me, parent).Scan(&ok)
	return ok, err
}

// wouldLoop reports whether making `parent` the parent of `goal` creates a cycle.
func wouldLoop(ctx contractshttp.Context, goal, parent uuid.UUID) (bool, error) {
	var loop bool
	err := core.DBFor(ctx).QueryRowContext(ctx, `WITH RECURSIVE up(id, depth) AS (
		SELECT $3::uuid, 0
		UNION ALL SELECT g.parent_id, u.depth+1 FROM up u JOIN perf_goals g ON g.tenant_id=$1 AND g.id=u.id WHERE g.parent_id IS NOT NULL AND u.depth < 20)
		SELECT EXISTS (SELECT 1 FROM up WHERE id=$2)`, core.TenantID(ctx), goal, parent).Scan(&loop)
	return loop, err
}

func parseOptUUID(s *string) (*uuid.UUID, error) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, nil
	}
	id, err := uuid.Parse(*s)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// CreateGoal handles POST /me/goals.
func CreateGoal(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req goalReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	status := "on_track"
	if req.Status != "" {
		s, ok := NormalizeGoalStatus(req.Status)
		if !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be not_started, on_track, at_risk, off_track, done or cancelled"}))
		}
		status = s
	}
	kind := req.Kind
	if kind == "" {
		kind = "objective"
	}
	parent, err := parseOptUUID(req.ParentID)
	if err != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"parent_id": "must be a valid id"}))
	}
	if kind == "key_result" && parent == nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"parent_id": "a key result must be aligned to an objective"}))
	}
	if parent != nil {
		ok, err := alignable(ctx, me.ID, *parent)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"parent_id": "must be one of your goals or a goal of someone you report to"}))
		}
	}
	cycle, err := parseOptUUID(req.CycleID)
	if err != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cycle_id": "must be a valid id"}))
	}
	var due any
	if req.DueDate != nil {
		d, _ := time.Parse(dateFmt, *req.DueDate)
		due = d
	}
	progress := 0.0
	if req.Progress != nil {
		progress = *req.Progress
	}
	var id uuid.UUID
	err = core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO perf_goals (tenant_id, employee_id, entity_id, cycle_id, parent_id, kind, title, description, target, progress, unit, status, due_date)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
		core.TenantID(ctx), me.ID, me.EntityID, cycle, parent, kind, strings.TrimSpace(req.Title), req.Description, req.Target, progress, req.Unit, status, due).Scan(&id)
	if err != nil {
		if core.IsFKViolation(err) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cycle_id": "does not exist"}))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	g, err := loadGoal(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.goal.create", ObjectType: "perf_goal", ObjectID: id.String(), EntityID: &me.EntityID, After: map[string]any{"title": g.Title, "status": g.Status}})
	return core.Created(ctx, g)
}

func loadGoal(ctx contractshttp.Context, id uuid.UUID) (goalOut, error) {
	g, err := scanGoal(core.DBFor(ctx).QueryRowContext(ctx, `SELECT `+goalCols+goalFrom+` WHERE g.tenant_id=$1 AND g.id=$2`, core.TenantID(ctx), id))
	if talent.IsNoRows(err) {
		return g, core.ErrNotFound("Goal")
	}
	return g, talent.Internal(err)
}

type goalPatch struct {
	Title       *string  `json:"title" validate:"omitempty,notblank,min=3,max=160"`
	Description *string  `json:"description" validate:"omitempty,max=2000"`
	Target      *float64 `json:"target" validate:"omitempty,gt=0,lte=1000000000"`
	Progress    *float64 `json:"progress" validate:"omitempty,gte=0,lte=1000000000"`
	Unit        *string  `json:"unit" validate:"omitempty,max=30"`
	Status      *string  `json:"status" validate:"omitempty,max=20"`
	DueDate     *string  `json:"due_date" validate:"omitempty,datetime=2006-01-02"`
	ParentID    *string  `json:"parent_id" validate:"omitempty,max=36"` // empty string detaches; the id is parsed in the handler
}

// PatchGoal handles PATCH /me/goals/{id}. Only the owner can change a goal; others get 404.
func PatchGoal(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Goal")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req goalPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	var owner uuid.UUID
	var curStatus string
	err = core.DBFor(ctx).QueryRowContext(ctx, `SELECT employee_id, status FROM perf_goals WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, core.TenantID(ctx), id).Scan(&owner, &curStatus)
	if talent.IsNoRows(err) || (err == nil && owner != me.ID) {
		return core.Fail(ctx, core.ErrNotFound("Goal"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var status *string
	if req.Status != nil {
		s, ok := NormalizeGoalStatus(*req.Status)
		if !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be not_started, on_track, at_risk, off_track, done or cancelled"}))
		}
		status = &s
	}
	var due any
	if req.DueDate != nil {
		d, _ := time.Parse(dateFmt, *req.DueDate)
		due = d
	}
	var parent any
	setParent := false
	if req.ParentID != nil {
		setParent = true
		if p, e := parseOptUUID(req.ParentID); e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"parent_id": "must be a valid id"}))
		} else if p != nil {
			if *p == id {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"parent_id": "a goal cannot be aligned to itself"}))
			}
			ok, e := alignable(ctx, me.ID, *p)
			if e != nil {
				return core.Fail(ctx, core.ErrInternal(e))
			}
			if !ok {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"parent_id": "must be one of your goals or a goal of someone you report to"}))
			}
			loop, e := wouldLoop(ctx, id, *p)
			if e != nil {
				return core.Fail(ctx, core.ErrInternal(e))
			}
			if loop {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"parent_id": "would create a loop"}))
			}
			parent = *p
		}
	}
	_, err = core.DBFor(ctx).ExecContext(ctx, `UPDATE perf_goals SET title=coalesce($3,title), description=coalesce($4,description), target=coalesce($5,target),
		progress=coalesce($6,progress), unit=coalesce($7,unit), status=coalesce($8,status), due_date=coalesce($9,due_date),
		parent_id = CASE WHEN $10 THEN $11::uuid ELSE parent_id END, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		core.TenantID(ctx), id, trimPtr(req.Title), req.Description, req.Target, req.Progress, req.Unit, status, due, setParent, parent)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	g, err := loadGoal(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.goal.update", ObjectType: "perf_goal", ObjectID: id.String(), EntityID: &me.EntityID,
		Before: map[string]any{"status": curStatus}, After: map[string]any{"status": g.Status, "progress_pct": g.ProgressPct}})
	return core.OK(ctx, g)
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}

// ---------- /me/performance ----------

type reviewOut struct {
	ID              uuid.UUID  `json:"id"`
	CycleID         uuid.UUID  `json:"cycle_id"`
	Status          string     `json:"status"`
	SelfReviewDue   string     `json:"self_review_due"`
	SelfSubmittedAt *time.Time `json:"self_submitted_at"`
	SelfSummary     *string    `json:"self_summary"`
	SelfRating      *int       `json:"self_rating"`
	ManagerName     *string    `json:"manager_name"`
	Rating          *int       `json:"rating"`
	RatingLabel     *string    `json:"rating_label"`
	CanSelfReview   bool       `json:"can_self_review"`
}

// MyPerformance handles GET /me/performance: the current cycle, my review in it and my goals.
// The final rating is only shown once the cycle is closed.
func MyPerformance(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	var cid uuid.UUID
	var cname, cstatus, cphase string
	var sd, sr, mr, cd time.Time
	var scale int
	want, qerr := talent.QueryUUID(ctx, "cycle")
	if qerr != nil {
		return core.Fail(ctx, qerr)
	}
	err = db.QueryRowContext(ctx, `SELECT id, name, status, phase, start_date, self_review_due, manager_review_due, calibration_due, rating_scale FROM perf_cycles
		WHERE tenant_id=$1 AND status IN ('open','closed') AND ($2::uuid IS NULL OR id=$2) ORDER BY (status='open') DESC, start_date DESC, id DESC LIMIT 1`, core.TenantID(ctx), want).Scan(&cid, &cname, &cstatus, &cphase, &sd, &sr, &mr, &cd, &scale)
	if talent.IsNoRows(err) && want != nil {
		return core.Fail(ctx, core.ErrNotFound("Cycle"))
	}
	hasCycle := err == nil
	if err != nil && !talent.IsNoRows(err) {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out := map[string]any{"cycle": nil, "review": nil}
	if hasCycle {
		out["cycle"] = map[string]any{"id": cid, "name": cname, "status": cstatus, "phase": cphase, "self_review_due": sr.Format(dateFmt),
			"manager_review_due": mr.Format(dateFmt), "calibration_due": cd.Format(dateFmt), "rating_scale": scale, "steps": Steps(cstatus, cphase, sr, mr, cd)}
		var r reviewOut
		var fin *int
		err := db.QueryRowContext(ctx, `SELECT r.id, r.cycle_id, r.status, r.self_submitted_at, r.self_summary, r.self_rating, m.first_name || ' ' || m.last_name, r.final_rating
			FROM perf_reviews r LEFT JOIN employees m ON m.tenant_id=r.tenant_id AND m.id=r.manager_id
			WHERE r.tenant_id=$1 AND r.cycle_id=$2 AND r.employee_id=$3`, core.TenantID(ctx), cid, me.ID).
			Scan(&r.ID, &r.CycleID, &r.Status, &r.SelfSubmittedAt, &r.SelfSummary, &r.SelfRating, &r.ManagerName, &fin)
		if err == nil {
			r.SelfReviewDue = sr.Format(dateFmt)
			r.CanSelfReview = CanSelfSubmit(r.Status) && SelfReviewOpen(cstatus, cphase)
			if cstatus == "closed" && fin != nil {
				r.Rating = fin
				l := Bucket(*fin, scale)
				r.RatingLabel = &l
			}
			out["review"] = r
		} else if !talent.IsNoRows(err) {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	goals, _, err := queryGoals(ctx, `g.employee_id=$2`, []any{core.TenantID(ctx), me.ID}, 50, nil)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out["goals"] = goals
	out["history"] = myHistory(ctx, me.ID)
	return core.OK(ctx, out)
}

type selfReq struct {
	Summary      string  `json:"summary" validate:"required,notblank,min=10,max=4000"`
	Strengths    *string `json:"strengths" validate:"omitempty,max=4000"`
	Improvements *string `json:"improvements" validate:"omitempty,max=4000"`
	Rating       *int    `json:"rating" validate:"omitempty,min=1,max=10"`
}

// SubmitSelfReview handles POST /me/reviews/{id}/self.
func SubmitSelfReview(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Review")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req selfReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	var emp, cycleID uuid.UUID
	var status string
	err = db.QueryRowContext(ctx, `SELECT employee_id, cycle_id, status FROM perf_reviews WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, core.TenantID(ctx), id).Scan(&emp, &cycleID, &status)
	if talent.IsNoRows(err) || (err == nil && emp != me.ID) {
		return core.Fail(ctx, core.ErrNotFound("Review")) // somebody else's review is indistinguishable from a missing one
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var cstatus, cphase string
	var scale int
	if err := db.QueryRowContext(ctx, `SELECT status, phase, rating_scale FROM perf_cycles WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), cycleID).Scan(&cstatus, &cphase, &scale); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !SelfReviewOpen(cstatus, cphase) {
		return core.Fail(ctx, core.ErrConflict("Self reviews are closed for this cycle"))
	}
	if !CanSelfSubmit(status) {
		return core.Fail(ctx, core.ErrConflict("You have already submitted your self review"))
	}
	if req.Rating != nil && *req.Rating > scale {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"rating": fmt.Sprintf("must be between 1 and %d", scale)}))
	}
	if _, err := db.ExecContext(ctx, `UPDATE perf_reviews SET self_summary=$3, self_strengths=$4, self_improvements=$5, self_rating=$6, self_submitted_at=now(),
		status=$7, version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		core.TenantID(ctx), id, strings.TrimSpace(req.Summary), req.Strengths, req.Improvements, req.Rating, ReviewStatusAfterSelf(status)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.review.self_submit", ObjectType: "perf_review", ObjectID: id.String(), EntityID: &me.EntityID, Sensitive: true})
	return core.OK(ctx, map[string]any{"id": id, "status": "self_submitted", "self_submitted_at": time.Now().UTC()})
}

// ---------- feedback ----------

type feedbackReq struct {
	To           string `json:"to" validate:"omitempty,uuid"`
	ToEmployeeID string `json:"to_employee_id" validate:"omitempty,uuid"`
	Message      string `json:"message" validate:"required,notblank,max=1500"`
	Visibility   string `json:"visibility" validate:"omitempty,oneof=recipient manager"`
}

type feedbackOut struct {
	ID         uuid.UUID `json:"id"`
	FromName   *string   `json:"from_name,omitempty"`
	ToName     *string   `json:"to_name,omitempty"`
	Message    string    `json:"message"`
	Visibility string    `json:"visibility"`
	CreatedAt  time.Time `json:"created_at"`
}

// GiveFeedback handles POST /me/feedback. Feedback is visible to the recipient and the giver; with
// visibility "manager" the recipient's manager can read it too. Nobody else (including HR admins) can.
func GiveFeedback(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req feedbackReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	ref := req.ToEmployeeID
	if ref == "" {
		ref = req.To
	}
	if ref == "" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"to": "is required"}))
	}
	to, err := talent.EmployeeByRef(ctx, core.DBFor(ctx), core.TenantID(ctx), ref)
	if err != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"to": "person not found"}))
	}
	if to.ID == me.ID {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"to": "you cannot give feedback to yourself"}))
	}
	vis := req.Visibility
	if vis == "" {
		vis = "recipient"
	}
	var id uuid.UUID
	var created time.Time
	if err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO perf_feedback (tenant_id, from_id, to_id, message, visibility) VALUES ($1,$2,$3,$4,$5) RETURNING id, created_at`,
		core.TenantID(ctx), me.ID, to.ID, strings.TrimSpace(req.Message), vis).Scan(&id, &created); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if to.UserID != uuid.Nil {
		_ = core.Notify(ctx, to.UserID, "performance.feedback", "New feedback from "+me.Name, "You received new feedback.", "/performance")
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.feedback.give", ObjectType: "perf_feedback", ObjectID: id.String(), EntityID: &me.EntityID, Sensitive: true,
		Meta: map[string]any{"to": to.ID.String(), "visibility": vis}})
	return core.Created(ctx, feedbackOut{ID: id, ToName: &to.Name, Message: strings.TrimSpace(req.Message), Visibility: vis, CreatedAt: created})
}

func feedbackList(ctx contractshttp.Context, q string, args []any, nameField string, limit int) ([]feedbackOut, error) {
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []feedbackOut{}
	for rows.Next() {
		var f feedbackOut
		var name string
		if err := rows.Scan(&f.ID, &name, &f.Message, &f.Visibility, &f.CreatedAt); err != nil {
			return nil, err
		}
		if nameField == "from" {
			f.FromName = &name
		} else {
			f.ToName = &name
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// MyFeedback handles GET /me/feedback: feedback I received and gave (newest first, `limit` per list, default 50).
func MyFeedback(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	limit := talent.PageLimit(ctx, pq, 50)
	recv, err := feedbackList(ctx, `SELECT f.id, e.first_name || ' ' || e.last_name, f.message, f.visibility, f.created_at FROM perf_feedback f
		JOIN employees e ON e.tenant_id=f.tenant_id AND e.id=f.from_id WHERE f.tenant_id=$1 AND f.to_id=$2 ORDER BY f.created_at DESC, f.id DESC LIMIT $3`,
		[]any{core.TenantID(ctx), me.ID}, "from", limit)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	given, err := feedbackList(ctx, `SELECT f.id, e.first_name || ' ' || e.last_name, f.message, f.visibility, f.created_at FROM perf_feedback f
		JOIN employees e ON e.tenant_id=f.tenant_id AND e.id=f.to_id WHERE f.tenant_id=$1 AND f.from_id=$2 ORDER BY f.created_at DESC, f.id DESC LIMIT $3`,
		[]any{core.TenantID(ctx), me.ID}, "to", limit)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"received": recv, "given": given})
}

type historyOut struct {
	CycleID     uuid.UUID  `json:"cycle_id"`
	CycleName   string     `json:"cycle_name"`
	Rating      int        `json:"rating"`
	RatingLabel string     `json:"rating_label"`
	ClosedAt    *time.Time `json:"closed_at"`
}

// myHistory lists my final ratings of closed cycles, newest first (at most 10).
func myHistory(ctx contractshttp.Context, emp uuid.UUID) []historyOut {
	out := []historyOut{}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT c.id, c.name, r.final_rating, c.rating_scale, c.closed_at FROM perf_reviews r
		JOIN perf_cycles c ON c.tenant_id=r.tenant_id AND c.id=r.cycle_id AND c.status='closed'
		WHERE r.tenant_id=$1 AND r.employee_id=$2 AND r.final_rating IS NOT NULL ORDER BY c.start_date DESC LIMIT 10`, core.TenantID(ctx), emp)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var h historyOut
		var scale int
		if rows.Scan(&h.CycleID, &h.CycleName, &h.Rating, &scale, &h.ClosedAt) == nil {
			h.RatingLabel = Bucket(h.Rating, scale)
			out = append(out, h)
		}
	}
	return out
}
