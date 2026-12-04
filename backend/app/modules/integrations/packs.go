package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

var itemKinds = map[string]bool{"group": true, "license": true, "role": true, "team": true, "org_role": true, "channel": true, "project": true}

type packAppOut struct {
	Provider         string                 `json:"provider"`
	Name             string                 `json:"name"`
	Grants           string                 `json:"grants"`
	Items            []providers.AccessItem `json:"items"`
	ApprovalRequired bool                   `json:"approval_required"`
}

type packOut struct {
	ID          uuid.UUID    `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Department  string       `json:"department"`
	Entity      string       `json:"entity"`
	Grade       string       `json:"grade"`
	Role        string       `json:"role"`
	AutoAssign  bool         `json:"auto_assign"`
	Baseline    bool         `json:"baseline"`
	Active      bool         `json:"active"`
	PeopleCount int          `json:"people_count"`
	Apps        []packAppOut `json:"apps"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

type itemIn struct {
	Kind string `json:"kind" validate:"omitempty,oneof=group license role team org_role channel project"`
	Ref  string `json:"ref" validate:"required,notblank,max=200"`
	Name string `json:"name" validate:"max=200"`
}

type packAppIn struct {
	Provider         string   `json:"provider" validate:"required,oneof=google_workspace slack jira github gitlab zoho_books microsoft_365 notion figma zoom aws_iam"`
	Grants           string   `json:"grants" validate:"max=1000"`
	Items            []itemIn `json:"items" validate:"max=50,dive"`
	ApprovalRequired bool     `json:"approval_required"`
}

type packReq struct {
	Name        string      `json:"name" validate:"required,notblank,max=120"`
	Description string      `json:"description" validate:"max=500"`
	Department  string      `json:"department" validate:"max=120"`
	Entity      string      `json:"entity" validate:"max=120"`
	Grade       string      `json:"grade" validate:"max=120"`
	Role        string      `json:"role" validate:"max=120"`
	AutoAssign  *bool       `json:"auto_assign"`
	Baseline    *bool       `json:"baseline"`
	Active      *bool       `json:"active"`
	Apps        []packAppIn `json:"apps" validate:"max=20,dive"`
}

type packPatch struct {
	Name        *string      `json:"name" validate:"omitempty,notblank,max=120"`
	Description *string      `json:"description" validate:"omitempty,max=500"`
	Department  *string      `json:"department" validate:"omitempty,max=120"`
	Entity      *string      `json:"entity" validate:"omitempty,max=120"`
	Grade       *string      `json:"grade" validate:"omitempty,max=120"`
	Role        *string      `json:"role" validate:"omitempty,max=120"`
	AutoAssign  *bool        `json:"auto_assign"`
	Baseline    *bool        `json:"baseline"`
	Active      *bool        `json:"active"`
	Apps        *[]packAppIn `json:"apps" validate:"omitempty,max=20,dive"`
}

// itemsFrom converts the editor input (free text grants and/or explicit items) into access items.
func itemsFrom(d *providerDef, in packAppIn) ([]providers.AccessItem, string) {
	var out []providers.AccessItem
	seen := map[string]bool{}
	add := func(it providers.AccessItem) {
		if !seen[it.Key()] {
			seen[it.Key()] = true
			out = append(out, it)
		}
	}
	for _, it := range in.Items {
		kind := it.Kind
		if kind == "" {
			kind = d.DefaultKind
		}
		ref := strings.TrimSpace(it.Ref)
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = ref
		}
		add(providers.AccessItem{Kind: kind, Ref: ref, Name: name})
	}
	for _, tok := range strings.FieldsFunc(in.Grants, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		kind, ref := d.DefaultKind, tok
		if i := strings.IndexByte(tok, ':'); i > 0 && itemKinds[strings.ToLower(tok[:i])] {
			kind, ref = strings.ToLower(tok[:i]), strings.TrimSpace(tok[i+1:])
		}
		if ref == "" || len(ref) > 200 {
			continue
		}
		add(providers.AccessItem{Kind: kind, Ref: ref, Name: ref})
	}
	if len(out) > 50 {
		out = out[:50]
	}
	return out, grantsText(out)
}

func grantsText(items []providers.AccessItem) string {
	names := make([]string, 0, len(items))
	for _, it := range items {
		n := it.Name
		if n == "" {
			n = it.Ref
		}
		names = append(names, n)
	}
	return strings.Join(names, ", ")
}

func validateApps(apps []packAppIn) map[string]string {
	bad := map[string]string{}
	seen := map[string]bool{}
	for i, a := range apps {
		if seen[a.Provider] {
			bad["apps."+a.Provider] = "is listed more than once"
		}
		seen[a.Provider] = true
		_ = i
	}
	return bad
}

const packCols = `p.id, p.name, p.description, p.department, p.entity, p.grade, p.role_key, p.auto_assign, p.baseline, p.active, p.created_at, p.updated_at`

func scanPack(r rowScanner) (packOut, error) {
	var p packOut
	err := r.Scan(&p.ID, &p.Name, &p.Description, &p.Department, &p.Entity, &p.Grade, &p.Role, &p.AutoAssign, &p.Baseline, &p.Active, &p.CreatedAt, &p.UpdatedAt)
	p.Apps = []packAppOut{}
	return p, err
}

// fillPackExtras loads apps and people counts for a set of packs with two queries.
func fillPackExtras(ctx context.Context, db core.DBTX, tenantID uuid.UUID, packs []packOut) error {
	if len(packs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(packs))
	idx := map[uuid.UUID]int{}
	for i, p := range packs {
		ids[i] = p.ID
		idx[p.ID] = i
	}
	rows, err := db.QueryContext(ctx, `SELECT pack_id, provider, items, approval_required FROM integration_pack_apps WHERE tenant_id=$1 AND pack_id = ANY($2) ORDER BY provider`, tenantID, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid uuid.UUID
		var prov string
		var raw []byte
		var appr bool
		if err := rows.Scan(&pid, &prov, &raw, &appr); err != nil {
			rows.Close()
			return err
		}
		var items []providers.AccessItem
		_ = json.Unmarshal(raw, &items)
		if items == nil {
			items = []providers.AccessItem{}
		}
		name := prov
		if d, ok := lookupProvider(prov); ok {
			name = d.Name
		}
		i := idx[pid]
		packs[i].Apps = append(packs[i].Apps, packAppOut{Provider: prov, Name: name, Grants: grantsText(items), Items: items, ApprovalRequired: appr})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	crow, err := db.QueryContext(ctx, `SELECT p.id, (SELECT count(*) FROM employees e
			JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
			LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id
			WHERE e.tenant_id=p.tenant_id AND e.status <> 'terminated'
			  AND (p.department='' OR EXISTS (SELECT 1 FROM departments d WHERE d.tenant_id=e.tenant_id AND d.id IN (SELECT department_ancestors(e.department_id))
			        AND lower(p.department) IN (lower(d.name), lower(d.code))))
			  AND (p.entity='' OR lower(p.entity) IN (lower(en.name), lower(en.code)))
			  AND (p.grade='' OR lower(p.grade) IN (lower(coalesce(g.name,'')), lower(coalesce(g.code,''))))
			  AND (p.role_key='' OR position(lower(p.role_key) in lower(e.job_title)) > 0))
		FROM integration_access_packs p WHERE p.tenant_id=$1 AND p.id = ANY($2)`, tenantID, ids)
	if err != nil {
		return err
	}
	defer crow.Close()
	for crow.Next() {
		var pid uuid.UUID
		var n int
		if err := crow.Scan(&pid, &n); err != nil {
			return err
		}
		packs[idx[pid]].PeopleCount = n
	}
	return crow.Err()
}

// ListPacks handles GET /admin/integrations/access-packs?q=&page=&limit=.
func ListPacks(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	q := strings.TrimSpace(ctx.Request().Query("q"))
	args := []any{tenantID}
	where := ``
	if q != "" {
		args = append(args, "%"+escapeLike(q)+"%")
		where = ` AND (p.name ILIKE $2 ESCAPE '\' OR p.department ILIKE $2 ESCAPE '\' OR p.entity ILIKE $2 ESCAPE '\')`
	}
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM integration_access_packs p WHERE p.tenant_id=$1`+where, args...).Scan(&total); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	args = append(args, pq.Limit, pq.Offset)
	rows, err := db.QueryContext(ctx, `SELECT `+packCols+` FROM integration_access_packs p WHERE p.tenant_id=$1`+where+
		` ORDER BY p.baseline DESC, lower(p.name), p.id LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	packs := []packOut{}
	for rows.Next() {
		p, err := scanPack(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		packs = append(packs, p)
	}
	rows.Close()
	if err := fillPackExtras(ctx, db, tenantID, packs); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	page := pq.Page
	if page == 0 {
		page = 1
	}
	return core.PageReply(ctx, packs, core.PageInfo{Limit: pq.Limit, Total: core.Total(total), Page: page})
}

func loadPack(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID) (*packOut, error) {
	p, err := scanPack(db.QueryRowContext(ctx, `SELECT `+packCols+` FROM integration_access_packs p WHERE p.tenant_id=$1 AND p.id=$2`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Access pack")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	ps := []packOut{p}
	if err := fillPackExtras(ctx, db, tenantID, ps); err != nil {
		return nil, core.ErrInternal(err)
	}
	return &ps[0], nil
}

// GetPack handles GET /admin/integrations/access-packs/{id}.
func GetPack(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Access pack")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, err := loadPack(ctx, core.DBFor(ctx), core.TenantID(ctx), id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, p)
}

func replaceApps(ctx context.Context, db core.DBTX, tenantID, packID uuid.UUID, apps []packAppIn) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM integration_pack_apps WHERE tenant_id=$1 AND pack_id=$2`, tenantID, packID); err != nil {
		return err
	}
	for _, a := range apps {
		d, _ := lookupProvider(a.Provider)
		items, _ := itemsFrom(d, a)
		raw, _ := json.Marshal(items)
		if _, err := db.ExecContext(ctx, `INSERT INTO integration_pack_apps (tenant_id, pack_id, provider, items, approval_required) VALUES ($1,$2,$3,$4,$5)`,
			tenantID, packID, a.Provider, raw, a.ApprovalRequired); err != nil {
			return err
		}
	}
	return nil
}

func packRuleConflict(baseline bool, dep, ent, grade, role string) map[string]string {
	if baseline && (dep != "" || ent != "" || grade != "" || role != "") {
		return map[string]string{"baseline": "a baseline pack applies to everyone and cannot have department, entity, grade or role rules"}
	}
	return nil
}

// CreatePack handles POST /admin/integrations/access-packs.
func CreatePack(ctx contractshttp.Context) contractshttp.Response {
	var req packReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if bad := validateApps(req.Apps); len(bad) > 0 {
		return core.Fail(ctx, core.ErrValidation(bad))
	}
	baseline := req.Baseline != nil && *req.Baseline
	dep, ent, grade, role := strings.TrimSpace(req.Department), strings.TrimSpace(req.Entity), strings.TrimSpace(req.Grade), strings.TrimSpace(req.Role)
	if bad := packRuleConflict(baseline, dep, ent, grade, role); bad != nil {
		return core.Fail(ctx, core.ErrValidation(bad))
	}
	auto := req.AutoAssign == nil || *req.AutoAssign
	active := req.Active == nil || *req.Active
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	if baseline {
		if _, err := db.ExecContext(ctx, `UPDATE integration_access_packs SET baseline=false, updated_at=now() WHERE tenant_id=$1 AND baseline`, tenantID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO integration_access_packs (tenant_id, name, description, department, entity, grade, role_key, auto_assign, baseline, active, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, tenantID, strings.TrimSpace(req.Name), req.Description, dep, ent, grade, role, auto, baseline, active, core.PrincipalFrom(ctx).UserID).Scan(&id)
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("An access pack with this name already exists"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := replaceApps(ctx, db, tenantID, id, req.Apps); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	p, err := loadPack(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.pack.create", ObjectType: "access_pack", ObjectID: id.String(), After: packAudit(p)})
	return core.Created(ctx, p)
}

func packAudit(p *packOut) map[string]any {
	apps := make([]string, 0, len(p.Apps))
	for _, a := range p.Apps {
		apps = append(apps, a.Provider)
	}
	return map[string]any{"name": p.Name, "department": p.Department, "entity": p.Entity, "grade": p.Grade, "role": p.Role,
		"auto_assign": p.AutoAssign, "baseline": p.Baseline, "active": p.Active, "apps": apps}
}

// PatchPack handles PATCH /admin/integrations/access-packs/{id}.
func PatchPack(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Access pack")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req packPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	before, err := loadPack(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pick := func(p *string, cur string) string {
		if p == nil {
			return cur
		}
		return strings.TrimSpace(*p)
	}
	name := pick(req.Name, before.Name)
	dep, ent, grade, role := pick(req.Department, before.Department), pick(req.Entity, before.Entity), pick(req.Grade, before.Grade), pick(req.Role, before.Role)
	desc := before.Description
	if req.Description != nil {
		desc = *req.Description
	}
	baseline, auto, active := before.Baseline, before.AutoAssign, before.Active
	if req.Baseline != nil {
		baseline = *req.Baseline
	}
	if req.AutoAssign != nil {
		auto = *req.AutoAssign
	}
	if req.Active != nil {
		active = *req.Active
	}
	if bad := packRuleConflict(baseline, dep, ent, grade, role); bad != nil {
		return core.Fail(ctx, core.ErrValidation(bad))
	}
	if req.Apps != nil {
		if bad := validateApps(*req.Apps); len(bad) > 0 {
			return core.Fail(ctx, core.ErrValidation(bad))
		}
	}
	if baseline && !before.Baseline {
		if _, err := db.ExecContext(ctx, `UPDATE integration_access_packs SET baseline=false, updated_at=now() WHERE tenant_id=$1 AND baseline AND id<>$2`, tenantID, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE integration_access_packs SET name=$3, description=$4, department=$5, entity=$6, grade=$7, role_key=$8,
		auto_assign=$9, baseline=$10, active=$11, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, id, name, desc, dep, ent, grade, role, auto, baseline, active); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("An access pack with this name already exists"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Apps != nil {
		if err := replaceApps(ctx, db, tenantID, id, *req.Apps); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	after, err := loadPack(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.pack.update", ObjectType: "access_pack", ObjectID: id.String(), Before: packAudit(before), After: packAudit(after)})
	return core.OK(ctx, after)
}

// ---- resolution (which packs apply to a person) ----

// attrs are the employee attributes pack rules match on.
type attrs struct {
	DeptName, DeptCode, EntityName, EntityCode, GradeName, GradeCode, Title string
	// DeptAncestors holds the names and codes of the departments above the employee's own, so a pack written for a
	// parent department also reaches its sub departments.
	DeptAncestors []string
}

func deptJSON(a attrs) string {
	b, _ := json.Marshal(append([]string{a.DeptName, a.DeptCode}, a.DeptAncestors...))
	return string(b)
}

type matched struct {
	Packs     []string
	Pack      providers.Pack            // registry provider names, for the planner
	Approval  map[string]bool           // registry provider name -> approval required
	Access    map[string]matchedAppItem // contract provider id -> items
	Providers []string
}

type matchedAppItem struct {
	Items    []providers.AccessItem
	Approval bool
}

// matchPacks returns the merged access of every active pack whose rules match attrs.
// autoOnly restricts to packs with auto_assign (what a joiner receives automatically).
func matchPacks(ctx context.Context, db core.DBTX, tenantID uuid.UUID, a attrs, autoOnly bool) (*matched, error) {
	rows, err := db.QueryContext(ctx, `SELECT p.name, a.provider, a.items, a.approval_required
		FROM integration_access_packs p JOIN integration_pack_apps a ON a.tenant_id=p.tenant_id AND a.pack_id=p.id
		WHERE p.tenant_id=$1 AND p.active AND ($2::boolean = false OR p.auto_assign)
		  AND (p.department='' OR lower(p.department) IN (SELECT lower(x) FROM jsonb_array_elements_text($3::jsonb) AS x))
		  AND (p.entity='' OR lower(p.entity) IN (lower($4), lower($5)))
		  AND (p.grade='' OR lower(p.grade) IN (lower($6), lower($7)))
		  AND (p.role_key='' OR position(lower(p.role_key) in lower($8)) > 0)
		ORDER BY p.baseline DESC, lower(p.name), a.provider`,
		tenantID, autoOnly, deptJSON(a), a.EntityName, a.EntityCode, a.GradeName, a.GradeCode, a.Title)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := &matched{Approval: map[string]bool{}, Access: map[string]matchedAppItem{}}
	seenPack := map[string]bool{}
	grantsWithout := map[string]bool{} // provider granted by at least one pack without approval
	seenItem := map[string]map[string]bool{}
	for rows.Next() {
		var pname, prov string
		var raw []byte
		var appr bool
		if err := rows.Scan(&pname, &prov, &raw, &appr); err != nil {
			return nil, err
		}
		if !seenPack[pname] {
			seenPack[pname] = true
			m.Packs = append(m.Packs, pname)
		}
		var items []providers.AccessItem
		_ = json.Unmarshal(raw, &items)
		cur := m.Access[prov]
		if seenItem[prov] == nil {
			seenItem[prov] = map[string]bool{}
		}
		for _, it := range items {
			if !seenItem[prov][it.Key()] {
				seenItem[prov][it.Key()] = true
				cur.Items = append(cur.Items, it)
			}
		}
		if !appr {
			grantsWithout[prov] = true
		}
		m.Access[prov] = cur
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for prov, v := range m.Access {
		v.Approval = !grantsWithout[prov]
		m.Access[prov] = v
		m.Providers = append(m.Providers, prov)
	}
	sort.Strings(m.Providers)
	m.Pack = providers.Pack{Name: strings.Join(m.Packs, " + ")}
	for _, prov := range m.Providers {
		d, ok := lookupProvider(prov)
		if !ok {
			continue
		}
		m.Pack.Apps = append(m.Pack.Apps, providers.AppAccess{Provider: d.Registry, Items: m.Access[prov].Items})
		m.Approval[d.Registry] = m.Access[prov].Approval
	}
	return m, nil
}

type previewReq struct {
	Department string `json:"department" validate:"max=120"`
	Entity     string `json:"entity" validate:"max=120"`
	Grade      string `json:"grade" validate:"max=120"`
	Role       string `json:"role" validate:"max=120"`
}

// PreviewPacks handles POST /admin/integrations/access-packs/preview: what a new joiner with these attributes receives.
func PreviewPacks(ctx contractshttp.Context) contractshttp.Response {
	var req previewReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	a := attrs{DeptName: req.Department, DeptCode: req.Department, EntityName: req.Entity, EntityCode: req.Entity, GradeName: req.Grade, GradeCode: req.Grade, Title: req.Role}
	m, err := matchPacks(ctx, core.DBFor(ctx), core.TenantID(ctx), a, true)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	apps := []packAppOut{}
	for _, prov := range m.Providers {
		d, _ := lookupProvider(prov)
		items := m.Access[prov].Items
		if items == nil {
			items = []providers.AccessItem{}
		}
		apps = append(apps, packAppOut{Provider: prov, Name: d.Name, Grants: grantsText(items), Items: items, ApprovalRequired: m.Access[prov].Approval})
	}
	packs := m.Packs
	if packs == nil {
		packs = []string{}
	}
	return core.OK(ctx, map[string]any{"packs": packs, "apps": apps,
		"schedule": map[string]any{"create_days_before_start": providers.JoinerCreateLeadDays, "activate_at": "08:00 on the start date"}})
}
