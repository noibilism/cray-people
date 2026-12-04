package reports

import (
	"strings"

	"crayhr/app/core"
)

// liveEmp is the set of employee statuses that count as "currently with the company".
const liveEmp = `e.status <> 'terminated'`

// validCompletion mirrors the learning module's definition of a compliant mandatory enrolment.
const validCompletion = `(x.status = 'completed' AND (x.expires_at IS NULL OR x.expires_at > now()))`

// leaveBalanceCTE computes year balances from the append-only leave ledger exactly as the time off
// module does (carry_out rows are excluded because they are the mirror of next year's carry_over).
const leaveBalanceCTE = `bal AS (
	SELECT l.employee_id, l.leave_type_id,
		coalesce(sum(l.days) FILTER (WHERE l.entry_type = 'accrual'), 0) AS accrued,
		coalesce(sum(l.days) FILTER (WHERE l.entry_type = 'carry_over'), 0) AS carried_over,
		coalesce(sum(l.days) FILTER (WHERE l.entry_type = 'adjustment'), 0) AS adjustments,
		coalesce(-sum(l.days) FILTER (WHERE l.entry_type IN ('usage', 'reversal')), 0) AS taken,
		coalesce(-sum(l.days) FILTER (WHERE l.entry_type = 'expiry'), 0) AS lapsed,
		coalesce(sum(l.days) FILTER (WHERE l.entry_type <> 'carry_out'), 0) AS balance
	FROM leave_ledger l WHERE l.tenant_id = $1 AND l.period_year = %YEAR% GROUP BY 1, 2
)`

// rateCTE holds each person's latest paid basic salary; only built for payroll:read callers.
func rateCTE(q *qb) string {
	if !q.canPay {
		return `rate AS (SELECT NULL::uuid AS employee_id, NULL::bigint AS basic_minor, NULL::text AS currency WHERE false)`
	}
	return `rate AS (
		SELECT DISTINCT ON (l.employee_id) l.employee_id, l.basic_minor, l.currency::text AS currency
		FROM payroll_lines l JOIN payroll_runs r ON r.tenant_id = l.tenant_id AND r.id = l.run_id
		WHERE l.tenant_id = $1 AND r.status = 'paid' ORDER BY l.employee_id, r.period DESC
	)`
}

// workingDaysPerMonth converts a monthly basic salary into a daily rate for the leave liability estimate.
const workingDaysPerMonth = "22.0"

func yearArg(q *qb) string { return q.arg(q.num("year")) + "::int" }

func init() {
	// ---- Time off (timeoff:manage) -----------------------------------------------------------
	register(&Report{
		Key: "leave-balances", Title: "Leave balances", Category: "Time off", Module: "timeoff", Perm: "timeoff:manage",
		Description: "Each person's entitlement, days taken and remaining balance per leave type. The annual leave liability needs payroll access.",
		Params: []Param{{Key: "year", Label: "Year", Type: pYear, Default: "this_year"}, parEntity, parDepartment, parInclDesc,
			{Key: "type", Label: "Leave type code", Type: pString}},
		Cols: []Column{
			{Key: "employee_number", Label: "Employee no.", Type: tText}, {Key: "employee", Label: "Employee", Type: tText}, {Key: "entity", Label: "Entity", Type: tText},
			{Key: "department", Label: "Department", Type: tText}, {Key: "leave_type", Label: "Leave type", Type: tText}, {Key: "year", Label: "Year", Type: tInt},
			{Key: "accrued", Label: "Accrued", Type: tNumber}, {Key: "carried_over", Label: "Carried over", Type: tNumber},
			{Key: "adjustments", Label: "Adjustments", Type: tNumber}, {Key: "taken", Label: "Taken or booked", Type: tNumber},
			{Key: "lapsed", Label: "Lapsed", Type: tNumber}, {Key: "balance", Label: "Balance (days)", Type: tNumber},
			{Key: "currency", Label: "Pay currency", Type: tText},
			{Key: "liability", Label: "Annual leave liability", Type: tMoney, Sum: true, Perm: payPerm},
		},
		Sort: "employee", Tie: []string{"employee_number", "leave_type"},
		Build: func(q *qb) string {
			y := yearArg(q)
			typ := ""
			if q.has("type") {
				typ = ` AND lower(lt.code) = lower(` + q.arg(q.str("type")) + `)`
			}
			return `WITH ` + strings.ReplaceAll(leaveBalanceCTE, "%YEAR%", y) + `, ` + rateCTE(q) + `
			SELECT e.employee_number, ` + empName + ` AS employee, en.name AS entity, coalesce(dp.path, 'No department') AS department, lt.name AS leave_type,
				` + y + ` AS year, b.accrued, b.carried_over, b.adjustments, b.taken, b.lapsed, b.balance, e.pay_currency::text AS currency,
				CASE WHEN lt.code = 'annual' AND r.currency = e.pay_currency THEN round(greatest(b.balance, 0) * r.basic_minor / ` + workingDaysPerMonth + `)::bigint END AS liability
			FROM bal b
			JOIN employees e ON e.tenant_id = $1 AND e.id = b.employee_id
			JOIN leave_types lt ON lt.tenant_id = $1 AND lt.id = b.leave_type_id
			JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
			LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
			LEFT JOIN rate r ON r.employee_id = e.id
			WHERE ` + liveEmp + ` AND ` + q.entityScope("e.entity_id") + q.eq("e.entity_id", "entity") + q.dept("e.department_id") + typ
		},
	})

	register(&Report{
		Key: "leave-liability", Title: "Annual leave liability", Category: "Time off", Module: "timeoff", Perm: "timeoff:manage",
		Description: "Unused annual leave days by department or entity. The money value (days x daily basic pay) is shown only with payroll access.",
		Params: []Param{{Key: "year", Label: "Year", Type: pYear, Default: "this_year"}, parEntity, parDepartment, parInclDesc, parDeptLevel,
			{Key: "by", Label: "Group by", Type: pEnum, Enum: []string{"department", "entity"}, Default: "department"}},
		Cols: []Column{
			{Key: "group_label", Label: "Group", Type: tText}, {Key: "currency", Label: "Pay currency", Type: tText},
			{Key: "employees", Label: "People with unused leave", Type: tInt}, {Key: "days", Label: "Unused days", Type: tNumber},
			{Key: "liability", Label: "Liability", Type: tMoney, Sum: true, Perm: payPerm},
		},
		Sort: "-days", Tie: []string{"group_label", "currency"},
		Build: func(q *qb) string {
			y := yearArg(q)
			label := q.deptLabel("dp")
			if q.str("by") == "entity" {
				label = `en.name`
			}
			return `WITH ` + strings.ReplaceAll(leaveBalanceCTE, "%YEAR%", y) + `, ` + rateCTE(q) + `
			SELECT ` + label + ` AS group_label, e.pay_currency::text AS currency, count(*) FILTER (WHERE b.balance > 0)::int AS employees,
				round(coalesce(sum(greatest(b.balance, 0)), 0)::numeric, 1) AS days,
				CASE WHEN ` + boolSQL(q.canPay) + ` THEN coalesce(sum(round(greatest(b.balance, 0) * r.basic_minor / ` + workingDaysPerMonth + `)) FILTER (WHERE r.currency = e.pay_currency), 0)::bigint END AS liability
			FROM bal b
			JOIN employees e ON e.tenant_id = $1 AND e.id = b.employee_id
			JOIN leave_types lt ON lt.tenant_id = $1 AND lt.id = b.leave_type_id AND lt.code = 'annual'
			JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
			LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
			LEFT JOIN rate r ON r.employee_id = e.id
			WHERE ` + liveEmp + ` AND ` + q.entityScope("e.entity_id") + q.eq("e.entity_id", "entity") + q.dept("e.department_id") + `
			GROUP BY 1, 2`
		},
	})

	register(&Report{
		Key: "absence-by-department", Title: "Absence by department", Category: "Time off", Module: "timeoff", Perm: "timeoff:manage",
		Description: "Approved leave taken in the period by department and leave type, with days per head.",
		Params:      []Param{parFrom("-90d"), parTo("today"), parEntity, parDepartment, parInclDesc, parDeptLevel, {Key: "type", Label: "Leave type code", Type: pString}},
		Cols: []Column{
			{Key: "entity", Label: "Entity", Type: tText}, {Key: "department", Label: "Department", Type: tText}, {Key: "leave_type", Label: "Leave type", Type: tText},
			{Key: "requests", Label: "Requests", Type: tInt, Sum: true}, {Key: "people", Label: "People", Type: tInt}, {Key: "days_taken", Label: "Days taken", Type: tNumber},
			{Key: "avg_days", Label: "Average days per request", Type: tNumber}, {Key: "headcount", Label: "Department headcount", Type: tInt},
			{Key: "days_per_head", Label: "Days per head", Type: tNumber},
		},
		Sort: "-days_taken", Tie: []string{"entity", "department", "leave_type"},
		Build: func(q *qb) string {
			typ := ""
			if q.has("type") {
				typ = ` AND lower(lt.code) = lower(` + q.arg(q.str("type")) + `)`
			}
			lbl := q.deptLabel("dp")
			return `WITH hc AS (
				SELECT e.entity_id, ` + lbl + ` AS dlabel, count(*)::int AS n FROM employees e
				LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
				WHERE e.tenant_id = $1 AND ` + liveEmp + ` GROUP BY 1, 2
			)
			SELECT en.name AS entity, ` + lbl + ` AS department, lt.name AS leave_type, count(*)::int AS requests,
				count(DISTINCT r.employee_id)::int AS people, round(sum(r.days)::numeric, 1) AS days_taken, round(avg(r.days)::numeric, 1) AS avg_days,
				coalesce(max(hc.n), 0)::int AS headcount,
				CASE WHEN max(hc.n) > 0 THEN round((sum(r.days) / max(hc.n))::numeric, 2) END AS days_per_head
			FROM leave_requests r
			JOIN employees e ON e.tenant_id = r.tenant_id AND e.id = r.employee_id
			JOIN leave_types lt ON lt.tenant_id = r.tenant_id AND lt.id = r.leave_type_id
			JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
			LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
			LEFT JOIN hc ON hc.entity_id = e.entity_id AND hc.dlabel = ` + lbl + `
			WHERE r.tenant_id = $1 AND r.status = 'approved' AND ` + q.entityScope("r.entity_id") + q.dateRange("r.start_date", "from", "to") +
				q.eq("r.entity_id", "entity") + q.dept("e.department_id") + typ + `
			GROUP BY en.name, ` + lbl + `, lt.name`
		},
	})

	// ---- Benefits (benefits:manage) -----------------------------------------------------------
	register(&Report{
		Key: "benefits-enrolment", Title: "Benefits enrolment and premiums", Category: "Benefits", Module: "benefits", Perm: "benefits:manage",
		Description: "People enrolled per plan on a date, dependants covered, coverage of eligible staff and the monthly premium bill (employee and employer share).",
		Params: []Param{{Key: "as_of", Label: "As of", Type: pDate, Default: "today"}, parEntity,
			{Key: "category", Label: "Category", Type: pEnum, Enum: []string{"hmo", "pension_addon", "life", "wellness"}}},
		Cols: []Column{
			{Key: "plan", Label: "Plan", Type: tText}, {Key: "provider", Label: "Provider", Type: tText}, {Key: "category", Label: "Category", Type: tText},
			{Key: "currency", Label: "Currency", Type: tText}, {Key: "enrolled", Label: "Enrolled", Type: tInt, Sum: true},
			{Key: "dependants", Label: "Dependants covered", Type: tInt, Sum: true}, {Key: "eligible", Label: "Eligible staff", Type: tInt},
			{Key: "coverage_pct", Label: "Coverage %", Type: tPercent}, {Key: "employee_premium", Label: "Employee premiums (monthly)", Type: tMoney, Sum: true},
			{Key: "employer_premium", Label: "Employer premiums (monthly)", Type: tMoney, Sum: true}, {Key: "total_premium", Label: "Total premiums (monthly)", Type: tMoney, Sum: true},
		},
		Sort: "category", Tie: []string{"plan", "currency"},
		Build: func(q *qb) string {
			asof := q.arg(q.date("as_of")) + "::date"
			return `WITH elig AS (
				SELECT e.pay_currency AS currency, count(*)::int AS n FROM employees e
				WHERE e.tenant_id = $1 AND e.start_date <= ` + asof + ` AND (e.end_date IS NULL OR e.end_date > ` + asof + `) AND ` + q.entityScope("e.entity_id") + q.eq("e.entity_id", "entity") + ` GROUP BY 1
			)
			SELECT p.name AS plan, pr.name AS provider, p.category, p.currency::text AS currency, count(*)::int AS enrolled,
				coalesce(sum(b.dependants_count), 0)::int AS dependants,
				coalesce(max(el.n), 0)::int AS eligible,
				CASE WHEN max(el.n) > 0 THEN round(count(*) * 100.0 / max(el.n), 1) END AS coverage_pct,
				sum(b.employee_premium_minor)::bigint AS employee_premium, sum(b.employer_premium_minor)::bigint AS employer_premium,
				sum(b.employee_premium_minor + b.employer_premium_minor)::bigint AS total_premium
			FROM benefit_enrolments b
			JOIN benefit_plans p ON p.tenant_id = b.tenant_id AND p.id = b.plan_id
			JOIN benefit_providers pr ON pr.tenant_id = p.tenant_id AND pr.id = p.provider_id
			LEFT JOIN elig el ON el.currency = p.currency
			WHERE b.tenant_id = $1 AND b.effective_date <= ` + asof + ` AND (b.end_date IS NULL OR b.end_date >= ` + asof + `) AND ` + q.entityScope("b.entity_id") +
				q.eq("b.entity_id", "entity") + q.eq("p.category", "category") + `
			GROUP BY p.id, p.name, pr.name, p.category, p.currency`
		},
	})

	// ---- Recruitment (recruit:read) ----------------------------------------------------------
	register(&Report{
		Key: "recruitment-funnel", Title: "Recruitment funnel", Category: "Recruitment", Module: "recruitment", Perm: "recruit:read",
		Description: "How many applications reached each stage (cumulative), by vacancy, department or month of application.",
		Params: []Param{parFrom("-12m"), parTo("today"), parEntity, parDepartment, parInclDesc, parDeptLevel,
			{Key: "by", Label: "Group by", Type: pEnum, Enum: []string{"vacancy", "department", "month"}, Default: "vacancy"},
			{Key: "status", Label: "Vacancy status", Type: pEnum, Enum: []string{"draft", "open", "closed", "filled"}}},
		Cols: []Column{
			{Key: "group_label", Label: "Group", Type: tText}, {Key: "applied", Label: "Applied", Type: tInt, Sum: true}, {Key: "screened", Label: "Screening", Type: tInt, Sum: true},
			{Key: "interviewed", Label: "Interview", Type: tInt, Sum: true}, {Key: "offered", Label: "Offer", Type: tInt, Sum: true}, {Key: "hired", Label: "Hired", Type: tInt, Sum: true},
			{Key: "rejected", Label: "Rejected", Type: tInt, Sum: true}, {Key: "conversion_pct", Label: "Applied to hired %", Type: tPercent},
		},
		Sort: "-applied", Tie: []string{"group_label"},
		Build: func(q *qb) string {
			label := map[string]string{"vacancy": `v.title`, "department": q.vacancyDeptLabel(), "month": `to_char(a.applied_at, 'YYYY-MM')`}[q.str("by")]
			return `WITH reach AS (
				SELECT h.application_id, max(st.position) AS maxpos FROM application_stage_history h
				JOIN recruitment_stages st ON st.tenant_id = h.tenant_id AND st.key = h.to_stage AND st.kind <> 'rejected'
				WHERE h.tenant_id = $1 GROUP BY h.application_id
			), pos AS (
				SELECT key, position FROM recruitment_stages WHERE tenant_id = $1
			)
			SELECT ` + label + ` AS group_label, count(*)::int AS applied,
				count(*) FILTER (WHERE coalesce(r.maxpos, 0) >= coalesce((SELECT position FROM pos WHERE key = 'screening'), 20))::int AS screened,
				count(*) FILTER (WHERE coalesce(r.maxpos, 0) >= coalesce((SELECT position FROM pos WHERE key = 'interview'), 30))::int AS interviewed,
				count(*) FILTER (WHERE coalesce(r.maxpos, 0) >= coalesce((SELECT position FROM pos WHERE key = 'offer'), 40))::int AS offered,
				count(*) FILTER (WHERE a.stage_key = 'hired' OR a.hired_at IS NOT NULL)::int AS hired,
				count(*) FILTER (WHERE a.stage_key = 'rejected')::int AS rejected,
				round(count(*) FILTER (WHERE a.stage_key = 'hired' OR a.hired_at IS NOT NULL) * 100.0 / count(*), 1) AS conversion_pct
			FROM applications a
			JOIN vacancies v ON v.tenant_id = a.tenant_id AND v.id = a.vacancy_id
			LEFT JOIN department_paths vdp ON vdp.tenant_id = v.tenant_id AND vdp.id = v.department_id
			LEFT JOIN reach r ON r.application_id = a.id
			WHERE a.tenant_id = $1 AND ` + q.entityScope("v.entity_id") + q.dateRange("a.applied_at", "from", "to") + q.eq("v.entity_id", "entity") + q.dept("v.department_id") + q.eq("v.status", "status") + `
			GROUP BY 1`
		},
	})

	register(&Report{
		Key: "time-to-hire", Title: "Time to hire", Category: "Recruitment", Module: "recruitment", Perm: "recruit:read",
		Description: "Days from application to hire, for each hire or averaged by month or department.",
		Params: []Param{parFrom("-12m"), parTo("today"), parEntity, parDepartment, parInclDesc, parDeptLevel,
			{Key: "by", Label: "Group by", Type: pEnum, Enum: []string{"hire", "month", "department"}, Default: "month"}},
		Cols: []Column{
			{Key: "group_label", Label: "Group", Type: tText}, {Key: "hires", Label: "Hires", Type: tInt, Sum: true}, {Key: "avg_days", Label: "Average days", Type: tNumber},
			{Key: "median_days", Label: "Median days", Type: tNumber}, {Key: "fastest_days", Label: "Fastest", Type: tNumber}, {Key: "slowest_days", Label: "Slowest", Type: tNumber},
		},
		Sort: "group_label", Tie: []string{"group_label"},
		Build: func(q *qb) string {
			label := map[string]string{"month": `to_char(a.hired_at, 'YYYY-MM')`, "department": q.vacancyDeptLabel(),
				"hire": `c.first_name || ' ' || c.last_name || ' (' || v.title || ')'`}[q.str("by")]
			return `SELECT ` + label + ` AS group_label, count(*)::int AS hires,
				round(avg(extract(epoch FROM a.hired_at - a.applied_at) / 86400)::numeric, 1) AS avg_days,
				round((percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM a.hired_at - a.applied_at) / 86400))::numeric, 1) AS median_days,
				round(min(extract(epoch FROM a.hired_at - a.applied_at) / 86400)::numeric, 1) AS fastest_days,
				round(max(extract(epoch FROM a.hired_at - a.applied_at) / 86400)::numeric, 1) AS slowest_days
			FROM applications a
			JOIN vacancies v ON v.tenant_id = a.tenant_id AND v.id = a.vacancy_id
			LEFT JOIN department_paths vdp ON vdp.tenant_id = v.tenant_id AND vdp.id = v.department_id
			JOIN candidates c ON c.tenant_id = a.tenant_id AND c.id = a.candidate_id
			WHERE a.tenant_id = $1 AND a.hired_at IS NOT NULL AND ` + q.entityScope("v.entity_id") + q.dateRange("a.hired_at", "from", "to") + q.eq("v.entity_id", "entity") + q.dept("v.department_id") + `
			GROUP BY 1`
		},
	})

	// ---- Learning (learning:manage) ----------------------------------------------------------
	register(&Report{
		Key: "training-compliance", Title: "Mandatory training compliance", Category: "Learning", Module: "learning", Perm: "learning:manage",
		Description: "Assigned, compliant and overdue mandatory training by department and course. Compliant means completed and not expired.",
		Params:      []Param{parEntity, parDepartment, parInclDesc, parDeptLevel, {Key: "course", Label: "Course", Type: pUUID, Ref: "course"}},
		Cols: []Column{
			{Key: "department", Label: "Department", Type: tText}, {Key: "course", Label: "Course", Type: tText}, {Key: "assigned", Label: "Assigned", Type: tInt, Sum: true},
			{Key: "compliant", Label: "Compliant", Type: tInt, Sum: true}, {Key: "overdue", Label: "Overdue", Type: tInt, Sum: true},
			{Key: "expiring_30d", Label: "Expiring in 30 days", Type: tInt, Sum: true}, {Key: "compliance_pct", Label: "Compliance %", Type: tPercent},
		},
		Sort: "compliance_pct", Tie: []string{"department", "course"},
		Build: func(q *qb) string {
			return `SELECT ` + q.deptLabel("dp") + ` AS department, c.title AS course, count(*)::int AS assigned,
				count(*) FILTER (WHERE ` + validCompletion + `)::int AS compliant,
				count(*) FILTER (WHERE NOT ` + validCompletion + ` AND x.due_date < ` + q.arg(q.today) + `::date)::int AS overdue,
				count(*) FILTER (WHERE x.status = 'completed' AND x.expires_at > now() AND x.expires_at < now() + interval '30 days')::int AS expiring_30d,
				round(count(*) FILTER (WHERE ` + validCompletion + `) * 100.0 / count(*), 1) AS compliance_pct
			FROM learn_enrolments x
			JOIN learn_courses c ON c.tenant_id = x.tenant_id AND c.id = x.course_id
			JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id
			LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
			WHERE x.tenant_id = $1 AND x.mandatory AND c.status = 'published' AND e.status IN ('active', 'on_leave', 'notice') AND ` + q.entityScope("e.entity_id") +
				q.eq("e.entity_id", "entity") + q.dept("e.department_id") + q.eq("x.course_id", "course") + `
			GROUP BY 1, 2`
		},
	})

	// ---- Performance (performance:manage) ----------------------------------------------------
	register(&Report{
		Key: "performance-completion", Title: "Performance cycle completion", Category: "Performance", Module: "performance", Perm: "performance:manage",
		Description: "How far each department is through a review cycle: self reviews, manager reviews, calibration and final ratings.",
		Params:      []Param{{Key: "cycle", Label: "Cycle", Type: pUUID, Ref: "cycle"}, parEntity, parDepartment, parInclDesc, parDeptLevel},
		Cols: []Column{
			{Key: "cycle", Label: "Cycle", Type: tText}, {Key: "department", Label: "Department", Type: tText}, {Key: "participants", Label: "Participants", Type: tInt, Sum: true},
			{Key: "self_done", Label: "Self review done", Type: tInt, Sum: true}, {Key: "manager_done", Label: "Manager review done", Type: tInt, Sum: true},
			{Key: "calibrated", Label: "Calibrated", Type: tInt, Sum: true}, {Key: "self_pct", Label: "Self %", Type: tPercent},
			{Key: "manager_pct", Label: "Manager %", Type: tPercent}, {Key: "avg_rating", Label: "Average final rating", Type: tNumber},
		},
		Sort: "cycle", Tie: []string{"cycle", "department"},
		Build: func(q *qb) string {
			cyc := ""
			if q.has("cycle") {
				cyc = q.eq("rv.cycle_id", "cycle")
			} else {
				cyc = ` AND rv.cycle_id = (SELECT id FROM perf_cycles WHERE tenant_id = $1 ORDER BY start_date DESC LIMIT 1)`
			}
			lbl := q.deptLabel("dp")
			return `SELECT pc.name AS cycle, ` + lbl + ` AS department, count(*)::int AS participants,
				count(*) FILTER (WHERE rv.self_submitted_at IS NOT NULL)::int AS self_done,
				count(*) FILTER (WHERE rv.mgr_submitted_at IS NOT NULL)::int AS manager_done,
				count(*) FILTER (WHERE rv.calibrated_at IS NOT NULL OR rv.status IN ('calibrated', 'completed'))::int AS calibrated,
				round(count(*) FILTER (WHERE rv.self_submitted_at IS NOT NULL) * 100.0 / count(*), 1) AS self_pct,
				round(count(*) FILTER (WHERE rv.mgr_submitted_at IS NOT NULL) * 100.0 / count(*), 1) AS manager_pct,
				round(avg(rv.final_rating)::numeric, 2) AS avg_rating
			FROM perf_reviews rv
			JOIN perf_cycles pc ON pc.tenant_id = rv.tenant_id AND pc.id = rv.cycle_id
			LEFT JOIN department_paths dp ON dp.tenant_id = rv.tenant_id AND dp.id = rv.department_id
			WHERE rv.tenant_id = $1 AND ` + q.entityScope("rv.entity_id") + cyc + q.eq("rv.entity_id", "entity") + q.dept("rv.department_id") + `
			GROUP BY pc.id, pc.name, ` + lbl
		},
	})

	// ---- Engagement (surveys:manage) ---------------------------------------------------------
	register(&Report{
		Key: "survey-participation", Title: "Survey participation", Category: "Engagement", Module: "surveys", Perm: "surveys:manage",
		Description: "Invited against responded per survey. Groups with fewer responses than the survey's minimum cohort are suppressed.",
		Params: []Param{parFrom("-36m"), parTo("today"),
			{Key: "status", Label: "Status", Type: pEnum, Enum: []string{"draft", "live", "closed"}}, {Key: "survey", Label: "Survey", Type: pUUID, Ref: "survey"}},
		Cols: []Column{
			{Key: "survey", Label: "Survey", Type: tText}, {Key: "kind", Label: "Kind", Type: tText}, {Key: "status", Label: "Status", Type: tText},
			{Key: "launched_at", Label: "Launched", Type: tDate}, {Key: "invited", Label: "Invited", Type: tInt}, {Key: "responded", Label: "Responded", Type: tInt},
			{Key: "participation_pct", Label: "Participation %", Type: tPercent}, {Key: "min_cohort", Label: "Minimum cohort", Type: tInt}, {Key: "suppressed", Label: "Suppressed", Type: tBool},
		},
		Sort: "-launched_at", Tie: []string{"survey"},
		Build: func(q *qb) string {
			grp := boolSQL(q.scope.Kind == core.ScopeGroup)
			return `SELECT s.title AS survey, s.kind, s.status, s.launched_at::date AS launched_at,
				CASE WHEN ` + grp + ` THEN s.invited_count END AS invited,
				CASE WHEN coalesce(r.n, 0) < s.min_cohort THEN NULL ELSE r.n END::int AS responded,
				CASE WHEN ` + grp + ` AND coalesce(r.n, 0) >= s.min_cohort AND s.invited_count > 0 THEN round(r.n * 100.0 / s.invited_count, 1) END AS participation_pct,
				s.min_cohort::int AS min_cohort, coalesce(r.n, 0) < s.min_cohort AS suppressed
			FROM surveys s
			LEFT JOIN (SELECT survey_id, count(*)::int AS n FROM survey_responses WHERE tenant_id = $1 AND ` + q.entityScope("entity_id") + ` GROUP BY survey_id) r ON r.survey_id = s.id
			WHERE s.tenant_id = $1 AND s.launched_at IS NOT NULL` + q.dateRange("s.launched_at", "from", "to") + q.eq("s.status", "status") + q.eq("s.id", "survey")
		},
	})

	// ---- Assets (assets:manage) --------------------------------------------------------------
	register(&Report{
		Key: "asset-register", Title: "Asset register", Category: "Assets", Module: "assets", Perm: "assets:manage",
		Description: "Every device with its status, current holder, age and warranty.",
		Params: []Param{parEntity, {Key: "status", Label: "Status", Type: pEnum, Enum: []string{"in_stock", "assigned", "repair", "retired", "lost"}},
			{Key: "type", Label: "Type", Type: pString}, {Key: "warranty", Label: "Warranty", Type: pEnum, Enum: []string{"expiring", "expired"}}},
		Cols: []Column{
			{Key: "asset_tag", Label: "Asset tag", Type: tText}, {Key: "type", Label: "Type", Type: tText}, {Key: "make", Label: "Make", Type: tText},
			{Key: "model", Label: "Model", Type: tText}, {Key: "serial", Label: "Serial", Type: tText}, {Key: "status", Label: "Status", Type: tText},
			{Key: "entity", Label: "Entity", Type: tText}, {Key: "assigned_to", Label: "Assigned to", Type: tText}, {Key: "assigned_at", Label: "Assigned on", Type: tDate},
			{Key: "purchase_date", Label: "Purchased", Type: tDate}, {Key: "age_months", Label: "Age (months)", Type: tInt}, {Key: "warranty_end", Label: "Warranty ends", Type: tDate},
			{Key: "currency", Label: "Currency", Type: tText}, {Key: "purchase_cost", Label: "Purchase cost", Type: tMoney, Sum: true},
		},
		Sort: "asset_tag", Tie: []string{"asset_tag"},
		Build: func(q *qb) string {
			w := ""
			today := q.arg(q.today) + "::date"
			switch q.str("warranty") {
			case "expiring":
				w = ` AND a.warranty_end >= ` + today + ` AND a.warranty_end < ` + today + ` + 90`
			case "expired":
				w = ` AND a.warranty_end < ` + today
			}
			return `SELECT a.asset_tag, a.type, a.make, a.model, a.serial, a.status, en.name AS entity, ` + empName + ` AS assigned_to, a.assigned_at::date AS assigned_at,
				a.purchase_date, CASE WHEN a.purchase_date IS NOT NULL THEN ((` + today + ` - a.purchase_date) / 30.4375)::int END AS age_months, a.warranty_end,
				a.purchase_currency::text AS currency, a.purchase_cost_minor AS purchase_cost
			FROM assets a
			JOIN entities en ON en.tenant_id = a.tenant_id AND en.id = a.entity_id
			LEFT JOIN employees e ON e.tenant_id = a.tenant_id AND e.id = a.assigned_employee_id
			WHERE a.tenant_id = $1 AND ` + q.entityScope("a.entity_id") + q.eq("a.entity_id", "entity") + q.eq("a.status", "status") + q.eq("lower(a.type)", "type") + w
		},
	})

	register(&Report{
		Key: "assets-unreturned", Title: "Unreturned devices", Category: "Assets", Module: "assets", Perm: "assets:manage",
		Description: "Devices still assigned to people who have left or are past their last day.",
		Params:      []Param{parEntity},
		Cols: []Column{
			{Key: "employee_number", Label: "Employee no.", Type: tText}, {Key: "employee", Label: "Employee", Type: tText}, {Key: "entity", Label: "Entity", Type: tText},
			{Key: "department", Label: "Department", Type: tText}, {Key: "left_on", Label: "Left on", Type: tDate}, {Key: "days_overdue", Label: "Days overdue", Type: tInt},
			{Key: "asset_tag", Label: "Asset tag", Type: tText}, {Key: "type", Label: "Type", Type: tText}, {Key: "model", Label: "Model", Type: tText},
			{Key: "recovery_case", Label: "Recovery case", Type: tText},
		},
		Sort: "-days_overdue", Tie: []string{"employee_number", "asset_tag"},
		Build: func(q *qb) string {
			today := q.arg(q.today) + "::date"
			return `SELECT e.employee_number, ` + empName + ` AS employee, en.name AS entity, coalesce(dp.path, 'No department') AS department, e.end_date AS left_on,
				greatest(` + today + ` - e.end_date, 0) AS days_overdue, a.asset_tag, a.type, a.model, rc.status AS recovery_case
			FROM assets a
			JOIN employees e ON e.tenant_id = a.tenant_id AND e.id = a.assigned_employee_id
			JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
			LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
			LEFT JOIN asset_recovery_cases rc ON rc.tenant_id = e.tenant_id AND rc.employee_id = e.id AND rc.status = 'open'
			WHERE a.tenant_id = $1 AND a.status = 'assigned' AND e.end_date IS NOT NULL AND e.end_date <= ` + today + ` AND e.status IN ('terminated', 'notice') AND ` +
				q.entityScope("a.entity_id") + q.eq("a.entity_id", "entity")
		},
	})

	// ---- Access (integrations:manage) --------------------------------------------------------
	register(&Report{
		Key: "provisioning-activity", Title: "Provisioning and integration activity", Category: "Access", Module: "integrations", Perm: "integrations:manage",
		Description: "Joiner, mover and leaver actions sent to connected apps with their outcome and any error.",
		Params: []Param{parFrom("-30d"), parTo("today"), parEntity,
			{Key: "provider", Label: "App", Type: pString},
			{Key: "status", Label: "Status", Type: pEnum, Enum: []string{"awaiting_approval", "pending", "running", "done", "failed", "manual", "cancelled"}},
			{Key: "event", Label: "Event", Type: pEnum, Enum: []string{"joiner", "mover", "leaver"}}},
		Cols: []Column{
			{Key: "created_at", Label: "Created", Type: tDateTime}, {Key: "employee", Label: "Person", Type: tText}, {Key: "entity", Label: "Entity", Type: tText},
			{Key: "provider", Label: "App", Type: tText}, {Key: "kind", Label: "Action", Type: tText}, {Key: "event", Label: "Event", Type: tText},
			{Key: "title", Label: "Detail", Type: tText}, {Key: "status", Label: "Status", Type: tText}, {Key: "attempts", Label: "Attempts", Type: tInt},
			{Key: "simulated", Label: "Simulated", Type: tBool}, {Key: "finished_at", Label: "Finished", Type: tDateTime}, {Key: "last_error", Label: "Last error", Type: tText},
		},
		Sort: "-created_at", Tie: []string{"employee", "provider", "kind", "title"},
		Build: func(q *qb) string {
			return `SELECT x.created_at, x.person_name AS employee, en.name AS entity, x.provider, x.kind, x.event_kind AS event, x.title, x.status,
				x.attempts, x.simulated, x.finished_at, x.last_error
			FROM integration_actions x
			JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id
			JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
			WHERE x.tenant_id = $1 AND ` + q.entityScope("e.entity_id") + q.dateRange("x.created_at", "from", "to") + q.eq("e.entity_id", "entity") +
				q.eq("x.provider", "provider") + q.eq("x.status", "status") + q.eq("x.event_kind", "event")
		},
	})

	// ---- Compliance (content:manage, audit:read) ---------------------------------------------
	register(&Report{
		Key: "policy-acknowledgement", Title: "Policy acknowledgement", Category: "Compliance", Module: "content", Perm: "content:manage",
		Description: "For each published policy that needs acknowledgement: audience, how many signed the current version and how many are outstanding.",
		Params:      []Param{parEntity, {Key: "category", Label: "Category", Type: pString}},
		Cols: []Column{
			{Key: "policy", Label: "Policy", Type: tText}, {Key: "category", Label: "Category", Type: tText}, {Key: "owner", Label: "Owner", Type: tText},
			{Key: "version", Label: "Version", Type: tInt}, {Key: "published_at", Label: "Published", Type: tDate}, {Key: "due_date", Label: "Sign by", Type: tDate},
			{Key: "audience", Label: "Audience", Type: tInt, Sum: true}, {Key: "acknowledged", Label: "Acknowledged", Type: tInt, Sum: true},
			{Key: "outstanding", Label: "Outstanding", Type: tInt, Sum: true}, {Key: "acknowledged_pct", Label: "Acknowledged %", Type: tPercent},
			{Key: "overdue", Label: "Overdue", Type: tBool},
		},
		Sort: "acknowledged_pct", Tie: []string{"policy"},
		Build: func(q *qb) string {
			today := q.arg(q.today) + "::date"
			return `WITH aud AS (
				SELECT p.id AS policy_id, e.id AS employee_id FROM policies p
				JOIN employees e ON e.tenant_id = p.tenant_id AND e.status IN ('active', 'on_leave', 'notice')
				WHERE p.tenant_id = $1 AND p.status = 'published' AND p.requires_acknowledgement AND ` + q.entityScope("e.entity_id") + q.eq("e.entity_id", "entity") + `
					AND (NOT EXISTS (SELECT 1 FROM policy_audience a WHERE a.tenant_id = p.tenant_id AND a.policy_id = p.id)
						OR EXISTS (SELECT 1 FROM policy_audience a WHERE a.tenant_id = p.tenant_id AND a.policy_id = p.id
							AND (a.entity_id IS NULL OR a.entity_id = e.entity_id) AND (a.department_id IS NULL OR a.department_id IN (SELECT department_ancestors(e.department_id)))))
			)
			SELECT p.title AS policy, p.category, p.owner, p.current_version AS version, p.published_at::date AS published_at,
				(p.published_at::date + p.ack_due_days) AS due_date, count(aud.employee_id)::int AS audience,
				count(pa.id)::int AS acknowledged, (count(aud.employee_id) - count(pa.id))::int AS outstanding,
				CASE WHEN count(aud.employee_id) > 0 THEN round(count(pa.id) * 100.0 / count(aud.employee_id), 1) END AS acknowledged_pct,
				(p.published_at::date + p.ack_due_days < ` + today + ` AND count(aud.employee_id) > count(pa.id)) AS overdue
			FROM policies p
			JOIN aud ON aud.policy_id = p.id
			LEFT JOIN policy_acknowledgements pa ON pa.tenant_id = p.tenant_id AND pa.policy_id = p.id AND pa.version = p.current_version AND pa.employee_id = aud.employee_id
			WHERE p.tenant_id = $1` + q.eq("p.category", "category") + `
			GROUP BY p.id, p.title, p.category, p.owner, p.current_version, p.published_at, p.ack_due_days`
		},
	})

	register(&Report{
		Key: "audit-log", Title: "Audit log extract", Category: "Compliance", Module: "core", Perm: "audit:read",
		Description: "Audit events for a period: who did what to which object, from where, and the result. Event details are not included.",
		Params: []Param{parFrom("-30d"), parTo("today"), parEntity, {Key: "actor", Label: "Actor", Type: pUUID, Ref: "user"},
			{Key: "action", Label: "Action or prefix ending in a dot", Type: pString},
			{Key: "result", Label: "Result", Type: pEnum, Enum: []string{"success", "failure", "denied"}}, {Key: "sensitive", Label: "Sensitive only", Type: pBool}},
		Cols: []Column{
			{Key: "seq", Label: "Seq", Type: tInt}, {Key: "occurred_at", Label: "Time", Type: tDateTime}, {Key: "actor", Label: "Actor", Type: tText},
			{Key: "actor_type", Label: "Actor type", Type: tText}, {Key: "action", Label: "Action", Type: tText}, {Key: "object_type", Label: "Object type", Type: tText},
			{Key: "object_id", Label: "Object", Type: tText}, {Key: "entity", Label: "Entity", Type: tText}, {Key: "ip", Label: "IP", Type: tText},
			{Key: "result", Label: "Result", Type: tText}, {Key: "sensitive", Label: "Sensitive", Type: tBool},
		},
		Sort: "-occurred_at", Tie: []string{"seq"}, NoTotals: false,
		Build: func(q *qb) string {
			act := ""
			if q.has("action") {
				a := q.str("action")
				if strings.HasSuffix(a, ".") {
					act = ` AND l.action LIKE ` + q.arg(escapeLike(a)+"%") + ` ESCAPE '\'`
				} else {
					act = ` AND l.action = ` + q.arg(a)
				}
			}
			sens := ""
			if q.has("sensitive") && q.flag("sensitive") {
				sens = ` AND l.sensitive`
			}
			return `SELECT l.seq, l.occurred_at, l.actor_label AS actor, l.actor_type, l.action, l.object_type, l.object_id, en.name AS entity, l.ip, l.result, l.sensitive
			FROM audit_log l LEFT JOIN entities en ON en.tenant_id = l.tenant_id AND en.id = l.entity_id
			WHERE l.tenant_id = $1 AND (l.entity_id IS NULL OR ` + q.entityScope("l.entity_id") + `)` + q.dateRange("l.occurred_at", "from", "to") +
				q.eq("l.entity_id", "entity") + q.eq("l.actor_id", "actor") + q.eq("l.result", "result") + act + sens
		},
	})
}

func boolSQL(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
