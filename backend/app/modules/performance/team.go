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

// Every /team query joins employees on manager_id = the caller's employee id, so a manager can only
// ever reach direct reports; any other id is a 404.

type teamReview struct {
	ID             uuid.UUID  `json:"id"`
	CycleID        uuid.UUID  `json:"cycle_id"`
	EmployeeID     uuid.UUID  `json:"employee_id"`
	EmployeeName   string     `json:"employee_name"`
	Status         string     `json:"status"`
	SelfSummary    *string    `json:"self_summary"`
	SelfRating     *int       `json:"self_rating"`
	SelfSubmitted  *time.Time `json:"self_submitted_at"`
	ManagerRating  *int       `json:"manager_rating"`
	ManagerComment *string    `json:"manager_comment"`
	Due            string     `json:"due"`
	CanReview      bool       `json:"can_review"`
	sortLast       string
	sortFirst      string
}

// TeamReviews handles GET /team/reviews?cycle=: reviews of my direct reports in the current (or given) cycle.
func TeamReviews(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cid, found, err := pickCycle(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !found {
		return core.PageReply(ctx, []teamReview{}, core.PageInfo{Limit: pq.Limit})
	}
	var cstatus, cphase string
	var due time.Time
	if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT status, phase, manager_review_due FROM perf_cycles WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), cid).Scan(&cstatus, &cphase, &due); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	args := []any{core.TenantID(ctx), cid, me.ID}
	q := `SELECT r.id, r.cycle_id, e.id, e.first_name || ' ' || e.last_name, r.status, r.self_summary, r.self_rating, r.self_submitted_at, r.mgr_rating, r.mgr_comment, lower(e.last_name), lower(e.first_name)
		FROM perf_reviews r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
		WHERE r.tenant_id=$1 AND r.cycle_id=$2 AND e.manager_id=$3`
	if len(pq.Cursor) != 0 {
		if len(pq.Cursor) != 3 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		id, e := uuid.Parse(pq.Cursor[2])
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, pq.Cursor[0], pq.Cursor[1], id)
		q += fmt.Sprintf(` AND (lower(e.last_name), lower(e.first_name), r.id) > ($%d,$%d,$%d)`, len(args)-2, len(args)-1, len(args))
	}
	args = append(args, pq.Limit+1)
	q += ` ORDER BY lower(e.last_name), lower(e.first_name), r.id LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []teamReview{}
	for rows.Next() {
		var t teamReview
		if err := rows.Scan(&t.ID, &t.CycleID, &t.EmployeeID, &t.EmployeeName, &t.Status, &t.SelfSummary, &t.SelfRating, &t.SelfSubmitted, &t.ManagerRating, &t.ManagerComment, &t.sortLast, &t.sortFirst); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		t.Due = due.Format(dateFmt)
		t.CanReview = ManagerReviewOpen(cstatus, cphase) && CanManagerSubmit(t.Status)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.sortLast, last.sortFirst, last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

type managerReq struct {
	Rating  int    `json:"rating" validate:"required,min=1,max=10"`
	Comment string `json:"comment" validate:"required,notblank,max=4000"`
}

// SubmitManagerReview handles POST /team/reviews/{id}/manager.
func SubmitManagerReview(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Review")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req managerReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	var cycleID, empID, entityID uuid.UUID
	var status string
	err = db.QueryRowContext(ctx, `SELECT r.cycle_id, r.employee_id, r.entity_id, r.status FROM perf_reviews r
		JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
		WHERE r.tenant_id=$1 AND r.id=$2 AND e.manager_id=$3 FOR UPDATE OF r`, core.TenantID(ctx), id, me.ID).Scan(&cycleID, &empID, &entityID, &status)
	if talent.IsNoRows(err) {
		return core.Fail(ctx, core.ErrNotFound("Review")) // not my report, or no such review
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var cstatus, cphase string
	var scale int
	if err := db.QueryRowContext(ctx, `SELECT status, phase, rating_scale FROM perf_cycles WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), cycleID).Scan(&cstatus, &cphase, &scale); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ManagerReviewOpen(cstatus, cphase) {
		return core.Fail(ctx, core.ErrConflict("Manager reviews are not open for this cycle"))
	}
	if !CanManagerSubmit(status) {
		return core.Fail(ctx, core.ErrConflict("This review has already been calibrated"))
	}
	if req.Rating > scale {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"rating": fmt.Sprintf("must be between 1 and %d", scale)}))
	}
	if _, err := db.ExecContext(ctx, `UPDATE perf_reviews SET mgr_rating=$3, mgr_comment=$4, mgr_submitted_at=now(), mgr_submitted_by=$5, status='manager_submitted', version=version+1, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id, req.Rating, strings.TrimSpace(req.Comment), me.ID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.review.manager_submit", ObjectType: "perf_review", ObjectID: id.String(), EntityID: &entityID, Sensitive: true,
		After: map[string]any{"rating": req.Rating}, Meta: map[string]any{"employee_id": empID.String()}})
	return core.OK(ctx, map[string]any{"id": id, "status": "manager_submitted", "rating": req.Rating})
}

// TeamGoals handles GET /team/goals?employee_id=: goals of my direct reports.
func TeamGoals(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	args := []any{core.TenantID(ctx), me.ID}
	where := `g.employee_id IN (SELECT id FROM employees WHERE tenant_id=$1 AND manager_id=$2)`
	if v, e := talent.QueryUUID(ctx, "employee_id"); e != nil {
		return core.Fail(ctx, e)
	} else if v != nil {
		args = append(args, *v)
		where += ` AND g.employee_id=$3`
	}
	goals, next, err := queryGoals(ctx, where, args, pq.Limit, pq.Cursor)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.PageReply(ctx, goals, core.PageInfo{Limit: pq.Limit, NextCursor: next})
}

// TeamFeedback handles GET /team/feedback: feedback about my direct reports that its giver marked as
// visible to the manager. Feedback left at "recipient" visibility is never returned here.
func TeamFeedback(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT f.id, fe.first_name || ' ' || fe.last_name, te.first_name || ' ' || te.last_name, f.message, f.created_at
		FROM perf_feedback f JOIN employees te ON te.tenant_id=f.tenant_id AND te.id=f.to_id AND te.manager_id=$2
		JOIN employees fe ON fe.tenant_id=f.tenant_id AND fe.id=f.from_id
		WHERE f.tenant_id=$1 AND f.visibility='manager' ORDER BY f.created_at DESC, f.id DESC LIMIT $3`, core.TenantID(ctx), me.ID, pq.Limit)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []feedbackOut{}
	for rows.Next() {
		var f feedbackOut
		var from, to string
		if err := rows.Scan(&f.ID, &from, &to, &f.Message, &f.CreatedAt); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		f.FromName, f.ToName, f.Visibility = &from, &to, "manager"
		out = append(out, f)
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit})
}

// ---------- 1:1s ----------

const ooLabel = "performance.one_on_one"

type ooOut struct {
	ID           uuid.UUID  `json:"id"`
	ManagerID    uuid.UUID  `json:"manager_id"`
	ManagerName  string     `json:"manager_name"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmployeeName string     `json:"employee_name"`
	ScheduledFor time.Time  `json:"scheduled_for"`
	Agenda       *string    `json:"agenda"`
	NoteCount    int        `json:"note_count"`
	LastNoteAt   *time.Time `json:"last_note_at"`
}

type noteOut struct {
	ID         uuid.UUID `json:"id"`
	AuthorID   uuid.UUID `json:"author_id"`
	AuthorName string    `json:"author_name"`
	Mine       bool      `json:"mine"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

const ooSelect = `SELECT o.id, o.manager_id, m.first_name || ' ' || m.last_name, o.employee_id, e.first_name || ' ' || e.last_name, o.scheduled_for, o.agenda,
	coalesce(n.cnt,0), n.last_at, o.created_at
	FROM perf_one_on_ones o JOIN employees m ON m.tenant_id=o.tenant_id AND m.id=o.manager_id JOIN employees e ON e.tenant_id=o.tenant_id AND e.id=o.employee_id
	LEFT JOIN LATERAL (SELECT count(*)::int AS cnt, max(created_at) AS last_at FROM perf_one_on_one_notes x WHERE x.tenant_id=o.tenant_id AND x.one_on_one_id=o.id) n ON true`

func listOneOnOnes(ctx contractshttp.Context, side string, me uuid.UUID) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	args := []any{core.TenantID(ctx), me}
	q := ooSelect + ` WHERE o.tenant_id=$1 AND o.` + side + `=$2` // side is a constant column name chosen by the caller
	if v, e := talent.QueryUUID(ctx, "employee_id"); e != nil {
		return core.Fail(ctx, e)
	} else if v != nil && side == "manager_id" {
		args = append(args, *v)
		q += ` AND o.employee_id=$3`
	}
	if len(pq.Cursor) != 0 {
		if len(pq.Cursor) != 2 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, ts, id)
		q += fmt.Sprintf(` AND (o.scheduled_for, o.id) < ($%d,$%d)`, len(args)-1, len(args))
	}
	args = append(args, pq.Limit+1)
	q += ` ORDER BY o.scheduled_for DESC, o.id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []ooOut{}
	for rows.Next() {
		var o ooOut
		var created time.Time
		if err := rows.Scan(&o.ID, &o.ManagerID, &o.ManagerName, &o.EmployeeID, &o.EmployeeName, &o.ScheduledFor, &o.Agenda, &o.NoteCount, &o.LastNoteAt, &created); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.ScheduledFor.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

// TeamOneOnOnes handles GET /team/one-on-ones (meetings where I am the manager).
func TeamOneOnOnes(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return listOneOnOnes(ctx, "manager_id", me.ID)
}

// MyOneOnOnes handles GET /me/one-on-ones (meetings where I am the employee).
func MyOneOnOnes(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return listOneOnOnes(ctx, "employee_id", me.ID)
}

type ooReq struct {
	EmployeeID   string  `json:"employee_id" validate:"required,uuid"`
	ScheduledFor string  `json:"scheduled_for" validate:"required,datetime=2006-01-02T15:04:05Z07:00"`
	Agenda       *string `json:"agenda" validate:"omitempty,max=2000"`
	Notes        *string `json:"notes" validate:"omitempty,max=4000"`
}

// CreateOneOnOne handles POST /team/one-on-ones: a manager records a 1:1 with a direct report.
func CreateOneOnOne(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req ooReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	emp, _ := uuid.Parse(req.EmployeeID)
	when, _ := time.Parse(time.RFC3339, req.ScheduledFor)
	ok, err := talent.IsDirectReport(ctx, core.DBFor(ctx), core.TenantID(ctx), me.ID, emp)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Person")) // not a direct report: indistinguishable from unknown
	}
	var id uuid.UUID
	if err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO perf_one_on_ones (tenant_id, manager_id, employee_id, scheduled_for, agenda, created_by) VALUES ($1,$2,$3,$4,$5,$2) RETURNING id`,
		core.TenantID(ctx), me.ID, emp, when, req.Agenda).Scan(&id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Notes != nil && strings.TrimSpace(*req.Notes) != "" {
		if err := addNote(ctx, id, me.ID, *req.Notes); err != nil {
			return core.Fail(ctx, err)
		}
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.one_on_one.create", ObjectType: "perf_one_on_one", ObjectID: id.String(), EntityID: &me.EntityID, Sensitive: true,
		Meta: map[string]any{"employee_id": emp.String()}})
	return core.Created(ctx, map[string]any{"id": id, "manager_id": me.ID, "employee_id": emp, "scheduled_for": when})
}

func addNote(ctx contractshttp.Context, meeting, author uuid.UUID, body string) error {
	enc, err := core.Svc().Crypto.EncryptString(core.TenantID(ctx), ooLabel, strings.TrimSpace(body))
	if err != nil {
		return core.ErrInternal(err)
	}
	if _, err := core.DBFor(ctx).ExecContext(ctx, `INSERT INTO perf_one_on_one_notes (tenant_id, one_on_one_id, author_id, body_enc) VALUES ($1,$2,$3,$4)`, core.TenantID(ctx), meeting, author, enc); err != nil {
		return core.ErrInternal(err)
	}
	return nil
}

// meetingParty loads a meeting and verifies that `me` is the manager or the employee; anyone else gets 404.
func meetingParty(ctx contractshttp.Context, me *talent.Emp) (uuid.UUID, error) {
	id, err := talent.ParamUUID(ctx, "id", "Meeting")
	if err != nil {
		return uuid.Nil, err
	}
	var ok bool
	err = core.DBFor(ctx).QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM perf_one_on_ones WHERE tenant_id=$1 AND id=$2 AND (manager_id=$3 OR employee_id=$3))`, core.TenantID(ctx), id, me.ID).Scan(&ok)
	if err != nil {
		return uuid.Nil, core.ErrInternal(err)
	}
	if !ok {
		return uuid.Nil, core.ErrNotFound("Meeting")
	}
	return id, nil
}

// GetOneOnOne handles GET /one-on-ones/{id}: meeting and notes, for the two parties only.
func GetOneOnOne(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := meetingParty(ctx, me)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var o ooOut
	var created time.Time
	if err := core.DBFor(ctx).QueryRowContext(ctx, ooSelect+` WHERE o.tenant_id=$1 AND o.id=$2`, core.TenantID(ctx), id).
		Scan(&o.ID, &o.ManagerID, &o.ManagerName, &o.EmployeeID, &o.EmployeeName, &o.ScheduledFor, &o.Agenda, &o.NoteCount, &o.LastNoteAt, &created); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT n.id, n.author_id, a.first_name || ' ' || a.last_name, n.body_enc, n.created_at FROM perf_one_on_one_notes n
		JOIN employees a ON a.tenant_id=n.tenant_id AND a.id=n.author_id WHERE n.tenant_id=$1 AND n.one_on_one_id=$2 ORDER BY n.created_at, n.id LIMIT 200`, core.TenantID(ctx), id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type rawNote struct {
		n   noteOut
		enc string
	}
	var raws []rawNote
	for rows.Next() {
		var r rawNote
		if err := rows.Scan(&r.n.ID, &r.n.AuthorID, &r.n.AuthorName, &r.enc, &r.n.CreatedAt); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		raws = append(raws, r)
	}
	rows.Close()
	notes := make([]noteOut, 0, len(raws))
	for _, r := range raws {
		body, err := core.Svc().Crypto.DecryptString(core.TenantID(ctx), ooLabel, r.enc)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		r.n.Body, r.n.Mine = body, r.n.AuthorID == me.ID
		notes = append(notes, r.n)
	}
	return core.OK(ctx, map[string]any{"meeting": o, "notes": notes})
}

type noteReq struct {
	Body string `json:"body" validate:"required,notblank,max=4000"`
}

// AddOneOnOneNote handles POST /one-on-ones/{id}/notes: either party can add a note.
func AddOneOnOneNote(ctx contractshttp.Context) contractshttp.Response {
	me, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := meetingParty(ctx, me)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req noteReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := addNote(ctx, id, me.ID, req.Body); err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.one_on_one.note", ObjectType: "perf_one_on_one", ObjectID: id.String(), EntityID: &me.EntityID, Sensitive: true})
	return core.Created(ctx, map[string]any{"meeting_id": id, "author_id": me.ID})
}
