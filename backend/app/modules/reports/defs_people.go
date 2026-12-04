package reports

import "strings"

// Shared parameter declarations.
var (
	parEntity     = Param{Key: "entity", Label: "Entity", Type: pUUID, Ref: "entity"}
	parDepartment = Param{Key: "department", Label: "Department", Type: pUUID, Ref: "department"}
	parCurrency   = Param{Key: "currency", Label: "Currency", Type: pCurrency}
	// parInclDesc goes next to parDepartment: true (the default) makes a parent department match its sub departments.
	parInclDesc = Param{Key: "include_descendants", Label: "Include sub departments", Type: pBool, Default: "true"}
	// parDeptLevel rolls group by department reports up to the first n levels of the hierarchy (1 = top level only).
	parDeptLevel = Param{Key: "dept_level", Label: "Roll up to department level", Type: pInt}
)

func parFrom(def string) Param {
	return Param{Key: "from", Label: "From", Type: pDate, Default: def}
}
func parTo(def string) Param { return Param{Key: "to", Label: "To", Type: pDate, Default: def} }

func parFromMonth(def string) Param {
	return Param{Key: "from_month", Label: "From month", Type: pMonth, Default: def}
}
func parToMonth(def string) Param {
	return Param{Key: "to_month", Label: "To month", Type: pMonth, Default: def}
}

// Fragments reused by several people reports.
const empName = `e.first_name || ' ' || e.last_name`

func init() {
	// ---- People ------------------------------------------------------------------------------
	register(&Report{
		Key: "headcount", Title: "Headcount by entity and department", Category: "People", Module: "people", Perm: "people:read",
		Description: "Everyone on the books today (including people who have not started yet), or in post on a past date, split by entity and department.",
		Params:      []Param{{Key: "as_of", Label: "As of (blank = today)", Type: pDate}, parEntity, parDepartment, parInclDesc, parDeptLevel},
		Cols: []Column{
			{Key: "entity", Label: "Entity", Type: tText}, {Key: "department", Label: "Department", Type: tText},
			{Key: "headcount", Label: "Headcount", Type: tInt, Sum: true}, {Key: "pre_hire", Label: "Starting soon", Type: tInt, Sum: true},
			{Key: "on_leave", Label: "On leave", Type: tInt, Sum: true}, {Key: "on_notice", Label: "Serving notice", Type: tInt, Sum: true},
			{Key: "full_time", Label: "Full time", Type: tInt, Sum: true}, {Key: "other_contracts", Label: "Part time, contract, intern", Type: tInt, Sum: true},
			{Key: "avg_tenure_years", Label: "Average tenure (years)", Type: tNumber},
		},
		Sort: "-headcount", Tie: []string{"entity", "department"}, NoTotals: false,
		Build: func(q *qb) string {
			ref := q.arg(q.today) + "::date"
			cond := `e.status <> 'terminated'`
			pre := `count(*) FILTER (WHERE e.start_date > ` + ref + `)::int`
			if q.has("as_of") {
				a := q.arg(q.date("as_of")) + "::date"
				ref = a
				cond = `e.start_date <= ` + a + ` AND (e.end_date IS NULL OR e.end_date > ` + a + `)`
				pre = `0`
			}
			lbl := q.deptLabel("dp")
			return `SELECT en.name AS entity, ` + lbl + ` AS department,
				count(*)::int AS headcount, ` + pre + ` AS pre_hire,
				count(*) FILTER (WHERE e.status = 'on_leave')::int AS on_leave,
				count(*) FILTER (WHERE e.status = 'notice')::int AS on_notice,
				count(*) FILTER (WHERE e.employment_type = 'full_time')::int AS full_time,
				count(*) FILTER (WHERE e.employment_type <> 'full_time')::int AS other_contracts,
				round(avg(greatest((` + ref + ` - e.start_date) / 365.25, 0))::numeric, 1) AS avg_tenure_years
			FROM employees e
			JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
			LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
			WHERE e.tenant_id = $1 AND ` + q.entityScope("e.entity_id") + ` AND ` + cond +
				q.eq("e.entity_id", "entity") + q.dept("e.department_id") + `
			GROUP BY en.name, ` + lbl
		},
	})

	register(&Report{
		Key: "headcount-movement", Title: "Headcount movement by month", Category: "People", Module: "people", Perm: "people:read",
		Description: "Opening headcount, joiners, leavers and closing headcount for each month, with monthly attrition.",
		Params:      []Param{parFromMonth("-11m"), parToMonth("this_month"), parEntity, parDepartment, parInclDesc},
		Cols: []Column{
			{Key: "month", Label: "Month", Type: tText}, {Key: "opening", Label: "Opening", Type: tInt},
			{Key: "joiners", Label: "Joiners", Type: tInt, Sum: true}, {Key: "leavers", Label: "Leavers", Type: tInt, Sum: true},
			{Key: "closing", Label: "Closing", Type: tInt}, {Key: "net_change", Label: "Net change", Type: tInt, Sum: true},
			{Key: "attrition_pct", Label: "Monthly attrition %", Type: tPercent},
		},
		Sort: "month", Tie: []string{"month"},
		Build: func(q *qb) string {
			from, to := q.arg(q.date("from_month")), q.arg(q.date("to_month"))
			return `WITH f AS MATERIALIZED (
				SELECT e.start_date, e.end_date FROM employees e
				WHERE e.tenant_id = $1 AND ` + q.entityScope("e.entity_id") + q.eq("e.entity_id", "entity") + q.dept("e.department_id") + `
			), m AS (
				SELECT gs::date AS ms, (gs + interval '1 month')::date AS me
				FROM generate_series(` + from + `::date, ` + to + `::date, interval '1 month') gs
			), x AS (
				SELECT m.ms,
					(SELECT count(*) FROM f WHERE f.start_date < m.ms AND (f.end_date IS NULL OR f.end_date >= m.ms))::int AS opening,
					(SELECT count(*) FROM f WHERE f.start_date >= m.ms AND f.start_date < m.me)::int AS joiners,
					(SELECT count(*) FROM f WHERE f.end_date >= m.ms AND f.end_date < m.me)::int AS leavers,
					(SELECT count(*) FROM f WHERE f.start_date < m.me AND (f.end_date IS NULL OR f.end_date >= m.me))::int AS closing
				FROM m
			)
			SELECT to_char(ms, 'YYYY-MM') AS month, opening, joiners, leavers, closing, closing - opening AS net_change,
				CASE WHEN opening + closing > 0 THEN round((leavers * 200.0 / (opening + closing))::numeric, 2) END AS attrition_pct
			FROM x`
		},
	})

	register(&Report{
		Key: "joiners-leavers", Title: "Joiners and leavers", Category: "People", Module: "people", Perm: "people:read",
		Description: "Every person who joined or left in the period, with tenure and the recorded reason for leaving.",
		Params: []Param{parFrom("-90d"), parTo("today"), parEntity, parDepartment, parInclDesc,
			{Key: "event", Label: "Event", Type: pEnum, Enum: []string{"joiner", "leaver"}}},
		Cols: []Column{
			{Key: "employee_number", Label: "Employee no.", Type: tText}, {Key: "employee", Label: "Employee", Type: tText},
			{Key: "entity", Label: "Entity", Type: tText}, {Key: "department", Label: "Department", Type: tText},
			{Key: "job_title", Label: "Job title", Type: tText}, {Key: "event", Label: "Event", Type: tText},
			{Key: "event_date", Label: "Date", Type: tDate}, {Key: "tenure_months", Label: "Tenure (months)", Type: tNumber},
			{Key: "reason", Label: "Reason", Type: tText},
		},
		Sort: "-event_date", Tie: []string{"employee_number", "event"},
		Build: func(q *qb) string {
			sc := q.entityScope("e.entity_id")
			join := ` FROM employees e JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
				LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id `
			var parts []string
			ev := q.str("event")
			if ev == "" || ev == "joiner" {
				parts = append(parts, `SELECT e.employee_number, `+empName+` AS employee, en.name AS entity, coalesce(dp.path, 'No department') AS department,
					e.job_title, 'joiner'::text AS event, e.start_date AS event_date, NULL::numeric AS tenure_months, NULL::text AS reason`+join+`
					WHERE e.tenant_id = $1 AND `+sc+q.dateRange("e.start_date", "from", "to")+q.eq("e.entity_id", "entity")+q.dept("e.department_id"))
			}
			if ev == "" || ev == "leaver" {
				parts = append(parts, `SELECT e.employee_number, `+empName+` AS employee, en.name AS entity, coalesce(dp.path, 'No department') AS department,
					e.job_title, 'leaver'::text AS event, e.end_date AS event_date, round(((e.end_date - e.start_date) / 30.4375)::numeric, 1) AS tenure_months, h.reason`+join+`
					LEFT JOIN LATERAL (SELECT x.reason FROM employment_history x WHERE x.tenant_id = e.tenant_id AND x.employee_id = e.id AND x.kind = 'termination'
						ORDER BY x.effective_date DESC LIMIT 1) h ON true
					WHERE e.tenant_id = $1 AND e.end_date IS NOT NULL AND e.status IN ('terminated', 'notice') AND `+sc+q.dateRange("e.end_date", "from", "to")+q.eq("e.entity_id", "entity")+q.dept("e.department_id"))
			}
			return strings.Join(parts, " UNION ALL ")
		},
	})

	register(&Report{
		Key: "attrition", Title: "Attrition by department", Category: "People", Module: "people", Perm: "people:read",
		Description: "Leavers against average headcount, annualised, with voluntary (resignation) and other exits.",
		Params:      []Param{parFrom("-12m"), parTo("today"), parEntity, parDepartment, parInclDesc, parDeptLevel},
		Cols: []Column{
			{Key: "department", Label: "Department", Type: tText}, {Key: "hc_start", Label: "Headcount at start", Type: tInt},
			{Key: "hc_end", Label: "Headcount at end", Type: tInt}, {Key: "avg_headcount", Label: "Average headcount", Type: tNumber},
			{Key: "leavers", Label: "Leavers", Type: tInt}, {Key: "voluntary", Label: "Resignations", Type: tInt},
			{Key: "involuntary", Label: "Other exits", Type: tInt}, {Key: "attrition_pct", Label: "Attrition % (annualised)", Type: tPercent},
		},
		Sort: "-attrition_pct", Tie: []string{"department"},
		Build: func(q *qb) string {
			from, to := q.arg(q.date("from"))+"::date", q.arg(q.date("to"))+"::date"
			lbl := q.deptLabel("dp")
			return `WITH e AS (
				SELECT ` + lbl + ` AS dept, e.start_date, e.end_date,
					(SELECT h.reason FROM employment_history h WHERE h.tenant_id = e.tenant_id AND h.employee_id = e.id AND h.kind = 'termination'
						ORDER BY h.effective_date DESC LIMIT 1) AS reason
				FROM employees e LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
				WHERE e.tenant_id = $1 AND ` + q.entityScope("e.entity_id") + q.eq("e.entity_id", "entity") + q.dept("e.department_id") + `
			), a AS (
				SELECT dept,
					count(*) FILTER (WHERE start_date <= ` + from + ` AND (end_date IS NULL OR end_date > ` + from + `))::int AS hc_start,
					count(*) FILTER (WHERE start_date <= ` + to + ` AND (end_date IS NULL OR end_date > ` + to + `))::int AS hc_end,
					count(*) FILTER (WHERE end_date >= ` + from + ` AND end_date <= ` + to + `)::int AS leavers,
					count(*) FILTER (WHERE end_date >= ` + from + ` AND end_date <= ` + to + ` AND reason = 'resignation')::int AS voluntary
				FROM e GROUP BY ROLLUP (dept)
			)
			SELECT coalesce(dept, 'All departments') AS department, hc_start, hc_end, round((hc_start + hc_end) / 2.0, 1) AS avg_headcount,
				leavers, voluntary, leavers - voluntary AS involuntary,
				CASE WHEN hc_start + hc_end > 0 THEN round((leavers / ((hc_start + hc_end) / 2.0) * 100 * 365.0 / greatest(` + to + ` - ` + from + ` + 1, 1))::numeric, 1) END AS attrition_pct
			FROM a`
		},
	})
}
