package performance

import (
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

const dateFmt = "2006-01-02"

type cycleOut struct {
	ID               uuid.UUID  `json:"id"`
	Name             string     `json:"name"`
	Status           string     `json:"status"`
	Phase            string     `json:"phase"`
	StartDate        string     `json:"start_date"`
	EndDate          string     `json:"end_date"`
	SelfReviewDue    string     `json:"self_review_due"`
	ManagerReviewDue string     `json:"manager_review_due"`
	CalibrationDue   string     `json:"calibration_due"`
	RatingScale      int        `json:"rating_scale"`
	Participants     int        `json:"participants"`
	OpenedAt         *time.Time `json:"opened_at"`
	ClosedAt         *time.Time `json:"closed_at"`
	CreatedAt        time.Time  `json:"created_at"`
}

const cycleCols = `c.id, c.name, c.status, c.phase, c.start_date, c.end_date, c.self_review_due, c.manager_review_due, c.calibration_due,
	c.rating_scale, coalesce(p.n,0), c.opened_at, c.closed_at, c.created_at`

const cycleFrom = ` FROM perf_cycles c LEFT JOIN LATERAL (SELECT count(*)::int AS n FROM perf_reviews r WHERE r.tenant_id=c.tenant_id AND r.cycle_id=c.id) p ON true`

type rowScanner interface{ Scan(...any) error }

func scanCycle(r rowScanner) (cycleOut, error) {
	var c cycleOut
	var sd, ed, sr, mr, cd time.Time
	err := r.Scan(&c.ID, &c.Name, &c.Status, &c.Phase, &sd, &ed, &sr, &mr, &cd, &c.RatingScale, &c.Participants, &c.OpenedAt, &c.ClosedAt, &c.CreatedAt)
	c.StartDate, c.EndDate = sd.Format(dateFmt), ed.Format(dateFmt)
	c.SelfReviewDue, c.ManagerReviewDue, c.CalibrationDue = sr.Format(dateFmt), mr.Format(dateFmt), cd.Format(dateFmt)
	return c, err
}

func loadCycle(ctx contractshttp.Context, id uuid.UUID) (cycleOut, error) {
	c, err := scanCycle(core.DBFor(ctx).QueryRowContext(ctx, `SELECT `+cycleCols+cycleFrom+` WHERE c.tenant_id=$1 AND c.id=$2`, core.TenantID(ctx), id))
	if talent.IsNoRows(err) {
		return c, core.ErrNotFound("Cycle")
	}
	return c, talent.Internal(err)
}

// AdminListCycles handles GET /admin/performance/cycles (newest period first, cursor paged).
func AdminListCycles(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	args := []any{core.TenantID(ctx)}
	q := `SELECT ` + cycleCols + cycleFrom + ` WHERE c.tenant_id=$1`
	if s := ctx.Request().Query("status"); s != "" {
		if s != "draft" && s != "open" && s != "closed" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be draft, open or closed"}))
		}
		args = append(args, s)
		q += ` AND c.status=$` + strconv.Itoa(len(args))
	}
	if len(pq.Cursor) != 0 {
		if len(pq.Cursor) != 2 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		d, e1 := time.Parse(dateFmt, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, d, id)
		q += fmt.Sprintf(` AND (c.start_date, c.id) < ($%d,$%d)`, len(args)-1, len(args))
	}
	args = append(args, pq.Limit+1)
	q += ` ORDER BY c.start_date DESC, c.id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []cycleOut{}
	for rows.Next() {
		c, err := scanCycle(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.StartDate, last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

// AdminGetCycle handles GET /admin/performance/cycles/{id}.
func AdminGetCycle(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Cycle")
	if err != nil {
		return core.Fail(ctx, err)
	}
	c, err := loadCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, c)
}

type cycleReq struct {
	Name             string `json:"name" validate:"required,notblank,min=3,max=160"`
	StartDate        string `json:"start_date" validate:"required,datetime=2006-01-02"`
	EndDate          string `json:"end_date" validate:"required,datetime=2006-01-02"`
	SelfReviewDue    string `json:"self_review_due" validate:"omitempty,datetime=2006-01-02"`
	ManagerReviewDue string `json:"manager_review_due" validate:"omitempty,datetime=2006-01-02"`
	CalibrationDue   string `json:"calibration_due" validate:"omitempty,datetime=2006-01-02"`
	RatingScale      int    `json:"rating_scale" validate:"omitempty,min=3,max=10"`
}

type cycleDates struct{ start, end, self, mgr, cal time.Time }

func resolveDates(r cycleReq) (cycleDates, error) {
	var d cycleDates
	d.start, _ = time.Parse(dateFmt, r.StartDate)
	d.end, _ = time.Parse(dateFmt, r.EndDate)
	if d.end.Before(d.start) {
		return d, core.ErrValidation(map[string]string{"end_date": "must not be before the start date"})
	}
	d.self, d.mgr, d.cal = DefaultDueDates(d.start, d.end)
	if r.SelfReviewDue != "" {
		d.self, _ = time.Parse(dateFmt, r.SelfReviewDue)
	}
	if r.ManagerReviewDue != "" {
		d.mgr, _ = time.Parse(dateFmt, r.ManagerReviewDue)
	}
	if r.CalibrationDue != "" {
		d.cal, _ = time.Parse(dateFmt, r.CalibrationDue)
	}
	switch {
	case d.self.Before(d.start):
		return d, core.ErrValidation(map[string]string{"self_review_due": "must not be before the start date"})
	case d.mgr.Before(d.self):
		return d, core.ErrValidation(map[string]string{"manager_review_due": "must not be before the self review deadline"})
	case d.cal.Before(d.mgr):
		return d, core.ErrValidation(map[string]string{"calibration_due": "must not be before the manager review deadline"})
	}
	return d, nil
}

// AdminCreateCycle handles POST /admin/performance/cycles. New cycles are drafts.
func AdminCreateCycle(ctx contractshttp.Context) contractshttp.Response {
	var req cycleReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	d, err := resolveDates(req)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.RatingScale == 0 {
		req.RatingScale = 5
	}
	p := core.PrincipalFrom(ctx)
	var id uuid.UUID
	err = core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO perf_cycles (tenant_id, name, start_date, end_date, self_review_due, manager_review_due, calibration_due, rating_scale, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, p.TenantID, req.Name, d.start, d.end, d.self, d.mgr, d.cal, req.RatingScale, p.UserID).Scan(&id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := loadCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.cycle.create", ObjectType: "perf_cycle", ObjectID: id.String(), Sensitive: true,
		After: map[string]any{"name": c.Name, "start_date": c.StartDate, "end_date": c.EndDate}})
	return core.Created(ctx, c)
}

type cyclePatch struct {
	Name             *string `json:"name" validate:"omitempty,notblank,min=3,max=160"`
	StartDate        *string `json:"start_date" validate:"omitempty,datetime=2006-01-02"`
	EndDate          *string `json:"end_date" validate:"omitempty,datetime=2006-01-02"`
	SelfReviewDue    *string `json:"self_review_due" validate:"omitempty,datetime=2006-01-02"`
	ManagerReviewDue *string `json:"manager_review_due" validate:"omitempty,datetime=2006-01-02"`
	CalibrationDue   *string `json:"calibration_due" validate:"omitempty,datetime=2006-01-02"`
}

// AdminPatchCycle handles PATCH /admin/performance/cycles/{id}. Draft cycles can change
// everything; an open cycle may only have its deadlines moved; a closed cycle is frozen.
func AdminPatchCycle(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Cycle")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req cyclePatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	var status string
	var name string
	var sd, ed, sr, mr, cd time.Time
	err = db.QueryRowContext(ctx, `SELECT status, name, start_date, end_date, self_review_due, manager_review_due, calibration_due FROM perf_cycles WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		core.TenantID(ctx), id).Scan(&status, &name, &sd, &ed, &sr, &mr, &cd)
	if talent.IsNoRows(err) {
		return core.Fail(ctx, core.ErrNotFound("Cycle"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if status == "closed" {
		return core.Fail(ctx, core.ErrConflict("A closed cycle cannot be changed"))
	}
	if status == "open" && (req.Name != nil || req.StartDate != nil || req.EndDate != nil) {
		return core.Fail(ctx, core.ErrConflict("Only the deadlines of an open cycle can be changed"))
	}
	if req.Name != nil {
		name = *req.Name
	}
	set := func(dst *time.Time, s *string) {
		if s != nil {
			*dst, _ = time.Parse(dateFmt, *s)
		}
	}
	set(&sd, req.StartDate)
	set(&ed, req.EndDate)
	set(&sr, req.SelfReviewDue)
	set(&mr, req.ManagerReviewDue)
	set(&cd, req.CalibrationDue)
	if _, err := resolveDates(cycleReq{Name: name, StartDate: sd.Format(dateFmt), EndDate: ed.Format(dateFmt),
		SelfReviewDue: sr.Format(dateFmt), ManagerReviewDue: mr.Format(dateFmt), CalibrationDue: cd.Format(dateFmt)}); err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE perf_cycles SET name=$3, start_date=$4, end_date=$5, self_review_due=$6, manager_review_due=$7, calibration_due=$8, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id, name, sd, ed, sr, mr, cd); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := loadCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.cycle.update", ObjectType: "perf_cycle", ObjectID: id.String(), Sensitive: true, After: map[string]any{"name": c.Name}})
	return core.OK(ctx, c)
}

// lockCycle returns status and phase of a cycle under a row lock.
func lockCycle(ctx contractshttp.Context, id uuid.UUID) (status, phase string, scale int, err error) {
	err = core.DBFor(ctx).QueryRowContext(ctx, `SELECT status, phase, rating_scale FROM perf_cycles WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, core.TenantID(ctx), id).Scan(&status, &phase, &scale)
	if talent.IsNoRows(err) {
		return "", "", 0, core.ErrNotFound("Cycle")
	}
	return status, phase, scale, talent.Internal(err)
}

// AdminOpenCycle handles POST /admin/performance/cycles/{id}/open: draft to open, review rows are
// created for every active employee (idempotent) and employees with a login are notified.
func AdminOpenCycle(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Cycle")
	if err != nil {
		return core.Fail(ctx, err)
	}
	status, _, _, err := lockCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !CanOpen(status) {
		return core.Fail(ctx, core.ErrConflict("Only a draft cycle can be opened"))
	}
	db := core.DBFor(ctx)
	if _, err := db.ExecContext(ctx, `UPDATE perf_cycles SET status='open', phase='self', opened_at=now(), updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	res, err := db.ExecContext(ctx, `INSERT INTO perf_reviews (tenant_id, cycle_id, employee_id, entity_id, department_id, manager_id)
		SELECT e.tenant_id, $2, e.id, e.entity_id, e.department_id, e.manager_id FROM employees e
		WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice')
		ON CONFLICT (tenant_id, cycle_id, employee_id) DO NOTHING`, core.TenantID(ctx), id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	n, _ := res.RowsAffected()
	c, err := loadCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	notifyAll(ctx, "performance.cycle", "Performance review opened", c.Name+": your self review is due "+c.SelfReviewDue+".", "/performance")
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.cycle.open", ObjectType: "perf_cycle", ObjectID: id.String(), Sensitive: true,
		After: map[string]any{"name": c.Name, "reviews_created": n}})
	return core.OK(ctx, c)
}

// notifyAll sends an in-app notification to every employee that has a login.
func notifyAll(ctx contractshttp.Context, kind, title, body, link string) {
	db := core.DBFor(ctx)
	rows, err := db.QueryContext(ctx, `SELECT user_id FROM employees WHERE tenant_id=$1 AND user_id IS NOT NULL AND status IN ('active','on_leave','notice') LIMIT 5000`, core.TenantID(ctx))
	if err != nil {
		return
	}
	var ids []uuid.UUID
	for rows.Next() {
		var u uuid.UUID
		if rows.Scan(&u) == nil {
			ids = append(ids, u)
		}
	}
	rows.Close()
	for _, u := range ids {
		_ = core.Notify(ctx, u, kind, title, body, link)
	}
}

// AdminCloseCycle handles POST /admin/performance/cycles/{id}/close: open to closed. Reviews
// with a manager rating become completed and carry the final rating.
func AdminCloseCycle(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Cycle")
	if err != nil {
		return core.Fail(ctx, err)
	}
	status, _, _, err := lockCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !CanClose(status) {
		return core.Fail(ctx, core.ErrConflict("Only an open cycle can be closed"))
	}
	db := core.DBFor(ctx)
	if _, err := db.ExecContext(ctx, `UPDATE perf_reviews SET status='completed', final_rating=coalesce(final_rating, mgr_rating), version=version+1, updated_at=now()
		WHERE tenant_id=$1 AND cycle_id=$2 AND mgr_rating IS NOT NULL`, core.TenantID(ctx), id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE perf_cycles SET status='closed', closed_at=now(), updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := loadCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	notifyAll(ctx, "performance.cycle", "Performance review closed", c.Name+" is closed. Your results are available.", "/performance")
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.cycle.close", ObjectType: "perf_cycle", ObjectID: id.String(), Sensitive: true, After: map[string]any{"name": c.Name}})
	return core.OK(ctx, c)
}

type phaseReq struct {
	Phase string `json:"phase" validate:"required,oneof=self manager calibration"`
}

// AdminAdvancePhase handles POST /admin/performance/cycles/{id}/phase: self to manager to calibration, forward only.
func AdminAdvancePhase(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Cycle")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req phaseReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	status, phase, _, err := lockCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if status != "open" {
		return core.Fail(ctx, core.ErrConflict("Phases only apply to an open cycle"))
	}
	if !CanAdvancePhase(phase, req.Phase) {
		return core.Fail(ctx, core.ErrConflict("A cycle can only move forward from "+phase))
	}
	if _, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE perf_cycles SET phase=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id, req.Phase); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := loadCycle(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.cycle.phase", ObjectType: "perf_cycle", ObjectID: id.String(), Sensitive: true,
		Before: map[string]any{"phase": phase}, After: map[string]any{"phase": req.Phase}})
	return core.OK(ctx, c)
}

// pickCycle resolves ?cycle= or the most relevant cycle: the latest open one, else the latest closed one.
func pickCycle(ctx contractshttp.Context) (id uuid.UUID, found bool, err error) {
	if q, e := talent.QueryUUID(ctx, "cycle"); e != nil {
		return uuid.Nil, false, e
	} else if q != nil {
		var x uuid.UUID
		e := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id FROM perf_cycles WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), *q).Scan(&x)
		if talent.IsNoRows(e) {
			return uuid.Nil, false, core.ErrNotFound("Cycle")
		}
		return x, e == nil, talent.Internal(e)
	}
	e := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id FROM perf_cycles WHERE tenant_id=$1 AND status IN ('open','closed')
		ORDER BY (status='open') DESC, start_date DESC, id DESC LIMIT 1`, core.TenantID(ctx)).Scan(&id)
	if talent.IsNoRows(e) {
		return uuid.Nil, false, nil
	}
	return id, e == nil, talent.Internal(e)
}
