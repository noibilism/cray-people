package payroll

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

// ---------- helpers shared by the small config tables ----------

type pageArgs struct {
	limit, offset int
	page          int
}

func pageOf(ctx contractshttp.Context) (pageArgs, error) {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return pageArgs{}, err
	}
	pg := pq.Page
	if pg == 0 {
		pg = 1
	}
	return pageArgs{limit: pq.Limit, offset: pq.Offset, page: pg}, nil
}

func (p pageArgs) info(total int64) core.PageInfo {
	return core.PageInfo{Limit: p.limit, Page: p.page, Total: core.Total(total)}
}

func normCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func slugCode(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), "_")
	if s == "" {
		s = "ITEM"
	}
	if len(s) > 24 {
		s = s[:24]
	}
	return s
}

// ---------- pay groups ----------

type payGroupOut struct {
	ID            uuid.UUID `json:"id"`
	Entity        uuid.UUID `json:"entity"`
	EntityID      uuid.UUID `json:"entity_id"`
	EntityName    string    `json:"entity_name"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	Currency      string    `json:"currency"`
	Frequency     string    `json:"frequency"`
	PayDay        int       `json:"pay_day"`
	Status        string    `json:"status"`
	EmployeeCount int       `json:"employee_count"`
	CreatedAt     time.Time `json:"created_at"`
}

const payGroupSelect = `SELECT g.id, g.entity_id, e.name, g.code, g.name, g.currency, g.frequency, g.pay_day, g.status, g.created_at,
	(SELECT count(*) FROM payroll_pay_profiles p WHERE p.tenant_id=g.tenant_id AND p.pay_group_id=g.id AND p.status='active')
	FROM payroll_pay_groups g JOIN entities e ON e.tenant_id=g.tenant_id AND e.id=g.entity_id`

func scanPayGroup(r interface{ Scan(...any) error }) (payGroupOut, error) {
	var g payGroupOut
	err := r.Scan(&g.ID, &g.EntityID, &g.EntityName, &g.Code, &g.Name, &g.Currency, &g.Frequency, &g.PayDay, &g.Status, &g.CreatedAt, &g.EmployeeCount)
	g.Entity = g.EntityID
	return g, err
}

// ListPayGroups handles GET /admin/payroll/pay-groups.
func ListPayGroups(ctx contractshttp.Context) contractshttp.Response {
	pg, err := pageOf(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "g.entity_id", 2)
	if !ok {
		return core.Fail(ctx, core.ErrForbidden(""))
	}
	where := ` WHERE g.tenant_id=$1 AND ` + scope
	args := append([]any{tenant}, sargs...)
	if v := ctx.Request().Query("entity"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("entity", "must be an entity id"))
		}
		args = append(args, id)
		where += fmt.Sprintf(" AND g.entity_id=$%d", len(args))
	}
	if v := ctx.Request().Query("status"); v != "" {
		if v != "active" && v != "archived" {
			return core.Fail(ctx, validation("status", "must be active or archived"))
		}
		args = append(args, v)
		where += fmt.Sprintf(" AND g.status=$%d", len(args))
	}
	db := dbFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_pay_groups g`+where, args...).Scan(&total); err != nil {
		return core.Fail(ctx, internal(err))
	}
	args = append(args, pg.limit, pg.offset)
	rows, err := db.QueryContext(ctx, payGroupSelect+where+fmt.Sprintf(" ORDER BY e.name, g.name, g.id LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []payGroupOut{}
	for rows.Next() {
		g, err := scanPayGroup(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, out, pg.info(total))
}

type payGroupReq struct {
	Entity    string `json:"entity" validate:"omitempty,max=40"`
	EntityID  string `json:"entity_id" validate:"omitempty,max=40"`
	Name      string `json:"name" validate:"required,notblank,max=120"`
	Code      string `json:"code" validate:"omitempty,max=40"`
	Currency  string `json:"currency" validate:"omitempty,len=3"`
	Frequency string `json:"frequency" validate:"omitempty,oneof=monthly bi_weekly weekly"`
	PayDay    *int   `json:"pay_day" validate:"omitempty,min=1,max=31"`
}

// CreatePayGroup handles POST /admin/payroll/pay-groups.
func CreatePayGroup(ctx contractshttp.Context) contractshttp.Response {
	var req payGroupReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := actor(ctx)
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	eid := p.EntityID
	raw := req.Entity
	if raw == "" {
		raw = req.EntityID
	}
	var entityID uuid.UUID
	switch {
	case raw != "":
		id, err := uuid.Parse(raw)
		if err != nil {
			return core.Fail(ctx, validation("entity", "must be an entity id"))
		}
		entityID = id
	case eid != nil:
		entityID = *eid
	default:
		return core.Fail(ctx, validation("entity", "is required"))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, notFound("Entity"))
	}
	var ecur string
	if err := db.QueryRowContext(ctx, `SELECT currency FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, entityID).Scan(&ecur); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Entity"))
		}
		return core.Fail(ctx, internal(err))
	}
	cur := strings.ToUpper(req.Currency)
	if cur == "" {
		cur = ecur
	}
	if !payengine.ValidCurrency(cur) {
		return core.Fail(ctx, validation("currency", "is not a valid currency"))
	}
	freq := req.Frequency
	if freq == "" {
		freq = "monthly"
	}
	payDay := 25
	if req.PayDay != nil {
		payDay = *req.PayDay
	}
	code := normCode(req.Code)
	if code == "" {
		code = slugCode(req.Name)
	}
	if !validCode(code, 40) {
		return core.Fail(ctx, validation("code", "may contain letters, digits, _ and - only"))
	}
	row := db.QueryRowContext(ctx, `INSERT INTO payroll_pay_groups (tenant_id, entity_id, code, name, currency, frequency, pay_day)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, tenant, entityID, code, strings.TrimSpace(req.Name), cur, freq, payDay)
	var id uuid.UUID
	if err := row.Scan(&id); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("a pay group with this code already exists for the entity"))
		}
		return core.Fail(ctx, internal(err))
	}
	g, err := scanPayGroup(db.QueryRowContext(ctx, payGroupSelect+` WHERE g.tenant_id=$1 AND g.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.pay_group.create", ObjectType: "payroll_pay_group", ObjectID: id.String(), EntityID: &entityID,
		After: map[string]any{"name": g.Name, "currency": g.Currency, "frequency": g.Frequency, "pay_day": g.PayDay}})
	return core.Created(ctx, g)
}

type payGroupPatch struct {
	Name      *string `json:"name" validate:"omitempty,notblank,max=120"`
	Frequency *string `json:"frequency" validate:"omitempty,oneof=monthly bi_weekly weekly"`
	PayDay    *int    `json:"pay_day" validate:"omitempty,min=1,max=31"`
	Status    *string `json:"status" validate:"omitempty,oneof=active archived"`
}

// PatchPayGroup handles PATCH /admin/payroll/pay-groups/{id}.
func PatchPayGroup(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Pay group")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req payGroupPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var entityID uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT entity_id FROM payroll_pay_groups WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&entityID); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Pay group"))
		}
		return core.Fail(ctx, internal(err))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, notFound("Pay group"))
	}
	if req.Status != nil && *req.Status == "archived" {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_runs WHERE tenant_id=$1 AND pay_group_id=$2 AND status IN ('draft','calculated','submitted','approved')`, tenant, id).Scan(&n); err != nil {
			return core.Fail(ctx, internal(err))
		}
		if n > 0 {
			return core.Fail(ctx, core.ErrConflict("the pay group has open payroll runs"))
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE payroll_pay_groups SET name=coalesce($3,name), frequency=coalesce($4,frequency), pay_day=coalesce($5,pay_day),
		status=coalesce($6,status), updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, id, req.Name, req.Frequency, req.PayDay, req.Status); err != nil {
		return core.Fail(ctx, internal(err))
	}
	g, err := scanPayGroup(db.QueryRowContext(ctx, payGroupSelect+` WHERE g.tenant_id=$1 AND g.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.pay_group.update", ObjectType: "payroll_pay_group", ObjectID: id.String(), EntityID: &entityID,
		After: map[string]any{"name": g.Name, "frequency": g.Frequency, "pay_day": g.PayDay, "status": g.Status}})
	return core.OK(ctx, g)
}

func validCode(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for _, r := range s {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// ---------- salary structures ----------

// Component is one allowance of a salary structure. Weight splits the allowance pool.
type Component struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Weight      int64  `json:"weight"`
	Taxable     bool   `json:"taxable"`
	Pensionable bool   `json:"pensionable"`
}

var defaultComponents = []Component{
	{Code: "HOUSING", Label: "Housing allowance", Weight: 50, Taxable: true, Pensionable: true},
	{Code: "TRANSPORT", Label: "Transport allowance", Weight: 30, Taxable: true, Pensionable: true},
	{Code: "MEAL", Label: "Meal allowance", Weight: 20, Taxable: true, Pensionable: false},
}

type structureOut struct {
	ID                uuid.UUID   `json:"id"`
	Name              string      `json:"name"`
	Description       string      `json:"description"`
	BasicPercent      int         `json:"basic_percent"`
	AllowancesPercent int         `json:"allowances_percent"`
	Components        []Component `json:"components"`
	Status            string      `json:"status"`
	EmployeeCount     int         `json:"employee_count"`
	CreatedAt         time.Time   `json:"created_at"`
}

const structureSelect = `SELECT s.id, s.name, s.description, s.basic_percent, s.allowances_percent, s.components, s.status, s.created_at,
	(SELECT count(*) FROM payroll_pay_profiles p WHERE p.tenant_id=s.tenant_id AND p.structure_id=s.id)
	FROM payroll_structures s`

func scanStructure(r interface{ Scan(...any) error }) (structureOut, error) {
	var s structureOut
	var comp []byte
	if err := r.Scan(&s.ID, &s.Name, &s.Description, &s.BasicPercent, &s.AllowancesPercent, &comp, &s.Status, &s.CreatedAt, &s.EmployeeCount); err != nil {
		return s, err
	}
	s.Components = []Component{}
	_ = json.Unmarshal(comp, &s.Components)
	return s, nil
}

// ListStructures handles GET /admin/payroll/structures.
func ListStructures(ctx contractshttp.Context) contractshttp.Response {
	pg, err := pageOf(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_structures WHERE tenant_id=$1`, tenant).Scan(&total); err != nil {
		return core.Fail(ctx, internal(err))
	}
	rows, err := db.QueryContext(ctx, structureSelect+` WHERE s.tenant_id=$1 ORDER BY s.name, s.id LIMIT $2 OFFSET $3`, tenant, pg.limit, pg.offset)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []structureOut{}
	for rows.Next() {
		s, err := scanStructure(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, out, pg.info(total))
}

type structureReq struct {
	Name              string      `json:"name" validate:"required,notblank,max=120"`
	Description       string      `json:"description" validate:"max=500"`
	BasicPercent      int         `json:"basic_percent" validate:"required,min=1,max=100"`
	AllowancesPercent int         `json:"allowances_percent" validate:"min=0,max=99"`
	Components        []Component `json:"components" validate:"max=12,dive"`
}

func validateComponents(c []Component, allowancesPercent int) ([]Component, error) {
	if allowancesPercent == 0 {
		return []Component{}, nil
	}
	if len(c) == 0 {
		return append([]Component(nil), defaultComponents...), nil
	}
	seen := map[string]bool{}
	for i := range c {
		c[i].Code = normCode(c[i].Code)
		if !validCode(c[i].Code, 24) {
			return nil, validation("components", "each component needs a code of letters, digits, _ or -")
		}
		if seen[c[i].Code] {
			return nil, validation("components", "duplicate component code "+c[i].Code)
		}
		seen[c[i].Code] = true
		if c[i].Weight < 1 || c[i].Weight > 1000 {
			return nil, validation("components", "weights must be between 1 and 1000")
		}
		if strings.TrimSpace(c[i].Label) == "" || len(c[i].Label) > 80 {
			return nil, validation("components", "each component needs a label of at most 80 characters")
		}
	}
	return c, nil
}

// CreateStructure handles POST /admin/payroll/structures.
func CreateStructure(ctx contractshttp.Context) contractshttp.Response {
	var req structureReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.BasicPercent+req.AllowancesPercent != 100 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"allowances_percent": "basic and allowances must add up to 100%"}))
	}
	comps, err := validateComponents(req.Components, req.AllowancesPercent)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cj, _ := json.Marshal(comps)
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO payroll_structures (tenant_id, name, description, basic_percent, allowances_percent, components)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb) RETURNING id`, tenant, strings.TrimSpace(req.Name), req.Description, req.BasicPercent, req.AllowancesPercent, string(cj)).Scan(&id); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("a structure with this name already exists"))
		}
		return core.Fail(ctx, internal(err))
	}
	s, err := scanStructure(db.QueryRowContext(ctx, structureSelect+` WHERE s.tenant_id=$1 AND s.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.structure.create", ObjectType: "payroll_structure", ObjectID: id.String(),
		After: map[string]any{"name": s.Name, "basic_percent": s.BasicPercent, "allowances_percent": s.AllowancesPercent}})
	return core.Created(ctx, s)
}

type structurePatch struct {
	Name              *string      `json:"name" validate:"omitempty,notblank,max=120"`
	Description       *string      `json:"description" validate:"omitempty,max=500"`
	BasicPercent      *int         `json:"basic_percent" validate:"omitempty,min=1,max=100"`
	AllowancesPercent *int         `json:"allowances_percent" validate:"omitempty,min=0,max=99"`
	Components        *[]Component `json:"components" validate:"omitempty,max=12,dive"`
	Status            *string      `json:"status" validate:"omitempty,oneof=active archived"`
}

// PatchStructure handles PATCH /admin/payroll/structures/{id}. Open (unapproved) runs pick the change up
// on their next calculation; calculated and approved runs keep their own snapshot.
func PatchStructure(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Salary structure")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req structurePatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	cur, err := scanStructure(db.QueryRowContext(ctx, structureSelect+` WHERE s.tenant_id=$1 AND s.id=$2 FOR UPDATE OF s`, tenant, id))
	if err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Salary structure"))
		}
		return core.Fail(ctx, internal(err))
	}
	basic, allow, comps := cur.BasicPercent, cur.AllowancesPercent, cur.Components
	if req.BasicPercent != nil {
		basic = *req.BasicPercent
	}
	if req.AllowancesPercent != nil {
		allow = *req.AllowancesPercent
	}
	if basic+allow != 100 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"allowances_percent": "basic and allowances must add up to 100%"}))
	}
	if req.Components != nil {
		comps = *req.Components
	}
	comps, err = validateComponents(comps, allow)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cj, _ := json.Marshal(comps)
	if _, err := db.ExecContext(ctx, `UPDATE payroll_structures SET name=coalesce($3,name), description=coalesce($4,description), basic_percent=$5,
		allowances_percent=$6, components=$7::jsonb, status=coalesce($8,status), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, id, req.Name, req.Description, basic, allow, string(cj), req.Status); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("a structure with this name already exists"))
		}
		return core.Fail(ctx, internal(err))
	}
	s, err := scanStructure(db.QueryRowContext(ctx, structureSelect+` WHERE s.tenant_id=$1 AND s.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.structure.update", ObjectType: "payroll_structure", ObjectID: id.String(),
		Before: map[string]any{"basic_percent": cur.BasicPercent, "allowances_percent": cur.AllowancesPercent},
		After:  map[string]any{"basic_percent": s.BasicPercent, "allowances_percent": s.AllowancesPercent, "status": s.Status}})
	return core.OK(ctx, s)
}

// ---------- bonuses and deductions catalogues ----------

type bonusOut struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Code        string    `json:"code"`
	Type        string    `json:"type"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Taxable     bool      `json:"taxable"`
	Pensionable bool      `json:"pensionable"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

const bonusCols = `id, name, code, type, amount_minor, currency, taxable, pensionable, status, created_at`

func scanBonus(r interface{ Scan(...any) error }) (bonusOut, error) {
	var b bonusOut
	err := r.Scan(&b.ID, &b.Name, &b.Code, &b.Type, &b.AmountMinor, &b.Currency, &b.Taxable, &b.Pensionable, &b.Status, &b.CreatedAt)
	return b, err
}

// ListBonuses handles GET /admin/payroll/bonuses.
func ListBonuses(ctx contractshttp.Context) contractshttp.Response {
	pg, err := pageOf(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_bonuses WHERE tenant_id=$1`, tenant).Scan(&total); err != nil {
		return core.Fail(ctx, internal(err))
	}
	rows, err := db.QueryContext(ctx, `SELECT `+bonusCols+` FROM payroll_bonuses WHERE tenant_id=$1 ORDER BY name, id LIMIT $2 OFFSET $3`, tenant, pg.limit, pg.offset)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []bonusOut{}
	for rows.Next() {
		b, err := scanBonus(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, out, pg.info(total))
}

type bonusReq struct {
	Name        string `json:"name" validate:"required,notblank,max=120"`
	Code        string `json:"code" validate:"required,notblank,max=30"`
	Type        string `json:"type" validate:"omitempty,oneof=one_off recurring"`
	AmountMinor int64  `json:"amount_minor" validate:"min=0"`
	Currency    string `json:"currency" validate:"omitempty,len=3"`
	Taxable     *bool  `json:"taxable"`
	Pensionable *bool  `json:"pensionable"`
}

func tenantCurrency(ctx contractshttp.Context, requested string) (string, error) {
	cur := strings.ToUpper(requested)
	if cur == "" {
		var def sql.NullString
		if err := dbFor(ctx).QueryRowContext(ctx, `SELECT default_currency FROM tenants WHERE id=$1`, core.TenantID(ctx)).Scan(&def); err != nil {
			return "", internal(err)
		}
		cur = def.String
	}
	if !payengine.ValidCurrency(cur) {
		return "", validation("currency", "is required (3-letter code)")
	}
	return cur, nil
}

// CreateBonus handles POST /admin/payroll/bonuses.
func CreateBonus(ctx contractshttp.Context) contractshttp.Response {
	var req bonusReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	code := normCode(req.Code)
	if !validCode(code, 30) {
		return core.Fail(ctx, validation("code", "may contain letters, digits, _ and - only"))
	}
	cur, err := tenantCurrency(ctx, req.Currency)
	if err != nil {
		return core.Fail(ctx, err)
	}
	typ := req.Type
	if typ == "" {
		typ = "one_off"
	}
	taxable, pens := true, false
	if req.Taxable != nil {
		taxable = *req.Taxable
	}
	if req.Pensionable != nil {
		pens = *req.Pensionable
	}
	b, err := scanBonus(dbFor(ctx).QueryRowContext(ctx, `INSERT INTO payroll_bonuses (tenant_id, name, code, type, amount_minor, currency, taxable, pensionable)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+bonusCols, core.TenantID(ctx), strings.TrimSpace(req.Name), code, typ, req.AmountMinor, cur, taxable, pens))
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("a bonus with this code already exists"))
		}
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.bonus.create", ObjectType: "payroll_bonus", ObjectID: b.ID.String(), After: map[string]any{"name": b.Name, "code": b.Code, "type": b.Type}})
	return core.Created(ctx, b)
}

type bonusPatch struct {
	Name        *string `json:"name" validate:"omitempty,notblank,max=120"`
	Type        *string `json:"type" validate:"omitempty,oneof=one_off recurring"`
	AmountMinor *int64  `json:"amount_minor" validate:"omitempty,min=0"`
	Taxable     *bool   `json:"taxable"`
	Pensionable *bool   `json:"pensionable"`
	Status      *string `json:"status" validate:"omitempty,oneof=active archived"`
}

// PatchBonus handles PATCH /admin/payroll/bonuses/{id}.
func PatchBonus(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Bonus")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req bonusPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	b, err := scanBonus(dbFor(ctx).QueryRowContext(ctx, `UPDATE payroll_bonuses SET name=coalesce($3,name), type=coalesce($4,type), amount_minor=coalesce($5,amount_minor),
		taxable=coalesce($6,taxable), pensionable=coalesce($7,pensionable), status=coalesce($8,status), updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING `+bonusCols, core.TenantID(ctx), id, req.Name, req.Type, req.AmountMinor, req.Taxable, req.Pensionable, req.Status))
	if err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Bonus"))
		}
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.bonus.update", ObjectType: "payroll_bonus", ObjectID: id.String(), After: map[string]any{"name": b.Name, "status": b.Status}})
	return core.OK(ctx, b)
}

type deductionOut struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Code        string    `json:"code"`
	Method      string    `json:"method"`
	AmountMinor int64     `json:"amount_minor"`
	Percent     float64   `json:"percent"`
	Currency    string    `json:"currency"`
	PreTax      bool      `json:"pre_tax"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

const deductionCols = `id, name, code, method, amount_minor, percent::float8, currency, pre_tax, status, created_at`

func scanDeduction(r interface{ Scan(...any) error }) (deductionOut, error) {
	var d deductionOut
	err := r.Scan(&d.ID, &d.Name, &d.Code, &d.Method, &d.AmountMinor, &d.Percent, &d.Currency, &d.PreTax, &d.Status, &d.CreatedAt)
	return d, err
}

// ListDeductions handles GET /admin/payroll/deductions.
func ListDeductions(ctx contractshttp.Context) contractshttp.Response {
	pg, err := pageOf(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_deductions WHERE tenant_id=$1`, tenant).Scan(&total); err != nil {
		return core.Fail(ctx, internal(err))
	}
	rows, err := db.QueryContext(ctx, `SELECT `+deductionCols+` FROM payroll_deductions WHERE tenant_id=$1 ORDER BY name, id LIMIT $2 OFFSET $3`, tenant, pg.limit, pg.offset)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []deductionOut{}
	for rows.Next() {
		d, err := scanDeduction(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, out, pg.info(total))
}

type deductionReq struct {
	Name        string  `json:"name" validate:"required,notblank,max=120"`
	Code        string  `json:"code" validate:"required,notblank,max=30"`
	Method      string  `json:"method" validate:"required,oneof=fixed percent"`
	AmountMinor int64   `json:"amount_minor" validate:"min=0"`
	Percent     float64 `json:"percent" validate:"min=0,max=100"`
	Currency    string  `json:"currency" validate:"omitempty,len=3"`
	PreTax      bool    `json:"pre_tax"`
}

// CreateDeduction handles POST /admin/payroll/deductions.
func CreateDeduction(ctx contractshttp.Context) contractshttp.Response {
	var req deductionReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	code := normCode(req.Code)
	if !validCode(code, 30) {
		return core.Fail(ctx, validation("code", "may contain letters, digits, _ and - only"))
	}
	if req.Method == "fixed" && req.AmountMinor <= 0 {
		return core.Fail(ctx, validation("amount", "a fixed deduction needs an amount"))
	}
	if req.Method == "percent" && req.Percent <= 0 {
		return core.Fail(ctx, validation("percent", "a percent deduction needs a percent"))
	}
	amount, percent := req.AmountMinor, req.Percent
	if req.Method == "fixed" {
		percent = 0
	} else {
		amount = 0
	}
	cur, err := tenantCurrency(ctx, req.Currency)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := scanDeduction(dbFor(ctx).QueryRowContext(ctx, `INSERT INTO payroll_deductions (tenant_id, name, code, method, amount_minor, percent, currency, pre_tax)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+deductionCols, core.TenantID(ctx), strings.TrimSpace(req.Name), code, req.Method, amount, percent, cur, req.PreTax))
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("a deduction with this code already exists"))
		}
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.deduction.create", ObjectType: "payroll_deduction", ObjectID: d.ID.String(), After: map[string]any{"name": d.Name, "code": d.Code, "method": d.Method}})
	return core.Created(ctx, d)
}

type deductionPatch struct {
	Name        *string  `json:"name" validate:"omitempty,notblank,max=120"`
	AmountMinor *int64   `json:"amount_minor" validate:"omitempty,min=0"`
	Percent     *float64 `json:"percent" validate:"omitempty,min=0,max=100"`
	PreTax      *bool    `json:"pre_tax"`
	Status      *string  `json:"status" validate:"omitempty,oneof=active archived"`
}

// PatchDeduction handles PATCH /admin/payroll/deductions/{id}.
func PatchDeduction(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Deduction")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req deductionPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	cur, err := scanDeduction(db.QueryRowContext(ctx, `SELECT `+deductionCols+` FROM payroll_deductions WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, core.TenantID(ctx), id))
	if err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Deduction"))
		}
		return core.Fail(ctx, internal(err))
	}
	amount, percent := cur.AmountMinor, cur.Percent
	if req.AmountMinor != nil {
		if cur.Method != "fixed" {
			return core.Fail(ctx, validation("amount_minor", "only fixed deductions have an amount"))
		}
		amount = *req.AmountMinor
	}
	if req.Percent != nil {
		if cur.Method != "percent" {
			return core.Fail(ctx, validation("percent", "only percent deductions have a percent"))
		}
		percent = *req.Percent
	}
	d, err := scanDeduction(db.QueryRowContext(ctx, `UPDATE payroll_deductions SET name=coalesce($3,name), amount_minor=$4, percent=$5, pre_tax=coalesce($6,pre_tax),
		status=coalesce($7,status), updated_at=now() WHERE tenant_id=$1 AND id=$2 RETURNING `+deductionCols, core.TenantID(ctx), id, req.Name, amount, percent, req.PreTax, req.Status))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.deduction.update", ObjectType: "payroll_deduction", ObjectID: id.String(), After: map[string]any{"name": d.Name, "status": d.Status}})
	return core.OK(ctx, d)
}
