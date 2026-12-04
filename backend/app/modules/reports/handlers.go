package reports

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

func routeUUID(ctx contractshttp.Context, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound("Report")
	}
	return id, nil
}

// reservedQuery are the paging and sorting keys of the data endpoint (everything else is a parameter).
var reservedQuery = map[string]bool{"page": true, "limit": true, "sort": true, "cursor": true, "totals": true}

func queryParams(ctx contractshttp.Context) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range ctx.Request().Origin().URL.Query() {
		if reservedQuery[k] {
			continue
		}
		if len(v) != 1 {
			return nil, core.ErrValidation(map[string]string{k: "must be given once"})
		}
		out[k] = v[0]
	}
	return out, nil
}

func parseSort(s string) (string, bool) {
	if strings.HasPrefix(s, "-") {
		return s[1:], true
	}
	return s, false
}

func toObjects(cols []Column, rows [][]any) []map[string]any {
	out := make([]map[string]any, len(rows))
	for i, r := range rows {
		m := make(map[string]any, len(cols))
		for j, c := range cols {
			m[c.Key] = r[j]
		}
		out[i] = m
	}
	return out
}

func displayParams(params map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range params {
		switch t := v.(type) {
		case time.Time:
			if t.Day() == 1 && (k == "from_month" || k == "to_month") {
				out[k] = t.Format("2006-01")
			} else {
				out[k] = t.Format("2006-01-02")
			}
		default:
			out[k] = v
		}
	}
	return out
}

// ---------------------------------------------------------------------------------------------
// Library
// ---------------------------------------------------------------------------------------------

type libItem struct {
	ID          string     `json:"id"`
	Key         string     `json:"key"`
	Name        string     `json:"name"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Category    string     `json:"category"`
	Module      string     `json:"module"`
	Permission  string     `json:"permission"`
	Kind        string     `json:"kind"`
	Owner       string     `json:"owner"`
	Sensitive   bool       `json:"sensitive"`
	LastRunAt   *time.Time `json:"last_run_at"`
	Formats     []string   `json:"formats"`
	Params      []Param    `json:"params"`
	Columns     []colView  `json:"columns"`
	Dataset     string     `json:"dataset,omitempty"`
	Shared      bool       `json:"shared,omitempty"`
}

var exportFormats = []string{"csv", "xlsx"}

// Library handles GET /admin/reports/library: the reports the caller may run plus their saved ones.
func Library(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db, tenant := core.DBFor(ctx), p.TenantID
	last := map[string]time.Time{}
	rows, err := db.QueryContext(ctx, `SELECT coalesce(report_key, definition_id::text), max(created_at) FROM report_runs
		WHERE tenant_id = $1 AND user_id = $2 AND (report_key IS NOT NULL OR definition_id IS NOT NULL) GROUP BY 1`, tenant, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for rows.Next() {
		var k string
		var t time.Time
		if err := rows.Scan(&k, &t); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		last[k] = t
	}
	rows.Close()
	items := []libItem{}
	for _, r := range sortedCatalogue() {
		if !r.allowed(p) {
			continue
		}
		it := libItem{ID: r.Key, Key: r.Key, Name: r.Title, Title: r.Title, Description: r.Description, Category: r.Category, Module: r.Module,
			Permission: r.Perm, Kind: "system", Owner: "Happy People", Sensitive: r.Pay, Formats: exportFormats, Params: r.Params, Columns: viewColumns(r.visibleCols(p))}
		if t, ok := last[r.Key]; ok {
			t := t
			it.LastRunAt = &t
		}
		items = append(items, it)
	}
	drows, err := db.QueryContext(ctx, defSelect+` WHERE d.tenant_id = $1 AND (d.owner_user_id = $2 OR d.shared) ORDER BY d.name, d.id LIMIT 200`, tenant, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var defs []*definitionRow
	for drows.Next() {
		d, err := scanDef(drows, p.UserID)
		if err != nil {
			drows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		defs = append(defs, d)
	}
	drows.Close()
	for _, d := range defs {
		ds, ok := datasets[d.Dataset]
		if !ok || !ds.allowed(p) {
			continue
		}
		it := libItem{ID: d.ID.String(), Key: d.ID.String(), Name: d.Name, Title: d.Name, Description: d.Description, Category: "Saved reports", Module: ds.ID,
			Permission: ds.Perm, Kind: "saved", Owner: d.Owner, Dataset: d.Dataset, Shared: d.Shared, Formats: exportFormats, Params: []Param{}, Columns: []colView{}}
		for _, c := range ds.Cols {
			if c.Perm == payPerm {
				it.Sensitive = true
			}
		}
		if t, ok := last[d.ID.String()]; ok {
			t := t
			it.LastRunAt = &t
		}
		items = append(items, it)
	}
	return core.PageReply(ctx, items, core.PageInfo{Limit: len(items)})
}

// LibraryItem handles GET /admin/reports/library/{key}: parameters and columns of one report.
func LibraryItem(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	r, ok := lookup(ctx.Request().Route("key"))
	if !ok || !r.allowed(p) {
		return core.Fail(ctx, errNoReport)
	}
	return core.OK(ctx, libItem{ID: r.Key, Key: r.Key, Name: r.Title, Title: r.Title, Description: r.Description, Category: r.Category, Module: r.Module,
		Permission: r.Perm, Kind: "system", Owner: "Happy People", Sensitive: r.Pay, Formats: exportFormats, Params: r.Params, Columns: viewColumns(r.visibleCols(p))})
}

// ReportData handles GET /admin/reports/library/{key}/data?<params>&page=&limit=&sort=: one page of rows.
func ReportData(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pq.Cursor != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is not supported here, use page"}))
	}
	raw, err := queryParams(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db, tenant := &countingDB{DBTX: core.DBFor(ctx)}, p.TenantID
	pr, err := resolveTarget(ctx, db, p, tenant, target{Key: ctx.Request().Route("key")}, raw)
	if err != nil {
		return core.Fail(ctx, err)
	}
	sk, desc := parseSort(ctx.Request().Query("sort"))
	var rows [][]any
	out, err := pr.exec(ctx, db, p, runReq{tenant: tenant, p: p, params: pr.params, sortKey: sk, sortDesc: desc, limit: pq.Limit, offset: pq.Offset, total: pq.Offset == 0 || ctx.Request().Query("totals") == "true"}, func(r []any) error {
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pr.sensitive {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.view", ObjectType: "report", ObjectID: pr.key, Sensitive: true,
			After: map[string]any{"rows": len(rows), "params": displayParams(pr.params)}})
	}
	info := core.PageInfo{Limit: pq.Limit, Page: max(pq.Page, 1)}
	if pq.Offset == 0 || out.Total > 0 {
		info.Total = core.Total(out.Total)
	}
	body := map[string]any{
		"data": toObjects(out.Cols, rows), "columns": viewColumns(out.Cols), "page": info, "totals": out.Totals,
		"report": map[string]any{"key": pr.key, "title": pr.name}, "params": displayParams(pr.params),
	}
	return withCount(core.Raw(ctx, 200, body), db)
}

// ---------------------------------------------------------------------------------------------
// Run, runs, download
// ---------------------------------------------------------------------------------------------

type runBody struct {
	ReportID     string         `json:"report_id" validate:"max=80"`
	Key          string         `json:"key" validate:"max=80"`
	DefinitionID string         `json:"definition_id" validate:"max=40"`
	Definition   *Definition    `json:"definition"`
	Params       map[string]any `json:"params" validate:"max=20"`
	Format       string         `json:"format" validate:"omitempty,oneof=csv xlsx pdf"`
}

func (b runBody) target() (target, error) {
	id := b.ReportID
	if id == "" {
		id = b.Key
	}
	n := 0
	var t target
	if id != "" {
		n++
		if uuidRe.MatchString(id) {
			u, err := uuid.Parse(id)
			if err != nil {
				return t, core.ErrValidation(map[string]string{"report_id": "is invalid"})
			}
			t.DefinitionID = &u
		} else {
			t.Key = id
		}
	}
	if b.DefinitionID != "" {
		n++
		u, err := uuid.Parse(b.DefinitionID)
		if err != nil {
			return t, core.ErrValidation(map[string]string{"definition_id": "is invalid"})
		}
		t.DefinitionID = &u
	}
	if b.Definition != nil {
		n++
		t.Inline = b.Definition
	}
	if n != 1 {
		return t, core.ErrValidation(map[string]string{"report_id": "give exactly one of report_id, definition_id or definition"})
	}
	return t, nil
}

func runView(r *runRecord, actor string, preview []map[string]any) map[string]any {
	m := map[string]any{
		"id": r.ID, "report_id": r.ReportID, "report_name": r.Name, "name": r.Name, "actor": actor, "at": r.CreatedAt, "created_at": r.CreatedAt,
		"format": r.Format, "status": r.Status, "row_count": r.RowCount, "rows": r.RowCount, "truncated": r.Truncated, "sensitive": r.Sensitive,
		"source": r.Source, "size_bytes": r.SizeBytes, "sha256": r.SHA256, "formats": exportFormats,
		"download_url": "/api/v1/admin/reports/runs/" + r.ID.String() + "/download",
	}
	if r.Error != "" {
		m["error"] = r.Error
	}
	if preview != nil {
		m["preview"] = preview
	}
	return m
}

// Run handles POST /admin/reports/run: executes the report now, stores the run and its file.
func Run(ctx contractshttp.Context) contractshttp.Response {
	var req runBody
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Format == "pdf" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"format": "PDF export is not available, use csv or xlsx"}))
	}
	format := req.Format
	if format == "" {
		format = "csv"
	}
	t, err := req.target()
	if err != nil {
		return core.Fail(ctx, err)
	}
	raw, err := rawParams(req.Params)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db, tenant := core.DBFor(ctx), p.TenantID
	pr, err := resolveTarget(ctx, db, p, tenant, t, raw)
	if err != nil {
		return core.Fail(ctx, err)
	}
	rec, preview, out, err := storeRun(ctx, db, p, tenant, pr, format, "manual", nil)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.run", ObjectType: "report", ObjectID: pr.key, Sensitive: pr.sensitive,
		After: map[string]any{"run_id": rec.ID.String(), "name": pr.name, "rows": rec.RowCount, "truncated": rec.Truncated, "format": format, "params": displayParams(pr.params)}})
	return core.Created(ctx, runView(rec, p.Name, toObjects(out.Cols, preview)))
}

// Runs handles GET /admin/reports/runs: the caller's own recent runs, newest first.
func Runs(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	args := []any{p.TenantID, p.UserID}
	cur := ""
	if len(pq.Cursor) == 2 {
		t, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, t, id)
		cur = ` AND (created_at, id) < ($3, $4)`
	} else if pq.Cursor != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	args = append(args, pq.Limit+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT id, coalesce(report_key, definition_id::text, ''), name, format, status, row_count, truncated, sensitive, source, size_bytes, sha256, error, created_at
		FROM report_runs WHERE tenant_id = $1 AND user_id = $2`+cur+fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	var recs []*runRecord
	for rows.Next() {
		var r runRecord
		if err := rows.Scan(&r.ID, &r.ReportID, &r.Name, &r.Format, &r.Status, &r.RowCount, &r.Truncated, &r.Sensitive, &r.Source, &r.SizeBytes, &r.SHA256, &r.Error, &r.CreatedAt); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		recs = append(recs, &r)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(recs) > pq.Limit {
		recs = recs[:pq.Limit]
		last := recs[len(recs)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	out := make([]map[string]any, len(recs))
	for i, r := range recs {
		out[i] = runView(r, p.Name, nil)
	}
	return core.PageReply(ctx, out, info)
}

// RunGet handles GET /admin/reports/runs/{id}.
func RunGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	rec, _, _, err := loadRun(ctx, core.DBFor(ctx), p, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, runView(rec, p.Name, nil))
}

// RunDownload handles GET /admin/reports/runs/{id}/download?format=csv|xlsx. Only the person who ran
// the report can download it, and only while they still hold the permission the report needs.
func RunDownload(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	rec, cols, perm, err := loadRun(ctx, db, p, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if perm != "" && !p.Has(perm) || !p.Has("reports:read") || rec.Sensitive && !p.Has(payPerm) {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.download", ObjectType: "report_run", ObjectID: id.String(), Result: core.ResultDenied, Sensitive: rec.Sensitive})
		return core.Fail(ctx, core.ErrForbidden("You no longer have permission to download this report"))
	}
	format := ctx.Request().Query("format", rec.Format)
	if format == "pdf" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"format": "PDF export is not available, use csv or xlsx"}))
	}
	body, ctype, err := renderRun(ctx, db, p.TenantID, rec, cols, format)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.download", ObjectType: "report_run", ObjectID: id.String(), Sensitive: rec.Sensitive,
		After: map[string]any{"report": rec.ReportID, "format": format, "rows": rec.RowCount, "sha256": rec.SHA256}})
	name := fmt.Sprintf("%s-%s.%s", fileSlug(rec.Name), rec.CreatedAt.UTC().Format("20060102"), format)
	return core.Bytes(ctx, 200, ctype, body).
		Header("Content-Disposition", `attachment; filename="`+name+`"`).Header("Cache-Control", "no-store").Header("X-Content-Type-Options", "nosniff")
}

// ---------------------------------------------------------------------------------------------
// Datasets, preview, definitions
// ---------------------------------------------------------------------------------------------

// Datasets handles GET /admin/reports/datasets.
func Datasets(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	type opView struct {
		ID    string    `json:"id"`
		Label string    `json:"label"`
		Cols  []colView `json:"columns"`
		Ops   []string  `json:"filter_ops"`
	}
	out := []opView{}
	for _, d := range sortedDatasets() {
		if !d.allowed(p) {
			continue
		}
		out = append(out, opView{ID: d.ID, Label: d.Label, Cols: viewColumns(visible(d.Cols, p)), Ops: []string{"eq", "neq", "contains", "gt", "gte", "lt", "lte", "in", "is_null", "not_null"}})
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: len(out)})
}

type previewBody struct {
	Definition Definition `json:"definition" validate:"required"`
}

// Preview handles POST /admin/reports/preview: the first 50 rows of a builder definition.
func Preview(ctx contractshttp.Context) contractshttp.Response {
	var req previewBody
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	pr, err := resolveInline(p, p.TenantID, req.Definition)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var rows [][]any
	out, err := pr.exec(ctx, db, p, runReq{tenant: p.TenantID, p: p, params: pr.params, limit: 50, total: true}, func(r []any) error {
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pr.sensitive {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.preview", ObjectType: "dataset", ObjectID: req.Definition.Dataset, Sensitive: true, After: map[string]any{"rows": len(rows)}})
	}
	return core.Raw(ctx, 200, map[string]any{"columns": viewColumns(out.Cols), "rows": toObjects(out.Cols, rows), "total": out.Total, "totals": out.Totals})
}

type definitionBody struct {
	Name        string     `json:"name" validate:"required,notblank,max=120"`
	Description string     `json:"description" validate:"max=500"`
	Definition  Definition `json:"definition" validate:"required"`
	Shared      bool       `json:"shared"`
}

type definitionPatch struct {
	Name        *string     `json:"name" validate:"omitempty,notblank,max=120"`
	Description *string     `json:"description" validate:"omitempty,max=500"`
	Definition  *Definition `json:"definition"`
	Shared      *bool       `json:"shared"`
}

func validateDefinition(p *core.Principal, def Definition) error {
	_, err := resolveInline(p, p.TenantID, def)
	return err
}

// DefinitionsList handles GET /admin/reports/definitions.
func DefinitionsList(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	rows, err := core.DBFor(ctx).QueryContext(ctx, defSelect+` WHERE d.tenant_id = $1 AND (d.owner_user_id = $2 OR d.shared) ORDER BY d.name, d.id LIMIT 200`, p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []*definitionRow{}
	for rows.Next() {
		d, err := scanDef(rows, p.UserID)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if ds, ok := datasets[d.Dataset]; ok && ds.allowed(p) {
			out = append(out, d)
		}
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: len(out)})
}

// DefinitionGet handles GET /admin/reports/definitions/{id}.
func DefinitionGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	d, err := loadDefinition(ctx, core.DBFor(ctx), p, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// DefinitionCreate handles POST /admin/reports/definitions.
func DefinitionCreate(ctx contractshttp.Context) contractshttp.Response {
	var req definitionBody
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	if err := validateDefinition(p, req.Definition); err != nil {
		return core.Fail(ctx, err)
	}
	b, _ := json.Marshal(req.Definition)
	id := core.NewID()
	_, err := core.DBFor(ctx).ExecContext(ctx, `INSERT INTO report_definitions (id, tenant_id, owner_user_id, name, description, dataset, definition, shared)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8)`, id, p.TenantID, p.UserID, strings.TrimSpace(req.Name), req.Description, req.Definition.Dataset, string(b), req.Shared)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("You already have a report with that name"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.definition.create", ObjectType: "report_definition", ObjectID: id.String(),
		After: map[string]any{"name": req.Name, "dataset": req.Definition.Dataset, "shared": req.Shared}})
	d, err := loadDefinition(ctx, core.DBFor(ctx), p, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, d)
}

// DefinitionPatch handles PATCH /admin/reports/definitions/{id} (owner only).
func DefinitionPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req definitionPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	cur, err := loadDefinition(ctx, db, p, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !cur.Mine {
		return core.Fail(ctx, core.ErrForbidden("Only the owner can change a shared report"))
	}
	name, desc, shared, def := cur.Name, cur.Description, cur.Shared, cur.Definition
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		desc = *req.Description
	}
	if req.Shared != nil {
		shared = *req.Shared
	}
	if req.Definition != nil {
		if err := validateDefinition(p, *req.Definition); err != nil {
			return core.Fail(ctx, err)
		}
		def = *req.Definition
	}
	b, _ := json.Marshal(def)
	_, err = db.ExecContext(ctx, `UPDATE report_definitions SET name=$3, description=$4, dataset=$5, definition=$6::jsonb, shared=$7, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, name, desc, def.Dataset, string(b), shared)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("You already have a report with that name"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.definition.update", ObjectType: "report_definition", ObjectID: id.String(),
		Before: map[string]any{"name": cur.Name, "shared": cur.Shared}, After: map[string]any{"name": name, "shared": shared}})
	d, err := loadDefinition(ctx, db, p, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// DefinitionDelete handles DELETE /admin/reports/definitions/{id} (owner only).
func DefinitionDelete(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	cur, err := loadDefinition(ctx, db, p, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !cur.Mine {
		return core.Fail(ctx, core.ErrForbidden("Only the owner can delete a shared report"))
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM report_definitions WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.definition.delete", ObjectType: "report_definition", ObjectID: id.String(), Before: map[string]any{"name": cur.Name}})
	return core.NoContent(ctx)
}
