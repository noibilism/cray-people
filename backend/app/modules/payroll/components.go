package payroll

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

// Pay components. A component is one named part of pay: an earning (basic, housing, transport, ...) or a deduction
// (cooperative, union dues, ...). The catalogue is set per tenant (entity null: every entity) or for one entity.
// Pay structures and employees carry one line per component with an amount, or a percentage where the component
// is worked out from basic pay (or, for deductions, from gross). Tax and pension are not components: the country
// rules calculate them at every run, with per employee overrides on the pay record.

const (
	calcFixed        = "fixed"
	calcPercentBasic = "percent_basic"
	calcPercentGross = "percent_gross"
)

type compOut struct {
	ID           uuid.UUID  `json:"id"`
	EntityID     *uuid.UUID `json:"entity_id"`
	EntityName   *string    `json:"entity_name"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"` // earning or deduction
	Calc         string     `json:"calc"` // fixed, percent_basic, percent_gross
	DefaultMinor int64      `json:"default_minor"`
	DefaultBp    int        `json:"default_bp"`
	IsBasic      bool       `json:"is_basic"`
	Taxable      bool       `json:"taxable"`
	Pensionable  bool       `json:"pensionable"`
	PreTax       bool       `json:"pre_tax"`
	Prorate      bool       `json:"prorate"`
	SortOrder    int        `json:"sort_order"`
	Status       string     `json:"status"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

const compSelect = `SELECT c.id, c.entity_id, en.name, c.code, c.name, c.kind, c.calc, c.default_minor, c.default_bp, c.is_basic, c.taxable,
	c.pensionable, c.pre_tax, c.prorate, c.sort_order, c.status, c.updated_at
	FROM payroll_components c LEFT JOIN entities en ON en.tenant_id=c.tenant_id AND en.id=c.entity_id`

func scanComp(r interface{ Scan(...any) error }) (compOut, error) {
	var o compOut
	err := r.Scan(&o.ID, &o.EntityID, &o.EntityName, &o.Code, &o.Name, &o.Kind, &o.Calc, &o.DefaultMinor, &o.DefaultBp, &o.IsBasic, &o.Taxable,
		&o.Pensionable, &o.PreTax, &o.Prorate, &o.SortOrder, &o.Status, &o.UpdatedAt)
	return o, err
}

// isGroupScope reports whether the principal's grant of perm covers the whole tenant (not just some entities).
func isGroupScope(ctx context.Context, perm string) bool {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return false
	}
	sc, ok := p.ScopeFor(perm)
	return ok && sc.Kind == core.ScopeGroup
}

// ListComponents handles GET /admin/payroll/components (payroll:read). Filters: entity (an id; tenant wide components
// are always included), status (active by default).
func ListComponents(ctx contractshttp.Context) contractshttp.Response {
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	status := ctx.Request().Query("status", "active")
	if status != "active" && status != "archived" {
		return core.Fail(ctx, validation("status", "must be active or archived"))
	}
	q := compSelect + ` WHERE c.tenant_id=$1 AND c.status=$2`
	args := []any{tenant, status}
	if v := strings.TrimSpace(ctx.Request().Query("entity", "")); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("entity", "must be an entity id"))
		}
		args = append(args, id)
		q += ` AND (c.entity_id IS NULL OR c.entity_id=$3)`
	}
	if w, a, ok := scopeSQL(ctx, "payroll:read", "c.entity_id", len(args)+1); ok {
		if !isGroupScope(ctx, "payroll:read") {
			// an entity scoped reader sees tenant wide components and those of the entities they cover
			q += ` AND (c.entity_id IS NULL OR ` + w + `)`
			args = append(args, a...)
		}
	} else {
		return core.OK(ctx, []compOut{})
	}
	q += ` ORDER BY c.kind DESC, c.is_basic DESC, c.sort_order, c.name LIMIT 500`
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []compOut{}
	for rows.Next() {
		o, err := scanComp(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, out)
}

type compReq struct {
	Code         string  `json:"code" validate:"required,max=30"`
	Name         string  `json:"name" validate:"required,max=80"`
	Kind         string  `json:"kind" validate:"required,oneof=earning deduction"`
	Calc         string  `json:"calc" validate:"omitempty,oneof=fixed percent_basic percent_gross"`
	DefaultMinor int64   `json:"default_minor" validate:"omitempty,min=0,max=4503599627370496"`
	DefaultBp    int     `json:"default_bp" validate:"omitempty,min=0,max=10000"`
	IsBasic      bool    `json:"is_basic"`
	Taxable      *bool   `json:"taxable"`
	Pensionable  *bool   `json:"pensionable"`
	PreTax       *bool   `json:"pre_tax"`
	Prorate      *bool   `json:"prorate"`
	SortOrder    *int    `json:"sort_order" validate:"omitempty,min=0,max=10000"`
	Entity       *string `json:"entity" validate:"omitempty,max=40"` // empty = every entity
}

func boolOr(p *bool, d bool) bool {
	if p == nil {
		return d
	}
	return *p
}

// checkCalc enforces which calculations a kind may use.
func checkCalc(kind, calc string, basic bool) error {
	if basic && (kind != "earning" || calc != calcFixed) {
		return validation("calc", "basic pay is an earning with a fixed amount")
	}
	if kind == "earning" && calc == calcPercentGross {
		return validation("calc", "an earning cannot be a percentage of gross; use a percentage of basic")
	}
	return nil
}

// CreateComponent handles POST /admin/payroll/components (payroll:run). A tenant wide component needs access to every
// entity; an entity component needs access to that entity.
func CreateComponent(ctx contractshttp.Context) contractshttp.Response {
	var req compReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if code == "" || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "" {
		return core.Fail(ctx, validation("code", "use letters, digits, _ or -"))
	}
	calc := req.Calc
	if calc == "" {
		calc = calcFixed
	}
	if err := checkCalc(req.Kind, calc, req.IsBasic); err != nil {
		return core.Fail(ctx, err)
	}
	if calc != calcFixed && req.DefaultMinor != 0 || calc == calcFixed && req.DefaultBp != 0 {
		return core.Fail(ctx, validation("default_minor", "give an amount for a fixed component and a percentage for the others, not both"))
	}
	entID, err := parseOptUUID("entity", req.Entity)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if entID == nil && !isGroupScope(ctx, "payroll:run") {
		return core.Fail(ctx, core.ErrForbidden("A component for every entity needs payroll access to the whole group"))
	}
	if entID != nil && !scopeAllowsEntity(ctx, "payroll:run", *entID) {
		return core.Fail(ctx, validation("entity", "entity not found"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	if entID != nil {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, *entID).Scan(&n); err != nil {
			return core.Fail(ctx, internal(err))
		}
		if n == 0 {
			return core.Fail(ctx, validation("entity", "entity not found"))
		}
	}
	pension := boolOr(req.Pensionable, false)
	taxable := boolOr(req.Taxable, true)
	preTax := boolOr(req.PreTax, false)
	if req.Kind == "deduction" {
		taxable, pension = false, false
	} else {
		preTax = false
	}
	if req.IsBasic {
		pension = boolOr(req.Pensionable, true)
	}
	sortOrder := 100
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO payroll_components (tenant_id, entity_id, code, name, kind, calc, default_minor, default_bp, is_basic, taxable, pensionable, pre_tax, prorate, sort_order)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
		tenant, entID, code, strings.TrimSpace(req.Name), req.Kind, calc, req.DefaultMinor, req.DefaultBp, req.IsBasic, taxable, pension, preTax, boolOr(req.Prorate, true), sortOrder).Scan(&id); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("a component with this code already exists, or this scope already has basic pay"))
		}
		return core.Fail(ctx, internal(err))
	}
	o, err := scanComp(db.QueryRowContext(ctx, compSelect+` WHERE c.tenant_id=$1 AND c.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.component.create", ObjectType: "payroll_component", ObjectID: id.String(), EntityID: entID, Sensitive: true,
		After: map[string]any{"code": o.Code, "kind": o.Kind, "calc": o.Calc}})
	return core.Created(ctx, o)
}

type compPatch struct {
	Name         *string `json:"name" validate:"omitempty,max=80"`
	DefaultMinor *int64  `json:"default_minor" validate:"omitempty,min=0,max=4503599627370496"`
	DefaultBp    *int    `json:"default_bp" validate:"omitempty,min=0,max=10000"`
	Taxable      *bool   `json:"taxable"`
	Pensionable  *bool   `json:"pensionable"`
	PreTax       *bool   `json:"pre_tax"`
	Prorate      *bool   `json:"prorate"`
	SortOrder    *int    `json:"sort_order" validate:"omitempty,min=0,max=10000"`
	Status       *string `json:"status" validate:"omitempty,oneof=active archived"`
}

// PatchComponent handles PATCH /admin/payroll/components/{id} (payroll:run). Code, kind, calculation and scope are
// fixed once a component exists: archive it and add a new one instead. Changing a flag applies to every employee
// who carries the component from the next calculation. An archived component is no longer paid.
func PatchComponent(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Component")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req compPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	cur, err := scanComp(db.QueryRowContext(ctx, compSelect+` WHERE c.tenant_id=$1 AND c.id=$2 FOR UPDATE OF c`, tenant, id))
	if err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Component"))
		}
		return core.Fail(ctx, internal(err))
	}
	if cur.EntityID == nil && !isGroupScope(ctx, "payroll:run") || cur.EntityID != nil && !scopeAllowsEntity(ctx, "payroll:run", *cur.EntityID) {
		return core.Fail(ctx, notFound("Component"))
	}
	if req.Status != nil && *req.Status == "archived" && cur.IsBasic {
		return core.Fail(ctx, validation("status", "basic pay cannot be archived"))
	}
	name, minor, bp := cur.Name, cur.DefaultMinor, cur.DefaultBp
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			return core.Fail(ctx, validation("name", "is required"))
		}
	}
	if req.DefaultMinor != nil {
		minor = *req.DefaultMinor
	}
	if req.DefaultBp != nil {
		bp = *req.DefaultBp
	}
	if cur.Calc != calcFixed && minor != 0 || cur.Calc == calcFixed && bp != 0 {
		return core.Fail(ctx, validation("default_minor", "this component is "+map[bool]string{true: "a fixed amount", false: "a percentage"}[cur.Calc == calcFixed]))
	}
	taxable, pension, preTax, prorate, sortOrder, status := cur.Taxable, cur.Pensionable, cur.PreTax, cur.Prorate, cur.SortOrder, cur.Status
	if cur.Kind == "earning" {
		taxable, pension = boolOr(req.Taxable, taxable), boolOr(req.Pensionable, pension)
	} else {
		preTax = boolOr(req.PreTax, preTax)
	}
	prorate = boolOr(req.Prorate, prorate)
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	}
	if req.Status != nil {
		status = *req.Status
	}
	if _, err := db.ExecContext(ctx, `UPDATE payroll_components SET name=$3, default_minor=$4, default_bp=$5, taxable=$6, pensionable=$7, pre_tax=$8, prorate=$9, sort_order=$10, status=$11, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenant, id, name, minor, bp, taxable, pension, preTax, prorate, sortOrder, status); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("this scope already has active basic pay"))
		}
		return core.Fail(ctx, internal(err))
	}
	o, err := scanComp(db.QueryRowContext(ctx, compSelect+` WHERE c.tenant_id=$1 AND c.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.component.update", ObjectType: "payroll_component", ObjectID: id.String(), EntityID: cur.EntityID, Sensitive: true,
		Before: map[string]any{"code": cur.Code, "status": cur.Status, "taxable": cur.Taxable, "pensionable": cur.Pensionable, "pre_tax": cur.PreTax, "name": cur.Name, "prorate": cur.Prorate, "sort_order": cur.SortOrder, "default_minor": cur.DefaultMinor, "default_bp": cur.DefaultBp},
		After:  map[string]any{"code": o.Code, "status": o.Status, "taxable": o.Taxable, "pensionable": o.Pensionable, "pre_tax": o.PreTax, "name": o.Name, "prorate": o.Prorate, "sort_order": o.SortOrder, "default_minor": o.DefaultMinor, "default_bp": o.DefaultBp}})
	return core.OK(ctx, o)
}

// ---- lines: one amount per component, on a pay structure or an employee ----

// lineReq is one line as sent by the client.
type lineReq struct {
	Component   string `json:"component" validate:"required,max=40"`
	AmountMinor int64  `json:"amount_minor" validate:"min=0,max=4503599627370496"`
	PercentBp   int    `json:"percent_bp" validate:"min=0,max=10000"`
}

// payLine is a line as stored (inside the encrypted pay record, and in payroll_pay_scale_lines).
type payLine struct {
	Component   uuid.UUID `json:"component"`
	AmountMinor int64     `json:"amount_minor,omitempty"`
	PercentBp   int       `json:"percent_bp,omitempty"`
}

// payLineOut is a line shown to the client, with its component and the amount it works out to.
type payLineOut struct {
	Component     uuid.UUID `json:"component"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	Calc          string    `json:"calc"`
	IsBasic       bool      `json:"is_basic"`
	AmountMinor   int64     `json:"amount_minor"`
	PercentBp     int       `json:"percent_bp"`
	ComputedMinor int64     `json:"computed_minor"`
	Status        string    `json:"status"`
}

type compMap map[uuid.UUID]compOut

func loadComponentMap(ctx context.Context, db core.DBTX, tenant uuid.UUID) (compMap, error) {
	rows, err := db.QueryContext(ctx, compSelect+` WHERE c.tenant_id=$1`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := compMap{}
	for rows.Next() {
		o, err := scanComp(rows)
		if err != nil {
			return nil, err
		}
		out[o.ID] = o
	}
	return out, rows.Err()
}

// applies reports whether a component can be used for an entity.
// uuid.Nil means no particular entity (a pay structure), where every component applies.
func (c compOut) applies(entity uuid.UUID) bool {
	return entity == uuid.Nil || c.EntityID == nil || *c.EntityID == entity
}

// parseLines validates client lines against the catalogue. entity is the employee's entity (nil for a pay structure,
// which is per currency and may carry any component). It returns the lines to store.
func parseLines(in []lineReq, comps compMap, entity *uuid.UUID) ([]payLine, error) {
	if len(in) == 0 {
		return nil, validation("lines", "add at least basic pay")
	}
	if len(in) > 60 {
		return nil, validation("lines", "too many lines")
	}
	seen := map[uuid.UUID]bool{}
	hasBasic := false
	out := make([]payLine, 0, len(in))
	for _, l := range in {
		id, err := uuid.Parse(strings.TrimSpace(l.Component))
		if err != nil {
			return nil, validation("lines", "each line needs a component id")
		}
		c, ok := comps[id]
		if !ok || c.Status != "active" || entity != nil && !c.applies(*entity) {
			return nil, validation("lines", "a component on the list was not found for this employee")
		}
		if seen[id] {
			return nil, validation("lines", "each component can appear once ("+c.Code+")")
		}
		seen[id] = true
		if c.IsBasic {
			if hasBasic {
				return nil, validation("lines", "only one basic pay line is allowed")
			}
			hasBasic = true
		}
		pl := payLine{Component: id}
		if c.Calc == calcFixed {
			if l.PercentBp != 0 {
				return nil, validation("lines", c.Name+" is a fixed amount")
			}
			pl.AmountMinor = l.AmountMinor
		} else {
			if l.AmountMinor != 0 {
				return nil, validation("lines", c.Name+" is a percentage")
			}
			pl.PercentBp = l.PercentBp
		}
		out = append(out, pl)
	}
	return out, nil
}

// resolvedPay is what a set of lines works out to for one pay period (before proration).
type resolvedPay struct {
	Basic      payengine.Money
	Allowances []payengine.Allowance
	Deductions []payengine.Deduction
	Gross      int64
	Out        []payLineOut
}

// resolveLines works the lines out. Archived components, and components that do not apply to the entity, are
// skipped (they stop being paid). It fails when there is no basic pay.
func resolveLines(lines []payLine, comps compMap, entity uuid.UUID, cur string) (resolvedPay, error) {
	var r resolvedPay
	var basic int64
	hasBasic := false
	for _, l := range lines {
		if c, ok := comps[l.Component]; ok && c.Status == "active" && c.applies(entity) && c.IsBasic {
			basic, hasBasic = l.AmountMinor, true
		}
	}
	if !hasBasic || basic <= 0 {
		return r, validation("lines", "basic pay is required and must be above zero")
	}
	r.Basic = payengine.M(basic, cur)
	type pending struct {
		c payLineOut
		l payLine
		k compOut
	}
	var earn, ded []pending
	gross := basic
	for _, l := range lines {
		c, ok := comps[l.Component]
		if !ok || c.Status != "active" || !c.applies(entity) {
			continue
		}
		o := payLineOut{Component: c.ID, Code: c.Code, Name: c.Name, Kind: c.Kind, Calc: c.Calc, IsBasic: c.IsBasic, AmountMinor: l.AmountMinor, PercentBp: l.PercentBp, Status: c.Status}
		switch {
		case c.IsBasic:
			o.ComputedMinor = basic
			r.Out = append(r.Out, o)
		case c.Kind == "earning":
			amt := l.AmountMinor
			if c.Calc == calcPercentBasic {
				amt = mulBp(basic, int64(l.PercentBp))
			}
			o.ComputedMinor = amt
			gross += amt
			earn = append(earn, pending{o, l, c})
		default:
			ded = append(ded, pending{o, l, c})
		}
	}
	for _, e := range earn {
		if e.c.ComputedMinor > 0 {
			r.Allowances = append(r.Allowances, payengine.Allowance{Code: e.k.Code, Label: e.k.Name, Amount: payengine.M(e.c.ComputedMinor, cur),
				Taxable: e.k.Taxable, Pensionable: e.k.Pensionable, NoProrate: !e.k.Prorate})
		}
		r.Out = append(r.Out, e.c)
	}
	for _, d := range ded {
		amt := d.l.AmountMinor
		switch d.k.Calc {
		case calcPercentBasic:
			amt = mulBp(basic, int64(d.l.PercentBp))
		case calcPercentGross:
			amt = mulBp(gross, int64(d.l.PercentBp))
		}
		d.c.ComputedMinor = amt
		if amt > 0 {
			r.Deductions = append(r.Deductions, payengine.Deduction{Code: d.k.Code, Label: d.k.Name, Amount: payengine.M(amt, cur), PreTax: d.k.PreTax})
		}
		r.Out = append(r.Out, d.c)
	}
	r.Gross = gross
	sort.SliceStable(r.Out, func(i, j int) bool {
		a, b := r.Out[i], r.Out[j]
		if a.Kind != b.Kind {
			return a.Kind == "earning"
		}
		if a.IsBasic != b.IsBasic {
			return a.IsBasic
		}
		return comps[a.Component].SortOrder < comps[b.Component].SortOrder
	})
	return r, nil
}

// linesOut builds the display form of stored lines (archived and out of scope components are shown with their status).
func linesOut(lines []payLine, comps compMap, entity uuid.UUID, cur string) []payLineOut {
	if len(lines) == 0 {
		return []payLineOut{}
	}
	r, err := resolveLines(lines, comps, entity, cur)
	if err != nil {
		out := []payLineOut{}
		for _, l := range lines {
			if c, ok := comps[l.Component]; ok {
				out = append(out, payLineOut{Component: c.ID, Code: c.Code, Name: c.Name, Kind: c.Kind, Calc: c.Calc, IsBasic: c.IsBasic, AmountMinor: l.AmountMinor, PercentBp: l.PercentBp, Status: c.Status})
			}
		}
		return out
	}
	return r.Out
}

// loadScaleLines reads the lines of pay structures.
func loadScaleLines(ctx context.Context, db core.DBTX, tenant uuid.UUID, scaleIDs []uuid.UUID) (map[uuid.UUID][]payLine, error) {
	out := map[uuid.UUID][]payLine{}
	if len(scaleIDs) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT l.scale_id, l.component_id, l.amount_minor, l.percent_bp FROM payroll_pay_scale_lines l
		WHERE l.tenant_id=$1 AND l.scale_id = ANY($2::uuid[])`, tenant, uuidArray(scaleIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid uuid.UUID
		var l payLine
		if err := rows.Scan(&sid, &l.Component, &l.AmountMinor, &l.PercentBp); err != nil {
			return nil, err
		}
		out[sid] = append(out[sid], l)
	}
	return out, rows.Err()
}

func uuidArray(ids []uuid.UUID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = id.String()
	}
	return "{" + strings.Join(s, ",") + "}"
}

// writeScaleLines replaces the lines of a pay structure.
func writeScaleLines(ctx context.Context, db core.DBTX, tenant, scale uuid.UUID, lines []payLine) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM payroll_pay_scale_lines WHERE tenant_id=$1 AND scale_id=$2`, tenant, scale); err != nil {
		return err
	}
	for _, l := range lines {
		if _, err := db.ExecContext(ctx, `INSERT INTO payroll_pay_scale_lines (tenant_id, scale_id, component_id, amount_minor, percent_bp) VALUES ($1,$2,$3,$4,$5)`,
			tenant, scale, l.Component, l.AmountMinor, l.PercentBp); err != nil {
			return err
		}
	}
	return nil
}

// grossOfLines is the monthly gross a set of lines works out to, for a pay structure (any entity).
func grossOfLines(lines []payLine, comps compMap, cur string) (int64, error) {
	var basic int64
	for _, l := range lines {
		if c, ok := comps[l.Component]; ok && c.IsBasic {
			basic = l.AmountMinor
		}
	}
	if basic <= 0 {
		return 0, validation("lines", "basic pay is required and must be above zero")
	}
	gross := basic
	for _, l := range lines {
		c, ok := comps[l.Component]
		if !ok || c.IsBasic || c.Kind != "earning" {
			continue
		}
		if c.Calc == calcPercentBasic {
			gross += mulBp(basic, int64(l.PercentBp))
		} else {
			gross += l.AmountMinor
		}
	}
	if gross > maxGrossMinor {
		return 0, validation("lines", "the total is too large")
	}
	return gross, nil
}

// standardComponents is the starting set: basic pay, three allowances and two deductions. Tenants edit, archive and add
// to it freely; nothing refers to these by code.
var standardComponents = []struct {
	Code, Name, Kind, Calc                   string
	Minor                                    int64
	Bp, Sort                                 int
	Basic, Taxable, Pensionable, PreTax, Pro bool
}{
	{"BASIC", "Basic salary", "earning", calcFixed, 0, 0, 10, true, true, true, false, true},
	{"HOUSING", "Housing allowance", "earning", calcFixed, 0, 0, 20, false, true, true, false, true},
	{"TRANSPORT", "Transport allowance", "earning", calcFixed, 0, 0, 30, false, true, true, false, true},
	{"MEAL", "Meal allowance", "earning", calcFixed, 0, 0, 40, false, true, false, false, true},
	{"COOP", "Staff cooperative", "deduction", calcFixed, 0, 0, 100, false, false, false, false, true},
	{"UNION", "Union dues", "deduction", calcPercentBasic, 0, 100, 110, false, false, false, false, true},
}

// addStandardComponents inserts the starting set for a tenant (tenant wide); codes that exist are left alone.
func addStandardComponents(ctx context.Context, db core.DBTX, tenant uuid.UUID) (int, error) {
	n := 0
	for _, c := range standardComponents {
		res, err := db.ExecContext(ctx, `INSERT INTO payroll_components (tenant_id, code, name, kind, calc, default_minor, default_bp, is_basic, taxable, pensionable, pre_tax, prorate, sort_order)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT DO NOTHING`,
			tenant, c.Code, c.Name, c.Kind, c.Calc, c.Minor, c.Bp, c.Basic, c.Taxable, c.Pensionable, c.PreTax, c.Pro, c.Sort)
		if err != nil {
			return n, err
		}
		if k, _ := res.RowsAffected(); k > 0 {
			n++
		}
	}
	return n, nil
}

// AddStandardComponents handles POST /admin/payroll/components/standard (payroll:run, whole group): adds the starting set.
func AddStandardComponents(ctx contractshttp.Context) contractshttp.Response {
	if !isGroupScope(ctx, "payroll:run") {
		return core.Fail(ctx, core.ErrForbidden("The standard components are for every entity and need payroll access to the whole group"))
	}
	n, err := addStandardComponents(ctx, dbFor(ctx), core.TenantID(ctx))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.component.standard", ObjectType: "payroll_component", Sensitive: true, After: map[string]any{"added": n}})
	return core.Created(ctx, map[string]any{"added": n})
}

// mulBp returns x * bp / 10000 rounded down without overflowing int64 (x and bp are not negative).
func mulBp(x, bp int64) int64 {
	if x <= 0 || bp <= 0 {
		return 0
	}
	return x/10000*bp + x%10000*bp/10000
}

// auditLines is the audit view of pay lines: component id, amount and percentage, nothing else.
func auditLines(in []payLine) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, l := range in {
		out = append(out, map[string]any{"component": l.Component.String(), "amount_minor": l.AmountMinor, "percent_bp": l.PercentBp})
	}
	return out
}
