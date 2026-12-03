package timeoff

import (
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

func adminScope(ctx contractshttp.Context) (*core.Principal, core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	sc, ok := p.ScopeFor("timeoff:manage")
	if !ok {
		return p, sc, core.ErrForbidden("")
	}
	return p, sc, nil
}

// ------------------------------------------------------------------------------------------------ requests

// AdminRequests handles GET /admin/leave/requests.
func AdminRequests(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	f := &reqFilter{}
	f.b.and("r.tenant_id = %s", p.TenantID)
	f.b.scope(sc, "e.user_id", "r.entity_id")
	if err := addCommonFilters(ctx, &f.b); err != nil {
		return core.Fail(ctx, err)
	}
	for _, q := range []struct{ name, col string }{{"entity_id", "r.entity_id"}, {"employee_id", "r.employee_id"}} {
		if v := ctx.Request().Query(q.name); v != "" {
			id, ok := parseUUID(v)
			if !ok {
				return core.Fail(ctx, valErr(q.name, "must be a valid UUID"))
			}
			f.b.and(q.col+" = %s", id)
		}
	}
	if v := ctx.Request().Query("type"); v != "" {
		f.b.and("t.code = %s", strings.ToLower(v))
	}
	if v := strings.TrimSpace(ctx.Request().Query("q")); v != "" {
		if len(v) > 80 {
			return core.Fail(ctx, valErr("q", "is too long"))
		}
		f.b.and("(lower(e.first_name || ' ' || e.last_name) LIKE %s ESCAPE '\\')", "%"+escapeLike(strings.ToLower(v))+"%")
	}
	items, info, err := listRequests(ctx, core.DBFor(ctx), p.TenantID, f, pq)
	if err != nil {
		return core.Fail(ctx, asApp(err))
	}
	return core.PageReply(ctx, items, info)
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// AdminCancel handles POST /admin/leave/requests/{id}/cancel (HR cancels pending or approved leave, any date).
func AdminCancel(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	var req struct {
		Reason string `json:"reason" validate:"required,notblank,max=500"`
	}
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	l, err := lockRequest(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if l == nil || !sc.Allows(p.UserID, entityPtr(l.EntityID), false) {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	before := l.Status
	if err := cancelLocked(ctx, db, p.TenantID, l, &p.UserID, strings.TrimSpace(req.Reason)); err != nil {
		return core.Fail(ctx, asApp(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.request.admin_cancel", ObjectType: "leave_request", ObjectID: id.String(), EntityID: entityPtr(l.EntityID),
		Before: map[string]any{"status": before}, After: map[string]any{"status": "cancelled", "reason": req.Reason}})
	if l.EmpUserID != nil {
		_ = core.Notify(ctx, *l.EmpUserID, "leave.cancelled", "Your leave was cancelled by HR", l.TypeName+" "+fmtDate(l.Start)+" to "+fmtDate(l.End)+". "+req.Reason, "/time-off")
	}
	o, err := requestByID(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, o)
}

// ------------------------------------------------------------------------------------------------ types

type typeOut struct {
	ID                  string   `json:"id"`
	Code                string   `json:"code"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	Paid                bool     `json:"paid"`
	AllowHalfDay        bool     `json:"allow_half_day"`
	AttachmentAfterDays *float64 `json:"attachment_after_days"`
	BackdateDays        int      `json:"backdate_days"`
	IsPrivate           bool     `json:"is_private"`
	Color               string   `json:"color"`
	SortOrder           int      `json:"sort_order"`
	Active              bool     `json:"active"`
}

func toTypeOut(t *typeRow) typeOut {
	o := typeOut{ID: t.ID.String(), Code: t.Code, Name: t.Name, Description: t.Description, Paid: t.Paid, AllowHalfDay: t.AllowHalf, BackdateDays: t.Backdate, IsPrivate: t.Private, Color: t.Color, SortOrder: t.Sort, Active: t.Active}
	if t.AttachAfter != nil {
		f := t.AttachAfter.Float()
		o.AttachmentAfterDays = &f
	}
	return o
}

// AdminTypes handles GET /admin/leave/types.
func AdminTypes(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	ts, err := loadTypes(ctx, core.DBFor(ctx), p.TenantID, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out := make([]typeOut, 0, len(ts))
	for _, t := range ts {
		out = append(out, toTypeOut(t))
	}
	n := int64(len(out))
	return core.PageReply(ctx, out, core.PageInfo{Limit: len(out), Total: core.Total(n)})
}

type typeCreate struct {
	Code                string   `json:"code" validate:"required,max=32"`
	Name                string   `json:"name" validate:"required,notblank,max=80"`
	Description         string   `json:"description" validate:"max=500"`
	Paid                *bool    `json:"paid"`
	AllowHalfDay        *bool    `json:"allow_half_day"`
	AttachmentAfterDays *float64 `json:"attachment_after_days" validate:"omitempty,min=0,max=366"`
	BackdateDays        int      `json:"backdate_days" validate:"min=0,max=90"`
	IsPrivate           bool     `json:"is_private"`
	Color               string   `json:"color" validate:"omitempty,len=7"`
	SortOrder           *int     `json:"sort_order" validate:"omitempty,min=0,max=10000"`
}

func optDays(f *float64) any {
	if f == nil {
		return nil
	}
	return dec(DaysFromFloat(*f))
}

// AdminTypeCreate handles POST /admin/leave/types.
func AdminTypeCreate(ctx contractshttp.Context) contractshttp.Response {
	var req typeCreate
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	code := strings.ToLower(strings.TrimSpace(req.Code))
	if !codeRe.MatchString(code) {
		return core.Fail(ctx, valErr("code", "must be 2-32 lowercase letters, digits or underscores, starting with a letter"))
	}
	paid, half, sort, color := true, true, 100, "#1E498F"
	if req.Paid != nil {
		paid = *req.Paid
	}
	if req.AllowHalfDay != nil {
		half = *req.AllowHalfDay
	}
	if req.SortOrder != nil {
		sort = *req.SortOrder
	}
	if req.Color != "" {
		if !colorRe.MatchString(req.Color) {
			return core.Fail(ctx, valErr("color", "must be a hex colour like #1E498F"))
		}
		color = req.Color
	}
	var id uuid.UUID
	err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO leave_types (tenant_id, code, name, description, paid, allow_half_day, attachment_after_days, backdate_days, is_private, color, sort_order)
		VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8,$9,$10,$11) RETURNING id`,
		p.TenantID, code, strings.TrimSpace(req.Name), req.Description, paid, half, optDays(req.AttachmentAfterDays), req.BackdateDays, req.IsPrivate, color, sort).Scan(&id)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("A leave type with this code already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	t, err := scanType(core.DBFor(ctx).QueryRowContext(ctx, `SELECT `+typeCols+` FROM leave_types t WHERE t.tenant_id=$1 AND t.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.type.create", ObjectType: "leave_type", ObjectID: id.String(), After: toTypeOut(t)})
	return core.Created(ctx, toTypeOut(t))
}

type typePatch struct {
	Name                *string  `json:"name" validate:"omitempty,notblank,max=80"`
	Description         *string  `json:"description" validate:"omitempty,max=500"`
	Paid                *bool    `json:"paid"`
	AllowHalfDay        *bool    `json:"allow_half_day"`
	AttachmentAfterDays *float64 `json:"attachment_after_days" validate:"omitempty,min=0,max=366"`
	BackdateDays        *int     `json:"backdate_days" validate:"omitempty,min=0,max=90"`
	IsPrivate           *bool    `json:"is_private"`
	Color               *string  `json:"color" validate:"omitempty,len=7"`
	SortOrder           *int     `json:"sort_order" validate:"omitempty,min=0,max=10000"`
	Active              *bool    `json:"active"`
}

// AdminTypePatch handles PATCH /admin/leave/types/{id}.
func AdminTypePatch(ctx contractshttp.Context) contractshttp.Response {
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Leave type"))
	}
	var req typePatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Color != nil && !colorRe.MatchString(*req.Color) {
		return core.Fail(ctx, valErr("color", "must be a hex colour like #1E498F"))
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	before, err := scanType(db.QueryRowContext(ctx, `SELECT `+typeCols+` FROM leave_types t WHERE t.tenant_id=$1 AND t.id=$2`, p.TenantID, id))
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Leave type"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_, err = db.ExecContext(ctx, `UPDATE leave_types SET name=coalesce($3,name), description=coalesce($4,description), paid=coalesce($5,paid), allow_half_day=coalesce($6,allow_half_day),
		attachment_after_days=CASE WHEN $7::boolean THEN $8::numeric ELSE attachment_after_days END, backdate_days=coalesce($9,backdate_days), is_private=coalesce($10,is_private),
		color=coalesce($11,color), sort_order=coalesce($12,sort_order), active=coalesce($13,active), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, req.Name, req.Description, req.Paid, req.AllowHalfDay, req.AttachmentAfterDays != nil, optDays(req.AttachmentAfterDays), req.BackdateDays, req.IsPrivate, req.Color, req.SortOrder, req.Active)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	after, err := scanType(db.QueryRowContext(ctx, `SELECT `+typeCols+` FROM leave_types t WHERE t.tenant_id=$1 AND t.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.type.update", ObjectType: "leave_type", ObjectID: id.String(), Before: toTypeOut(before), After: toTypeOut(after)})
	return core.OK(ctx, toTypeOut(after))
}

// ------------------------------------------------------------------------------------------------ policies

type policyOut struct {
	ID                string   `json:"id"`
	LeaveTypeID       string   `json:"leave_type_id"`
	Type              string   `json:"type"`
	TypeName          string   `json:"type_name"`
	EntityID          *string  `json:"entity_id"`
	EntityName        *string  `json:"entity_name"`
	GradeID           *string  `json:"grade_id"`
	GradeName         *string  `json:"grade_name"`
	Name              string   `json:"name"`
	AnnualDays        float64  `json:"annual_days"`
	Accrual           string   `json:"accrual"`
	CarryOverMax      float64  `json:"carry_over_max"`
	CarryOverExpiry   int      `json:"carry_over_expiry_months"`
	BalanceCap        *float64 `json:"balance_cap"`
	EnforceBalance    bool     `json:"enforce_balance"`
	MaxDaysPerRequest *float64 `json:"max_days_per_request"`
	EffectiveFrom     string   `json:"effective_from"`
	Active            bool     `json:"active"`
}

const polSel = `SELECT ` + `p.id, p.leave_type_id, t.code, t.name, p.entity_id, en.name, p.grade_id, g.name, p.name, ` + `round(p.annual_days*100)::bigint` + `, p.accrual, ` + `round(p.carry_over_max*100)::bigint` + `, p.carry_over_expiry_months, ` +
	`CASE WHEN p.balance_cap IS NULL THEN NULL ELSE round(p.balance_cap*100)::bigint END, p.enforce_balance, CASE WHEN p.max_days_per_request IS NULL THEN NULL ELSE round(p.max_days_per_request*100)::bigint END, p.effective_from, p.active
	FROM leave_policies p JOIN leave_types t ON t.tenant_id=p.tenant_id AND t.id=p.leave_type_id
	LEFT JOIN entities en ON en.tenant_id=p.tenant_id AND en.id=p.entity_id LEFT JOIN grades g ON g.tenant_id=p.tenant_id AND g.id=p.grade_id`

func scanPolicyOut(r interface{ Scan(...any) error }) (policyOut, error) {
	var o policyOut
	var annual, carry int64
	var cp, mx sql.NullInt64
	var ef time.Time
	if err := r.Scan(&o.ID, &o.LeaveTypeID, &o.Type, &o.TypeName, &o.EntityID, &o.EntityName, &o.GradeID, &o.GradeName, &o.Name, &annual, &o.Accrual, &carry, &o.CarryOverExpiry, &cp, &o.EnforceBalance, &mx, &ef, &o.Active); err != nil {
		return o, err
	}
	o.AnnualDays, o.CarryOverMax = Days(annual).Float(), Days(carry).Float()
	if cp.Valid {
		f := Days(cp.Int64).Float()
		o.BalanceCap = &f
	}
	if mx.Valid {
		f := Days(mx.Int64).Float()
		o.MaxDaysPerRequest = &f
	}
	o.EffectiveFrom = fmtDate(ef)
	return o, nil
}

// AdminPolicies handles GET /admin/leave/policies?type=&entity_id=.
func AdminPolicies(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.and("p.tenant_id = %s", p.TenantID)
	if v := ctx.Request().Query("type"); v != "" {
		b.and("t.code = %s", strings.ToLower(v))
	}
	if v := ctx.Request().Query("entity_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("entity_id", "must be a valid UUID"))
		}
		b.and("p.entity_id = %s", id)
	}
	var total int64
	if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT count(*) FROM leave_policies p JOIN leave_types t ON t.tenant_id=p.tenant_id AND t.id=p.leave_type_id WHERE `+b.sql(), b.args...).Scan(&total); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	lim, off := b.arg(pq.Limit), b.arg(pq.Offset)
	rows, err := core.DBFor(ctx).QueryContext(ctx, polSel+` WHERE `+b.sql()+` ORDER BY t.sort_order, t.code, (p.entity_id IS NULL) DESC, (p.grade_id IS NULL) DESC, p.effective_from DESC, p.id LIMIT `+lim+` OFFSET `+off, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []policyOut{}
	for rows.Next() {
		o, err := scanPolicyOut(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	pg := pq.Page
	if pg == 0 {
		pg = 1
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit, Page: pg, Total: core.Total(total)})
}

type policyCreate struct {
	Type              string   `json:"type" validate:"required,max=64"`
	EntityID          *string  `json:"entity_id" validate:"omitempty,uuid"`
	GradeID           *string  `json:"grade_id" validate:"omitempty,uuid"`
	Name              string   `json:"name" validate:"required,notblank,max=120"`
	AnnualDays        float64  `json:"annual_days" validate:"min=0,max=366"`
	Accrual           string   `json:"accrual" validate:"required,oneof=upfront monthly none"`
	CarryOverMax      float64  `json:"carry_over_max" validate:"min=0,max=366"`
	CarryOverExpiry   int      `json:"carry_over_expiry_months" validate:"min=0,max=24"`
	BalanceCap        *float64 `json:"balance_cap" validate:"omitempty,min=0,max=366"`
	EnforceBalance    *bool    `json:"enforce_balance"`
	MaxDaysPerRequest *float64 `json:"max_days_per_request" validate:"omitempty,gt=0,max=366"`
	EffectiveFrom     string   `json:"effective_from" validate:"omitempty,len=10"`
}

func uuidPtr(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	id, err := uuid.Parse(*s)
	if err != nil {
		return nil
	}
	return id
}

func checkQuarterDays(field string, f float64) error {
	if f != 0 && DaysFromFloat(f)%25 != 0 {
		return valErr(field, "must be a multiple of 0.25 days")
	}
	return nil
}

// AdminPolicyCreate handles POST /admin/leave/policies.
func AdminPolicyCreate(ctx contractshttp.Context) contractshttp.Response {
	var req policyCreate
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	t, err := typeByRef(ctx, db, p.TenantID, req.Type)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if t == nil {
		return core.Fail(ctx, valErr("type", "Unknown leave type"))
	}
	for f, v := range map[string]float64{"annual_days": req.AnnualDays, "carry_over_max": req.CarryOverMax} {
		if err := checkQuarterDays(f, v); err != nil {
			return core.Fail(ctx, err)
		}
	}
	eff := "2000-01-01"
	if req.EffectiveFrom != "" {
		d, err := parseDate(req.EffectiveFrom)
		if err != nil {
			return core.Fail(ctx, valErr("effective_from", err.Error()))
		}
		eff = fmtDate(d)
	}
	enforce := req.Accrual != "none"
	if req.EnforceBalance != nil {
		enforce = *req.EnforceBalance
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO leave_policies (tenant_id, leave_type_id, entity_id, grade_id, name, annual_days, accrual, carry_over_max, carry_over_expiry_months, balance_cap, enforce_balance, max_days_per_request, effective_from)
		VALUES ($1,$2,$3,$4,$5,$6::numeric,$7,$8::numeric,$9,$10::numeric,$11,$12::numeric,$13::date) RETURNING id`,
		p.TenantID, t.ID, uuidPtr(req.EntityID), uuidPtr(req.GradeID), strings.TrimSpace(req.Name), dec(DaysFromFloat(req.AnnualDays)), req.Accrual, dec(DaysFromFloat(req.CarryOverMax)),
		req.CarryOverExpiry, optDays(req.BalanceCap), enforce, optDays(req.MaxDaysPerRequest), eff).Scan(&id)
	switch {
	case core.IsUniqueViolation(err):
		return core.Fail(ctx, core.ErrConflict("A policy for this leave type, entity, grade and effective date already exists"))
	case core.IsFKViolation(err):
		return core.Fail(ctx, valErr("entity_id", "Unknown entity or grade"))
	case err != nil:
		return core.Fail(ctx, core.ErrInternal(err))
	}
	o, err := scanPolicyOut(db.QueryRowContext(ctx, polSel+` WHERE p.tenant_id=$1 AND p.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.policy.create", ObjectType: "leave_policy", ObjectID: id.String(), After: o})
	return core.Created(ctx, o)
}

type policyPatch struct {
	Name              *string  `json:"name" validate:"omitempty,notblank,max=120"`
	AnnualDays        *float64 `json:"annual_days" validate:"omitempty,min=0,max=366"`
	Accrual           *string  `json:"accrual" validate:"omitempty,oneof=upfront monthly none"`
	CarryOverMax      *float64 `json:"carry_over_max" validate:"omitempty,min=0,max=366"`
	CarryOverExpiry   *int     `json:"carry_over_expiry_months" validate:"omitempty,min=0,max=24"`
	BalanceCap        *float64 `json:"balance_cap" validate:"omitempty,min=0,max=366"`
	EnforceBalance    *bool    `json:"enforce_balance"`
	MaxDaysPerRequest *float64 `json:"max_days_per_request" validate:"omitempty,gt=0,max=366"`
	Active            *bool    `json:"active"`
}

// AdminPolicyPatch handles PATCH /admin/leave/policies/{id}. Entity, grade, type and start date are fixed
// at creation: to change who a policy applies to, add a new policy and deactivate the old one.
func AdminPolicyPatch(ctx contractshttp.Context) contractshttp.Response {
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Leave policy"))
	}
	var req policyPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	for f, v := range map[string]*float64{"annual_days": req.AnnualDays, "carry_over_max": req.CarryOverMax} {
		if v != nil {
			if err := checkQuarterDays(f, *v); err != nil {
				return core.Fail(ctx, err)
			}
		}
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	before, err := scanPolicyOut(db.QueryRowContext(ctx, polSel+` WHERE p.tenant_id=$1 AND p.id=$2`, p.TenantID, id))
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Leave policy"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var annual, carry any
	if req.AnnualDays != nil {
		annual = dec(DaysFromFloat(*req.AnnualDays))
	}
	if req.CarryOverMax != nil {
		carry = dec(DaysFromFloat(*req.CarryOverMax))
	}
	_, err = db.ExecContext(ctx, `UPDATE leave_policies SET name=coalesce($3,name), annual_days=coalesce($4::numeric,annual_days), accrual=coalesce($5,accrual), carry_over_max=coalesce($6::numeric,carry_over_max),
		carry_over_expiry_months=coalesce($7,carry_over_expiry_months), balance_cap=CASE WHEN $8::boolean THEN $9::numeric ELSE balance_cap END, enforce_balance=coalesce($10,enforce_balance),
		max_days_per_request=CASE WHEN $11::boolean THEN $12::numeric ELSE max_days_per_request END, active=coalesce($13,active), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, req.Name, annual, req.Accrual, carry, req.CarryOverExpiry, req.BalanceCap != nil, optDays(req.BalanceCap), req.EnforceBalance, req.MaxDaysPerRequest != nil, optDays(req.MaxDaysPerRequest), req.Active)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	after, err := scanPolicyOut(db.QueryRowContext(ctx, polSel+` WHERE p.tenant_id=$1 AND p.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.policy.update", ObjectType: "leave_policy", ObjectID: id.String(), Before: before, After: after})
	return core.OK(ctx, after)
}

// ------------------------------------------------------------------------------------------------ holidays

// AdminHolidays handles GET /admin/leave/holidays?country=&year=.
func AdminHolidays(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.and("tenant_id = %s", p.TenantID)
	if v := strings.ToUpper(ctx.Request().Query("country")); v != "" {
		if !countryRe.MatchString(v) {
			return core.Fail(ctx, valErr("country", "must be a two letter country code"))
		}
		b.and("country = %s", v)
	}
	if v := ctx.Request().Query("year"); v != "" {
		y, err := yearParam(ctx, 0)
		if err != nil {
			return core.Fail(ctx, err)
		}
		b.and("holiday_date BETWEEN %s::date AND %s::date", fmtDate(time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)), fmtDate(time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC)))
	}
	var total int64
	if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT count(*) FROM public_holidays WHERE `+b.sql(), b.args...).Scan(&total); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	lim, off := b.arg(pq.Limit), b.arg(pq.Offset)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT id::text, country, holiday_date, name FROM public_holidays WHERE `+b.sql()+` ORDER BY holiday_date, country LIMIT `+lim+` OFFSET `+off, b.args...)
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
	pg := pq.Page
	if pg == 0 {
		pg = 1
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit, Page: pg, Total: core.Total(total)})
}

type holidayCreate struct {
	Country string `json:"country" validate:"required,len=2"`
	Date    string `json:"date" validate:"required,len=10"`
	Name    string `json:"name" validate:"required,notblank,max=120"`
}

// AdminHolidayCreate handles POST /admin/leave/holidays.
func AdminHolidayCreate(ctx contractshttp.Context) contractshttp.Response {
	var req holidayCreate
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	c := strings.ToUpper(req.Country)
	if !countryRe.MatchString(c) {
		return core.Fail(ctx, valErr("country", "must be a two letter country code"))
	}
	d, err := parseDate(req.Date)
	if err != nil {
		return core.Fail(ctx, valErr("date", err.Error()))
	}
	p := core.PrincipalFrom(ctx)
	var id string
	err = core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO public_holidays (tenant_id, country, holiday_date, name) VALUES ($1,$2,$3::date,$4) RETURNING id::text`, p.TenantID, c, fmtDate(d), strings.TrimSpace(req.Name)).Scan(&id)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("A holiday already exists on this date for that country"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	o := holidayOut{ID: id, Country: c, Date: fmtDate(d), Name: strings.TrimSpace(req.Name)}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.holiday.create", ObjectType: "public_holiday", ObjectID: id, After: o})
	return core.Created(ctx, o)
}

type holidayPatch struct {
	Date *string `json:"date" validate:"omitempty,len=10"`
	Name *string `json:"name" validate:"omitempty,notblank,max=120"`
}

// AdminHolidayPatch handles PATCH /admin/leave/holidays/{id}.
func AdminHolidayPatch(ctx contractshttp.Context) contractshttp.Response {
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Holiday"))
	}
	var req holidayPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	var date any
	if req.Date != nil {
		d, err := parseDate(*req.Date)
		if err != nil {
			return core.Fail(ctx, valErr("date", err.Error()))
		}
		date = fmtDate(d)
	}
	p := core.PrincipalFrom(ctx)
	var o holidayOut
	var d time.Time
	err := core.DBFor(ctx).QueryRowContext(ctx, `UPDATE public_holidays SET holiday_date=coalesce($3::date,holiday_date), name=coalesce($4,name) WHERE tenant_id=$1 AND id=$2 RETURNING id::text, country, holiday_date, name`,
		p.TenantID, id, date, req.Name).Scan(&o.ID, &o.Country, &d, &o.Name)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Holiday"))
	}
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("A holiday already exists on this date for that country"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	o.Date = fmtDate(d)
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.holiday.update", ObjectType: "public_holiday", ObjectID: o.ID, After: o})
	return core.OK(ctx, o)
}

// AdminHolidayDelete handles DELETE /admin/leave/holidays/{id}. Past requests keep the days they were charged.
func AdminHolidayDelete(ctx contractshttp.Context) contractshttp.Response {
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Holiday"))
	}
	p := core.PrincipalFrom(ctx)
	res, err := core.DBFor(ctx).ExecContext(ctx, `DELETE FROM public_holidays WHERE tenant_id=$1 AND id=$2`, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Holiday"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.holiday.delete", ObjectType: "public_holiday", ObjectID: id.String()})
	return core.NoContent(ctx)
}

// ------------------------------------------------------------------------------------------------ adjustments and balances

type adjustReq struct {
	EmployeeID string  `json:"employee_id" validate:"required,uuid"`
	Type       string  `json:"type" validate:"required,max=64"`
	Days       float64 `json:"days" validate:"required,min=-365,max=365"`
	Year       *int    `json:"year" validate:"omitempty,min=2000,max=2100"`
	Reason     string  `json:"reason" validate:"required,notblank,max=500"`
}

// AdminAdjust handles POST /admin/leave/adjust: a signed manual change recorded as a ledger adjustment.
func AdminAdjust(ctx contractshttp.Context) contractshttp.Response {
	var req adjustReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := checkQuarterDays("days", req.Days); err != nil {
		return core.Fail(ctx, err)
	}
	d := DaysFromFloat(req.Days)
	if d == 0 {
		return core.Fail(ctx, valErr("days", "must not be zero"))
	}
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	empID, _ := uuid.Parse(req.EmployeeID)
	emp, err := employeeByID(ctx, db, p.TenantID, empID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if emp == nil || !sc.Allows(p.UserID, entityPtr(emp.EntityID), false) {
		return core.Fail(ctx, core.ErrNotFound("Employee"))
	}
	t, err := typeByRef(ctx, db, p.TenantID, req.Type)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if t == nil {
		return core.Fail(ctx, valErr("type", "Unknown leave type"))
	}
	now := today()
	year := now.Year()
	if req.Year != nil {
		year = *req.Year
	}
	if year < now.Year()-3 || year > now.Year()+1 {
		return core.Fail(ctx, valErr("year", "must be within the last three years or next year"))
	}
	if err := lockEmployee(ctx, db, p.TenantID, emp.ID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	pols, err := loadPolicies(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	pol := pickPolicy(pols, t.ID, emp.EntityID, emp.GradeID, time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC))
	if err := provisionType(ctx, db, p.TenantID, emp, pol, year, now); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if d < 0 {
		bal, err := ledgerSum(ctx, db, p.TenantID, emp.ID, t.ID, year)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if bal+d < 0 {
			return core.Fail(ctx, valErr("days", "This adjustment would take the balance below zero"))
		}
	}
	eff := now
	if eff.Year() != year {
		eff = time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if _, err := insertEntry(ctx, db, p.TenantID, emp.ID, t.ID, entry{Type: "adjustment", Days: d, Year: year, Effective: eff, Note: strings.TrimSpace(req.Reason)}, nil, &p.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.balance.adjust", ObjectType: "employee", ObjectID: emp.ID.String(), EntityID: entityPtr(emp.EntityID),
		After: map[string]any{"type": t.Code, "days": d.Float(), "year": year, "reason": req.Reason}})
	if emp.UserID != nil {
		_ = core.Notify(ctx, *emp.UserID, "leave.adjusted", "Your leave balance was adjusted", t.Name+": "+trimFloat(d.Float())+" days. "+req.Reason, "/time-off")
	}
	bs, err := computeBalances(ctx, db, p.TenantID, emp, year, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, b := range bs {
		if b.Type == t.Code {
			return core.Created(ctx, b)
		}
	}
	return core.Created(ctx, nil)
}

// adminEmployee loads the employee named in ?employee_id= within the admin's scope.
func adminEmployee(ctx contractshttp.Context) (*core.Principal, *empRow, error) {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return nil, nil, err
	}
	id, ok := parseUUID(ctx.Request().Query("employee_id"))
	if !ok {
		return nil, nil, valErr("employee_id", "is required and must be a valid UUID")
	}
	e, err := employeeByID(ctx, core.DBFor(ctx), p.TenantID, id)
	if err != nil {
		return nil, nil, core.ErrInternal(err)
	}
	if e == nil || !sc.Allows(p.UserID, entityPtr(e.EntityID), false) {
		return nil, nil, core.ErrNotFound("Employee")
	}
	return p, e, nil
}

// AdminBalances handles GET /admin/leave/balances?employee_id=&year=.
func AdminBalances(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := adminEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	now := today()
	year, err := yearParam(ctx, now.Year())
	if err != nil {
		return core.Fail(ctx, err)
	}
	b, err := computeBalances(ctx, core.DBFor(ctx), p.TenantID, e, year, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, b)
}

type ledgerOut struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	Year       int     `json:"year"`
	Entry      string  `json:"entry_type"`
	Days       float64 `json:"days"`
	Effective  string  `json:"effective_date"`
	ExpiresOn  *string `json:"expires_on"`
	RequestID  *string `json:"request_id"`
	Note       string  `json:"note"`
	CreatedAt  string  `json:"created_at"`
	CreatedBy  *string `json:"created_by"`
	RunningSum float64 `json:"-"`
}

// AdminLedger handles GET /admin/leave/ledger?employee_id=&type=&year= (cursor on created_at, id).
func AdminLedger(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := adminEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.and("l.tenant_id = %s", p.TenantID)
	b.and("l.employee_id = %s", e.ID)
	if v := ctx.Request().Query("type"); v != "" {
		b.and("t.code = %s", strings.ToLower(v))
	}
	if ctx.Request().Query("year") != "" {
		y, err := yearParam(ctx, 0)
		if err != nil {
			return core.Fail(ctx, err)
		}
		b.and("l.period_year = %s", y)
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, valErr("cursor", "is invalid"))
		}
		b.and("(l.created_at, l.id) < (%s::timestamptz, %s::uuid)", ts, id)
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, valErr("cursor", "is invalid"))
	}
	lim := b.arg(pq.Limit + 1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT l.id::text, t.code, l.period_year, l.entry_type, round(l.days*100)::bigint, l.effective_date, l.expires_on, l.request_id::text, l.note, l.created_at, l.created_by::text
		FROM leave_ledger l JOIN leave_types t ON t.tenant_id=l.tenant_id AND t.id=l.leave_type_id WHERE `+b.sql()+` ORDER BY l.created_at DESC, l.id DESC LIMIT `+lim, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []ledgerOut{}
	var stamps []time.Time
	for rows.Next() {
		var o ledgerOut
		var d int64
		var eff time.Time
		var exp sql.NullTime
		var ca time.Time
		if err := rows.Scan(&o.ID, &o.Type, &o.Year, &o.Entry, &d, &eff, &exp, &o.RequestID, &o.Note, &ca, &o.CreatedBy); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		o.Days, o.Effective, o.CreatedAt = Days(d).Float(), fmtDate(eff), ca.UTC().Format(time.RFC3339Nano)
		if exp.Valid {
			s := fmtDate(exp.Time)
			o.ExpiresOn = &s
		}
		stamps = append(stamps, ca)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		info.NextCursor = core.EncodeCursor(out[pq.Limit-1].CreatedAt, out[pq.Limit-1].ID)
	}
	return core.PageReply(ctx, out, info)
}

// AdminReconcile handles GET /admin/leave/reconcile: requests whose ledger rows disagree with their status.
func AdminReconcile(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	m, err := Reconcile(ctx, core.DBFor(ctx), p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"ok": len(m) == 0, "mismatches": m})
}

// AdminRunAccruals handles POST /admin/leave/accruals/run: idempotent grant, accrual and carry-over expiry for
// every active employee in the caller's scope as of today (what the monthly job does).
func AdminRunAccruals(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	n, err := RunProvisioning(ctx, core.DBFor(ctx), p.TenantID, &sc, today())
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.accruals.run", ObjectType: "tenant", ObjectID: p.TenantID.String(), After: map[string]any{"employees": n}})
	return core.OK(ctx, map[string]any{"employees_processed": n})
}
