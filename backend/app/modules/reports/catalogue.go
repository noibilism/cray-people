package reports

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// colType drives how a column is scanned from the database and formatted in exports.
type colType string

const (
	tText     colType = "text"
	tInt      colType = "int"
	tMoney    colType = "money" // bigint minor units; the row carries a "currency" column
	tNumber   colType = "number"
	tPercent  colType = "percent"
	tDate     colType = "date"
	tDateTime colType = "datetime"
	tBool     colType = "bool"
)

// payPerm is the permission that unlocks salary and payroll figures everywhere in this module.
const payPerm = "payroll:read"

// Column is one output column of a report or dataset.
type Column struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Type  colType `json:"type"`
	// Perm, when set, hides the column from callers without that permission (for example payroll:read).
	Perm string `json:"-"`
	// Sum marks columns that add up (counts and money); totals are computed per currency.
	Sum bool `json:"sum,omitempty"`
	// Filterable and Groupable are used by the builder datasets.
	Filterable bool `json:"filterable,omitempty"`
	Groupable  bool `json:"groupable,omitempty"`
	// Expr is the SQL expression of a dataset column (static text, never user input).
	Expr string `json:"-"`
}

// colView is the JSON form of a column in catalogue responses (adds the sensitive flag).
type colView struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Type       colType `json:"type"`
	Sensitive  bool    `json:"sensitive,omitempty"`
	Sum        bool    `json:"sum,omitempty"`
	Filterable bool    `json:"filterable,omitempty"`
	Groupable  bool    `json:"groupable,omitempty"`
}

func viewColumns(cols []Column) []colView {
	out := make([]colView, len(cols))
	for i, c := range cols {
		out[i] = colView{Key: c.Key, Label: c.Label, Type: c.Type, Sensitive: c.Perm != "", Sum: c.Sum, Filterable: c.Filterable, Groupable: c.Groupable}
	}
	return out
}

// ParamType is the type of a report parameter.
type ParamType string

const (
	pDate     ParamType = "date"  // YYYY-MM-DD
	pMonth    ParamType = "month" // YYYY-MM
	pYear     ParamType = "year"
	pUUID     ParamType = "uuid"
	pEnum     ParamType = "enum"
	pString   ParamType = "string"
	pCurrency ParamType = "currency"
	pInt      ParamType = "int"
	pBool     ParamType = "bool"
)

// Param declares one accepted parameter of a report.
type Param struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Type     ParamType `json:"type"`
	Enum     []string  `json:"enum,omitempty"`
	Required bool      `json:"required,omitempty"`
	// Default is applied when the caller omits the parameter. "today", "year_start", "-90d" (days ago),
	// "-12m" (months ago, for month parameters) and "this_month" are understood for dates and months.
	Default string `json:"default,omitempty"`
	Ref     string `json:"ref,omitempty"` // lookup for uuid params: entity, department, cycle ...
}

// Report is one entry of the catalogue.
type Report struct {
	Key         string
	Title       string
	Description string
	Category    string
	Module      string
	// Perm is the admin permission needed on top of reports:read.
	Perm   string
	Params []Param
	Cols   []Column
	// Sort is the default sort ("-period" is descending). Tie columns make paging deterministic.
	Sort string
	Tie  []string
	// Build writes the SELECT (columns exactly as Cols, in order, aliased to the keys).
	Build func(q *qb) string
	// Pay marks reports whose every row is payroll data: they additionally need payroll:read.
	Pay bool
	// NoTotals skips the totals query.
	NoTotals bool
}

var (
	catalogue    []*Report
	catalogueIdx = map[string]*Report{}
)

func register(r *Report) {
	if _, dup := catalogueIdx[r.Key]; dup {
		panic("reports: duplicate report key " + r.Key)
	}
	catalogue = append(catalogue, r)
	catalogueIdx[r.Key] = r
}

// Lookup returns a catalogue report by key.
func lookup(key string) (*Report, bool) {
	r, ok := catalogueIdx[key]
	return r, ok
}

// allowed reports whether the principal may see and run r.
func (r *Report) allowed(p *core.Principal) bool {
	if p == nil || !p.Has("reports:read") || !p.Has(r.Perm) {
		return false
	}
	if r.Pay && !p.Has(payPerm) {
		return false
	}
	return true
}

// visibleCols are the columns the principal may see.
func (r *Report) visibleCols(p *core.Principal) []Column { return visible(r.Cols, p) }

func visible(cols []Column, p *core.Principal) []Column {
	out := make([]Column, 0, len(cols))
	for _, c := range cols {
		if c.Perm == "" || (p != nil && p.Has(c.Perm)) {
			out = append(out, c)
		}
	}
	return out
}

func colIndex(cols []Column, key string) int {
	for i, c := range cols {
		if c.Key == key {
			return i
		}
	}
	return -1
}

// ---------------------------------------------------------------------------------------------
// Query builder
// ---------------------------------------------------------------------------------------------

// deptLevelCap clamps dept_level to the depth the hierarchy allows.
func deptLevelCap(n int) int {
	if n < 1 {
		return 1
	}
	if n > core.MaxDepartmentDepth {
		return core.MaxDepartmentDepth
	}
	return n
}

// qb carries the bound arguments and parsed parameters while a report SQL text is assembled.
// Every value goes through arg(): report builders never concatenate request data.
type qb struct {
	args   []any
	p      map[string]any
	scope  core.Scope
	canPay bool
	today  time.Time
}

func newQB(tenant uuid.UUID, scope core.Scope, canPay bool, params map[string]any) *qb {
	return &qb{args: []any{tenant}, p: params, scope: scope, canPay: canPay, today: nowFn().UTC().Truncate(24 * time.Hour)}
}

// nowFn exists so tests can pin the clock.
var nowFn = time.Now

func (q *qb) arg(v any) string {
	q.args = append(q.args, v)
	return "$" + strconv.Itoa(len(q.args))
}

func (q *qb) has(k string) bool { _, ok := q.p[k]; return ok }

func (q *qb) str(k string) string { s, _ := q.p[k].(string); return s }

func (q *qb) num(k string) int { n, _ := q.p[k].(int); return n }

func (q *qb) flag(k string) bool { b, _ := q.p[k].(bool); return b }

func (q *qb) date(k string) time.Time { t, _ := q.p[k].(time.Time); return t }

// eq returns " AND col = $n" when the parameter is present, else "".
func (q *qb) eq(col, key string) string {
	v, ok := q.p[key]
	if !ok {
		return ""
	}
	return " AND " + col + " = " + q.arg(v)
}

// dept returns " AND <col> in department" for the department parameter. With include_descendants (default true) a
// parent department also matches everything below it; false is an exact match. col is the department id column.
func (q *qb) dept(col string) string {
	v, ok := q.p["department"]
	if !ok {
		return ""
	}
	incl := true
	if b, ok := q.p["include_descendants"].(bool); ok {
		incl = b
	}
	return " AND " + core.DeptFilterSQL(col, q.arg(v), incl)
}

// deptLabel is the SQL text that names a department in a group-by report: its full path ("Finance / Settlements"),
// or with dept_level=n the path cut to its first n levels, so a report can roll everything up to Finance. alias is a
// join of department_paths. The level is an integer parsed and clamped by this package, so it is inlined, not bound.
func (q *qb) deptLabel(alias string) string { return q.deptLabelOr(alias, "") }

// deptLabelOr is deptLabel with a text fallback for rows that have no department id (free text or a name snapshot).
func (q *qb) deptLabelOr(alias, fallback string) string {
	fb := ""
	if fallback != "" {
		fb = `nullif(` + fallback + `, ''), `
	}
	if n := q.num("dept_level"); n > 0 {
		return `coalesce(array_to_string((` + alias + `.names)[1:` + strconv.Itoa(deptLevelCap(n)) + `], ' / '), ` + fb + `'No department')`
	}
	return `coalesce(` + alias + `.path, ` + fb + `'No department')`
}

// vacancyDeptLabel names a vacancy's department in group-by reports (the vdp join, else the free text).
func (q *qb) vacancyDeptLabel() string { return q.deptLabelOr("vdp", "v.department") }

// deptSnapshot is dept for tables that keep both a department id and the department name as it was when the row
// was written (payroll lines). Rows without an id fall back to matching the name of the chosen department tree.
func (q *qb) deptSnapshot(idCol, nameCol string) string {
	v, ok := q.p["department"]
	if !ok {
		return ""
	}
	incl := true
	if b, ok := q.p["include_descendants"].(bool); ok {
		incl = b
	}
	return " AND " + core.DeptSnapshotFilterSQL(idCol, nameCol, q.arg(v), incl)
}

// dateRange returns conditions col >= from and col < to+1day for date parameters from/to when present.
func (q *qb) dateRange(col, from, to string) string {
	s := ""
	if v, ok := q.p[from]; ok {
		s += " AND " + col + " >= " + q.arg(v)
	}
	if v, ok := q.p[to]; ok {
		s += " AND " + col + " < " + q.arg(v.(time.Time).AddDate(0, 0, 1))
	}
	return s
}

// entityScope restricts col to the entities the caller's grant covers. Group scope is unrestricted.
func (q *qb) entityScope(col string) string {
	clause, a := q.scope.SQL("", col, len(q.args)+1)
	q.args = append(q.args, a...)
	if clause == "TRUE" {
		return "TRUE"
	}
	return "(" + clause + ")"
}

// ---------------------------------------------------------------------------------------------
// Parameter parsing
// ---------------------------------------------------------------------------------------------

var (
	monthRe    = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	textRe     = regexp.MustCompile(`^[A-Za-z0-9_. :/-]{1,60}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
)

// parseParams validates raw (string valued) parameters against the declaration. Unknown keys are
// rejected, required keys enforced and defaults applied. The result holds typed values.
func parseParams(decl []Param, raw map[string]string, today time.Time) (map[string]any, error) {
	out := map[string]any{}
	errs := map[string]string{}
	known := map[string]Param{}
	for _, d := range decl {
		known[d.Key] = d
	}
	for k := range raw {
		if _, ok := known[k]; !ok {
			errs[k] = "is not a parameter of this report"
		}
	}
	for _, d := range decl {
		s, given := raw[d.Key]
		s = strings.TrimSpace(s)
		if !given || s == "" {
			if d.Default != "" {
				s = resolveDefault(d, today)
			} else if d.Required {
				errs[d.Key] = "is required"
				continue
			} else {
				continue
			}
		}
		v, err := parseParam(d, s)
		if err != nil {
			errs[d.Key] = err.Error()
			continue
		}
		out[d.Key] = v
	}
	if len(errs) > 0 {
		return nil, core.ErrValidation(errs)
	}
	// from must not follow to
	if f, ok1 := out["from"].(time.Time); ok1 {
		if t, ok2 := out["to"].(time.Time); ok2 && f.After(t) {
			return nil, core.ErrValidation(map[string]string{"to": "must not be before from"})
		}
	}
	if f, ok1 := out["from_month"].(time.Time); ok1 {
		if t, ok2 := out["to_month"].(time.Time); ok2 && f.After(t) {
			return nil, core.ErrValidation(map[string]string{"to_month": "must not be before from_month"})
		}
	}
	return out, nil
}

func resolveDefault(d Param, today time.Time) string {
	switch {
	case d.Default == "today":
		return today.Format("2006-01-02")
	case d.Default == "year_start":
		return fmt.Sprintf("%04d-01-01", today.Year())
	case d.Default == "this_month" && d.Type == pMonth:
		return today.Format("2006-01")
	case d.Default == "this_year" && d.Type == pYear:
		return strconv.Itoa(today.Year())
	case strings.HasSuffix(d.Default, "d") && strings.HasPrefix(d.Default, "-"):
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(d.Default, "-"), "d"))
		return today.AddDate(0, 0, -n).Format("2006-01-02")
	case strings.HasSuffix(d.Default, "m") && strings.HasPrefix(d.Default, "-"):
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(d.Default, "-"), "m"))
		t := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -n, 0)
		if d.Type == pMonth {
			return t.Format("2006-01")
		}
		return t.Format("2006-01-02")
	}
	return d.Default
}

func parseParam(d Param, s string) (any, error) {
	if len(s) > 100 {
		return nil, fmt.Errorf("is too long")
	}
	switch d.Type {
	case pDate:
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return nil, fmt.Errorf("must be a date (YYYY-MM-DD)")
		}
		if t.Year() < 1990 || t.Year() > 2100 {
			return nil, fmt.Errorf("is out of range")
		}
		return t, nil
	case pMonth:
		if !monthRe.MatchString(s) {
			return nil, fmt.Errorf("must be a month (YYYY-MM)")
		}
		t, _ := time.Parse("2006-01", s)
		if t.Year() < 1990 || t.Year() > 2100 {
			return nil, fmt.Errorf("is out of range")
		}
		return t, nil
	case pYear:
		n, err := strconv.Atoi(s)
		if err != nil || n < 1990 || n > 2100 {
			return nil, fmt.Errorf("must be a year")
		}
		return n, nil
	case pInt:
		n, err := strconv.Atoi(s)
		if err != nil || n < -1000000 || n > 1000000 {
			return nil, fmt.Errorf("must be a whole number")
		}
		return n, nil
	case pUUID:
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("must be an id")
		}
		return id.String(), nil
	case pBool:
		switch strings.ToLower(s) {
		case "true", "1", "yes":
			return true, nil
		case "false", "0", "no":
			return false, nil
		}
		return nil, fmt.Errorf("must be true or false")
	case pEnum:
		for _, e := range d.Enum {
			if e == s {
				return s, nil
			}
		}
		return nil, fmt.Errorf("must be one of %s", strings.Join(d.Enum, ", "))
	case pCurrency:
		u := strings.ToUpper(s)
		if !currencyRe.MatchString(u) {
			return nil, fmt.Errorf("must be a 3 letter currency code")
		}
		return u, nil
	default: // string
		if !textRe.MatchString(s) {
			return nil, fmt.Errorf("is invalid")
		}
		return s, nil
	}
}

// rawParams flattens a JSON/loosely typed parameter map to strings.
func rawParams(in map[string]any) (map[string]string, error) {
	out := make(map[string]string, len(in))
	for k, v := range in {
		switch t := v.(type) {
		case nil:
		case string:
			out[k] = t
		case bool:
			out[k] = strconv.FormatBool(t)
		case float64:
			if t == float64(int64(t)) {
				out[k] = strconv.FormatInt(int64(t), 10)
			} else {
				return nil, core.ErrValidation(map[string]string{k: "must be a string, number or boolean"})
			}
		default:
			return nil, core.ErrValidation(map[string]string{k: "must be a string, number or boolean"})
		}
	}
	return out, nil
}

// categories in display order.
func categoryOrder(c string) int {
	switch c {
	case "People":
		return 1
	case "Payroll":
		return 2
	case "Expenses":
		return 3
	case "Time off":
		return 4
	case "Benefits":
		return 5
	case "Recruitment":
		return 6
	case "Learning":
		return 7
	case "Performance":
		return 8
	case "Engagement":
		return 9
	case "Assets":
		return 10
	case "Access":
		return 11
	case "Compliance":
		return 12
	}
	return 99
}

func sortedCatalogue() []*Report {
	out := append([]*Report(nil), catalogue...)
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := categoryOrder(out[i].Category), categoryOrder(out[j].Category); a != b {
			return a < b
		}
		return out[i].Title < out[j].Title
	})
	return out
}
