package assets

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/clean"
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// bindOptional decodes a JSON body when one was sent; an empty body leaves dst untouched.
func bindOptional(ctx contractshttp.Context, dst any) error {
	r := ctx.Request().Origin()
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return nil
	}
	return bind(ctx, dst)
}

// bind decodes strictly (unknown fields are a 422) and rejects NUL bytes and invalid UTF-8 in any text field.
func bind(ctx contractshttp.Context, dst any) error {
	if err := core.Bind(ctx, dst); err != nil {
		return err
	}
	return clean.Struct(dst)
}

func adminScope(ctx contractshttp.Context) (*core.Principal, core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, core.Scope{}, core.ErrUnauthenticated("")
	}
	sc, ok := p.ScopeFor("assets:manage")
	if !ok {
		return nil, core.Scope{}, core.ErrForbidden("")
	}
	return p, sc, nil
}

func routeID(ctx contractshttp.Context, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return uuid.Nil, core.ErrNotFound(what)
	}
	return id, nil
}

func parseDate(field, v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return nil, core.ErrValidation(map[string]string{field: "must be a date like 2026-03-31"})
	}
	return &t, nil
}

// ---------- list / get ----------

// AdminList handles GET /admin/assets.
func AdminList(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	req := ctx.Request()
	lp := ListParams{Q: strings.TrimSpace(req.Query("q")), Status: req.Query("status"), Type: req.Query("type"), Warranty: req.Query("warranty")}
	if len(lp.Q) > 100 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "is too long"}))
	}
	if lp.Status != "" && !inList(validStatuses, lp.Status) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "is not a valid status"}))
	}
	if lp.Type != "" && !inList(AssetTypes, lp.Type) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"type": "is not a valid type"}))
	}
	if lp.Warranty != "" && lp.Warranty != "expiring" && lp.Warranty != "expired" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"warranty": "must be expiring or expired"}))
	}
	if v := req.Query("entity"); v != "" {
		id, e := uuid.Parse(v)
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"entity": "must be an entity id"}))
		}
		lp.Entity = &id
	}
	if v := req.Query("employee_id"); v != "" {
		id, e := uuid.Parse(v)
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"employee_id": "must be an employee id"}))
		}
		lp.EmployeeID = &id
	}
	if v := req.Query("department"); v != "" {
		id, e := uuid.Parse(v)
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"department": "must be a department id"}))
		}
		incl, e := core.IncludeDescendants(ctx)
		if e != nil {
			return core.Fail(ctx, e)
		}
		lp.Department, lp.ExactDept = &id, !incl
	}
	db := core.DBFor(ctx)
	out, info, err := ListAssets(ctx, db, p.TenantID, sc, lp, pq)
	if err != nil {
		return core.Fail(ctx, err)
	}
	body := map[string]any{"data": out, "page": info}
	if len(pq.Cursor) == 0 {
		s, err := AssetSummary(ctx, db, p.TenantID, sc)
		if err != nil {
			return core.Fail(ctx, err)
		}
		body["summary"] = s
	}
	return core.JSON(ctx, http.StatusOK, body)
}

type assignmentOut struct {
	ID             uuid.UUID  `json:"id"`
	EmployeeID     uuid.UUID  `json:"employee_id"`
	EmployeeName   string     `json:"employee_name"`
	AssignedAt     time.Time  `json:"assigned_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	ReturnedAt     *time.Time `json:"returned_at"`
	ReturnCond     *string    `json:"return_condition"`
}

type issueOut struct {
	ID           uuid.UUID  `json:"id"`
	AssetID      uuid.UUID  `json:"asset_id"`
	AssetTag     string     `json:"asset_tag"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmployeeName string     `json:"employee_name"`
	Kind         string     `json:"kind"`
	Description  string     `json:"description"`
	Status       string     `json:"status"`
	Resolution   string     `json:"resolution"`
	CreatedAt    time.Time  `json:"created_at"`
	ResolvedAt   *time.Time `json:"resolved_at"`
}

type assetDetail struct {
	AssetOut
	Assignments []assignmentOut `json:"assignments"`
	Issues      []issueOut      `json:"issues"`
	History     []HistoryItem   `json:"history"`
}

// AdminGet handles GET /admin/assets/{id}.
func AdminGet(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Asset")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	a, err := GetAsset(ctx, db, p.TenantID, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d := assetDetail{AssetOut: a, Assignments: []assignmentOut{}, Issues: []issueOut{}}
	rows, err := db.QueryContext(ctx, `SELECT s.id, s.employee_id, e.first_name || ' ' || e.last_name, s.assigned_at, s.acknowledged_at, s.returned_at, s.return_condition
		FROM asset_assignments s JOIN employees e ON e.tenant_id=s.tenant_id AND e.id=s.employee_id
		WHERE s.tenant_id=$1 AND s.asset_id=$2 ORDER BY s.assigned_at DESC, s.id DESC LIMIT 20`, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for rows.Next() {
		var x assignmentOut
		if err := rows.Scan(&x.ID, &x.EmployeeID, &x.EmployeeName, &x.AssignedAt, &x.AcknowledgedAt, &x.ReturnedAt, &x.ReturnCond); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		d.Assignments = append(d.Assignments, x)
	}
	rows.Close()
	if iss, err := listIssues(ctx, db, p.TenantID, sc, "", &id, core.PageQuery{Limit: 20}); err != nil {
		return core.Fail(ctx, err)
	} else {
		d.Issues = iss
	}
	h, _, err := History(ctx, db, p.TenantID, id, core.PageQuery{Limit: 25})
	if err != nil {
		return core.Fail(ctx, err)
	}
	d.History = h
	return core.OK(ctx, d)
}

// AdminHistory handles GET /admin/assets/{id}/history.
func AdminHistory(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Asset")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := GetAsset(ctx, core.DBFor(ctx), p.TenantID, sc, id); err != nil {
		return core.Fail(ctx, err)
	}
	h, info, err := History(ctx, core.DBFor(ctx), p.TenantID, id, pq)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.PageReply(ctx, h, info)
}

// ---------- create / patch ----------

type createReq struct {
	AssetTag          string `json:"asset_tag" validate:"required,notblank,max=40"`
	Type              string `json:"type" validate:"required,oneof=laptop desktop phone tablet monitor hardware_key peripheral access_card sim other"`
	Make              string `json:"make" validate:"max=80"`
	Model             string `json:"model" validate:"max=120"`
	Serial            string `json:"serial" validate:"max=80"`
	EntityID          string `json:"entity_id" validate:"omitempty,uuid"`
	Condition         string `json:"condition" validate:"omitempty,oneof=new good fair poor damaged"`
	Location          string `json:"location" validate:"max=100"`
	Supplier          string `json:"supplier" validate:"max=120"`
	PurchaseDate      string `json:"purchase_date" validate:"max=10"`
	PurchaseCostMinor *int64 `json:"purchase_cost_minor" validate:"omitempty,min=0,max=100000000000000"`
	PurchaseCurrency  string `json:"purchase_currency" validate:"max=3"`
	WarrantyEnd       string `json:"warranty_end" validate:"max=10"`
	Notes             string `json:"notes" validate:"max=2000"`
}

// validateMoneyDates checks the money pair and the date logic shared by create, patch and import.
func validateMoneyDates(cost *int64, cur, purchase, warranty string) (*time.Time, *time.Time, error) {
	f := map[string]string{}
	if (cost == nil) != (cur == "") {
		f["purchase_cost_minor"] = "purchase_cost_minor and purchase_currency must be given together"
	}
	if cur != "" && !currencyRe.MatchString(cur) {
		f["purchase_currency"] = "must be a 3 letter ISO code such as NGN"
	}
	pd, e1 := parseDate("purchase_date", purchase)
	wd, e2 := parseDate("warranty_end", warranty)
	if e1 != nil {
		f["purchase_date"] = "must be a date like 2026-03-31"
	}
	if e2 != nil {
		f["warranty_end"] = "must be a date like 2026-03-31"
	}
	if pd != nil && wd != nil && wd.Before(*pd) {
		f["warranty_end"] = "cannot be before the purchase date"
	}
	if len(f) > 0 {
		return nil, nil, core.ErrValidation(f)
	}
	return pd, wd, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// AdminCreate handles POST /admin/assets.
func AdminCreate(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req createReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	pd, wd, err := validateMoneyDates(req.PurchaseCostMinor, req.PurchaseCurrency, req.PurchaseDate, req.WarrantyEnd)
	if err != nil {
		return core.Fail(ctx, err)
	}
	entity, err := resolveEntity(req.EntityID, p, sc)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.Condition == "" {
		req.Condition = "new"
	}
	db := core.DBFor(ctx)
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO assets (tenant_id, entity_id, asset_tag, type, make, model, serial, condition, location, supplier,
		purchase_date, purchase_cost_minor, purchase_currency, warranty_end, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
		p.TenantID, entity, strings.TrimSpace(req.AssetTag), req.Type, req.Make, req.Model, nullStr(strings.TrimSpace(req.Serial)), req.Condition, req.Location, req.Supplier,
		pd, req.PurchaseCostMinor, nullStr(req.PurchaseCurrency), wd, req.Notes, p.UserID).Scan(&id)
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("A device with this asset tag or serial already exists"))
		}
		if core.IsFKViolation(err) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"entity_id": "entity not found"}))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := recordEvent(ctx, db, p.TenantID, id, "created", nil, p.UserID, map[string]any{"asset_tag": req.AssetTag}); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "assets.asset.create", id, &entity, nil, map[string]any{"asset_tag": req.AssetTag, "type": req.Type, "entity_id": entity.String()})
	a, err := GetAsset(ctx, db, p.TenantID, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, a)
}

func resolveEntity(raw string, p *core.Principal, sc core.Scope) (uuid.UUID, error) {
	var entity uuid.UUID
	switch {
	case raw != "":
		id, err := uuid.Parse(raw)
		if err != nil {
			return uuid.Nil, core.ErrValidation(map[string]string{"entity_id": "must be an entity id"})
		}
		entity = id
	case p.EntityID != nil:
		entity = *p.EntityID
	default:
		return uuid.Nil, core.ErrValidation(map[string]string{"entity_id": "is required"})
	}
	if !sc.Allows(uuid.Nil, &entity, false) {
		return uuid.Nil, core.ErrForbidden("You cannot manage devices of this entity")
	}
	return entity, nil
}

type patchReq struct {
	Type              *string `json:"type" validate:"omitempty,oneof=laptop desktop phone tablet monitor hardware_key peripheral access_card sim other"`
	Make              *string `json:"make" validate:"omitempty,max=80"`
	Model             *string `json:"model" validate:"omitempty,max=120"`
	Serial            *string `json:"serial" validate:"omitempty,max=80"`
	EntityID          *string `json:"entity_id" validate:"omitempty,uuid"`
	Condition         *string `json:"condition" validate:"omitempty,oneof=new good fair poor damaged"`
	Location          *string `json:"location" validate:"omitempty,max=100"`
	Supplier          *string `json:"supplier" validate:"omitempty,max=120"`
	PurchaseDate      *string `json:"purchase_date" validate:"omitempty,max=10"`
	PurchaseCostMinor *int64  `json:"purchase_cost_minor" validate:"omitempty,min=0,max=100000000000000"`
	PurchaseCurrency  *string `json:"purchase_currency" validate:"omitempty,max=3"`
	WarrantyEnd       *string `json:"warranty_end" validate:"omitempty,max=10"`
	Notes             *string `json:"notes" validate:"omitempty,max=2000"`
	Version           *int    `json:"version" validate:"omitempty,min=1"`
}

func (r patchReq) changed() []string {
	var c []string
	add := func(ok bool, n string) {
		if ok {
			c = append(c, n)
		}
	}
	add(r.Type != nil, "type")
	add(r.Make != nil, "make")
	add(r.Model != nil, "model")
	add(r.Serial != nil, "serial")
	add(r.EntityID != nil, "entity_id")
	add(r.Condition != nil, "condition")
	add(r.Location != nil, "location")
	add(r.Supplier != nil, "supplier")
	add(r.PurchaseDate != nil, "purchase_date")
	add(r.PurchaseCostMinor != nil, "purchase_cost_minor")
	add(r.PurchaseCurrency != nil, "purchase_currency")
	add(r.WarrantyEnd != nil, "warranty_end")
	add(r.Notes != nil, "notes")
	return c
}

func deref(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// AdminPatch handles PATCH /admin/assets/{id}. Status and assignment change only through the action endpoints.
func AdminPatch(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Asset")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req patchReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	changed := req.changed()
	if len(changed) == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"body": "no changes given"}))
	}
	if (req.PurchaseCostMinor == nil) != (req.PurchaseCurrency == nil) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"purchase_cost_minor": "purchase_cost_minor and purchase_currency must be given together"}))
	}
	var cur string
	if req.PurchaseCurrency != nil {
		cur = *req.PurchaseCurrency
	}
	pdS, wdS := "", ""
	if req.PurchaseDate != nil {
		pdS = *req.PurchaseDate
	}
	if req.WarrantyEnd != nil {
		wdS = *req.WarrantyEnd
	}
	if _, _, err := validateMoneyDates(req.PurchaseCostMinor, cur, pdS, wdS); err != nil {
		return core.Fail(ctx, err)
	}
	if req.PurchaseCurrency != nil && *req.PurchaseCurrency == "" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"purchase_currency": "must be a 3 letter ISO code such as NGN"}))
	}
	var newEntity any
	if req.EntityID != nil {
		eid, e := uuid.Parse(*req.EntityID)
		if e != nil || !sc.Allows(uuid.Nil, &eid, false) {
			return core.Fail(ctx, core.ErrForbidden("You cannot manage devices of this entity"))
		}
		newEntity = eid
	}
	db := core.DBFor(ctx)
	h, err := lockAsset(ctx, db, p.TenantID, id, &sc)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if h.Status == StRetired {
		return core.Fail(ctx, core.ErrConflict("A retired device cannot be edited"))
	}
	var ver any
	if req.Version != nil {
		ver = *req.Version
	}
	var pd, wd any
	if req.PurchaseDate != nil {
		pd = nullStr(*req.PurchaseDate)
	}
	if req.WarrantyEnd != nil {
		wd = nullStr(*req.WarrantyEnd)
	}
	res, err := db.ExecContext(ctx, `UPDATE assets SET
		type = coalesce($3, type), make = coalesce($4, make), model = coalesce($5, model),
		serial = CASE WHEN $6::text IS NULL THEN serial WHEN $6::text = '' THEN NULL ELSE $6::text END,
		entity_id = coalesce($7::uuid, entity_id), condition = coalesce($8, condition), location = coalesce($9, location), supplier = coalesce($10, supplier),
		purchase_date = CASE WHEN $11::text IS NULL AND NOT $17::boolean THEN purchase_date ELSE $11::date END,
		purchase_cost_minor = coalesce($12, purchase_cost_minor), purchase_currency = coalesce($13, purchase_currency),
		warranty_end = CASE WHEN $14::text IS NULL AND NOT $18::boolean THEN warranty_end ELSE $14::date END,
		notes = coalesce($15, notes), version = version + 1, updated_at = now()
		WHERE tenant_id=$1 AND id=$2 AND ($16::int IS NULL OR version = $16::int)`,
		p.TenantID, id, deref(req.Type), deref(req.Make), deref(req.Model), deref(req.Serial), newEntity, deref(req.Condition), deref(req.Location), deref(req.Supplier),
		pd, req.PurchaseCostMinor, deref(req.PurchaseCurrency), wd, deref(req.Notes), ver, req.PurchaseDate != nil, req.WarrantyEnd != nil)
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("A device with this serial already exists"))
		}
		if core.IsFKViolation(err) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"entity_id": "entity not found"}))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrConflict("The device was changed by someone else, reload and retry"))
	}
	if err := recordEvent(ctx, db, p.TenantID, id, "updated", nil, p.UserID, map[string]any{"fields": changed}); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "assets.asset.update", id, &h.EntityID, nil, map[string]any{"fields": changed})
	a, err := GetAsset(ctx, db, p.TenantID, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, a)
}

// ---------- state actions ----------

type assignReq struct {
	EmployeeID string `json:"employee_id" validate:"required,uuid"`
	Notes      string `json:"notes" validate:"max=500"`
}

// AdminAssign handles POST /admin/assets/{id}/assign.
func AdminAssign(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Asset")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req assignReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	emp, _ := uuid.Parse(req.EmployeeID)
	db := core.DBFor(ctx)
	if err := Assign(ctx, db, p.TenantID, &sc, p.UserID, id, emp, req.Notes); err != nil {
		return core.Fail(ctx, err)
	}
	return respondAsset(ctx, db, p.TenantID, sc, id, http.StatusOK)
}

type returnReq struct {
	Condition string `json:"condition" validate:"omitempty,oneof=new good fair poor damaged"`
	Notes     string `json:"notes" validate:"max=500"`
	ToRepair  bool   `json:"to_repair"`
}

// AdminReturn handles POST /admin/assets/{id}/return.
func AdminReturn(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Asset")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req returnReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	if err := Return(ctx, db, p.TenantID, &sc, p.UserID, id, ReturnOpts{Condition: req.Condition, Notes: req.Notes, ToRepair: req.ToRepair}); err != nil {
		return core.Fail(ctx, err)
	}
	return respondAsset(ctx, db, p.TenantID, sc, id, http.StatusOK)
}

type reasonReq struct {
	Reason string `json:"reason" validate:"max=500"`
	Notes  string `json:"notes" validate:"max=500"`
}

func respondAsset(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, sc core.Scope, id uuid.UUID, status int) contractshttp.Response {
	a, err := GetAsset(ctx, db, tenant, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.JSON(ctx, status, map[string]any{"data": a})
}

// action wires a simple state action handler.
func action(do func(ctx contractshttp.Context, db core.DBTX, p *core.Principal, sc core.Scope, id uuid.UUID, r reasonReq) error) func(contractshttp.Context) contractshttp.Response {
	return func(ctx contractshttp.Context) contractshttp.Response {
		p, sc, err := adminScope(ctx)
		if err != nil {
			return core.Fail(ctx, err)
		}
		id, err := routeID(ctx, "Asset")
		if err != nil {
			return core.Fail(ctx, err)
		}
		var req reasonReq
		if err := bindOptional(ctx, &req); err != nil {
			return core.Fail(ctx, err)
		}
		db := core.DBFor(ctx)
		if err := do(ctx, db, p, sc, id, req); err != nil {
			return core.Fail(ctx, err)
		}
		return respondAsset(ctx, db, p.TenantID, sc, id, http.StatusOK)
	}
}

// AdminRetire handles POST /admin/assets/{id}/retire.
var AdminRetire = action(func(ctx contractshttp.Context, db core.DBTX, p *core.Principal, sc core.Scope, id uuid.UUID, r reasonReq) error {
	reason := strings.TrimSpace(r.Reason)
	if reason == "" {
		reason = "Retired from the register"
	}
	return Retire(ctx, db, p.TenantID, &sc, p.UserID, id, reason)
})

// AdminRepair handles POST /admin/assets/{id}/repair.
var AdminRepair = action(func(ctx contractshttp.Context, db core.DBTX, p *core.Principal, sc core.Scope, id uuid.UUID, r reasonReq) error {
	return SendToRepair(ctx, db, p.TenantID, &sc, p.UserID, id, r.Notes)
})

// AdminRestore handles POST /admin/assets/{id}/restore.
var AdminRestore = action(func(ctx contractshttp.Context, db core.DBTX, p *core.Principal, sc core.Scope, id uuid.UUID, r reasonReq) error {
	return Restore(ctx, db, p.TenantID, &sc, p.UserID, id, r.Notes)
})

// AdminLost handles POST /admin/assets/{id}/lost.
var AdminLost = action(func(ctx contractshttp.Context, db core.DBTX, p *core.Principal, sc core.Scope, id uuid.UUID, r reasonReq) error {
	return MarkLost(ctx, db, p.TenantID, &sc, p.UserID, id, r.Notes)
})

// AdminUnreturned handles GET /admin/assets/unreturned.
func AdminUnreturned(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out, info, err := Unreturned(ctx, core.DBFor(ctx), p.TenantID, sc, pq)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.PageReply(ctx, out, info)
}
