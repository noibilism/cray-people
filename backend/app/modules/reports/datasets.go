package reports

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"crayhr/app/core"
)

// Dataset is a row level source for the report builder. Its SQL selects every column under the key
// as alias; the builder only ever references those aliases, which are validated against this list.
type Dataset struct {
	ID    string
	Label string
	Perm  string
	Cols  []Column
	Build func(q *qb) string
}

// Filter is one builder condition.
type Filter struct {
	Column string `json:"column" validate:"required,max=60"`
	Op     string `json:"op" validate:"required,oneof=eq neq contains gt gte lt lte in is_null not_null"`
	Value  string `json:"value" validate:"max=300"`
}

// Definition is a builder report: a dataset, the columns to show, filters, one grouping and a sort.
type Definition struct {
	Dataset string   `json:"dataset" validate:"required,max=60"`
	Columns []string `json:"columns" validate:"required,min=1,max=30,dive,max=60"`
	Filters []Filter `json:"filters" validate:"omitempty,max=10,dive"`
	GroupBy string   `json:"group_by" validate:"max=60"`
	SortBy  string   `json:"sort_by" validate:"max=60"`
	SortDir string   `json:"sort_dir" validate:"omitempty,oneof=asc desc"`
	Formats []string `json:"formats" validate:"omitempty,max=3,dive,oneof=csv xlsx"`
}

var datasets = map[string]*Dataset{}

func registerDataset(d *Dataset) {
	for i := range d.Cols {
		d.Cols[i].Filterable, d.Cols[i].Groupable = true, d.Cols[i].Type == tText || d.Cols[i].Type == tDate || d.Cols[i].Type == tBool
	}
	datasets[d.ID] = d
}

func sortedDatasets() []*Dataset {
	out := make([]*Dataset, 0, len(datasets))
	for _, d := range datasets {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

func (d *Dataset) allowed(p *core.Principal) bool {
	return p != nil && p.Has("reports:read") && p.Has(d.Perm)
}

func init() {
	registerDataset(&Dataset{
		ID: "employees", Label: "Employees", Perm: "people:read",
		Cols: []Column{
			{Key: "employee_number", Label: "Employee no.", Type: tText}, {Key: "first_name", Label: "First name", Type: tText}, {Key: "last_name", Label: "Last name", Type: tText},
			{Key: "work_email", Label: "Work email", Type: tText}, {Key: "job_title", Label: "Job title", Type: tText}, {Key: "entity", Label: "Entity", Type: tText},
			{Key: "department", Label: "Department", Type: tText}, {Key: "grade", Label: "Grade", Type: tText}, {Key: "location", Label: "Location", Type: tText},
			{Key: "country", Label: "Country", Type: tText}, {Key: "status", Label: "Status", Type: tText}, {Key: "employment_type", Label: "Employment type", Type: tText},
			{Key: "start_date", Label: "Start date", Type: tDate}, {Key: "end_date", Label: "End date", Type: tDate}, {Key: "manager", Label: "Manager", Type: tText},
			{Key: "tenure_years", Label: "Tenure (years)", Type: tNumber},
		},
		Build: func(q *qb) string {
			return `SELECT e.employee_number, e.first_name, e.last_name, e.work_email, e.job_title, en.name AS entity, coalesce(d.path, '') AS department,
				coalesce(g.name, '') AS grade, coalesce(lo.name, '') AS location, e.country::text AS country, e.status, e.employment_type, e.start_date, e.end_date,
				coalesce(m.first_name || ' ' || m.last_name, '') AS manager,
				round((greatest(coalesce(e.end_date, ` + q.arg(q.today) + `::date) - e.start_date, 0) / 365.25)::numeric, 1) AS tenure_years
			FROM employees e JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
			LEFT JOIN department_paths d ON d.tenant_id = e.tenant_id AND d.id = e.department_id
			LEFT JOIN grades g ON g.tenant_id = e.tenant_id AND g.id = e.grade_id
			LEFT JOIN locations lo ON lo.tenant_id = e.tenant_id AND lo.id = e.location_id
			LEFT JOIN employees m ON m.tenant_id = e.tenant_id AND m.id = e.manager_id
			WHERE e.tenant_id = $1 AND ` + q.entityScope("e.entity_id")
		},
	})
	registerDataset(&Dataset{
		ID: "payroll_lines", Label: "Payroll lines (per employee per run)", Perm: payPerm,
		Cols: []Column{
			{Key: "period", Label: "Period", Type: tText, Perm: payPerm}, {Key: "entity", Label: "Entity", Type: tText, Perm: payPerm},
			{Key: "employee_number", Label: "Employee no.", Type: tText, Perm: payPerm}, {Key: "employee", Label: "Employee", Type: tText, Perm: payPerm},
			{Key: "department", Label: "Department", Type: tText, Perm: payPerm}, {Key: "run_status", Label: "Run status", Type: tText, Perm: payPerm},
			{Key: "currency", Label: "Currency", Type: tText, Perm: payPerm},
			{Key: "basic", Label: "Basic", Type: tMoney, Perm: payPerm}, {Key: "allowances", Label: "Allowances", Type: tMoney, Perm: payPerm},
			{Key: "bonus", Label: "Bonus", Type: tMoney, Perm: payPerm}, {Key: "gross", Label: "Gross", Type: tMoney, Perm: payPerm},
			{Key: "paye", Label: "PAYE", Type: tMoney, Perm: payPerm}, {Key: "pension_employee", Label: "Pension (employee)", Type: tMoney, Perm: payPerm},
			{Key: "pension_employer", Label: "Pension (employer)", Type: tMoney, Perm: payPerm}, {Key: "nhf", Label: "NHF", Type: tMoney, Perm: payPerm},
			{Key: "loans", Label: "Loan repayments", Type: tMoney, Perm: payPerm}, {Key: "total_deductions", Label: "Total deductions", Type: tMoney, Perm: payPerm},
			{Key: "net", Label: "Net pay", Type: tMoney, Perm: payPerm}, {Key: "employer_cost", Label: "Employer cost", Type: tMoney, Perm: payPerm},
		},
		Build: func(q *qb) string {
			return `SELECT r.period::text AS period, en.name AS entity, l.employee_number, l.employee_name AS employee, l.department, r.status AS run_status, l.currency::text AS currency,
				l.basic_minor AS basic, l.allowances_minor AS allowances, l.bonus_minor AS bonus, l.gross_minor AS gross, l.tax_minor AS paye,
				l.pension_employee_minor AS pension_employee, l.pension_employer_minor AS pension_employer, l.nhf_minor AS nhf, l.loans_minor AS loans,
				l.total_deductions_minor AS total_deductions, l.net_minor AS net, l.employer_cost_minor AS employer_cost
			FROM payroll_lines l JOIN payroll_runs r ON r.tenant_id = l.tenant_id AND r.id = l.run_id
			JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
			WHERE l.tenant_id = $1 AND ` + q.entityScope("r.entity_id")
		},
	})
	registerDataset(&Dataset{
		ID: "expenses", Label: "Expense claims", Perm: "expenses:read",
		Cols: []Column{
			{Key: "number", Label: "Claim", Type: tText}, {Key: "expense_date", Label: "Expense date", Type: tDate}, {Key: "employee", Label: "Employee", Type: tText},
			{Key: "entity", Label: "Entity", Type: tText}, {Key: "department", Label: "Department", Type: tText}, {Key: "category", Label: "Category", Type: tText},
			{Key: "merchant", Label: "Merchant", Type: tText}, {Key: "currency", Label: "Currency", Type: tText}, {Key: "amount", Label: "Amount", Type: tMoney},
			{Key: "status", Label: "Status", Type: tText}, {Key: "flags", Label: "Flags", Type: tText}, {Key: "receipts", Label: "Receipts", Type: tInt},
			{Key: "submitted_at", Label: "Submitted", Type: tDateTime}, {Key: "paid_at", Label: "Paid", Type: tDateTime},
		},
		Build: func(q *qb) string {
			return `SELECT c.claim_number AS number, c.expense_date, ` + empName + ` AS employee, en.name AS entity, coalesce(d.path, '') AS department,
				coalesce(cat.name, '') AS category, c.merchant, c.currency::text AS currency, c.amount_minor AS amount, c.status, array_to_string(c.flags, ', ') AS flags,
				c.receipts_count AS receipts, c.submitted_at, c.paid_at
			FROM expense_claims c JOIN employees e ON e.tenant_id = c.tenant_id AND e.id = c.employee_id
			JOIN entities en ON en.tenant_id = c.tenant_id AND en.id = c.entity_id
			LEFT JOIN department_paths d ON d.tenant_id = c.tenant_id AND d.id = c.department_id
			LEFT JOIN expense_categories cat ON cat.tenant_id = c.tenant_id AND cat.id = c.category_id
			WHERE c.tenant_id = $1 AND c.status <> 'draft' AND ` + q.entityScope("c.entity_id")
		},
	})
	registerDataset(&Dataset{
		ID: "leave_requests", Label: "Leave requests", Perm: "timeoff:manage",
		Cols: []Column{
			{Key: "employee_number", Label: "Employee no.", Type: tText}, {Key: "employee", Label: "Employee", Type: tText}, {Key: "entity", Label: "Entity", Type: tText},
			{Key: "department", Label: "Department", Type: tText}, {Key: "leave_type", Label: "Leave type", Type: tText}, {Key: "status", Label: "Status", Type: tText},
			{Key: "start_date", Label: "Start", Type: tDate}, {Key: "end_date", Label: "End", Type: tDate}, {Key: "days", Label: "Days", Type: tNumber},
			{Key: "requested_at", Label: "Requested", Type: tDateTime}, {Key: "decided_at", Label: "Decided", Type: tDateTime},
		},
		Build: func(q *qb) string {
			return `SELECT e.employee_number, ` + empName + ` AS employee, en.name AS entity, coalesce(d.path, '') AS department, lt.name AS leave_type, r.status,
				r.start_date, r.end_date, r.days, r.created_at AS requested_at, r.decided_at
			FROM leave_requests r JOIN employees e ON e.tenant_id = r.tenant_id AND e.id = r.employee_id
			JOIN leave_types lt ON lt.tenant_id = r.tenant_id AND lt.id = r.leave_type_id
			JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
			LEFT JOIN department_paths d ON d.tenant_id = e.tenant_id AND d.id = e.department_id
			WHERE r.tenant_id = $1 AND ` + q.entityScope("r.entity_id")
		},
	})
	registerDataset(&Dataset{
		ID: "assets", Label: "Assets", Perm: "assets:manage",
		Cols: []Column{
			{Key: "asset_tag", Label: "Asset tag", Type: tText}, {Key: "type", Label: "Type", Type: tText}, {Key: "make", Label: "Make", Type: tText},
			{Key: "model", Label: "Model", Type: tText}, {Key: "serial", Label: "Serial", Type: tText}, {Key: "status", Label: "Status", Type: tText},
			{Key: "condition", Label: "Condition", Type: tText}, {Key: "entity", Label: "Entity", Type: tText}, {Key: "assigned_to", Label: "Assigned to", Type: tText},
			{Key: "purchase_date", Label: "Purchased", Type: tDate}, {Key: "warranty_end", Label: "Warranty ends", Type: tDate},
			{Key: "currency", Label: "Currency", Type: tText}, {Key: "purchase_cost", Label: "Purchase cost", Type: tMoney},
		},
		Build: func(q *qb) string {
			return `SELECT a.asset_tag, a.type, a.make, a.model, a.serial, a.status, a.condition, en.name AS entity, coalesce(` + empName + `, '') AS assigned_to,
				a.purchase_date, a.warranty_end, a.purchase_currency::text AS currency, a.purchase_cost_minor AS purchase_cost
			FROM assets a JOIN entities en ON en.tenant_id = a.tenant_id AND en.id = a.entity_id
			LEFT JOIN employees e ON e.tenant_id = a.tenant_id AND e.id = a.assigned_employee_id
			WHERE a.tenant_id = $1 AND ` + q.entityScope("a.entity_id")
		},
	})
	registerDataset(&Dataset{
		ID: "learning", Label: "Course enrolments", Perm: "learning:manage",
		Cols: []Column{
			{Key: "employee", Label: "Employee", Type: tText}, {Key: "entity", Label: "Entity", Type: tText}, {Key: "department", Label: "Department", Type: tText},
			{Key: "course", Label: "Course", Type: tText}, {Key: "category", Label: "Category", Type: tText}, {Key: "mandatory", Label: "Mandatory", Type: tBool},
			{Key: "status", Label: "Status", Type: tText}, {Key: "progress_pct", Label: "Progress %", Type: tInt}, {Key: "enrolled_at", Label: "Enrolled", Type: tDateTime},
			{Key: "completed_at", Label: "Completed", Type: tDateTime}, {Key: "expires_at", Label: "Expires", Type: tDateTime}, {Key: "due_date", Label: "Due", Type: tDate},
		},
		Build: func(q *qb) string {
			return `SELECT ` + empName + ` AS employee, en.name AS entity, coalesce(d.path, '') AS department, c.title AS course, c.category, x.mandatory, x.status,
				x.progress_pct::int AS progress_pct, x.enrolled_at, x.completed_at, x.expires_at, x.due_date
			FROM learn_enrolments x JOIN learn_courses c ON c.tenant_id = x.tenant_id AND c.id = x.course_id
			JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id
			JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
			LEFT JOIN department_paths d ON d.tenant_id = e.tenant_id AND d.id = e.department_id
			WHERE x.tenant_id = $1 AND ` + q.entityScope("e.entity_id")
		},
	})
	registerDataset(&Dataset{
		ID: "applications", Label: "Job applications", Perm: "recruit:read",
		Cols: []Column{
			{Key: "candidate", Label: "Candidate", Type: tText}, {Key: "vacancy", Label: "Vacancy", Type: tText}, {Key: "department", Label: "Department", Type: tText},
			{Key: "stage", Label: "Stage", Type: tText}, {Key: "source", Label: "Source", Type: tText}, {Key: "applied_at", Label: "Applied", Type: tDateTime},
			{Key: "hired_at", Label: "Hired", Type: tDateTime}, {Key: "days_to_hire", Label: "Days to hire", Type: tNumber},
		},
		Build: func(q *qb) string {
			return `SELECT c.first_name || ' ' || c.last_name AS candidate, v.title AS vacancy, coalesce(vdp.path, v.department, '') AS department, a.stage_key AS stage, a.source,
				a.applied_at, a.hired_at, round((extract(epoch FROM a.hired_at - a.applied_at) / 86400)::numeric, 1) AS days_to_hire
			FROM applications a JOIN vacancies v ON v.tenant_id = a.tenant_id AND v.id = a.vacancy_id
			LEFT JOIN department_paths vdp ON vdp.tenant_id = v.tenant_id AND vdp.id = v.department_id
			JOIN candidates c ON c.tenant_id = a.tenant_id AND c.id = a.candidate_id
			WHERE a.tenant_id = $1 AND ` + q.entityScope("v.entity_id")
		},
	})
}

// compiled is a builder definition turned into a runnable query.
type compiled struct {
	rep   *Report // synthetic report carrying columns and default sort
	q     *qb
	inner string
}

func colByKey(cols []Column, key string) (Column, bool) {
	for _, c := range cols {
		if c.Key == key {
			return c, true
		}
	}
	return Column{}, false
}

// compileDefinition validates def against the dataset and the caller's permissions and builds the SQL.
// Every identifier comes from the dataset's static column list; every value is a bound argument.
func compileDefinition(tenantArgs *qb, p *core.Principal, def Definition) (*compiled, error) {
	ds, ok := datasets[def.Dataset]
	if !ok || !ds.allowed(p) {
		return nil, core.ErrValidation(map[string]string{"dataset": "is not available"})
	}
	scope, ok := p.ScopeFor(ds.Perm)
	if !ok {
		return nil, core.ErrForbidden("You do not have permission to use this dataset")
	}
	q := tenantArgs
	q.scope = scope
	q.canPay = p.Has(payPerm)
	avail := visible(ds.Cols, p)
	errs := map[string]string{}

	chosen := make([]Column, 0, len(def.Columns))
	seen := map[string]bool{}
	for _, k := range def.Columns {
		c, ok := colByKey(avail, k)
		if !ok {
			errs["columns"] = "unknown column " + strconv.Quote(truncateStr(k, 40))
			continue
		}
		if !seen[k] {
			seen[k] = true
			chosen = append(chosen, c)
		}
	}
	if len(errs) > 0 {
		return nil, core.ErrValidation(errs)
	}
	_, hasCur := colByKey(avail, "currency")
	needCur := false
	for _, c := range chosen {
		if c.Type == tMoney {
			needCur = true
		}
	}
	if needCur && !hasCur {
		return nil, core.ErrValidation(map[string]string{"columns": "money columns need a currency column in the dataset"})
	}

	var out []Column
	var selects []string
	where := ""
	for i, f := range def.Filters {
		field := fmt.Sprintf("filters.%d", i)
		c, ok := colByKey(avail, f.Column)
		if !ok {
			errs[field] = "unknown column"
			continue
		}
		cond, err := filterSQL(q, c, f)
		if err != nil {
			errs[field] = err.Error()
			continue
		}
		where += " AND " + cond
	}
	if len(errs) > 0 {
		return nil, core.ErrValidation(errs)
	}

	rep := &Report{Key: "builder:" + ds.ID, Title: ds.Label, Perm: ds.Perm}
	if def.GroupBy != "" {
		g, ok := colByKey(avail, def.GroupBy)
		if !ok || !g.Groupable {
			return nil, core.ErrValidation(map[string]string{"group_by": "cannot group by this column"})
		}
		out = append(out, Column{Key: g.Key, Label: g.Label, Type: g.Type})
		selects = append(selects, quoteIdent(g.Key))
		groupBy := []string{quoteIdent(g.Key)}
		if needCur && g.Key != "currency" {
			out = append(out, Column{Key: "currency", Label: "Currency", Type: tText})
			selects = append(selects, `"currency"`)
			groupBy = append(groupBy, `"currency"`)
		}
		out = append(out, Column{Key: "count", Label: "Rows", Type: tInt, Sum: true})
		selects = append(selects, `count(*)::int AS "count"`)
		for _, c := range chosen {
			if c.Key == g.Key || c.Key == "currency" {
				continue
			}
			switch c.Type {
			case tMoney, tInt:
				out = append(out, Column{Key: c.Key, Label: "Total " + strings.ToLower(c.Label), Type: c.Type, Sum: true})
				selects = append(selects, `coalesce(sum(`+quoteIdent(c.Key)+`), 0)::bigint AS `+quoteIdent(c.Key))
			case tNumber:
				out = append(out, Column{Key: c.Key, Label: "Total " + strings.ToLower(c.Label), Type: c.Type})
				selects = append(selects, `round(coalesce(sum(`+quoteIdent(c.Key)+`), 0)::numeric, 2) AS `+quoteIdent(c.Key))
			default:
				return nil, core.ErrValidation(map[string]string{"columns": c.Label + " cannot be summed; remove it or group by it"})
			}
		}
		rep.Sort = "-count"
		rep.Tie = []string{g.Key}
		inner := `SELECT ` + strings.Join(selects, ", ") + ` FROM (` + ds.Build(q) + `) d WHERE TRUE` + where + ` GROUP BY ` + strings.Join(groupBy, ", ")
		rep.Cols = out
		if err := applySort(rep, def); err != nil {
			return nil, err
		}
		return &compiled{rep: rep, q: q, inner: inner}, nil
	}

	for _, c := range chosen {
		out = append(out, Column{Key: c.Key, Label: c.Label, Type: c.Type, Perm: c.Perm, Sum: c.Type == tMoney})
	}
	if needCur {
		if _, ok := colByKey(out, "currency"); !ok {
			cc, _ := colByKey(avail, "currency")
			out = append(out, Column{Key: "currency", Label: "Currency", Type: tText, Perm: cc.Perm})
		}
	}
	for _, c := range out {
		selects = append(selects, quoteIdent(c.Key))
	}
	rep.Cols = out
	rep.Sort = out[0].Key
	rep.Tie = nil
	inner := `SELECT ` + strings.Join(selects, ", ") + ` FROM (` + ds.Build(q) + `) d WHERE TRUE` + where
	if err := applySort(rep, def); err != nil {
		return nil, err
	}
	return &compiled{rep: rep, q: q, inner: inner}, nil
}

func applySort(rep *Report, def Definition) error {
	if def.SortBy == "" {
		return nil
	}
	if colIndex(rep.Cols, def.SortBy) < 0 {
		return core.ErrValidation(map[string]string{"sort_by": "must be one of the report's columns"})
	}
	rep.Sort = def.SortBy
	if def.SortDir == "desc" {
		rep.Sort = "-" + def.SortBy
	}
	return nil
}

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// filterSQL builds one parameterised condition on a dataset alias.
func filterSQL(q *qb, c Column, f Filter) (string, error) {
	col := "d." + quoteIdent(c.Key)
	switch f.Op {
	case "is_null":
		return col + " IS NULL", nil
	case "not_null":
		return col + " IS NOT NULL", nil
	}
	val := strings.TrimSpace(f.Value)
	if val == "" {
		return "", fmt.Errorf("needs a value")
	}
	typed := func(s string) (any, error) {
		switch c.Type {
		case tInt, tMoney:
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("must be a whole number")
			}
			return n, nil
		case tNumber, tPercent:
			n, err := strconv.ParseFloat(s, 64)
			if err != nil || n != n {
				return nil, fmt.Errorf("must be a number")
			}
			return n, nil
		case tDate, tDateTime:
			t, err := time.Parse("2006-01-02", s)
			if err != nil {
				t, err = time.Parse(time.RFC3339, s)
			}
			if err != nil {
				return nil, fmt.Errorf("must be a date (YYYY-MM-DD)")
			}
			return t, nil
		case tBool:
			switch strings.ToLower(s) {
			case "true", "yes", "1":
				return true, nil
			case "false", "no", "0":
				return false, nil
			}
			return nil, fmt.Errorf("must be true or false")
		}
		return s, nil
	}
	switch f.Op {
	case "eq", "neq", "gt", "gte", "lt", "lte":
		v, err := typed(val)
		if err != nil {
			return "", err
		}
		if (f.Op == "gt" || f.Op == "gte" || f.Op == "lt" || f.Op == "lte") && (c.Type == tText || c.Type == tBool) {
			return "", fmt.Errorf("cannot compare this column with %s", f.Op)
		}
		op := map[string]string{"eq": "=", "neq": "<>", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[f.Op]
		if c.Type == tText && (f.Op == "eq" || f.Op == "neq") {
			return "lower(" + col + ") " + op + " lower(" + q.arg(v) + ")", nil
		}
		if c.Type == tDateTime && f.Op == "lte" {
			if t, ok := v.(time.Time); ok && t.Hour() == 0 && t.Minute() == 0 {
				return col + " < " + q.arg(t.AddDate(0, 0, 1)), nil
			}
		}
		return col + " " + op + " " + q.arg(v), nil
	case "contains":
		if c.Type != tText {
			return "", fmt.Errorf("contains works on text columns only")
		}
		return col + " ILIKE " + q.arg("%"+core.EscapeLike(val)+"%") + ` ESCAPE '\'`, nil
	case "in":
		parts := strings.Split(val, ",")
		if len(parts) > 20 {
			return "", fmt.Errorf("at most 20 values")
		}
		var vs []string
		for _, s := range parts {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if _, err := typed(s); err != nil {
				return "", err
			}
			vs = append(vs, s)
		}
		if len(vs) == 0 {
			return "", fmt.Errorf("needs a value")
		}
		if c.Type == tText {
			for i := range vs {
				vs[i] = strings.ToLower(vs[i])
			}
			return "lower(" + col + ") = ANY(" + q.arg(vs) + "::text[])", nil
		}
		if c.Type == tInt || c.Type == tMoney {
			ns := make([]int64, len(vs))
			for i, s := range vs {
				ns[i], _ = strconv.ParseInt(s, 10, 64)
			}
			return col + " = ANY(" + q.arg(ns) + "::bigint[])", nil
		}
		return "", fmt.Errorf("in works on text and whole number columns only")
	}
	return "", fmt.Errorf("unknown operator")
}
