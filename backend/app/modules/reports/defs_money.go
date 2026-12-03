package reports

import "strings"

var runStatuses = []string{"draft", "calculated", "submitted", "approved", "paid", "rejected", "reversed"}
var claimStatuses = []string{"submitted", "manager_approved", "finance_approved", "paid", "rejected", "info_requested", "withdrawn"}

func period(q *qb, key string) string { return q.date(key).Format("2006-01") }

func init() {
	// ---- Payroll (payroll:read) --------------------------------------------------------------
	register(&Report{
		Key: "payroll-runs", Title: "Payroll run history", Category: "Payroll", Module: "payroll", Perm: payPerm, Pay: true,
		Description: "Every payroll run with totals, variance against the previous run and who prepared and approved it.",
		Params: []Param{{Key: "year", Label: "Year", Type: pYear}, parEntity,
			{Key: "status", Label: "Status", Type: pEnum, Enum: runStatuses}, parCurrency},
		Cols: []Column{
			{Key: "period", Label: "Period", Type: tText}, {Key: "entity", Label: "Entity", Type: tText}, {Key: "pay_group", Label: "Pay group", Type: tText},
			{Key: "status", Label: "Status", Type: tText}, {Key: "employees", Label: "Employees", Type: tInt}, {Key: "currency", Label: "Currency", Type: tText},
			{Key: "gross", Label: "Gross", Type: tMoney, Sum: true}, {Key: "deductions", Label: "Deductions", Type: tMoney, Sum: true},
			{Key: "net", Label: "Net pay", Type: tMoney, Sum: true}, {Key: "employer_cost", Label: "Employer cost", Type: tMoney, Sum: true},
			{Key: "paye", Label: "PAYE", Type: tMoney, Sum: true}, {Key: "pension_employee", Label: "Pension (employee)", Type: tMoney, Sum: true},
			{Key: "pension_employer", Label: "Pension (employer)", Type: tMoney, Sum: true}, {Key: "prev_net", Label: "Previous net", Type: tMoney},
			{Key: "variance", Label: "Variance", Type: tMoney}, {Key: "variance_pct", Label: "Variance %", Type: tPercent},
			{Key: "flagged", Label: "Flagged lines", Type: tInt}, {Key: "issues", Label: "Open issues", Type: tInt},
			{Key: "pay_date", Label: "Pay date", Type: tDate}, {Key: "paid_at", Label: "Paid at", Type: tDateTime},
			{Key: "created_by", Label: "Prepared by", Type: tText}, {Key: "approved_by", Label: "Approved by", Type: tText},
		},
		Sort: "-period", Tie: []string{"entity", "pay_group"},
		Build: func(q *qb) string {
			w := ""
			if q.has("year") {
				y := q.num("year")
				w += ` AND r.period >= ` + q.arg(itoa4(y)+"-01") + ` AND r.period <= ` + q.arg(itoa4(y)+"-12")
			}
			return `SELECT r.period::text AS period, en.name AS entity, g.name AS pay_group, r.status, r.employee_count AS employees, r.currency::text AS currency,
				r.total_gross_minor AS gross, r.total_deductions_minor AS deductions, r.total_net_minor AS net, r.employer_cost_minor AS employer_cost,
				r.total_paye_minor AS paye, r.total_pension_ee_minor AS pension_employee, r.total_pension_er_minor AS pension_employer,
				pr.total_net_minor AS prev_net,
				CASE WHEN pr.id IS NOT NULL THEN r.total_net_minor - pr.total_net_minor END AS variance,
				CASE WHEN pr.total_net_minor > 0 THEN round(((r.total_net_minor - pr.total_net_minor)::numeric / pr.total_net_minor) * 100, 1) END AS variance_pct,
				r.flagged_count AS flagged, r.issue_count AS issues, r.pay_date, r.paid_at, cu.name AS created_by, au.name AS approved_by
			FROM payroll_runs r
			JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
			JOIN payroll_pay_groups g ON g.tenant_id = r.tenant_id AND g.id = r.pay_group_id
			LEFT JOIN payroll_runs pr ON pr.tenant_id = r.tenant_id AND pr.id = r.prev_run_id
			LEFT JOIN users cu ON cu.tenant_id = r.tenant_id AND cu.id = r.created_by
			LEFT JOIN users au ON au.tenant_id = r.tenant_id AND au.id = r.approved_by
			WHERE r.tenant_id = $1 AND ` + q.entityScope("r.entity_id") + w + q.eq("r.entity_id", "entity") + q.eq("r.status", "status") + q.eq("r.currency", "currency")
		},
	})

	register(&Report{
		Key: "payroll-cost-by-department", Title: "Payroll cost by department", Category: "Payroll", Module: "payroll", Perm: payPerm, Pay: true,
		Description: "Gross pay, net pay and employer cost of approved and paid runs, by department, per month or over the whole range.",
		Params: []Param{parFromMonth("-11m"), parToMonth("this_month"), parEntity, parDepartment, parCurrency,
			{Key: "by", Label: "Group by", Type: pEnum, Enum: []string{"month", "department"}, Default: "month"}},
		Cols: []Column{
			{Key: "period", Label: "Period", Type: tText}, {Key: "entity", Label: "Entity", Type: tText}, {Key: "department", Label: "Department", Type: tText},
			{Key: "currency", Label: "Currency", Type: tText}, {Key: "headcount", Label: "Employees paid", Type: tInt},
			{Key: "gross", Label: "Gross", Type: tMoney, Sum: true}, {Key: "net", Label: "Net pay", Type: tMoney, Sum: true},
			{Key: "employer_cost", Label: "Employer cost", Type: tMoney, Sum: true}, {Key: "pension_employer", Label: "Pension (employer)", Type: tMoney, Sum: true},
		},
		Sort: "-employer_cost", Tie: []string{"period", "entity", "department", "currency"},
		Build: func(q *qb) string {
			from, to := period(q, "from_month"), period(q, "to_month")
			dept := ""
			if q.has("department") {
				dept = ` AND l.department = (SELECT dd.name FROM departments dd WHERE dd.tenant_id = $1 AND dd.id = ` + q.arg(q.str("department")) + `)`
			}
			label, group := `r.period::text`, `1, 2, 3, 4`
			if q.str("by") == "department" {
				label, group = q.arg(from+" to "+to)+`::text`, `2, 3, 4`
			}
			return `SELECT ` + label + ` AS period, en.name AS entity, coalesce(nullif(l.department, ''), 'No department') AS department, l.currency::text AS currency,
				count(DISTINCT l.employee_id)::int AS headcount, sum(l.gross_minor)::bigint AS gross, sum(l.net_minor)::bigint AS net,
				sum(l.employer_cost_minor)::bigint AS employer_cost, sum(l.pension_employer_minor)::bigint AS pension_employer
			FROM payroll_lines l
			JOIN payroll_runs r ON r.tenant_id = l.tenant_id AND r.id = l.run_id
			JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
			WHERE l.tenant_id = $1 AND ` + q.entityScope("r.entity_id") + ` AND r.status IN ('approved', 'paid')
				AND r.period >= ` + q.arg(from) + ` AND r.period <= ` + q.arg(to) + q.eq("r.entity_id", "entity") + q.eq("l.currency", "currency") + dept + `
			GROUP BY ` + group
		},
	})

	register(&Report{
		Key: "statutory-remittance", Title: "Statutory remittance summary", Category: "Payroll", Module: "payroll", Perm: payPerm, Pay: true,
		Description: "PAYE, pension (employee and employer), NHF and other statutory deductions per run, with the remittance due date.",
		Params: []Param{parFromMonth("-11m"), parToMonth("this_month"), parEntity, parCurrency,
			{Key: "status", Label: "Run status", Type: pEnum, Enum: []string{"approved", "paid"}}},
		Cols: []Column{
			{Key: "period", Label: "Period", Type: tText}, {Key: "entity", Label: "Entity", Type: tText}, {Key: "run_status", Label: "Run status", Type: tText},
			{Key: "currency", Label: "Currency", Type: tText}, {Key: "employees", Label: "Employees", Type: tInt},
			{Key: "paye", Label: "PAYE", Type: tMoney, Sum: true}, {Key: "pension_employee", Label: "Pension (employee)", Type: tMoney, Sum: true},
			{Key: "pension_employer", Label: "Pension (employer)", Type: tMoney, Sum: true}, {Key: "pension_total", Label: "Pension total", Type: tMoney, Sum: true},
			{Key: "nhf", Label: "NHF", Type: tMoney, Sum: true}, {Key: "statutory_other", Label: "Other statutory", Type: tMoney, Sum: true},
			{Key: "total_remittance", Label: "Total to remit", Type: tMoney, Sum: true},
			{Key: "pay_date", Label: "Pay date", Type: tDate}, {Key: "due_date", Label: "Remit by", Type: tDate},
		},
		Sort: "-period", Tie: []string{"entity", "currency"},
		Build: func(q *qb) string {
			statuses := `r.status IN ('approved', 'paid')`
			return `SELECT r.period::text AS period, en.name AS entity, r.status AS run_status, r.currency::text AS currency, r.employee_count AS employees,
				coalesce(s.tax, 0)::bigint AS paye, coalesce(s.pen_ee, 0)::bigint AS pension_employee, coalesce(s.pen_er, 0)::bigint AS pension_employer,
				(coalesce(s.pen_ee, 0) + coalesce(s.pen_er, 0))::bigint AS pension_total, coalesce(s.nhf, 0)::bigint AS nhf, coalesce(s.other, 0)::bigint AS statutory_other,
				(coalesce(s.tax, 0) + coalesce(s.pen_ee, 0) + coalesce(s.pen_er, 0) + coalesce(s.nhf, 0) + coalesce(s.other, 0))::bigint AS total_remittance,
				r.pay_date, (date_trunc('month', r.pay_date) + interval '1 month' + interval '9 days')::date AS due_date
			FROM payroll_runs r
			JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
			LEFT JOIN (SELECT run_id, sum(tax_minor) AS tax, sum(pension_employee_minor) AS pen_ee, sum(pension_employer_minor) AS pen_er,
					sum(nhf_minor) AS nhf, sum(statutory_other_minor) AS other
				FROM payroll_lines WHERE tenant_id = $1 GROUP BY run_id) s ON s.run_id = r.id
			WHERE r.tenant_id = $1 AND ` + q.entityScope("r.entity_id") + ` AND ` + statuses + `
				AND r.period >= ` + q.arg(period(q, "from_month")) + ` AND r.period <= ` + q.arg(period(q, "to_month")) +
				q.eq("r.entity_id", "entity") + q.eq("r.currency", "currency") + q.eq("r.status", "status")
		},
	})

	// ---- Expenses (expenses:read) --------------------------------------------------------------
	register(&Report{
		Key: "expense-history", Title: "Expense history", Category: "Expenses", Module: "expenses", Perm: "expenses:read",
		Description: "Every submitted expense claim with category, amount, status, flags and time to pay.",
		Params: []Param{parFrom("-90d"), parTo("today"), parEntity, parDepartment,
			{Key: "status", Label: "Status", Type: pEnum, Enum: claimStatuses},
			{Key: "category", Label: "Category", Type: pUUID, Ref: "expense_category"},
			{Key: "flag", Label: "Flag", Type: pEnum, Enum: []string{"over_limit", "no_receipt", "duplicate", "duplicate_receipt", "weekend"}},
			{Key: "employee", Label: "Employee", Type: pUUID, Ref: "employee"}, parCurrency},
		Cols: []Column{
			{Key: "number", Label: "Claim", Type: tText}, {Key: "expense_date", Label: "Expense date", Type: tDate}, {Key: "employee", Label: "Employee", Type: tText},
			{Key: "entity", Label: "Entity", Type: tText}, {Key: "department", Label: "Department", Type: tText}, {Key: "category", Label: "Category", Type: tText},
			{Key: "merchant", Label: "Merchant", Type: tText}, {Key: "amount", Label: "Amount", Type: tMoney, Sum: true}, {Key: "currency", Label: "Currency", Type: tText},
			{Key: "status", Label: "Status", Type: tText}, {Key: "flags", Label: "Flags", Type: tText}, {Key: "receipts", Label: "Receipts", Type: tInt},
			{Key: "submitted_at", Label: "Submitted", Type: tDateTime}, {Key: "paid_at", Label: "Paid", Type: tDateTime}, {Key: "days_to_pay", Label: "Days to pay", Type: tNumber},
		},
		Sort: "-expense_date", Tie: []string{"number"},
		Build: func(q *qb) string {
			flag := ""
			if q.has("flag") {
				flag = ` AND ` + q.arg(q.str("flag")) + ` = ANY(c.flags)`
			}
			return `SELECT c.claim_number AS number, c.expense_date, ` + empName + ` AS employee, en.name AS entity, coalesce(d.name, '') AS department,
				coalesce(cat.name, '') AS category, c.merchant, c.amount_minor AS amount, c.currency::text AS currency, c.status,
				array_to_string(c.flags, ', ') AS flags, c.receipts_count AS receipts, c.submitted_at, c.paid_at,
				CASE WHEN c.paid_at IS NOT NULL AND c.submitted_at IS NOT NULL THEN round((extract(epoch FROM c.paid_at - c.submitted_at) / 86400)::numeric, 1) END AS days_to_pay
			FROM expense_claims c
			JOIN employees e ON e.tenant_id = c.tenant_id AND e.id = c.employee_id
			JOIN entities en ON en.tenant_id = c.tenant_id AND en.id = c.entity_id
			LEFT JOIN departments d ON d.tenant_id = c.tenant_id AND d.id = c.department_id
			LEFT JOIN expense_categories cat ON cat.tenant_id = c.tenant_id AND cat.id = c.category_id
			WHERE c.tenant_id = $1 AND c.status <> 'draft' AND ` + q.entityScope("c.entity_id") + q.dateRange("c.expense_date", "from", "to") +
				q.eq("c.entity_id", "entity") + q.eq("c.department_id", "department") + q.eq("c.status", "status") + q.eq("c.category_id", "category") +
				q.eq("c.employee_id", "employee") + q.eq("c.currency", "currency") + flag
		},
	})

	register(&Report{
		Key: "expense-summary", Title: "Expense summary", Category: "Expenses", Module: "expenses", Perm: "expenses:read",
		Description: "Claims and spend grouped by month, category, employee, department or entity, with flagged and rejected counts.",
		Params: []Param{parFrom("-12m"), parTo("today"), parEntity, parDepartment, parCurrency,
			{Key: "by", Label: "Group by", Type: pEnum, Enum: []string{"month", "category", "employee", "department", "entity"}, Default: "month"}},
		Cols: []Column{
			{Key: "group_label", Label: "Group", Type: tText}, {Key: "currency", Label: "Currency", Type: tText}, {Key: "claims", Label: "Claims", Type: tInt, Sum: true},
			{Key: "amount", Label: "Amount (excl. rejected and withdrawn)", Type: tMoney, Sum: true}, {Key: "paid_amount", Label: "Paid", Type: tMoney, Sum: true},
			{Key: "flagged", Label: "Flagged claims", Type: tInt, Sum: true}, {Key: "rejected", Label: "Rejected", Type: tInt, Sum: true},
			{Key: "avg_days_to_pay", Label: "Average days to pay", Type: tNumber},
		},
		Sort: "group_label", Tie: []string{"group_label", "currency"},
		Build: func(q *qb) string {
			label := map[string]string{
				"month": `to_char(c.expense_date, 'YYYY-MM')`, "category": `coalesce(cat.name, 'Uncategorised')`, "employee": empName,
				"department": `coalesce(d.name, 'No department')`, "entity": `en.name`,
			}[q.str("by")]
			return `SELECT ` + label + ` AS group_label, c.currency::text AS currency, count(*)::int AS claims,
				coalesce(sum(c.amount_minor) FILTER (WHERE c.status NOT IN ('rejected', 'withdrawn')), 0)::bigint AS amount,
				coalesce(sum(c.amount_minor) FILTER (WHERE c.status = 'paid'), 0)::bigint AS paid_amount,
				count(*) FILTER (WHERE cardinality(c.flags) > 0)::int AS flagged, count(*) FILTER (WHERE c.status = 'rejected')::int AS rejected,
				round(avg(extract(epoch FROM c.paid_at - c.submitted_at) / 86400) FILTER (WHERE c.paid_at IS NOT NULL AND c.submitted_at IS NOT NULL)::numeric, 1) AS avg_days_to_pay
			FROM expense_claims c
			JOIN employees e ON e.tenant_id = c.tenant_id AND e.id = c.employee_id
			JOIN entities en ON en.tenant_id = c.tenant_id AND en.id = c.entity_id
			LEFT JOIN departments d ON d.tenant_id = c.tenant_id AND d.id = c.department_id
			LEFT JOIN expense_categories cat ON cat.tenant_id = c.tenant_id AND cat.id = c.category_id
			WHERE c.tenant_id = $1 AND c.status <> 'draft' AND ` + q.entityScope("c.entity_id") + q.dateRange("c.expense_date", "from", "to") +
				q.eq("c.entity_id", "entity") + q.eq("c.department_id", "department") + q.eq("c.currency", "currency") + `
			GROUP BY 1, 2`
		},
	})
}

func itoa4(y int) string {
	s := strings.Repeat("0", 4)
	n := []byte(s)
	for i := 3; i >= 0 && y > 0; i-- {
		n[i] = byte('0' + y%10)
		y /= 10
	}
	return string(n)
}
