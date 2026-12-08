package career

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

const (
	permManage = "career:manage"
	dateFmt    = "2006-01-02"
	// maxGoals is the most goals one plan can hold (any status). Enforced in code under a plan row lock.
	maxGoals = 4
	// maxPlanComments bounds the comments of one plan so a thread cannot be used to flood the record.
	maxPlanComments = 200
	// maxDownlineDepth bounds the manager chain walk (and protects against a cycle in bad data).
	maxDownlineDepth = 12
	// maxMapBatch is the most employees one bulk mapping call takes.
	maxMapBatch = 500
	// readyShare is the share of plan goals that must be done before readiness reads "ready to discuss".
	readyShare = 0.75
)

var codeRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ---------- validation helpers ----------

type fieldErrs map[string]string

func (f fieldErrs) err() error {
	if len(f) == 0 {
		return nil
	}
	return core.ErrValidation(map[string]string(f))
}

// text checks the trimmed length of a required text field and returns the trimmed value.
func (f fieldErrs) text(name, v string, min, max int) string {
	v = strings.TrimSpace(v)
	n := utf8.RuneCountInString(v)
	switch {
	case n == 0 && min > 0:
		f[name] = "is required"
	case n < min:
		f[name] = fmt.Sprintf("must be at least %d characters", min)
	case n > max:
		f[name] = fmt.Sprintf("must be at most %d characters", max)
	}
	return v
}

// optText checks an optional text field: nil leaves it alone, blank clears it.
func (f fieldErrs) optText(name string, v *string, max int) (set bool, out *string) {
	if v == nil {
		return false, nil
	}
	t := strings.TrimSpace(*v)
	if utf8.RuneCountInString(t) > max {
		f[name] = fmt.Sprintf("must be at most %d characters", max)
		return true, nil
	}
	if t == "" {
		return true, nil
	}
	return true, &t
}

// optUUID parses an optional id: nil leaves it alone, blank clears it.
func (f fieldErrs) optUUID(name string, v *string) (set bool, out *uuid.UUID) {
	if v == nil {
		return false, nil
	}
	t := strings.TrimSpace(*v)
	if t == "" {
		return true, nil
	}
	id, err := uuid.Parse(t)
	if err != nil {
		f[name] = "must be a valid id"
		return true, nil
	}
	return true, &id
}

// optDate parses an optional YYYY-MM-DD date: nil leaves it alone, blank clears it.
func (f fieldErrs) optDate(name string, v *string) (set bool, out *time.Time) {
	if v == nil {
		return false, nil
	}
	t := strings.TrimSpace(*v)
	if t == "" {
		return true, nil
	}
	d, err := time.Parse(dateFmt, t)
	if err != nil {
		f[name] = "must be a date as YYYY-MM-DD"
		return true, nil
	}
	return true, &d
}

func (f fieldErrs) code(name, v string) string {
	v = f.text(name, v, 2, 30)
	if _, bad := f[name]; !bad && !codeRe.MatchString(v) {
		f[name] = "may only contain letters, digits, dot, underscore and hyphen"
	}
	return v
}

func (f fieldErrs) sortVal(name string, v *int) {
	if v != nil && (*v < 0 || *v > 10000) {
		f[name] = "must be between 0 and 10000"
	}
}

func dateOut(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(dateFmt)
	return &s
}

// ---------- scope ----------

// adminScope returns the principal and the scope career:manage grants (group wide or limited to entities).
func adminScope(ctx contractshttp.Context) (*core.Principal, core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, core.Scope{}, core.ErrUnauthenticated("")
	}
	sc, ok := p.ScopeFor(permManage)
	if !ok {
		return nil, core.Scope{}, core.ErrForbidden("You do not have permission to do this")
	}
	return p, sc, nil
}

// groupAdmin is adminScope for routes that change group wide structure (families, levels, notes, group competencies).
func groupAdmin(ctx contractshttp.Context) (*core.Principal, error) {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return nil, err
	}
	if sc.Kind != core.ScopeGroup {
		return nil, core.ErrForbidden("Only group wide administrators can change the career framework")
	}
	return p, nil
}

// qb builds a WHERE clause with numbered placeholders.
type qb struct {
	args  []any
	conds []string
}

// add appends a condition; every ? is replaced by the next $n placeholder.
func (b *qb) add(cond string, vals ...any) {
	for _, v := range vals {
		b.args = append(b.args, v)
		cond = strings.Replace(cond, "?", "$"+strconv.Itoa(len(b.args)), 1)
	}
	b.conds = append(b.conds, cond)
}

// scope adds the access scope of an admin as a condition on an employee entity column.
func (b *qb) scope(sc core.Scope, userCol, entityCol string) {
	frag, args := sc.SQL(userCol, entityCol, len(b.args)+1)
	b.args = append(b.args, args...)
	b.conds = append(b.conds, frag)
}

func (b *qb) where() string {
	if len(b.conds) == 0 {
		return "TRUE"
	}
	return strings.Join(b.conds, " AND ")
}

func (b *qb) next() int { return len(b.args) + 1 }

// resolveEntity turns the ?entity= value (an id or a code) into an entity id.
func resolveEntity(ctx contractshttp.Context, v string) (*uuid.UUID, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	if id, err := uuid.Parse(v); err == nil {
		return &id, nil
	}
	var id uuid.UUID
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id FROM entities WHERE tenant_id=$1 AND upper(code)=upper($2)`, core.TenantID(ctx), v).Scan(&id)
	if talent.IsNoRows(err) {
		return nil, core.ErrValidation(map[string]string{"entity": "is not a known entity"})
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &id, nil
}

// ---------- people ----------

// person is the slice of an employee the career module needs.
type person struct {
	ID         uuid.UUID
	UserID     uuid.NullUUID
	EntityID   uuid.UUID
	EntityName string
	Name       string
	Number     string
	JobTitle   string
	Status     string
	GradeID    *uuid.UUID
	GradeName  string
}

const personCols = `e.id, e.user_id, e.entity_id, en.name, e.first_name || ' ' || e.last_name, e.employee_number, e.job_title, e.status, e.grade_id, coalesce(g.name,'')`
const personFrom = ` FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id`

type rowScanner interface{ Scan(dest ...any) error }

func scanPerson(r rowScanner) (*person, error) {
	var p person
	if err := r.Scan(&p.ID, &p.UserID, &p.EntityID, &p.EntityName, &p.Name, &p.Number, &p.JobTitle, &p.Status, &p.GradeID, &p.GradeName); err != nil {
		return nil, err
	}
	return &p, nil
}

// adminPerson loads an employee inside the admin's scope. Out of scope and unknown ids are the same 404.
func adminPerson(ctx contractshttp.Context, sc core.Scope, id uuid.UUID) (*person, error) {
	b := &qb{}
	b.add("e.tenant_id = ?", core.TenantID(ctx))
	b.add("e.id = ?", id)
	b.scope(sc, "e.user_id", "e.entity_id")
	p, err := scanPerson(core.DBFor(ctx).QueryRowContext(ctx, `SELECT `+personCols+personFrom+` WHERE `+b.where(), b.args...))
	if talent.IsNoRows(err) {
		return nil, core.ErrNotFound("Employee")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return p, nil
}

// downlineCTE lists the people below manager $2 (direct reports and everyone under them) in tenant $1.
var downlineCTE = `WITH RECURSIVE down(id, depth) AS (
	SELECT e.id, 1 FROM employees e WHERE e.tenant_id=$1 AND e.manager_id=$2 AND e.id<>$2
	UNION ALL SELECT e.id, d.depth+1 FROM employees e JOIN down d ON e.manager_id=d.id WHERE e.tenant_id=$1 AND e.id<>$2 AND d.depth < ` + strconv.Itoa(maxDownlineDepth) + `)`

// reportPerson loads an employee only when they are below the manager in the reporting line and still employed (the team
// list hides people who left, so the detail and write routes do too). Anyone else is a 404.
func reportPerson(ctx contractshttp.Context, mgr uuid.UUID, id uuid.UUID) (*person, error) {
	p, err := scanPerson(core.DBFor(ctx).QueryRowContext(ctx, downlineCTE+` SELECT `+personCols+personFrom+` WHERE e.tenant_id=$1 AND e.id=$3 AND e.status <> 'terminated' AND e.id IN (SELECT id FROM down)`,
		core.TenantID(ctx), mgr, id))
	if talent.IsNoRows(err) {
		return nil, core.ErrNotFound("Employee")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return p, nil
}

// ---------- audit ----------

// auditView records that someone other than the owner opened a plan. It writes at most one row per
// actor, employee and hour so repeated page loads do not flood the log. The row is not sensitive.
func auditView(ctx contractshttp.Context, p *person, via string) {
	pr := core.PrincipalFrom(ctx)
	if pr == nil {
		return
	}
	actor := pr.UserID
	if pr.Impersonating {
		actor = pr.ImpersonatorID
	}
	var seen bool
	if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM audit_log WHERE tenant_id=$1 AND actor_id=$2 AND action='career.plan.view'
		AND object_type='employee' AND object_id=$3 AND occurred_at > now() - interval '1 hour')`, core.TenantID(ctx), actor, p.ID.String()).Scan(&seen); err == nil && seen {
		return
	}
	ent := p.EntityID
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "career.plan.view", ObjectType: "employee", ObjectID: p.ID.String(), EntityID: &ent,
		Meta: map[string]any{"via": via, "employee_id": p.ID.String()}})
}

func recordEvent(ctx contractshttp.Context, action, objType string, id uuid.UUID, entity *uuid.UUID, before, after any, meta map[string]any) {
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: action, ObjectType: objType, ObjectID: id.String(), EntityID: entity, Before: before, After: after, Meta: meta})
}

// pageCursor reads the three part cursor used by name ordered lists.
func nameCursor(pq core.PageQuery) (last, first string, id uuid.UUID, has bool, err error) {
	if len(pq.Cursor) == 0 {
		return "", "", uuid.Nil, false, nil
	}
	if len(pq.Cursor) != 3 {
		return "", "", uuid.Nil, false, core.ErrValidation(map[string]string{"cursor": "is invalid"})
	}
	id, e := uuid.Parse(pq.Cursor[2])
	if e != nil {
		return "", "", uuid.Nil, false, core.ErrValidation(map[string]string{"cursor": "is invalid"})
	}
	return pq.Cursor[0], pq.Cursor[1], id, true, nil
}

// bindOptional is Bind for bodies that may be left out completely (every field has a default).
func bindOptional(ctx contractshttp.Context, dst any) error {
	r := ctx.Request().Origin()
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return nil
	}
	return core.Bind(ctx, dst)
}
