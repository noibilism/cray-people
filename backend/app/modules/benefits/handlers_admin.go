package benefits

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

const perm = "benefits:manage"

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

func adminScope(ctx contractshttp.Context) (*core.Principal, core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	sc, ok := p.ScopeFor(perm)
	if !ok {
		return p, sc, core.ErrForbidden("")
	}
	return p, sc, nil
}

func pageOf(pq core.PageQuery) int {
	if pq.Page == 0 {
		return 1
	}
	return pq.Page
}

// ---------------------------------------------------------------------------------------------- providers

type providerOut struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Type          string  `json:"type"`
	Kind          string  `json:"kind"`
	ContactEmail  *string `json:"contact_email"`
	Phone         *string `json:"phone"`
	PlansCount    int     `json:"plans_count"`
	EnrolledCount int     `json:"enrolled_count"`
	Active        bool    `json:"active"`
}

const provSel = `SELECT pr.id, pr.name, pr.kind, pr.contact_email, pr.phone, pr.active,
	(SELECT count(*) FROM benefit_plans p WHERE p.tenant_id=pr.tenant_id AND p.provider_id=pr.id),
	(SELECT count(*) FROM benefit_enrolments en JOIN benefit_plans p ON p.tenant_id=en.tenant_id AND p.id=en.plan_id WHERE en.tenant_id=pr.tenant_id AND p.provider_id=pr.id AND en.status='active')
	FROM benefit_providers pr`

func scanProv(r interface{ Scan(...any) error }) (providerOut, error) {
	var o providerOut
	err := r.Scan(&o.ID, &o.Name, &o.Kind, &o.ContactEmail, &o.Phone, &o.Active, &o.PlansCount, &o.EnrolledCount)
	o.Type = o.Kind
	return o, err
}

// AdminProviders handles GET /admin/benefits/providers.
func AdminProviders(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.and("pr.tenant_id = %s", p.TenantID)
	if v := ctx.Request().Query("kind"); v != "" {
		b.and("pr.kind = %s", v)
	}
	if v := strings.TrimSpace(ctx.Request().Query("q")); v != "" {
		b.and("lower(pr.name) LIKE %s ESCAPE '\\'", "%"+escapeLike(strings.ToLower(v))+"%")
	}
	var total int64
	if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT count(*) FROM benefit_providers pr WHERE `+b.sql(), b.args...).Scan(&total); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	lim, off := b.arg(pq.Limit), b.arg(pq.Offset)
	rows, err := core.DBFor(ctx).QueryContext(ctx, provSel+` WHERE `+b.sql()+` ORDER BY lower(pr.name), pr.id LIMIT `+lim+` OFFSET `+off, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []providerOut{}
	for rows.Next() {
		o, err := scanProv(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit, Page: pageOf(pq), Total: core.Total(total)})
}

type providerCreate struct {
	Name         string  `json:"name" validate:"required,notblank,max=120"`
	Type         string  `json:"type" validate:"omitempty,oneof=hmo insurer pension wellness other"`
	Kind         string  `json:"kind" validate:"omitempty,oneof=hmo insurer pension wellness other"`
	ContactEmail *string `json:"contact_email" validate:"omitempty,email,max=200"`
	Phone        *string `json:"phone" validate:"omitempty,max=40"`
}

func blankNil(s *string) any {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return strings.TrimSpace(*s)
}

// AdminProviderCreate handles POST /admin/benefits/providers.
func AdminProviderCreate(ctx contractshttp.Context) contractshttp.Response {
	var req providerCreate
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	kind := req.Kind
	if kind == "" {
		kind = req.Type
	}
	if kind == "" {
		kind = "hmo"
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO benefit_providers (tenant_id, name, kind, contact_email, phone) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		p.TenantID, strings.TrimSpace(req.Name), kind, blankNil(req.ContactEmail), blankNil(req.Phone)).Scan(&id)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("A provider with this name already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	o, err := scanProv(db.QueryRowContext(ctx, provSel+` WHERE pr.tenant_id=$1 AND pr.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.provider.create", ObjectType: "benefit_provider", ObjectID: id.String(), After: map[string]any{"name": o.Name, "kind": o.Kind}})
	return core.Created(ctx, o)
}

type providerPatch struct {
	Name         *string `json:"name" validate:"omitempty,notblank,max=120"`
	Type         *string `json:"type" validate:"omitempty,oneof=hmo insurer pension wellness other"`
	Kind         *string `json:"kind" validate:"omitempty,oneof=hmo insurer pension wellness other"`
	ContactEmail *string `json:"contact_email" validate:"omitempty,email,max=200"`
	Phone        *string `json:"phone" validate:"omitempty,max=40"`
	Active       *bool   `json:"active"`
}

// AdminProviderPatch handles PATCH /admin/benefits/providers/{id}.
func AdminProviderPatch(ctx contractshttp.Context) contractshttp.Response {
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Provider"))
	}
	var req providerPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	kind := req.Kind
	if kind == nil {
		kind = req.Type
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	res, err := db.ExecContext(ctx, `UPDATE benefit_providers SET name=coalesce($3,name), kind=coalesce($4,kind), contact_email=CASE WHEN $5::boolean THEN $6 ELSE contact_email END,
		phone=CASE WHEN $7::boolean THEN $8 ELSE phone END, active=coalesce($9,active), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, req.Name, kind, req.ContactEmail != nil, blankNil(req.ContactEmail), req.Phone != nil, blankNil(req.Phone), req.Active)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("A provider with this name already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Provider"))
	}
	o, err := scanProv(db.QueryRowContext(ctx, provSel+` WHERE pr.tenant_id=$1 AND pr.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.provider.update", ObjectType: "benefit_provider", ObjectID: id.String(), After: map[string]any{"name": o.Name, "kind": o.Kind, "active": o.Active}})
	return core.OK(ctx, o)
}

// ---------------------------------------------------------------------------------------------- plans

func loadPlanOut(ctx contractshttp.Context, tenant, id uuid.UUID) (*plan, error) {
	db := core.DBFor(ctx)
	pl, err := scanPlan(db.QueryRowContext(ctx, `SELECT `+planCols+planFrom+` WHERE p.tenant_id=$1 AND p.id=$2`, tenant, id))
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT entity_id FROM benefit_plan_entities WHERE tenant_id=$1 AND plan_id=$2 ORDER BY entity_id`, tenant, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e uuid.UUID
		if err := rows.Scan(&e); err != nil {
			rows.Close()
			return nil, err
		}
		pl.EntityIDs = append(pl.EntityIDs, e)
	}
	rows.Close()
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM benefit_enrolments WHERE tenant_id=$1 AND plan_id=$2 AND status='active'`, tenant, id).Scan(&pl.Enrolled)
	return pl, err
}

// AdminPlans handles GET /admin/benefits/plans?category=&active=&provider_id=&q=.
func AdminPlans(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.and("p.tenant_id = %s", p.TenantID)
	if v := ctx.Request().Query("category"); v != "" {
		b.and("p.category = %s", v)
	}
	switch ctx.Request().Query("active") {
	case "true":
		b.and("p.active")
	case "false":
		b.and("NOT p.active")
	}
	if v := ctx.Request().Query("provider_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("provider_id", "must be a valid UUID"))
		}
		b.and("p.provider_id = %s", id)
	}
	if v := strings.TrimSpace(ctx.Request().Query("q")); v != "" {
		b.and("lower(p.name) LIKE %s ESCAPE '\\'", "%"+escapeLike(strings.ToLower(v))+"%")
	}
	db := core.DBFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM benefit_plans p WHERE `+b.sql(), b.args...).Scan(&total); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	lim, off := b.arg(pq.Limit), b.arg(pq.Offset)
	rows, err := db.QueryContext(ctx, `SELECT `+planCols+planFrom+` WHERE `+b.sql()+` ORDER BY p.category, p.currency, p.employee_premium_minor, lower(p.name), p.id LIMIT `+lim+` OFFSET `+off, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var plans []*plan
	idx := map[uuid.UUID]*plan{}
	var ids []string
	for rows.Next() {
		pl, err := scanPlan(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		plans = append(plans, pl)
		idx[pl.ID] = pl
		ids = append(ids, pl.ID.String())
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows.Close()
	if len(ids) > 0 {
		arr := "{" + strings.Join(ids, ",") + "}"
		er, err := db.QueryContext(ctx, `SELECT plan_id, entity_id FROM benefit_plan_entities WHERE tenant_id=$1 AND plan_id = ANY($2::uuid[]) ORDER BY entity_id`, p.TenantID, arr)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for er.Next() {
			var pid, eid uuid.UUID
			if err := er.Scan(&pid, &eid); err != nil {
				er.Close()
				return core.Fail(ctx, core.ErrInternal(err))
			}
			idx[pid].EntityIDs = append(idx[pid].EntityIDs, eid)
		}
		er.Close()
		cr, err := db.QueryContext(ctx, `SELECT plan_id, count(*) FROM benefit_enrolments WHERE tenant_id=$1 AND plan_id = ANY($2::uuid[]) AND status='active' GROUP BY plan_id`, p.TenantID, arr)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for cr.Next() {
			var pid uuid.UUID
			var n int
			if err := cr.Scan(&pid, &n); err != nil {
				cr.Close()
				return core.Fail(ctx, core.ErrInternal(err))
			}
			idx[pid].Enrolled = n
		}
		cr.Close()
	}
	out := make([]planOut, 0, len(plans))
	for _, pl := range plans {
		out = append(out, toPlanOut(pl))
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit, Page: pageOf(pq), Total: core.Total(total)})
}

type planCreate struct {
	Name          string   `json:"name" validate:"required,notblank,max=120"`
	Category      string   `json:"category" validate:"omitempty,oneof=hmo pension_addon life wellness"`
	ProviderID    *string  `json:"provider_id" validate:"omitempty,uuid"`
	Description   string   `json:"description" validate:"max=1000"`
	Currency      string   `json:"currency" validate:"required,len=3"`
	PremiumMinor  *int64   `json:"premium_minor" validate:"omitempty,min=0,max=1000000000000"`
	EmployeeMinor *int64   `json:"employee_premium_minor" validate:"omitempty,min=0,max=1000000000000"`
	EmployerMinor *int64   `json:"employer_premium_minor" validate:"omitempty,min=0,max=1000000000000"`
	PerDependant  *int64   `json:"per_dependant_minor" validate:"omitempty,min=0,max=1000000000000"`
	MaxDependants *int     `json:"max_dependants" validate:"omitempty,min=0,max=12"`
	MinGrade      *int     `json:"min_grade_level" validate:"omitempty,min=1,max=20"`
	EntityIDs     []string `json:"entity_ids" validate:"max=20,dive,uuid"`
	Active        *bool    `json:"active"`
}

func int64Or(p *int64, p2 *int64) int64 {
	if p != nil {
		return *p
	}
	if p2 != nil {
		return *p2
	}
	return 0
}

// AdminPlanCreate handles POST /admin/benefits/plans.
func AdminPlanCreate(ctx contractshttp.Context) contractshttp.Response {
	var req planCreate
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	cur := strings.ToUpper(req.Currency)
	if !currencyRe.MatchString(cur) {
		return core.Fail(ctx, valErr("currency", "must be a three letter ISO code"))
	}
	cat := req.Category
	if cat == "" {
		cat = "hmo"
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	maxDep := 0
	if req.MaxDependants != nil {
		maxDep = *req.MaxDependants
	} else if cat == "hmo" {
		maxDep = 4
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	if err := checkEntities(ctx, db, p.TenantID, req.EntityIDs, cur); err != nil {
		return core.Fail(ctx, err)
	}
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO benefit_plans (tenant_id, provider_id, name, category, description, currency, employee_premium_minor, employer_premium_minor, per_dependant_minor, max_dependants, min_grade_level, active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
		p.TenantID, uuidOrNil(req.ProviderID), strings.TrimSpace(req.Name), cat, strings.TrimSpace(req.Description), cur, int64Or(req.PremiumMinor, req.EmployeeMinor), int64Or(req.EmployerMinor, nil), int64Or(req.PerDependant, nil), maxDep, req.MinGrade, active).Scan(&id)
	switch {
	case core.IsUniqueViolation(err):
		return core.Fail(ctx, core.ErrConflict("A plan with this name and currency already exists"))
	case core.IsFKViolation(err):
		return core.Fail(ctx, valErr("provider_id", "Unknown provider"))
	case err != nil:
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, e := range req.EntityIDs {
		eid, _ := uuid.Parse(e)
		if _, err := db.ExecContext(ctx, `INSERT INTO benefit_plan_entities (tenant_id, plan_id, entity_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, p.TenantID, id, eid); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	pl, err := loadPlanOut(ctx, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.plan.create", ObjectType: "benefit_plan", ObjectID: id.String(), After: toPlanOut(pl)})
	return core.Created(ctx, toPlanOut(pl))
}

func uuidOrNil(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	id, err := uuid.Parse(*s)
	if err != nil {
		return nil
	}
	return id
}

// checkEntities makes sure each entity exists in the tenant and uses the plan currency.
func checkEntities(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, ids []string, currency string) error {
	for _, s := range ids {
		eid, _ := uuid.Parse(s)
		var cur string
		if err := db.QueryRowContext(ctx, `SELECT currency FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, eid).Scan(&cur); err != nil {
			return valErr("entity_ids", "Unknown entity")
		}
		if strings.TrimSpace(cur) != currency {
			return valErr("entity_ids", "An entity pays in "+strings.TrimSpace(cur)+", the plan is priced in "+currency)
		}
	}
	return nil
}

type planPatch struct {
	Name          *string  `json:"name" validate:"omitempty,notblank,max=120"`
	ProviderID    *string  `json:"provider_id" validate:"omitempty,uuid"`
	Description   *string  `json:"description" validate:"omitempty,max=1000"`
	PremiumMinor  *int64   `json:"premium_minor" validate:"omitempty,min=0,max=1000000000000"`
	EmployeeMinor *int64   `json:"employee_premium_minor" validate:"omitempty,min=0,max=1000000000000"`
	EmployerMinor *int64   `json:"employer_premium_minor" validate:"omitempty,min=0,max=1000000000000"`
	PerDependant  *int64   `json:"per_dependant_minor" validate:"omitempty,min=0,max=1000000000000"`
	MaxDependants *int     `json:"max_dependants" validate:"omitempty,min=0,max=12"`
	MinGrade      *int     `json:"min_grade_level" validate:"omitempty,min=1,max=20"`
	EntityIDs     []string `json:"entity_ids" validate:"max=20,dive,uuid"`
	Active        *bool    `json:"active"`
	Currency      *string  `json:"currency" validate:"omitempty,len=3"`
}

// AdminPlanPatch handles PATCH /admin/benefits/plans/{id}. Price changes apply to new enrolments only:
// existing enrolments keep the premium snapshot they were created with.
func AdminPlanPatch(ctx contractshttp.Context) contractshttp.Response {
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Plan"))
	}
	var req planPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	before, err := loadPlanOut(ctx, p.TenantID, id)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Plan"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Currency != nil && strings.ToUpper(*req.Currency) != before.Currency {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM benefit_enrolments WHERE tenant_id=$1 AND plan_id=$2`, p.TenantID, id).Scan(&n); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if n > 0 {
			return core.Fail(ctx, core.ErrConflict("The currency of a plan with enrolments cannot change. Create a new plan."))
		}
	}
	cur := before.Currency
	if req.Currency != nil {
		cur = strings.ToUpper(*req.Currency)
		if !currencyRe.MatchString(cur) {
			return core.Fail(ctx, valErr("currency", "must be a three letter ISO code"))
		}
	}
	if req.EntityIDs != nil || req.Currency != nil {
		ids := req.EntityIDs
		if ids == nil {
			for _, e := range before.EntityIDs {
				ids = append(ids, e.String())
			}
		}
		if err := checkEntities(ctx, db, p.TenantID, ids, cur); err != nil {
			return core.Fail(ctx, err)
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE benefit_plans SET name=coalesce($3,name), provider_id=coalesce($4,provider_id), description=coalesce($5,description), currency=$6,
		employee_premium_minor=coalesce($7,employee_premium_minor), employer_premium_minor=coalesce($8,employer_premium_minor), per_dependant_minor=coalesce($9,per_dependant_minor),
		max_dependants=coalesce($10,max_dependants), min_grade_level=CASE WHEN $11::boolean THEN $12 ELSE min_grade_level END, active=coalesce($13,active), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, req.Name, uuidOrNil(req.ProviderID), req.Description, cur, nz(req.PremiumMinor, req.EmployeeMinor), req.EmployerMinor, req.PerDependant, req.MaxDependants, req.MinGrade != nil, req.MinGrade, req.Active)
	switch {
	case core.IsUniqueViolation(err):
		return core.Fail(ctx, core.ErrConflict("A plan with this name and currency already exists"))
	case core.IsFKViolation(err):
		return core.Fail(ctx, valErr("provider_id", "Unknown provider"))
	case err != nil:
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.EntityIDs != nil {
		if _, err := db.ExecContext(ctx, `DELETE FROM benefit_plan_entities WHERE tenant_id=$1 AND plan_id=$2`, p.TenantID, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for _, e := range req.EntityIDs {
			eid, _ := uuid.Parse(e)
			if _, err := db.ExecContext(ctx, `INSERT INTO benefit_plan_entities (tenant_id, plan_id, entity_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, p.TenantID, id, eid); err != nil {
				return core.Fail(ctx, core.ErrInternal(err))
			}
		}
	}
	after, err := loadPlanOut(ctx, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.plan.update", ObjectType: "benefit_plan", ObjectID: id.String(), Before: toPlanOut(before), After: toPlanOut(after)})
	return core.OK(ctx, toPlanOut(after))
}

func nz(a, b *int64) any {
	if a != nil {
		return *a
	}
	if b != nil {
		return *b
	}
	return nil
}

// ---------------------------------------------------------------------------------------------- enrolments

// AdminEnrolments handles GET /admin/benefits/enrolments?q=&plan_id=&status=&entity_id=&category=.
func AdminEnrolments(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	now := today()
	b := &qb{}
	todayArg := b.arg(fmtDate(now))
	b.and("en.tenant_id = %s", p.TenantID)
	b.scope(sc, "e.user_id", "en.entity_id")
	if v := ctx.Request().Query("plan") + ctx.Request().Query("plan_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("plan_id", "must be a valid UUID"))
		}
		b.and("en.plan_id = %s", id)
	}
	if v := ctx.Request().Query("entity_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("entity_id", "must be a valid UUID"))
		}
		b.and("en.entity_id = %s", id)
	}
	if v := ctx.Request().Query("employee_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("employee_id", "must be a valid UUID"))
		}
		b.and("en.employee_id = %s", id)
	}
	if v := ctx.Request().Query("department"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("department", "must be a valid UUID"))
		}
		incl, ierr := core.IncludeDescendants(ctx)
		if ierr != nil {
			return core.Fail(ctx, ierr)
		}
		b.and(core.DeptFilterSQL("e.department_id", "%s", incl), id)
	}
	if v := ctx.Request().Query("category"); v != "" {
		b.and("en.category = %s", v)
	}
	switch v := ctx.Request().Query("status"); v {
	case "":
	case "active":
		b.where = append(b.where, "(en.status='active' AND en.effective_date <= "+todayArg+"::date)")
	case "pending":
		b.where = append(b.where, "(en.status='active' AND en.effective_date > "+todayArg+"::date)")
	case "cancelled":
		b.where = append(b.where, "en.status='cancelled'")
	case "needs_documents", "documents_missing":
		b.where = append(b.where, `(en.status='active' AND EXISTS (SELECT 1 FROM benefit_enrolment_dependants x JOIN benefit_dependants bd ON bd.tenant_id=x.tenant_id AND bd.id=x.dependant_id WHERE x.tenant_id=en.tenant_id AND x.enrolment_id=en.id AND bd.document_status IN ('missing','rejected')))`)
	default:
		return core.Fail(ctx, valErr("status", "must be active, pending, cancelled or needs_documents"))
	}
	if v := strings.TrimSpace(ctx.Request().Query("q")); v != "" {
		if len(v) > 80 {
			return core.Fail(ctx, valErr("q", "is too long"))
		}
		b.and("(lower(e.first_name || ' ' || e.last_name) LIKE %s ESCAPE '\\' OR lower(e.employee_number) = %s)", "%"+escapeLike(strings.ToLower(v))+"%", strings.ToLower(v))
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, valErr("cursor", "is invalid"))
		}
		b.and("(en.created_at, en.id) < (%s::timestamptz, %s::uuid)", ts, id)
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, valErr("cursor", "is invalid"))
	}
	lim := b.arg(pq.Limit + 1)
	db := core.DBFor(ctx)
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT `+enrolCols, statusExpr(todayArg))+enrolFrom+` WHERE `+b.sql()+` ORDER BY en.created_at DESC, en.id DESC LIMIT `+lim, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out := []*enrolmentOut{}
	for rows.Next() {
		o, err := scanEnrolment(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows.Close()
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)
	}
	if err := withDependantIDs(ctx, db, p.TenantID, out); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.PageReply(ctx, out, info)
}

// AdminCancelEnrolment handles POST /admin/benefits/enrolments/{id}/cancel.
func AdminCancelEnrolment(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Enrolment"))
	}
	var req struct {
		Reason string `json:"reason" validate:"required,notblank,max=500"`
	}
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	now := today()
	o, err := enrolmentByID(ctx, db, p.TenantID, id, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	eid, _ := uuid.Parse(func() string {
		if o == nil {
			return ""
		}
		return o.EntityID
	}())
	if o == nil || !sc.Allows(p.UserID, entityPtr(eid), false) {
		return core.Fail(ctx, core.ErrNotFound("Enrolment"))
	}
	if err := cancelEnrolment(ctx, db, p.TenantID, id, strings.TrimSpace(req.Reason), now); err != nil {
		return core.Fail(ctx, asApp(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.enrolment.admin_cancel", ObjectType: "benefit_enrolment", ObjectID: id.String(), EntityID: &eid, Sensitive: true, Before: map[string]any{"status": o.Status}, After: map[string]any{"reason": req.Reason}})
	out, err := enrolmentByID(ctx, db, p.TenantID, id, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

// ---------------------------------------------------------------------------------------------- dependants review

// AdminDependants handles GET /admin/benefits/dependants?status=submitted|missing|rejected|verified&employee_id=.
func AdminDependants(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.and("d.tenant_id = %s", p.TenantID)
	b.where = append(b.where, "d.deleted_at IS NULL")
	b.scope(sc, "e.user_id", "e.entity_id")
	if v := ctx.Request().Query("status"); v != "" {
		if v != "missing" && v != "submitted" && v != "verified" && v != "rejected" {
			return core.Fail(ctx, valErr("status", "must be missing, submitted, verified or rejected"))
		}
		b.and("d.document_status = %s", v)
	}
	if v := ctx.Request().Query("employee_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("employee_id", "must be a valid UUID"))
		}
		b.and("d.employee_id = %s", id)
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, valErr("cursor", "is invalid"))
		}
		b.and("(d.created_at, d.id) < (%s::timestamptz, %s::uuid)", ts, id)
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, valErr("cursor", "is invalid"))
	}
	lim := b.arg(pq.Limit + 1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT `+depCols+`, d.employee_id, e.first_name || ' ' || e.last_name, d.created_at FROM benefit_dependants d JOIN employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id WHERE `+b.sql()+` ORDER BY d.created_at DESC, d.id DESC LIMIT `+lim, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	type row struct {
		depOut
		EmployeeID   string    `json:"employee_id"`
		EmployeeName string    `json:"employee_name"`
		CreatedAt    time.Time `json:"created_at"`
	}
	out := []row{}
	for rows.Next() {
		var r row
		var dob time.Time
		if err := rows.Scan(&r.ID, &r.Name, &r.Relationship, &dob, &r.DocumentStatus, &r.DocumentName, &r.ReviewNote, &r.Enrolled, &r.EmployeeID, &r.EmployeeName, &r.CreatedAt); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		r.DOB = fmtDate(dob)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)
	}
	return core.PageReply(ctx, out, info)
}

// AdminDependantDocument handles GET /admin/benefits/dependants/{id}/document.
func AdminDependantDocument(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Document"))
	}
	return serveDocument(ctx, p.TenantID, id, nil, &sc)
}

type reviewReq struct {
	Decision string `json:"decision" validate:"required,oneof=verified rejected"`
	Note     string `json:"note" validate:"max=500"`
}

// AdminReviewDependant handles POST /admin/benefits/dependants/{id}/review.
func AdminReviewDependant(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Dependant"))
	}
	var req reviewReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Decision == "rejected" && strings.TrimSpace(req.Note) == "" {
		return core.Fail(ctx, valErr("note", "Say why the document was rejected"))
	}
	db := core.DBFor(ctx)
	var entity uuid.UUID
	var empUser *uuid.UUID
	var status string
	err = db.QueryRowContext(ctx, `SELECT e.entity_id, e.user_id, d.document_status FROM benefit_dependants d JOIN employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id WHERE d.tenant_id=$1 AND d.id=$2 AND d.deleted_at IS NULL FOR UPDATE OF d`, p.TenantID, id).Scan(&entity, &empUser, &status)
	if err != nil || !sc.Allows(p.UserID, entityPtr(entity), false) {
		return core.Fail(ctx, core.ErrNotFound("Dependant"))
	}
	if status != "submitted" {
		return core.Fail(ctx, core.ErrConflict("There is no submitted document to review"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE benefit_dependants SET document_status=$3, verified_by=$4, verified_at=now(), review_note=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, req.Decision, p.UserID, strings.TrimSpace(req.Note)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.dependant.review", ObjectType: "benefit_dependant", ObjectID: id.String(), EntityID: &entity, Sensitive: true, Before: map[string]any{"document_status": status}, After: map[string]any{"document_status": req.Decision}})
	if empUser != nil {
		_ = core.Notify(ctx, *empUser, "benefits.document", "Dependant document "+req.Decision, strings.TrimSpace(req.Note), "/benefits")
	}
	d, err := scanDep(db.QueryRowContext(ctx, `SELECT `+depCols+` FROM benefit_dependants d WHERE d.tenant_id=$1 AND d.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, d)
}
