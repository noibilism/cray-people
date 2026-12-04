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

// adminScope returns the row scope of the caller's performance:manage grant.
func adminScope(ctx contractshttp.Context) (core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	sc, ok := p.ScopeFor("performance:manage")
	if !ok {
		return sc, core.ErrForbidden("You do not have access to performance data")
	}
	return sc, nil
}

type calItem struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	Employee       string    `json:"employee"`
	Department     *string   `json:"department"`
	DepartmentPath *string   `json:"department_path"`
	Manager        *string   `json:"manager"`
	Rating         *string   `json:"rating"`
	ProposedRating *string   `json:"proposed_rating"`
	RatingValue    *int      `json:"rating_value"`
	ProposedValue  *int      `json:"proposed_value"`
	Status         string    `json:"status"`
	Calibrated     bool      `json:"calibrated"`
}

// AdminCalibration handles GET /admin/performance/calibration?cycle=&department=&include_descendants=&entity=&limit=.
// department matches that department and (include_descendants, default true) everything below it.
// It returns every review of the cycle that has a manager rating, with the proposed (manager) and
// the current (calibrated) bucket. The grid shows the whole population so the limit defaults to 500
// (max 1000) instead of the usual 100; filter by department or entity to narrow it.
func AdminCalibration(ctx contractshttp.Context) contractshttp.Response {
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cid, found, err := pickCycle(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	empty := map[string]any{"data": []calItem{}, "targets": TargetDistribution, "cycle": nil, "distribution": map[string]int{}}
	if !found {
		return core.JSON(ctx, 200, empty)
	}
	limit := 500
	if s := ctx.Request().Query("limit"); s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"limit": "must be a positive integer"}))
		}
		if n > 1000 {
			n = 1000
		}
		limit = n
	}
	var cname, cstatus, cphase string
	var scale int
	if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT name, status, phase, rating_scale FROM perf_cycles WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), cid).Scan(&cname, &cstatus, &cphase, &scale); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	where, sargs := sc.SQL("r.employee_id", "r.entity_id", 3)
	args := append([]any{core.TenantID(ctx), cid}, sargs...)
	q := `SELECT r.id, e.first_name || ' ' || e.last_name, d.name, dp.path, m.first_name || ' ' || m.last_name, r.mgr_rating, r.final_rating, r.status
		FROM perf_reviews r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
		LEFT JOIN departments d ON d.tenant_id=r.tenant_id AND d.id=r.department_id
		LEFT JOIN department_paths dp ON dp.tenant_id=r.tenant_id AND dp.id=r.department_id
		LEFT JOIN employees m ON m.tenant_id=r.tenant_id AND m.id=r.manager_id
		WHERE r.tenant_id=$1 AND r.cycle_id=$2 AND (r.mgr_rating IS NOT NULL OR r.final_rating IS NOT NULL) AND ` + where
	if v, e := talent.QueryUUID(ctx, "department"); e != nil {
		return core.Fail(ctx, e)
	} else if v != nil {
		incl, ie := core.IncludeDescendants(ctx)
		if ie != nil {
			return core.Fail(ctx, ie)
		}
		args = append(args, *v)
		q += ` AND ` + core.DeptFilterSQL("r.department_id", "$"+strconv.Itoa(len(args)), incl)
	}
	if v, e := talent.QueryUUID(ctx, "entity"); e != nil {
		return core.Fail(ctx, e)
	} else if v != nil {
		args = append(args, *v)
		q += ` AND r.entity_id=$` + strconv.Itoa(len(args))
	}
	args = append(args, limit)
	q += ` ORDER BY e.last_name, e.first_name, r.id LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	items := []calItem{}
	dist := map[string]int{BucketExceeds: 0, BucketMeets: 0, BucketNeedsImprovement: 0}
	for rows.Next() {
		var it calItem
		var mgr, fin *int
		if err := rows.Scan(&it.ID, &it.Employee, &it.Department, &it.DepartmentPath, &it.Manager, &mgr, &fin, &it.Status); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		it.Name = it.Employee
		it.ProposedValue = mgr
		if mgr != nil {
			b := Bucket(*mgr, scale)
			it.ProposedRating = &b
		}
		cur := fin
		if cur == nil {
			cur = mgr
		}
		it.RatingValue = cur
		if cur != nil {
			b := Bucket(*cur, scale)
			it.Rating = &b
			dist[b]++
		}
		it.Calibrated = fin != nil
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.JSON(ctx, 200, map[string]any{"data": items, "targets": TargetDistribution, "cycle": cname, "cycle_id": cid,
		"cycle_status": cstatus, "phase": cphase, "rating_scale": scale, "distribution": dist, "can_calibrate": CalibrationOpen(cstatus, cphase)})
}

type ratingReq struct {
	Rating any     `json:"rating" validate:"required"`
	Reason *string `json:"reason" validate:"omitempty,max=500"`
}

// parseRating accepts a bucket key or a numeric rating (number or numeric string) on the cycle scale.
func parseRating(v any, scale, current int) (int, error) {
	switch t := v.(type) {
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		if n, err := strconv.Atoi(s); err == nil {
			return checkScale(n, scale)
		}
		r, ok := BucketRating(s, scale, current)
		if !ok {
			return 0, core.ErrValidation(map[string]string{"rating": "must be exceeds, meets, needs_improvement or a number on the scale"})
		}
		return r, nil
	case float64:
		if t != float64(int(t)) {
			return 0, core.ErrValidation(map[string]string{"rating": "must be a whole number"})
		}
		return checkScale(int(t), scale)
	}
	return 0, core.ErrValidation(map[string]string{"rating": "must be a bucket key or a number"})
}

func checkScale(n, scale int) (int, error) {
	if n < 1 || n > scale {
		return 0, core.ErrValidation(map[string]string{"rating": fmt.Sprintf("must be between 1 and %d", scale)})
	}
	return n, nil
}

// AdminSetRating handles POST /admin/performance/calibration/{id}/rating. {id} is the review id.
// The change is recorded in perf_rating_changes (append only) and in the audit log.
func AdminSetRating(ctx contractshttp.Context) contractshttp.Response {
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Review")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req ratingReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	p := core.PrincipalFrom(ctx)
	var cycleID, empID, entityID uuid.UUID
	var status string
	var mgr, fin *int
	err = db.QueryRowContext(ctx, `SELECT cycle_id, employee_id, entity_id, status, mgr_rating, final_rating FROM perf_reviews WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		p.TenantID, id).Scan(&cycleID, &empID, &entityID, &status, &mgr, &fin)
	if talent.IsNoRows(err) {
		return core.Fail(ctx, core.ErrNotFound("Review"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !sc.Allows(empID, &entityID, false) {
		return core.Fail(ctx, core.ErrNotFound("Review")) // outside the admin's entity scope: do not reveal
	}
	var cstatus, cphase string
	var scale int
	if err := db.QueryRowContext(ctx, `SELECT status, phase, rating_scale FROM perf_cycles WHERE tenant_id=$1 AND id=$2`, p.TenantID, cycleID).Scan(&cstatus, &cphase, &scale); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !CalibrationOpen(cstatus, cphase) {
		return core.Fail(ctx, core.ErrConflict("Ratings can only be calibrated while the cycle is open in the manager or calibration phase"))
	}
	if !CanCalibrate(status) {
		return core.Fail(ctx, core.ErrConflict("The manager review has not been submitted yet"))
	}
	cur := 0
	if fin != nil {
		cur = *fin
	} else if mgr != nil {
		cur = *mgr
	}
	to, err := parseRating(req.Rating, scale, cur)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if fin != nil && *fin == to {
		return core.OK(ctx, map[string]any{"id": id, "rating": Bucket(to, scale), "rating_value": to, "changed": false})
	}
	if _, err := db.ExecContext(ctx, `UPDATE perf_reviews SET final_rating=$3, status='calibrated', calibrated_at=now(), calibrated_by=$4, version=version+1, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.TenantID, id, to, p.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var from any
	if cur > 0 {
		from = cur
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO perf_rating_changes (tenant_id, review_id, changed_by, changed_by_name, from_rating, to_rating, reason)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, p.TenantID, id, p.UserID, p.Name, from, to, req.Reason); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "performance.rating.calibrate", ObjectType: "perf_review", ObjectID: id.String(), EntityID: &entityID, Sensitive: true,
		Before: map[string]any{"rating": from}, After: map[string]any{"rating": to}, Meta: map[string]any{"reason": req.Reason, "employee_id": empID.String()}})
	return core.OK(ctx, map[string]any{"id": id, "rating": Bucket(to, scale), "rating_value": to, "changed": true})
}

type changeOut struct {
	ID        uuid.UUID `json:"id"`
	ChangedBy string    `json:"changed_by"`
	From      *int      `json:"from_rating"`
	To        int       `json:"to_rating"`
	Reason    *string   `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// AdminRatingHistory handles GET /admin/performance/calibration/{id}/history (audit of rating changes).
func AdminRatingHistory(ctx contractshttp.Context) contractshttp.Response {
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Review")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var empID, entityID uuid.UUID
	err = core.DBFor(ctx).QueryRowContext(ctx, `SELECT employee_id, entity_id FROM perf_reviews WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id).Scan(&empID, &entityID)
	if talent.IsNoRows(err) || (err == nil && !sc.Allows(empID, &entityID, false)) {
		return core.Fail(ctx, core.ErrNotFound("Review"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT id, changed_by_name, from_rating, to_rating, reason, created_at FROM perf_rating_changes
		WHERE tenant_id=$1 AND review_id=$2 ORDER BY created_at DESC, id DESC LIMIT 100`, core.TenantID(ctx), id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []changeOut{}
	for rows.Next() {
		var c changeOut
		if err := rows.Scan(&c.ID, &c.ChangedBy, &c.From, &c.To, &c.Reason, &c.CreatedAt); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, c)
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: 100})
}

type deptCompletion struct {
	Department string `json:"department"`
	Pct        int    `json:"pct"`
}

// AdminCompletion handles GET /admin/performance/completion?cycle=&dept_level=. Departments are named by their full path;
// dept_level=n rolls them up to the first n levels (1 = top level departments). Percentages count reviews of the
// cycle (within the admin's entity scope); a department's pct is the mean of its self and manager completion.
func AdminCompletion(ctx contractshttp.Context) contractshttp.Response {
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cid, found, err := pickCycle(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !found {
		return core.OK(ctx, map[string]any{"cycle": nil, "cycle_name": nil, "self_review_pct": 0, "manager_review_pct": 0, "goals_pct": 0, "goals_count": 0, "feedback_count": 0, "by_department": []deptCompletion{}})
	}
	db := core.DBFor(ctx)
	var cname string
	var selfDue, mgrDue, start, end time.Time
	if err := db.QueryRowContext(ctx, `SELECT name, self_review_due, manager_review_due, start_date, end_date FROM perf_cycles WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), cid).Scan(&cname, &selfDue, &mgrDue, &start, &end); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	where, sargs := sc.SQL("r.employee_id", "r.entity_id", 3)
	args := append([]any{core.TenantID(ctx), cid}, sargs...)
	var total, selfN, mgrN, withGoals int
	if err := db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE r.self_submitted_at IS NOT NULL), count(*) FILTER (WHERE r.mgr_submitted_at IS NOT NULL),
		count(*) FILTER (WHERE EXISTS (SELECT 1 FROM perf_goals g WHERE g.tenant_id=r.tenant_id AND g.employee_id=r.employee_id AND g.status<>'cancelled'))
		FROM perf_reviews r WHERE r.tenant_id=$1 AND r.cycle_id=$2 AND `+where, args...).Scan(&total, &selfN, &mgrN, &withGoals); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var goalsCount, feedbackCount int
	whereG, gargs := sc.SQL("g.employee_id", "g.entity_id", 5)
	whereF, _ := sc.SQL("te.id", "te.entity_id", 5)
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM perf_goals g WHERE g.tenant_id=$1 AND g.status<>'cancelled' AND (g.cycle_id=$2 OR g.created_at::date BETWEEN $3 AND $4) AND `+whereG+`),
		(SELECT count(*) FROM perf_feedback f JOIN employees te ON te.tenant_id=f.tenant_id AND te.id=f.to_id
		   WHERE f.tenant_id=$1 AND f.created_at::date BETWEEN $3 AND $4 AND `+whereF+`)`,
		append([]any{core.TenantID(ctx), cid, start, end}, gargs...)...).Scan(&goalsCount, &feedbackCount); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	label := `d.path`
	if v := ctx.Request().Query("dept_level"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 || n > core.MaxDepartmentDepth {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"dept_level": "must be 0 (full path) to 8"}))
		}
		if n > 0 {
			label = `array_to_string((d.names)[1:` + strconv.Itoa(n) + `], ' / ')`
		}
	}
	// label is built from constants and a validated integer, never from the request text.
	rows, err := db.QueryContext(ctx, `SELECT coalesce(`+label+`,'Unassigned'), count(*), count(*) FILTER (WHERE r.self_submitted_at IS NOT NULL), count(*) FILTER (WHERE r.mgr_submitted_at IS NOT NULL)
		FROM perf_reviews r LEFT JOIN department_paths d ON d.tenant_id=r.tenant_id AND d.id=r.department_id
		WHERE r.tenant_id=$1 AND r.cycle_id=$2 AND `+where+` GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	depts := []deptCompletion{}
	for rows.Next() {
		var name string
		var n, s, m int
		if err := rows.Scan(&name, &n, &s, &m); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		depts = append(depts, deptCompletion{name, Percent(s+m, 2*n)})
	}
	return core.OK(ctx, map[string]any{
		"cycle": cid, "cycle_name": cname, "participants": total,
		"self_review_pct": Percent(selfN, total), "self_review_due": selfDue.Format(dateFmt),
		"manager_review_pct": Percent(mgrN, total), "manager_review_open": mgrDue.Format(dateFmt),
		"goals_pct": Percent(withGoals, total), "goals_count": goalsCount, "feedback_count": feedbackCount, "by_department": depts,
	})
}
