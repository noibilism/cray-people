package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

// MaxDepartmentDepth is how deep departments may nest. A root department is depth 1. The same limit lives in the
// database (department_max_depth(), enforced by the departments_hierarchy_guard trigger).
const MaxDepartmentDepth = 8

// DepartmentUsage describes one place that points at a department. Modules register theirs at start-up so the
// delete rule can see them without core importing module tables. CountSQL takes $1 = tenant, $2 = department id and
// must return one integer. Rows counted here block deletion (the admin deactivates the department instead), except
// the people module's employees, which core counts itself and which can be reassigned.
type DepartmentUsage struct {
	Key      string // stable machine key, for example "news_audience"
	Label    string // human text for the error message, for example "news audiences"
	CountSQL string
}

var (
	deptUsageMu sync.RWMutex
	deptUsages  []DepartmentUsage
)

// RegisterDepartmentUsage adds a reference that blocks deleting a department. Call it from a package init.
func RegisterDepartmentUsage(u DepartmentUsage) {
	deptUsageMu.Lock()
	defer deptUsageMu.Unlock()
	for _, e := range deptUsages {
		if e.Key == u.Key {
			return
		}
	}
	deptUsages = append(deptUsages, u)
}

// DeptView is a department as the API returns it.
type DeptView struct {
	ID                 string     `json:"id"`
	Code               string     `json:"code"`
	Name               string     `json:"name"`
	EntityID           *string    `json:"entity_id"`
	ParentID           *string    `json:"parent_id"`
	Active             bool       `json:"active"`
	Path               string     `json:"path"`
	Depth              int        `json:"depth"`
	ChildCount         int        `json:"child_count"`
	EmployeeCount      int        `json:"employee_count"`
	EmployeeCountTotal int        `json:"employee_count_total"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	Match              *bool      `json:"match,omitempty"`    // tree search only
	Children           []DeptView `json:"children,omitempty"` // tree only
}

type deptRec struct {
	id, parent, entity *uuid.UUID
	code, name         string
	active             bool
	created, updated   time.Time
}

// deptIndex is the whole department set of a tenant (a few hundred rows at most) with derived tree data.
type deptIndex struct {
	byID     map[uuid.UUID]*deptRec
	children map[uuid.UUID][]uuid.UUID
	roots    []uuid.UUID
	direct   map[uuid.UUID]int
}

func loadDeptIndex(ctx context.Context, db DBTX, tenant uuid.UUID, scope *Scope) (*deptIndex, error) {
	ix := &deptIndex{byID: map[uuid.UUID]*deptRec{}, children: map[uuid.UUID][]uuid.UUID{}, direct: map[uuid.UUID]int{}}
	rows, err := db.QueryContext(ctx, `SELECT id, parent_id, entity_id, code, name, active, created_at, updated_at FROM departments WHERE tenant_id=$1 ORDER BY lower(name), id`, tenant)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r deptRec
		var id uuid.UUID
		var parent, ent uuid.NullUUID
		if err := rows.Scan(&id, &parent, &ent, &r.code, &r.name, &r.active, &r.created, &r.updated); err != nil {
			rows.Close()
			return nil, err
		}
		r.id = &id
		if parent.Valid {
			p := parent.UUID
			r.parent = &p
		}
		if ent.Valid {
			e := ent.UUID
			r.entity = &e
		}
		ix.byID[id] = &r
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// ordered children keep the name order of the query above
	ordered := make([]*deptRec, 0, len(ix.byID))
	for _, r := range ix.byID {
		ordered = append(ordered, r)
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := strings.ToLower(ordered[i].name), strings.ToLower(ordered[j].name)
		if a != b {
			return a < b
		}
		return ordered[i].id.String() < ordered[j].id.String()
	})
	for _, r := range ordered {
		if r.parent != nil && ix.byID[*r.parent] != nil {
			ix.children[*r.parent] = append(ix.children[*r.parent], *r.id)
		} else {
			ix.roots = append(ix.roots, *r.id)
		}
	}
	// direct employee counts (current staff: everyone who has not left), within the caller's entity scope
	cond, sargs := "TRUE", []any(nil)
	if scope != nil {
		cond, sargs = scope.SQL("", "e.entity_id", 2)
	}
	crow, err := db.QueryContext(ctx, `SELECT e.department_id, count(*)::int FROM employees e
		WHERE e.tenant_id=$1 AND e.department_id IS NOT NULL AND e.status <> 'terminated' AND `+cond+` GROUP BY 1`, append([]any{tenant}, sargs...)...)
	if err != nil {
		return nil, err
	}
	defer crow.Close()
	for crow.Next() {
		var id uuid.UUID
		var n int
		if err := crow.Scan(&id, &n); err != nil {
			return nil, err
		}
		ix.direct[id] = n
	}
	return ix, crow.Err()
}

// path returns the names from the root and the depth (root = 1). A defensive hop limit stops a corrupt loop.
func (ix *deptIndex) path(id uuid.UUID) (string, int) {
	var names []string
	cur := ix.byID[id]
	for hops := 0; cur != nil && hops < 64; hops++ {
		names = append([]string{cur.name}, names...)
		if cur.parent == nil {
			break
		}
		cur = ix.byID[*cur.parent]
	}
	return strings.Join(names, " / "), len(names)
}

// total is the headcount of the department and everything below it.
func (ix *deptIndex) total(id uuid.UUID, hops int) int {
	n := ix.direct[id]
	if hops > 64 {
		return n
	}
	for _, c := range ix.children[id] {
		n += ix.total(c, hops+1)
	}
	return n
}

func (ix *deptIndex) view(id uuid.UUID) DeptView {
	r := ix.byID[id]
	p, d := ix.path(id)
	v := DeptView{ID: id.String(), Code: r.code, Name: r.name, Active: r.active, Path: p, Depth: d, ChildCount: len(ix.children[id]),
		EmployeeCount: ix.direct[id], EmployeeCountTotal: ix.total(id, 0), CreatedAt: r.created, UpdatedAt: r.updated}
	if r.entity != nil {
		s := r.entity.String()
		v.EntityID = &s
	}
	if r.parent != nil {
		s := r.parent.String()
		v.ParentID = &s
	}
	return v
}

// subtree returns id and every descendant.
func (ix *deptIndex) subtree(id uuid.UUID) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	var walk func(uuid.UUID, int)
	walk = func(n uuid.UUID, hops int) {
		if out[n] || hops > 64 {
			return
		}
		out[n] = true
		for _, c := range ix.children[n] {
			walk(c, hops+1)
		}
	}
	walk(id, 0)
	return out
}

func (ix *deptIndex) buildTree(id uuid.UUID, keep map[uuid.UUID]bool, matches map[uuid.UUID]bool, hops int) DeptView {
	v := ix.view(id)
	if matches != nil {
		m := matches[id]
		v.Match = &m
	}
	if hops > 64 {
		return v
	}
	for _, c := range ix.children[id] {
		if keep == nil || keep[c] {
			v.Children = append(v.Children, ix.buildTree(c, keep, matches, hops+1))
		}
	}
	return v
}

func deptScopeFor(ctx contractshttp.Context) *Scope {
	p := PrincipalFrom(ctx)
	if p == nil {
		s := Scope{Kind: ScopeSelf}
		return &s
	}
	if s, ok := p.ScopeFor("people:read"); ok {
		return &s
	}
	// An admin without people access sees the structure but no headcounts.
	s := Scope{Kind: ScopeEntity}
	return &s
}

// DeptList handles GET /admin/departments (flat). Filters: q, entity_id, active, parent_id (uuid or "root"),
// root_id (that department and everything under it), sort=name|path. Paged with page and limit.
func DeptList(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	pq, err := ParsePage(ctx)
	if err != nil {
		return Fail(ctx, err)
	}
	page := pq.Page
	if page == 0 {
		page = 1
	}
	flt, err := parseDeptFilter(ctx)
	if err != nil {
		return Fail(ctx, err)
	}
	ix, err := loadDeptIndex(ctx, DBFor(ctx), p.TenantID, deptScopeFor(ctx))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	views := []DeptView{}
	for id := range ix.byID {
		if !flt.keep(ix, id) {
			continue
		}
		views = append(views, ix.view(id))
	}
	sortKey := ctx.Request().Query("sort", "name")
	switch sortKey {
	case "name":
		sort.Slice(views, func(i, j int) bool {
			a, b := strings.ToLower(views[i].Name), strings.ToLower(views[j].Name)
			if a != b {
				return a < b
			}
			return views[i].ID < views[j].ID
		})
	case "path":
		sort.Slice(views, func(i, j int) bool {
			a, b := strings.ToLower(views[i].Path), strings.ToLower(views[j].Path)
			if a != b {
				return a < b
			}
			return views[i].ID < views[j].ID
		})
	default:
		return Fail(ctx, ErrValidation(map[string]string{"sort": "must be name or path"}))
	}
	total := int64(len(views))
	from := (page - 1) * pq.Limit
	if from > len(views) {
		from = len(views)
	}
	to := from + pq.Limit
	if to > len(views) {
		to = len(views)
	}
	return PageReply(ctx, views[from:to], PageInfo{Total: Total(total), Page: page, Limit: pq.Limit})
}

type deptFilter struct {
	q       string
	entity  *uuid.UUID
	active  *bool
	parent  *uuid.UUID
	rootsOn bool
	root    *uuid.UUID
}

func parseDeptFilter(ctx contractshttp.Context) (*deptFilter, error) {
	f := &deptFilter{q: strings.ToLower(strings.TrimSpace(ctx.Request().Query("q")))}
	errs := map[string]string{}
	if v := ctx.Request().Query("entity_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			errs["entity_id"] = "must be a UUID"
		} else {
			f.entity = &id
		}
	}
	switch ctx.Request().Query("active") {
	case "":
	case "true":
		t := true
		f.active = &t
	case "false":
		t := false
		f.active = &t
	default:
		errs["active"] = "must be true or false"
	}
	if v := ctx.Request().Query("parent_id"); v != "" {
		if v == "root" || v == "null" {
			f.rootsOn = true
		} else if id, err := uuid.Parse(v); err != nil {
			errs["parent_id"] = "must be a UUID or root"
		} else {
			f.parent = &id
		}
	}
	if v := ctx.Request().Query("root_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			errs["root_id"] = "must be a UUID"
		} else {
			f.root = &id
		}
	}
	if len(errs) > 0 {
		return nil, ErrValidation(errs)
	}
	return f, nil
}

func (f *deptFilter) matchesText(ix *deptIndex, id uuid.UUID) bool {
	if f.q == "" {
		return true
	}
	r := ix.byID[id]
	return strings.Contains(strings.ToLower(r.name), f.q) || strings.Contains(strings.ToLower(r.code), f.q)
}

func (f *deptFilter) keepStructural(ix *deptIndex, id uuid.UUID, rootSet map[uuid.UUID]bool) bool {
	r := ix.byID[id]
	if f.entity != nil && (r.entity == nil || *r.entity != *f.entity) {
		return false
	}
	if f.active != nil && r.active != *f.active {
		return false
	}
	if f.rootsOn && r.parent != nil {
		return false
	}
	if f.parent != nil && (r.parent == nil || *r.parent != *f.parent) {
		return false
	}
	if rootSet != nil && !rootSet[id] {
		return false
	}
	return true
}

func (f *deptFilter) keep(ix *deptIndex, id uuid.UUID) bool {
	var rootSet map[uuid.UUID]bool
	if f.root != nil {
		rootSet = ix.subtree(*f.root)
	}
	return f.keepStructural(ix, id, rootSet) && f.matchesText(ix, id)
}

// DeptTree handles GET /admin/departments/tree: nested JSON. Filters: q (matching nodes are returned with their
// ancestors, match=true marks the hits), entity_id, active, root_id (return only that subtree).
func DeptTree(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	flt, err := parseDeptFilter(ctx)
	if err != nil {
		return Fail(ctx, err)
	}
	ix, err := loadDeptIndex(ctx, DBFor(ctx), p.TenantID, deptScopeFor(ctx))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	var rootSet map[uuid.UUID]bool
	if flt.root != nil {
		if ix.byID[*flt.root] == nil {
			return Fail(ctx, ErrNotFound("Department"))
		}
		rootSet = ix.subtree(*flt.root)
	}
	var keep, matches map[uuid.UUID]bool
	filtering := flt.q != "" || flt.entity != nil || flt.active != nil
	if filtering {
		keep, matches = map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
		for id := range ix.byID {
			if rootSet != nil && !rootSet[id] {
				continue
			}
			hit := flt.matchesText(ix, id) && flt.keepStructural(ix, id, nil)
			if !hit {
				continue
			}
			matches[id] = true
			// keep the hit and every ancestor so the tree stays connected
			for cur, hops := ix.byID[id], 0; cur != nil && hops < 64; hops++ {
				keep[*cur.id] = true
				if cur.parent == nil {
					break
				}
				cur = ix.byID[*cur.parent]
			}
		}
	} else if rootSet != nil {
		keep = rootSet
	}
	out := []DeptView{}
	if flt.root != nil {
		if keep == nil || keep[*flt.root] {
			out = append(out, ix.buildTree(*flt.root, keep, matches, 0))
		}
		return OK(ctx, out)
	}
	for _, r := range ix.roots {
		if keep == nil || keep[r] {
			out = append(out, ix.buildTree(r, keep, matches, 0))
		}
	}
	return OK(ctx, out)
}

// DeptGet handles GET /admin/departments/{id}.
func DeptGet(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("Department"))
	}
	ix, err := loadDeptIndex(ctx, DBFor(ctx), p.TenantID, deptScopeFor(ctx))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if ix.byID[id] == nil {
		return Fail(ctx, ErrNotFound("Department"))
	}
	return OK(ctx, ix.view(id))
}

// lockDeptTree serialises every hierarchy write of one tenant for the rest of the transaction. The database guard
// trigger takes the same lock, so it is re-entrant here. Always take this before locking department rows.
func lockDeptTree(ctx context.Context, db DBTX, tenant uuid.UUID) error {
	_, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('department_tree:' || $1::text, 0))`, tenant.String())
	return err
}

func deptReason(msg, reason string, fields map[string]string) *AppError {
	return ErrValidation(fields).WithDetail("reason", reason).withMessage(msg)
}

func (e *AppError) withMessage(m string) *AppError {
	c := *e
	c.Message = m
	return &c
}

// ValidateDeptParent checks that parent is a legal parent for department self (nil while creating) inside the caller's
// transaction: it takes the tenant tree lock, locks the parent row, then walks the ancestors with a recursive CTE.
// It rejects an unknown or foreign parent, an inactive parent, self parenting, loops and nesting past
// MaxDepartmentDepth (counting the moved subtree's own height).
func ValidateDeptParent(ctx context.Context, db DBTX, tenant uuid.UUID, self *uuid.UUID, parent uuid.UUID) error {
	if err := lockDeptTree(ctx, db, tenant); err != nil {
		return ErrInternal(err)
	}
	if self != nil && *self == parent {
		return deptReason("A department cannot be its own parent", "self_parent", map[string]string{"parent_id": "a department cannot be its own parent"})
	}
	var active bool
	err := db.QueryRowContext(ctx, `SELECT active FROM departments WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, parent).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return deptReason("Parent department not found", "parent_not_found", map[string]string{"parent_id": "refers to a department that does not exist"})
	}
	if err != nil {
		return ErrInternal(err)
	}
	if !active {
		return deptReason("Parent department is inactive", "parent_inactive", map[string]string{"parent_id": "is inactive; choose an active department"})
	}
	var parentDepth int
	var loops bool
	selfArg := uuid.Nil
	if self != nil {
		selfArg = *self
	}
	if err := db.QueryRowContext(ctx, `WITH RECURSIVE a(id, parent_id, lvl) AS (
			SELECT id, parent_id, 1 FROM departments WHERE tenant_id=$1 AND id=$2
			UNION ALL
			SELECT p.id, p.parent_id, a.lvl + 1 FROM departments p JOIN a ON p.id = a.parent_id WHERE p.tenant_id=$1 AND a.lvl < 64)
		SELECT coalesce(max(lvl),0)::int, coalesce(bool_or(id = $3), false) FROM a`, tenant, parent, selfArg).Scan(&parentDepth, &loops); err != nil {
		return ErrInternal(err)
	}
	if self != nil && loops {
		return deptReason("That move would put a department inside its own subtree", "cycle", map[string]string{"parent_id": "would create a loop: the new parent is inside this department's own subtree"})
	}
	height := 1
	if self != nil {
		if err := db.QueryRowContext(ctx, `WITH RECURSIVE s(id, lvl) AS (
				SELECT id, 1 FROM departments WHERE tenant_id=$1 AND id=$2
				UNION ALL
				SELECT c.id, s.lvl + 1 FROM departments c JOIN s ON c.parent_id = s.id WHERE c.tenant_id=$1 AND s.lvl < 64)
			SELECT coalesce(max(lvl),1)::int FROM s`, tenant, *self).Scan(&height); err != nil {
			return ErrInternal(err)
		}
	}
	if parentDepth+height > MaxDepartmentDepth {
		return deptReason(fmt.Sprintf("Departments can be nested at most %d levels deep", MaxDepartmentDepth), "max_depth",
			map[string]string{"parent_id": fmt.Sprintf("would nest departments %d levels deep; the limit is %d", parentDepth+height, MaxDepartmentDepth)})
	}
	return nil
}

// deptHierarchyError maps the database guard trigger's errors to the same API errors as ValidateDeptParent.
func deptHierarchyError(err error) error {
	if err == nil {
		return nil
	}
	m := err.Error()
	switch {
	case strings.Contains(m, "department_cycle"):
		return deptReason("That move would put a department inside its own subtree", "cycle", map[string]string{"parent_id": "would create a loop"})
	case strings.Contains(m, "department_depth"):
		return deptReason(fmt.Sprintf("Departments can be nested at most %d levels deep", MaxDepartmentDepth), "max_depth", map[string]string{"parent_id": "nesting is too deep"})
	}
	return nil
}

func deptWriteError(err error) error {
	if he := deptHierarchyError(err); he != nil {
		return he
	}
	if IsUniqueViolation(err) {
		return ErrConflict("A department with this code already exists")
	}
	if IsFKViolation(err) {
		return ErrValidation(map[string]string{"parent_id": "refers to something that does not exist"})
	}
	return ErrInternal(err)
}

func entityExists(ctx context.Context, db DBTX, tenant, id uuid.UUID) (bool, error) {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (ix *deptIndex) auditSide(id *uuid.UUID) map[string]any {
	if id == nil || ix.byID[*id] == nil {
		return map[string]any{"parent_id": nil, "parent_path": nil}
	}
	p, _ := ix.path(*id)
	return map[string]any{"parent_id": id.String(), "parent_path": p}
}

// DeptCreate handles POST /admin/departments.
func DeptCreate(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	s := refSpecs["departments"]
	vals, err := s.decode(ctx, false)
	if err != nil {
		return Fail(ctx, err)
	}
	db := DBFor(ctx)
	if e, ok := vals["entity_id"].(uuid.UUID); ok {
		if ok2, err := entityExists(ctx, db, p.TenantID, e); err != nil {
			return Fail(ctx, ErrInternal(err))
		} else if !ok2 {
			return Fail(ctx, ErrValidation(map[string]string{"entity_id": "refers to something that does not exist"}))
		}
	}
	var parent *uuid.UUID
	if pv, ok := vals["parent_id"].(uuid.UUID); ok {
		parent = &pv
		if err := ValidateDeptParent(ctx, db, p.TenantID, nil, pv); err != nil {
			return Fail(ctx, err)
		}
	}
	cols, ph, args := []string{"tenant_id"}, []string{"$1"}, []any{p.TenantID}
	for _, f := range s.fields {
		if v, ok := vals[f.col]; ok {
			args = append(args, v)
			cols = append(cols, f.col)
			ph = append(ph, fmt.Sprintf("$%d", len(args)))
		}
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, fmt.Sprintf("INSERT INTO departments (%s) VALUES (%s) RETURNING id", strings.Join(cols, ","), strings.Join(ph, ",")), args...).Scan(&id); err != nil {
		return Fail(ctx, deptWriteError(err))
	}
	ix, err := loadDeptIndex(ctx, db, p.TenantID, deptScopeFor(ctx))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	v := ix.view(id)
	after := map[string]any{"id": v.ID, "code": v.Code, "name": v.Name, "entity_id": v.EntityID, "parent_id": v.ParentID, "active": v.Active, "path": v.Path}
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.department.create", ObjectType: "department", ObjectID: v.ID, After: after, Meta: map[string]any{"parent_id": parent}})
	return Created(ctx, v)
}

// DeptUpdate handles PATCH /admin/departments/{id}. Sending parent_id moves the department with its whole subtree;
// parent_id null makes it a root.
func DeptUpdate(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("Department"))
	}
	s := refSpecs["departments"]
	vals, err := s.decode(ctx, true)
	if err != nil {
		return Fail(ctx, err)
	}
	db := DBFor(ctx)
	_, moving := vals["parent_id"]
	if moving {
		// tree lock first, then the row lock, so concurrent moves queue instead of deadlocking
		if err := lockDeptTree(ctx, db, p.TenantID); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
	}
	var beforeRow struct {
		parent uuid.NullUUID
	}
	if err := db.QueryRowContext(ctx, `SELECT parent_id FROM departments WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.TenantID, id).Scan(&beforeRow.parent); errors.Is(err, sql.ErrNoRows) {
		return Fail(ctx, ErrNotFound("Department"))
	} else if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	beforeIx, err := loadDeptIndex(ctx, db, p.TenantID, deptScopeFor(ctx))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	beforeView := beforeIx.view(id)
	var newParent *uuid.UUID
	if moving {
		if pv, ok := vals["parent_id"].(uuid.UUID); ok {
			newParent = &pv
		}
		changed := (newParent == nil) != !beforeRow.parent.Valid || (newParent != nil && beforeRow.parent.Valid && *newParent != beforeRow.parent.UUID)
		if newParent != nil && changed {
			if err := ValidateDeptParent(ctx, db, p.TenantID, &id, *newParent); err != nil {
				return Fail(ctx, err)
			}
		}
		moving = changed
	}
	if e, ok := vals["entity_id"].(uuid.UUID); ok {
		if ok2, err := entityExists(ctx, db, p.TenantID, e); err != nil {
			return Fail(ctx, ErrInternal(err))
		} else if !ok2 {
			return Fail(ctx, ErrValidation(map[string]string{"entity_id": "refers to something that does not exist"}))
		}
	}
	sets, args := []string{}, []any{p.TenantID, id}
	for _, f := range s.fields {
		if v, ok := vals[f.col]; ok {
			args = append(args, v)
			sets = append(sets, fmt.Sprintf("%s = $%d", f.col, len(args)))
		}
	}
	sets = append(sets, "updated_at = now()")
	if _, err := db.ExecContext(ctx, fmt.Sprintf("UPDATE departments SET %s WHERE tenant_id=$1 AND id=$2", strings.Join(sets, ", ")), args...); err != nil {
		return Fail(ctx, deptWriteError(err))
	}
	ix, err := loadDeptIndex(ctx, db, p.TenantID, deptScopeFor(ctx))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	v := ix.view(id)
	mk := func(x DeptView) map[string]any {
		return map[string]any{"code": x.Code, "name": x.Name, "entity_id": x.EntityID, "parent_id": x.ParentID, "active": x.Active, "path": x.Path}
	}
	b, a := Diff(mk(beforeView), mk(v))
	delete(b, "path")
	delete(a, "path")
	if moving {
		delete(b, "parent_id")
		delete(a, "parent_id")
	}
	if len(a) > 0 || len(b) > 0 {
		_ = Audit.Record(ctx, AuditEvent{Action: "admin.department.update", ObjectType: "department", ObjectID: id.String(), Before: b, After: a})
	}
	if moving {
		var oldParent *uuid.UUID
		if beforeRow.parent.Valid {
			op := beforeRow.parent.UUID
			oldParent = &op
		}
		_ = Audit.Record(ctx, AuditEvent{Action: "admin.department.move", ObjectType: "department", ObjectID: id.String(),
			Before: beforeIx.auditSide(oldParent), After: ix.auditSide(newParent),
			Meta: map[string]any{"name": v.Name, "old_path": beforeView.Path, "new_path": v.Path, "descendants": len(ix.subtree(id)) - 1, "new_depth": v.Depth}})
	}
	return OK(ctx, v)
}

// DeptDelete handles DELETE /admin/departments/{id}[?reassign_to=<id>].
//
// A department that has child departments or employees cannot be deleted (409, reason has_children or has_employees)
// unless reassign_to names another department that receives its employees and its child departments (the children
// keep their own subtrees). Departments that history or audiences still point at (news and policy audiences,
// expense claims, review cycles, survey answers, targeted surveys and training) are never deleted (409, reason in_use):
// deactivate them instead with PATCH active=false.
func DeptDelete(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("Department"))
	}
	var target *uuid.UUID
	if v := ctx.Request().Query("reassign_to"); v != "" {
		t, err := uuid.Parse(v)
		if err != nil {
			return Fail(ctx, ErrValidation(map[string]string{"reassign_to": "must be a UUID"}))
		}
		target = &t
	}
	db := DBFor(ctx)
	if err := lockDeptTree(ctx, db, p.TenantID); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	var one int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM departments WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.TenantID, id).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return Fail(ctx, ErrNotFound("Department"))
	} else if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	ix, err := loadDeptIndex(ctx, db, p.TenantID, nil)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	before := ix.view(id)
	var empAll int
	if err := db.QueryRowContext(ctx, `SELECT count(*)::int FROM employees WHERE tenant_id=$1 AND department_id=$2`, p.TenantID, id).Scan(&empAll); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	children := len(ix.children[id])
	usage := map[string]int{}
	var blockers []string
	deptUsageMu.RLock()
	us := append([]DepartmentUsage(nil), deptUsages...)
	deptUsageMu.RUnlock()
	for _, u := range us {
		var n int
		if err := db.QueryRowContext(ctx, u.CountSQL, p.TenantID, id).Scan(&n); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		if n > 0 {
			usage[u.Key] = n
			blockers = append(blockers, fmt.Sprintf("%d %s", n, u.Label))
		}
	}
	if len(blockers) > 0 {
		return Fail(ctx, ErrConflict("This department is still used by "+strings.Join(blockers, ", ")+" and cannot be deleted. Deactivate it instead (PATCH active=false).").
			WithDetail("reason", "in_use").WithDetail("usage", usage).WithDetail("deactivate", true))
	}
	if (children > 0 || empAll > 0) && target == nil {
		reason := "has_children"
		var parts []string
		if children > 0 {
			parts = append(parts, fmt.Sprintf("%d sub-department(s)", children))
		}
		if empAll > 0 {
			reason = "has_employees"
			if children > 0 {
				reason = "has_children_and_employees"
			}
			parts = append(parts, fmt.Sprintf("%d employee record(s)", empAll))
		}
		return Fail(ctx, ErrConflict("This department still has "+strings.Join(parts, " and ")+". Move them first, or delete with reassign_to=<department id> to move them in one step.").
			WithDetail("reason", reason).WithDetail("children", children).WithDetail("employees", empAll).WithDetail("reassign_param", "reassign_to"))
	}
	movedKids, movedEmps := 0, 0
	if target != nil && (children > 0 || empAll > 0) {
		if *target == id {
			return Fail(ctx, ErrValidation(map[string]string{"reassign_to": "must be a different department"}))
		}
		if ix.byID[*target] == nil {
			return Fail(ctx, ErrValidation(map[string]string{"reassign_to": "refers to a department that does not exist"}))
		}
		if ix.subtree(id)[*target] {
			return Fail(ctx, ErrValidation(map[string]string{"reassign_to": "cannot be inside the department being deleted"}).WithDetail("reason", "cycle"))
		}
		if !ix.byID[*target].active {
			return Fail(ctx, ErrValidation(map[string]string{"reassign_to": "is inactive; choose an active department"}))
		}
		for _, c := range ix.children[id] {
			if err := ValidateDeptParent(ctx, db, p.TenantID, &c, *target); err != nil {
				return Fail(ctx, err)
			}
			if _, err := db.ExecContext(ctx, `UPDATE departments SET parent_id=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, c, *target); err != nil {
				return Fail(ctx, deptWriteError(err))
			}
			movedKids++
		}
		res, err := db.ExecContext(ctx, `UPDATE employees SET department_id=$3, updated_at=now() WHERE tenant_id=$1 AND department_id=$2`, p.TenantID, id, *target)
		if err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		n, _ := res.RowsAffected()
		movedEmps = int(n)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM departments WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
		if IsFKViolation(err) {
			return Fail(ctx, ErrConflict("This department is still referenced by other records and cannot be deleted. Deactivate it instead (PATCH active=false).").WithDetail("reason", "in_use"))
		}
		return Fail(ctx, ErrInternal(err))
	}
	meta := map[string]any{"name": before.Name, "path": before.Path, "children_moved": movedKids, "employees_moved": movedEmps}
	if target != nil {
		meta["reassign_to"] = target.String()
		if t := ix.byID[*target]; t != nil {
			tp, _ := ix.path(*target)
			meta["reassign_to_path"] = tp
		}
	}
	var oldParent *uuid.UUID
	if r := ix.byID[id]; r != nil {
		oldParent = r.parent
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.department.delete", ObjectType: "department", ObjectID: id.String(),
		Before: map[string]any{"code": before.Code, "name": before.Name, "path": before.Path, "parent_id": before.ParentID, "parent_path": ix.auditSide(oldParent)["parent_path"], "active": before.Active},
		Meta:   meta})
	return NoContent(ctx)
}

// IncludeDescendants reads the include_descendants query parameter. It defaults to true: filtering by a department
// also matches everything below it. Pass include_descendants=false for an exact match.
func IncludeDescendants(ctx contractshttp.Context) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(ctx.Request().Query("include_descendants"))) {
	case "", "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	}
	return true, ErrValidation(map[string]string{"include_descendants": "must be true or false"})
}

// DeptFilterSQL builds the condition "column is this department (or, with include, anywhere under it)". ph is a
// placeholder ($3 or ?) holding the department uuid; col is a static column expression. The subtree function reads
// departments under row level security, so it cannot reach another tenant.
func DeptFilterSQL(col, ph string, include bool) string {
	if include {
		return col + ` = ANY(ARRAY(SELECT department_subtree(` + ph + `::uuid)))`
	}
	return col + ` = ` + ph + `::uuid`
}

// DeptSnapshotFilterSQL is DeptFilterSQL for history rows that store the department id and the department name as it
// was at the time (payroll lines). Rows with an id match by id; rows from before the id existed (idCol NULL) match by
// the name of the chosen department, or of any department under it with include.
func DeptSnapshotFilterSQL(idCol, nameCol, ph string, include bool) string {
	if include {
		return `(` + idCol + ` = ANY(ARRAY(SELECT department_subtree(` + ph + `::uuid))) OR (` + idCol + ` IS NULL AND ` + nameCol +
			` IN (SELECT n.name FROM departments n WHERE n.tenant_id = app_tenant_id() AND n.id IN (SELECT department_subtree(` + ph + `::uuid)))))`
	}
	return `(` + idCol + ` = ` + ph + `::uuid OR (` + idCol + ` IS NULL AND ` + nameCol + ` = (SELECT n.name FROM departments n WHERE n.tenant_id = app_tenant_id() AND n.id = ` + ph + `::uuid)))`
}

// DeptNameSubtreeSQL matches a department by code or name (case insensitive) and, with include, its descendants.
// codeNamePh is bound twice by the caller order: first the code, then the name.
func DeptNameSubtreeSQL(col, codePh, namePh string, include bool) string {
	if include {
		return col + ` = ANY(ARRAY(SELECT department_subtree(x.id) FROM departments x WHERE x.tenant_id = app_tenant_id() AND (upper(x.code) = upper(` + codePh + `) OR lower(x.name) = lower(` + namePh + `))))`
	}
	return col + ` IN (SELECT x.id FROM departments x WHERE x.tenant_id = app_tenant_id() AND (upper(x.code) = upper(` + codePh + `) OR lower(x.name) = lower(` + namePh + `)))`
}

// DeptSubtreeIDs returns id and every descendant (the id alone when it has no children or does not exist).
func DeptSubtreeIDs(ctx context.Context, db DBTX, id uuid.UUID) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, `SELECT department_subtree($1)`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var x uuid.UUID
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// DeptAncestorIDs returns id and every ancestor up to the root.
func DeptAncestorIDs(ctx context.Context, db DBTX, id uuid.UUID) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, `SELECT department_ancestors($1)`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var x uuid.UUID
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
