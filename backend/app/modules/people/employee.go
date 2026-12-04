package people

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// empRec is one employee row joined with the names every screen needs (one query, no N+1).
type empRec struct {
	IncompleteSteps []string // onboarding handlers that failed at hire (not a column)
	ID              uuid.UUID
	Number          string
	First, Last     string
	Preferred       string
	Email           string
	PersonalEmail   string
	Phone           string
	EntityID        uuid.UUID
	EntityName      string
	EntityCode      string
	DeptID          uuid.NullUUID
	Dept            string
	DeptPath        string // root-to-leaf names, for example "Finance / Settlements"
	GradeID         uuid.NullUUID
	Grade           string
	LocID           uuid.NullUUID
	Loc             string
	CCID            uuid.NullUUID
	CC              string
	ManagerID       uuid.NullUUID
	ManagerName     string
	UserID          uuid.NullUUID
	Title           string
	EmpType         string
	Status          string // database vocabulary: onboarding, active, on_leave, notice, terminated
	Start           time.Time
	Probation       sql.NullTime
	End             sql.NullTime
	Country         string
	Currency        string
	Created         time.Time
	Updated         time.Time
}

const empCols = `e.id, e.employee_number, e.first_name, e.last_name, coalesce(e.preferred_name,''), e.work_email, coalesce(e.personal_email,''), coalesce(e.phone,''),
 e.entity_id, en.name, en.code, e.department_id, coalesce(d.name,''), e.grade_id, coalesce(g.name,''), e.location_id, coalesce(l.name,''),
 e.cost_centre_id, coalesce(cc.name,''), e.manager_id, coalesce(m.first_name || ' ' || m.last_name,''), e.user_id,
 e.job_title, e.employment_type, e.status, e.start_date, e.probation_end, e.end_date, e.country, e.pay_currency, e.created_at, e.updated_at, coalesce(dp.path,'')`

const empFrom = ` FROM employees e
 JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
 LEFT JOIN departments d ON d.tenant_id = e.tenant_id AND d.id = e.department_id
 LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
 LEFT JOIN grades g ON g.tenant_id = e.tenant_id AND g.id = e.grade_id
 LEFT JOIN locations l ON l.tenant_id = e.tenant_id AND l.id = e.location_id
 LEFT JOIN cost_centres cc ON cc.tenant_id = e.tenant_id AND cc.id = e.cost_centre_id
 LEFT JOIN employees m ON m.tenant_id = e.tenant_id AND m.id = e.manager_id`

type rowScanner interface{ Scan(...any) error }

func scanEmp(r rowScanner, extra ...any) (*empRec, error) {
	var e empRec
	dest := []any{&e.ID, &e.Number, &e.First, &e.Last, &e.Preferred, &e.Email, &e.PersonalEmail, &e.Phone,
		&e.EntityID, &e.EntityName, &e.EntityCode, &e.DeptID, &e.Dept, &e.GradeID, &e.Grade, &e.LocID, &e.Loc,
		&e.CCID, &e.CC, &e.ManagerID, &e.ManagerName, &e.UserID,
		&e.Title, &e.EmpType, &e.Status, &e.Start, &e.Probation, &e.End, &e.Country, &e.Currency, &e.Created, &e.Updated, &e.DeptPath}
	dest = append(dest, extra...)
	if err := r.Scan(dest...); err != nil {
		return nil, err
	}
	return &e, nil
}

func (e *empRec) name() string {
	return fullName(e.First, e.Last)
}

// apiStatus maps the database vocabulary to the one the screens use.
func apiStatus(s string) string {
	switch s {
	case "onboarding":
		return "pre_hire"
	case "notice":
		return "leaving"
	}
	return s
}

func getEmployee(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, lock bool) (*empRec, error) {
	q := `SELECT ` + empCols + empFrom + ` WHERE e.tenant_id = $1 AND e.id = $2`
	if lock {
		q += ` FOR UPDATE OF e`
	}
	e, err := scanEmp(db.QueryRowContext(ctx, q, tenant, id))
	if isNoRows(err) {
		return nil, core.ErrNotFound("Employee")
	}
	if err != nil {
		return nil, err
	}
	return e, nil
}

// getEmployeeScoped is getEmployee with an access scope applied in SQL (object level authorisation).
func getEmployeeScoped(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, scope core.Scope) (*empRec, error) {
	where, sargs := scope.SQL("e.user_id", "e.entity_id", 3)
	args := append([]any{tenant, id}, sargs...)
	e, err := scanEmp(db.QueryRowContext(ctx, `SELECT `+empCols+empFrom+` WHERE e.tenant_id = $1 AND e.id = $2 AND `+where, args...))
	if isNoRows(err) {
		return nil, core.ErrNotFound("Employee")
	}
	if err != nil {
		return nil, err
	}
	return e, nil
}

// employeeIDForUser returns the employee record linked to a login user.
func employeeIDForUser(ctx context.Context, db core.DBTX, tenant, user uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM employees WHERE tenant_id = $1 AND user_id = $2`, tenant, user).Scan(&id)
	if isNoRows(err) {
		return uuid.Nil, core.ErrNotFound("Employee record")
	}
	return id, err
}

// ---------- query builder ----------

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

func (b *qb) next() int { return len(b.args) + 1 }

func (b *qb) where() string {
	if len(b.conds) == 0 {
		return "TRUE"
	}
	return strings.Join(b.conds, " AND ")
}

// listFilter holds the optional filters shared by the admin list, export, directory and team views.
type listFilter struct {
	Q         string
	Entity    string
	Dept      string // department id, code or name; matches that department and (unless ExactDept) everything below it
	ExactDept bool   // include_descendants=false
	Location  string
	Status    string
	Country   string
	ManagerID *uuid.UUID
	IDs       []uuid.UUID
	Sort      string
	Directory bool // current staff only (hides pre-hires and leavers)
	Current   bool // everyone who has not left (includes pre-hires)
}

func (f *listFilter) apply(b *qb, now time.Time) error {
	for _, tok := range strings.Fields(strings.ToLower(f.Q)) {
		if len([]rune(tok)) > 60 {
			tok = string([]rune(tok)[:60])
		}
		b.add(`e.search_text LIKE ?`, "%"+core.EscapeLike(tok)+"%")
		if len(b.args) > 12 {
			break
		}
	}
	if f.Entity != "" {
		if id, err := uuid.Parse(f.Entity); err == nil {
			b.add(`e.entity_id = ?`, id)
		} else {
			b.add(`(upper(en.code) = upper(?) OR lower(en.name) = lower(?))`, f.Entity, f.Entity)
		}
	}
	if f.Dept != "" {
		if id, err := uuid.Parse(f.Dept); err == nil {
			b.add(core.DeptFilterSQL("e.department_id", "?", !f.ExactDept), id)
		} else {
			b.add(core.DeptNameSubtreeSQL("e.department_id", "?", "?", !f.ExactDept), f.Dept, f.Dept)
		}
	}
	if f.Location != "" {
		if id, err := uuid.Parse(f.Location); err == nil {
			b.add(`e.location_id = ?`, id)
		} else {
			b.add(`(upper(l.code) = upper(?) OR lower(l.name) = lower(?))`, f.Location, f.Location)
		}
	}
	if f.Country != "" {
		if len(f.Country) != 2 {
			return core.ErrValidation(map[string]string{"country": "must be a 2 letter country code"})
		}
		b.add(`e.country = ?`, strings.ToUpper(f.Country))
	}
	if f.ManagerID != nil {
		b.add(`e.manager_id = ?`, *f.ManagerID)
	}
	if len(f.IDs) > 0 {
		b.add(`e.id = ANY(?::uuid[])`, uuidArray(f.IDs))
	}
	switch strings.ToLower(f.Status) {
	case "":
	case "active":
		b.add(`e.status = 'active'`)
	case "probation":
		b.add(`e.status = 'active' AND e.probation_end >= ?`, now)
	case "on_leave":
		b.add(`e.status = 'on_leave'`)
	case "pre_hire", "onboarding":
		b.add(`e.status = 'onboarding'`)
	case "leaving", "notice", "exiting", "offboarding":
		b.add(`e.status = 'notice'`)
	case "terminated":
		b.add(`e.status = 'terminated'`)
	default:
		return core.ErrValidation(map[string]string{"status": "must be active, probation, on_leave, pre_hire, leaving or terminated"})
	}
	if f.Directory {
		b.add(`e.status IN ('active','on_leave','notice')`)
	}
	if f.Current {
		b.add(`e.status <> 'terminated'`)
	}
	return nil
}

type sortSpec struct {
	exprs []string // select expressions used for cursor values (text)
	casts []string // cast applied to each cursor placeholder
	order string
	cmpA  string // row comparison left side
}

var sorts = map[string]sortSpec{
	"name":        {[]string{"lower(e.last_name)", "lower(e.first_name)", "e.id::text"}, []string{"", "", "::uuid"}, "lower(e.last_name), lower(e.first_name), e.id", "(lower(e.last_name), lower(e.first_name), e.id)"},
	"-name":       {[]string{"lower(e.last_name)", "lower(e.first_name)", "e.id::text"}, []string{"", "", "::uuid"}, "lower(e.last_name) DESC, lower(e.first_name) DESC, e.id DESC", "(lower(e.last_name), lower(e.first_name), e.id)"},
	"start_date":  {[]string{"e.start_date::text", "e.id::text"}, []string{"::date", "::uuid"}, "e.start_date, e.id", "(e.start_date, e.id)"},
	"-start_date": {[]string{"e.start_date::text", "e.id::text"}, []string{"::date", "::uuid"}, "e.start_date DESC, e.id DESC", "(e.start_date, e.id)"},
	"number":      {[]string{"e.employee_number"}, []string{""}, "e.employee_number", "(e.employee_number)"},
}

// listEmployees runs one keyset-paginated query. It returns the page, the next cursor ("" when done)
// and, on the first page only, the filtered total.
func listEmployees(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, f listFilter, pq core.PageQuery) ([]*empRec, string, *int64, error) {
	if f.Sort == "" {
		f.Sort = "name"
	}
	sp, ok := sorts[f.Sort]
	if !ok {
		return nil, "", nil, core.ErrValidation(map[string]string{"sort": "must be one of name, -name, start_date, -start_date, number"})
	}
	b := &qb{}
	b.add(`e.tenant_id = ?`, tenant)
	if scope != nil {
		where, sargs := scope.SQL("e.user_id", "e.entity_id", b.next())
		b.args = append(b.args, sargs...)
		b.conds = append(b.conds, where)
	}
	if err := f.apply(b, today()); err != nil {
		return nil, "", nil, err
	}
	var total *int64
	if len(pq.Cursor) == 0 && pq.Page == 0 {
		var n int64
		if err := db.QueryRowContext(ctx, `SELECT count(*)`+empFrom+` WHERE `+b.where(), b.args...).Scan(&n); err != nil {
			return nil, "", nil, err
		}
		total = &n
	}
	if len(pq.Cursor) > 0 {
		if len(pq.Cursor) != len(sp.exprs) {
			return nil, "", nil, core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		ph := make([]string, len(pq.Cursor))
		for i, v := range pq.Cursor {
			b.args = append(b.args, v)
			ph[i] = "$" + strconv.Itoa(len(b.args)) + sp.casts[i]
		}
		op := ">"
		if strings.HasPrefix(f.Sort, "-") {
			op = "<"
		}
		b.conds = append(b.conds, fmt.Sprintf("%s %s (%s)", sp.cmpA, op, strings.Join(ph, ",")))
	}
	order := sp.order
	limit := pq.Limit + 1
	b.args = append(b.args, limit)
	q := `SELECT ` + empCols + `, ` + strings.Join(sp.exprs, ", ") + empFrom + ` WHERE ` + b.where() + ` ORDER BY ` + order + ` LIMIT $` + strconv.Itoa(len(b.args))
	if pq.Page > 0 {
		b.args = append(b.args, pq.Offset)
		q += ` OFFSET $` + strconv.Itoa(len(b.args))
	}
	rows, err := db.QueryContext(ctx, q, b.args...)
	if err != nil {
		return nil, "", nil, err
	}
	defer rows.Close()
	var out []*empRec
	var curs [][]string
	for rows.Next() {
		keys := make([]string, len(sp.exprs))
		extra := make([]any, len(keys))
		for i := range keys {
			extra[i] = &keys[i]
		}
		e, err := scanEmp(rows, extra...)
		if err != nil {
			return nil, "", nil, err
		}
		out = append(out, e)
		curs = append(curs, keys)
	}
	if err := rows.Err(); err != nil {
		return nil, "", nil, err
	}
	next := ""
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		next = core.EncodeCursor(curs[pq.Limit-1]...)
	}
	return out, next, total, nil
}

// ---------- reference resolution ----------

// refTables maps a reference kind to its table; only these static names are ever put in SQL.
var refTables = map[string]string{"departments": "departments", "grades": "grades", "locations": "locations", "cost_centres": "cost_centres"}

// resolveRef accepts a uuid, a code or a name and returns the id of the reference row in this tenant.
func resolveRef(ctx context.Context, db core.DBTX, tenant uuid.UUID, kind, field, value string) (uuid.UUID, error) {
	table, ok := refTables[kind]
	if !ok {
		return uuid.Nil, core.ErrInternal(fmt.Errorf("unknown reference kind %q", kind))
	}
	value = strings.TrimSpace(value)
	if id, err := uuid.Parse(value); err == nil {
		var got uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&got)
		if isNoRows(err) {
			return uuid.Nil, core.ErrValidation(map[string]string{field: "does not exist"})
		}
		return got, err
	}
	if kind == "departments" {
		return resolveDepartmentName(ctx, db, tenant, field, value)
	}
	var got uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE tenant_id = $1 AND (upper(code) = upper($2) OR lower(name) = lower($2)) ORDER BY code LIMIT 1`, tenant, value).Scan(&got)
	if isNoRows(err) {
		return uuid.Nil, core.ErrValidation(map[string]string{field: "was not found"})
	}
	return got, err
}

// resolveDepartmentName finds a department from text: its code first, then its full path ("Finance / Settlements"), then
// its plain name. Names repeat in a hierarchy, so a name that matches several departments is an error that asks for the
// code or path instead of silently picking one.
func resolveDepartmentName(ctx context.Context, db core.DBTX, tenant uuid.UUID, field, value string) (uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, `SELECT d.id, CASE WHEN upper(d.code) = upper($2) THEN 1 WHEN lower(dp.path) = lower($2) THEN 2 ELSE 3 END AS rank
		FROM departments d JOIN department_paths dp ON dp.tenant_id = d.tenant_id AND dp.id = d.id
		WHERE d.tenant_id = $1 AND (upper(d.code) = upper($2) OR lower(dp.path) = lower($2) OR lower(d.name) = lower($2)) ORDER BY rank, d.code`, tenant, value)
	if err != nil {
		return uuid.Nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	best := 0
	for rows.Next() {
		var id uuid.UUID
		var rank int
		if err := rows.Scan(&id, &rank); err != nil {
			return uuid.Nil, err
		}
		if best == 0 {
			best = rank
		}
		if rank == best {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return uuid.Nil, err
	}
	switch len(ids) {
	case 0:
		return uuid.Nil, core.ErrValidation(map[string]string{field: "was not found"})
	case 1:
		return ids[0], nil
	}
	return uuid.Nil, core.ErrValidation(map[string]string{field: "matches more than one department; use the department code or its full path such as \"Finance / Settlements\""})
}

func resolveEntity(ctx context.Context, db core.DBTX, tenant uuid.UUID, field, value string) (uuid.UUID, string, string, error) {
	value = strings.TrimSpace(value)
	var id uuid.UUID
	var country, currency string
	var err error
	if u, perr := uuid.Parse(value); perr == nil {
		err = db.QueryRowContext(ctx, `SELECT id, country, currency FROM entities WHERE tenant_id = $1 AND id = $2 AND status = 'active'`, tenant, u).Scan(&id, &country, &currency)
	} else {
		err = db.QueryRowContext(ctx, `SELECT id, country, currency FROM entities WHERE tenant_id = $1 AND status = 'active' AND (upper(code) = upper($2) OR lower(name) = lower($2))`, tenant, value).Scan(&id, &country, &currency)
	}
	if isNoRows(err) {
		return uuid.Nil, "", "", core.ErrValidation(map[string]string{field: "was not found"})
	}
	return id, country, currency, err
}

// checkManager makes sure the manager exists, is not the employee and would not create a reporting loop.
func checkManager(ctx context.Context, db core.DBTX, tenant, employee, manager uuid.UUID) error {
	if manager == employee {
		return core.ErrValidation(map[string]string{"manager_id": "an employee cannot manage themselves"})
	}
	var status string
	err := db.QueryRowContext(ctx, `SELECT status FROM employees WHERE tenant_id = $1 AND id = $2`, tenant, manager).Scan(&status)
	if isNoRows(err) {
		return core.ErrValidation(map[string]string{"manager_id": "was not found"})
	}
	if err != nil {
		return err
	}
	if status == "terminated" {
		return core.ErrValidation(map[string]string{"manager_id": "has left the company"})
	}
	if employee == uuid.Nil {
		return nil
	}
	var loop bool
	err = db.QueryRowContext(ctx, `WITH RECURSIVE chain AS (
		SELECT id, manager_id, 1 AS depth FROM employees WHERE tenant_id = $1 AND id = $2
		UNION ALL
		SELECT p.id, p.manager_id, c.depth + 1 FROM employees p JOIN chain c ON p.tenant_id = $1 AND p.id = c.manager_id WHERE c.depth < 50
	) SELECT EXISTS (SELECT 1 FROM chain WHERE id = $3)`, tenant, manager, employee).Scan(&loop)
	if err != nil {
		return err
	}
	if loop {
		return core.ErrValidation(map[string]string{"manager_id": "would create a reporting loop"})
	}
	return nil
}
