package timeoff

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// self resolves the caller and their employee record (404 when the login has none).
func self(ctx contractshttp.Context) (*core.Principal, *empRow, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, nil, core.ErrUnauthenticated("")
	}
	e, err := employeeByUser(ctx, core.DBFor(ctx), p.TenantID, p.UserID)
	if err != nil {
		return nil, nil, core.ErrInternal(err)
	}
	if e == nil {
		return p, nil, core.ErrNotFound("Employee record")
	}
	return p, e, nil
}

func entityPtr(id uuid.UUID) *uuid.UUID { return &id }

func yearParam(ctx contractshttp.Context, def int) (int, error) {
	s := ctx.Request().Query("year")
	if s == "" {
		return def, nil
	}
	y := 0
	for _, c := range s {
		if c < '0' || c > '9' || len(s) != 4 {
			return 0, valErr("year", "must be a four digit year")
		}
		y = y*10 + int(c-'0')
	}
	if y < 2000 || y > 2100 {
		return 0, valErr("year", "must be between 2000 and 2100")
	}
	return y, nil
}

// MyBalances handles GET /me/leave/balances?year=.
func MyBalances(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	now := today()
	year, err := yearParam(ctx, now.Year())
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	if year == now.Year() {
		pols, err := loadPolicies(ctx, db, p.TenantID)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err := provisionEmployee(ctx, db, p.TenantID, e, pols, now); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	b, err := computeBalances(ctx, db, p.TenantID, e, year, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, b)
}

var requestStatuses = map[string]bool{"pending": true, "approved": true, "rejected": true, "cancelled": true}

func dateQuery(ctx contractshttp.Context, name string) (*time.Time, error) {
	s := ctx.Request().Query(name)
	if s == "" {
		return nil, nil
	}
	t, err := parseDate(s)
	if err != nil {
		return nil, valErr(name, err.Error())
	}
	return &t, nil
}

// addCommonFilters applies status, from and to filters shared by the request lists.
func addCommonFilters(ctx contractshttp.Context, b *qb) error {
	if s := ctx.Request().Query("status"); s != "" && s != "all" {
		if !requestStatuses[s] {
			return valErr("status", "must be pending, approved, rejected, cancelled or all")
		}
		b.and("r.status = %s", s)
	}
	from, err := dateQuery(ctx, "from")
	if err != nil {
		return err
	}
	to, err := dateQuery(ctx, "to")
	if err != nil {
		return err
	}
	if from != nil {
		b.and("r.end_date >= %s::date", fmtDate(*from))
	}
	if to != nil {
		b.and("r.start_date <= %s::date", fmtDate(*to))
	}
	return nil
}

// MyRequests handles GET /me/leave/requests.
func MyRequests(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	f := &reqFilter{}
	f.b.and("r.tenant_id = %s", p.TenantID)
	f.b.and("r.employee_id = %s", e.ID)
	if err := addCommonFilters(ctx, &f.b); err != nil {
		return core.Fail(ctx, err)
	}
	items, info, err := listRequests(ctx, core.DBFor(ctx), p.TenantID, f, pq)
	if err != nil {
		return core.Fail(ctx, asApp(err))
	}
	return core.PageReply(ctx, items, info)
}

func asApp(err error) error {
	if _, ok := err.(*core.AppError); ok {
		return err
	}
	return core.ErrInternal(err)
}

// MyRequest handles GET /me/leave/requests/{id}.
func MyRequest(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	o, err := requestByID(ctx, core.DBFor(ctx), p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if o == nil || o.EmployeeID != e.ID.String() {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	return core.OK(ctx, o)
}

type createReq struct {
	Type    string `json:"type" validate:"required,notblank,max=64"`
	Start   string `json:"start" validate:"required,max=10"`
	End     string `json:"end" validate:"required,max=10"`
	HalfDay string `json:"half_day" validate:"omitempty,oneof=am pm none"`
	Reason  string `json:"reason" validate:"max=500"`
}

// CreateRequest handles POST /me/leave/requests.
func CreateRequest(ctx contractshttp.Context) contractshttp.Response {
	var req createReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	start, err := parseDate(req.Start)
	if err != nil {
		return core.Fail(ctx, valErr("start", err.Error()))
	}
	end, err := parseDate(req.End)
	if err != nil {
		return core.Fail(ctx, valErr("end", err.Error()))
	}
	half := req.HalfDay
	if half == "none" {
		half = ""
	}
	db := core.DBFor(ctx)
	id, warns, err := createRequest(ctx, db, p.TenantID, e, createInput{TypeRef: strings.TrimSpace(req.Type), Start: start, End: end, Half: half, Reason: strings.TrimSpace(req.Reason)}, today())
	if err != nil {
		return core.Fail(ctx, asApp(err))
	}
	o, err := requestByID(ctx, db, p.TenantID, id)
	if err != nil || o == nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	o.Warnings = warns
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.request.create", ObjectType: "leave_request", ObjectID: id.String(), EntityID: entityPtr(e.EntityID),
		After: map[string]any{"type": o.Type, "start": o.Start, "end": o.End, "days": o.Days, "status": o.Status}})
	if e.ManagerID != nil {
		notifyEmployee(ctx, db, p.TenantID, *e.ManagerID, "leave.request", "Leave request from "+e.Name(), o.TypeName+" "+o.Start+" to "+o.End+" ("+trimFloat(o.Days)+" days) is waiting for your approval.", "/time-off")
	}
	return core.Created(ctx, o)
}

// notifyEmployee notifies the login of an employee (no-op when the employee has no login).
func notifyEmployee(ctx context.Context, db core.DBTX, tenant, employee uuid.UUID, kind, title, body, link string) {
	var uid *uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT user_id FROM employees WHERE tenant_id=$1 AND id=$2`, tenant, employee).Scan(&uid); err != nil || uid == nil {
		return
	}
	_ = core.Notify(ctx, *uid, kind, title, body, link)
}

type cancelReq struct {
	Reason string `json:"reason" validate:"max=500"`
}

// CancelMine handles POST /me/leave/requests/{id}/cancel.
func CancelMine(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	var req cancelReq
	if ctx.Request().Origin().ContentLength != 0 {
		if err := core.Bind(ctx, &req); err != nil {
			return core.Fail(ctx, err)
		}
	}
	db := core.DBFor(ctx)
	l, err := lockRequest(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if l == nil || l.EmployeeID != e.ID {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	before := l.Status
	if l.Status == "approved" && !l.Start.After(today()) {
		return core.Fail(ctx, core.ErrConflict("This leave has already started. Ask HR to cancel it."))
	}
	if err := cancelLocked(ctx, db, p.TenantID, l, &p.UserID, strings.TrimSpace(req.Reason)); err != nil {
		return core.Fail(ctx, asApp(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.request.cancel", ObjectType: "leave_request", ObjectID: id.String(), EntityID: entityPtr(e.EntityID),
		Before: map[string]any{"status": before}, After: map[string]any{"status": "cancelled"}})
	if e.ManagerID != nil && before == "approved" {
		notifyEmployee(ctx, db, p.TenantID, *e.ManagerID, "leave.cancelled", e.Name()+" cancelled approved leave", l.TypeName+" "+fmtDate(l.Start)+" to "+fmtDate(l.End)+" was cancelled.", "/time-off")
	}
	o, err := requestByID(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, o)
}

type holidayOut struct {
	ID      string `json:"id"`
	Country string `json:"country"`
	Date    string `json:"date"`
	Name    string `json:"name"`
}

// Holidays handles GET /holidays?from=&to= for the caller's country (default: this year and next).
func Holidays(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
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
	f := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	t := time.Date(now.Year()+1, 12, 31, 0, 0, 0, 0, time.UTC)
	if from != nil {
		f = *from
	}
	if to != nil {
		t = *to
	}
	if t.Before(f) || t.Sub(f) > 800*24*time.Hour {
		return core.Fail(ctx, valErr("to", "range must be positive and at most 800 days"))
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT id::text, country, holiday_date, name FROM public_holidays WHERE tenant_id=$1 AND country=$2 AND holiday_date BETWEEN $3::date AND $4::date ORDER BY holiday_date LIMIT 400`,
		p.TenantID, e.Country, fmtDate(f), fmtDate(t))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []holidayOut{}
	for rows.Next() {
		var h holidayOut
		var d time.Time
		if err := rows.Scan(&h.ID, &h.Country, &d, &h.Name); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		h.Date = fmtDate(d)
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}
