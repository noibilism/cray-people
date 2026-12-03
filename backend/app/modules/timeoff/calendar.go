package timeoff

import (
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type calItem struct {
	EmployeeID   string   `json:"employee_id"`
	EmployeeName string   `json:"employee_name"`
	Start        string   `json:"start"`
	End          string   `json:"end"`
	HalfDay      *string  `json:"half_day"`
	Status       string   `json:"status"`
	Type         *string  `json:"type,omitempty"`
	TypeName     *string  `json:"type_name,omitempty"`
	Days         *float64 `json:"days,omitempty"`
	RequestID    *string  `json:"request_id,omitempty"`
	Mine         bool     `json:"mine"`
}

// Calendar handles GET /calendar/team?from=&to=&scope=team|org.
//
// Privacy: the leave type, day count and request id are visible only to the person themself, their manager
// and HR (timeoff:manage within scope). Everyone else on the team sees that a colleague is away, nothing more,
// and only for approved leave. Pending leave is visible to the employee and their manager only.
func Calendar(ctx contractshttp.Context) contractshttp.Response {
	p, me, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	now := today()
	from, err := dateQuery(ctx, "from")
	if err != nil {
		return core.Fail(ctx, err)
	}
	to, err := dateQuery(ctx, "to")
	if err != nil {
		return core.Fail(ctx, err)
	}
	f := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	t := f.AddDate(0, 1, -1)
	if from != nil {
		f = *from
		if to == nil {
			t = f.AddDate(0, 1, -1)
		}
	}
	if to != nil {
		t = *to
	}
	if t.Before(f) || t.Sub(f) > 93*24*time.Hour {
		return core.Fail(ctx, valErr("to", "range must be positive and at most 93 days"))
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if ctx.Request().Query("limit") == "" {
		pq.Limit = core.MaxLimit
	}
	b := &qb{}
	b.and("r.tenant_id = %s", p.TenantID)
	b.and("r.start_date <= %s::date", fmtDate(t))
	b.and("r.end_date >= %s::date", fmtDate(f))
	adminView := false
	switch ctx.Request().Query("scope") {
	case "", "team":
		var mgr any
		if me.ManagerID != nil {
			mgr = *me.ManagerID
		}
		b.and("(e.id = %s OR e.manager_id = %s OR ((%s::uuid) IS NOT NULL AND (e.manager_id = %s::uuid OR e.id = %s::uuid)))", me.ID, me.ID, mgr, mgr, mgr)
		b.and("(r.status = 'approved' OR (r.status = 'pending' AND (e.manager_id = %s OR e.id = %s)))", me.ID, me.ID)
	case "org":
		sc, ok := p.ScopeFor("timeoff:manage")
		if !ok {
			return core.Fail(ctx, core.ErrForbidden(""))
		}
		adminView = true
		b.scope(sc, "e.user_id", "e.entity_id")
		b.and("r.status IN ('approved','pending')")
	default:
		return core.Fail(ctx, valErr("scope", "must be team or org"))
	}
	if len(pq.Cursor) == 2 {
		d, e1 := parseDate(pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, valErr("cursor", "is invalid"))
		}
		b.and("(r.start_date, r.id) > (%s::date, %s::uuid)", fmtDate(d), id)
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, valErr("cursor", "is invalid"))
	}
	lim := b.arg(pq.Limit + 1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT r.id, e.id, e.first_name, e.last_name, e.manager_id, r.start_date, r.end_date, r.half_day, r.status, t.code, t.name, round(r.days*100)::bigint
		FROM leave_requests r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id JOIN leave_types t ON t.tenant_id=r.tenant_id AND t.id=r.leave_type_id
		WHERE `+b.sql()+` ORDER BY r.start_date, r.id LIMIT `+lim, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []calItem{}
	var keys [][2]string
	for rows.Next() {
		var rid, eid uuid.UUID
		var fn, ln, code, tname string
		var mgr *uuid.UUID
		var s, e time.Time
		var d int64
		var it calItem
		if err := rows.Scan(&rid, &eid, &fn, &ln, &mgr, &s, &e, &it.HalfDay, &it.Status, &code, &tname, &d); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		it.EmployeeID, it.EmployeeName, it.Start, it.End = eid.String(), fn+" "+ln, fmtDate(s), fmtDate(e)
		it.Mine = eid == me.ID
		reveal := it.Mine || adminView || (mgr != nil && *mgr == me.ID)
		if reveal {
			rs, days := rid.String(), Days(d).Float()
			it.Type, it.TypeName, it.Days, it.RequestID = &code, &tname, &days, &rs
		}
		keys = append(keys, [2]string{fmtDate(s), rid.String()})
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		k := keys[pq.Limit-1]
		info.NextCursor = core.EncodeCursor(k[0], k[1])
	}
	return core.PageReply(ctx, out, info)
}
