package reports

import (
	"database/sql"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// MeDashboard handles GET /me/dashboard: the employee's own start page. Every block is about the
// caller (their leave, latest payslip, tasks and claims); the team block appears only for people
// who hold team:access and counts their direct reports.
func MeDashboard(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db := &countingDB{DBTX: core.DBFor(ctx)}
	today := nowFn().UTC().Truncate(24 * time.Hour)
	out := map[string]any{"updated_at": nowFn().UTC(), "employee": nil, "leave": map[string]any{"balances": []any{}, "pending": 0, "upcoming": []any{}},
		"payslip": nil, "tasks": map[string]any{"training": []any{}, "policies": []any{}, "goals": []any{}}, "expenses": []any{}, "team": nil}

	var eid uuid.UUID
	var first, last, title, entity, dept, mgr string
	var start time.Time
	err := db.QueryRowContext(ctx, `SELECT e.id, e.first_name, e.last_name, e.job_title, en.name, coalesce(d.name, ''), e.start_date, coalesce(m.first_name || ' ' || m.last_name, '')
		FROM employees e JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
		LEFT JOIN departments d ON d.tenant_id = e.tenant_id AND d.id = e.department_id
		LEFT JOIN employees m ON m.tenant_id = e.tenant_id AND m.id = e.manager_id
		WHERE e.tenant_id = $1 AND e.user_id = $2 AND e.status <> 'terminated'`, p.TenantID, p.UserID).Scan(&eid, &first, &last, &title, &entity, &dept, &start, &mgr)
	if err == sql.ErrNoRows {
		return withCount(core.OK(ctx, out), db)
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out["employee"] = map[string]any{"id": eid, "name": first + " " + last, "job_title": title, "entity": entity, "department": dept, "manager": nilIfEmpty(mgr), "start_date": start.Format("2006-01-02")}
	fail := func(err error) contractshttp.Response { return core.Fail(ctx, core.ErrInternal(err)) }

	// leave balances for this year (ledger entries are signed: accruals positive, usage negative)
	rows, err := db.QueryContext(ctx, `SELECT t.id, t.code, t.name, t.color, coalesce(sum(l.days), 0)::float8
		FROM leave_types t LEFT JOIN leave_ledger l ON l.tenant_id = t.tenant_id AND l.leave_type_id = t.id AND l.employee_id = $2 AND l.period_year = $3
		WHERE t.tenant_id = $1 AND t.active AND NOT t.is_private GROUP BY t.id, t.code, t.name, t.color, t.sort_order ORDER BY t.sort_order, t.name, t.id`, p.TenantID, eid, today.Year())
	if err != nil {
		return fail(err)
	}
	balances := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var code, name, color string
		var bal float64
		if err := rows.Scan(&id, &code, &name, &color, &bal); err != nil {
			rows.Close()
			return fail(err)
		}
		balances = append(balances, map[string]any{"leave_type_id": id, "code": code, "name": name, "color": color, "balance": bal})
	}
	rows.Close()
	var pending int
	if err := db.QueryRowContext(ctx, `SELECT count(*)::int FROM leave_requests WHERE tenant_id = $1 AND employee_id = $2 AND status = 'pending'`, p.TenantID, eid).Scan(&pending); err != nil {
		return fail(err)
	}
	rows, err = db.QueryContext(ctx, `SELECT r.id, t.name, r.start_date, r.end_date, r.days::float8, r.status FROM leave_requests r JOIN leave_types t ON t.tenant_id = r.tenant_id AND t.id = r.leave_type_id
		WHERE r.tenant_id = $1 AND r.employee_id = $2 AND r.status IN ('pending', 'approved') AND r.end_date >= $3::date ORDER BY r.start_date, r.id LIMIT 5`, p.TenantID, eid, today)
	if err != nil {
		return fail(err)
	}
	upcoming := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var typ, st string
		var s, e time.Time
		var days float64
		if err := rows.Scan(&id, &typ, &s, &e, &days, &st); err != nil {
			rows.Close()
			return fail(err)
		}
		upcoming = append(upcoming, map[string]any{"id": id, "type": typ, "start_date": s.Format("2006-01-02"), "end_date": e.Format("2006-01-02"), "days": days, "status": st})
	}
	rows.Close()
	out["leave"] = map[string]any{"balances": balances, "pending": pending, "upcoming": upcoming}

	// latest paid payslip: the caller's own line only
	var per, cur string
	var pay time.Time
	var net, gross int64
	err = db.QueryRowContext(ctx, `SELECT r.period, r.pay_date, l.currency, l.net_minor, l.gross_minor FROM payroll_lines l JOIN payroll_runs r ON r.tenant_id = l.tenant_id AND r.id = l.run_id
		WHERE l.tenant_id = $1 AND l.employee_id = $2 AND r.status = 'paid' ORDER BY r.period DESC, r.pay_date DESC LIMIT 1`, p.TenantID, eid).Scan(&per, &pay, &cur, &net, &gross)
	if err == nil {
		out["payslip"] = map[string]any{"period": per, "pay_date": pay.Format("2006-01-02"), "currency": cur, "net_minor": net, "gross_minor": gross, "href": "/me/payslips"}
	} else if err != sql.ErrNoRows {
		return fail(err)
	}

	// tasks
	tasks := out["tasks"].(map[string]any)
	rows, err = db.QueryContext(ctx, `SELECT x.id, c.title, x.due_date, x.progress_pct FROM learn_enrolments x JOIN learn_courses c ON c.tenant_id = x.tenant_id AND c.id = x.course_id
		WHERE x.tenant_id = $1 AND x.employee_id = $2 AND x.status <> 'completed' AND c.status = 'published' ORDER BY x.due_date NULLS LAST, c.title, x.id LIMIT 5`, p.TenantID, eid)
	if err != nil {
		return fail(err)
	}
	training := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var t string
		var due sql.NullTime
		var prog int
		if err := rows.Scan(&id, &t, &due, &prog); err != nil {
			rows.Close()
			return fail(err)
		}
		m := map[string]any{"id": id, "title": t, "progress_pct": prog, "due_date": nil, "overdue": false}
		if due.Valid {
			m["due_date"], m["overdue"] = due.Time.Format("2006-01-02"), due.Time.Before(today)
		}
		training = append(training, m)
	}
	rows.Close()
	tasks["training"] = training

	rows, err = db.QueryContext(ctx, `SELECT po.id, po.title, (po.published_at::date + po.ack_due_days) FROM policies po JOIN employees e ON e.tenant_id = po.tenant_id AND e.id = $2
		WHERE po.tenant_id = $1 AND po.status = 'published' AND po.requires_acknowledgement
			AND (NOT EXISTS (SELECT 1 FROM policy_audience a WHERE a.tenant_id = po.tenant_id AND a.policy_id = po.id)
				OR EXISTS (SELECT 1 FROM policy_audience a WHERE a.tenant_id = po.tenant_id AND a.policy_id = po.id
					AND (a.entity_id IS NULL OR a.entity_id = e.entity_id) AND (a.department_id IS NULL OR a.department_id IN (SELECT department_ancestors(e.department_id)))))
			AND NOT EXISTS (SELECT 1 FROM policy_acknowledgements pa WHERE pa.tenant_id = po.tenant_id AND pa.policy_id = po.id AND pa.version = po.current_version AND pa.employee_id = e.id)
		ORDER BY 3 NULLS LAST, po.title, po.id LIMIT 5`, p.TenantID, eid)
	if err != nil {
		return fail(err)
	}
	policies := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var t string
		var due sql.NullTime
		if err := rows.Scan(&id, &t, &due); err != nil {
			rows.Close()
			return fail(err)
		}
		m := map[string]any{"id": id, "title": t, "due_date": nil}
		if due.Valid {
			m["due_date"] = due.Time.Format("2006-01-02")
		}
		policies = append(policies, m)
	}
	rows.Close()
	tasks["policies"] = policies

	rows, err = db.QueryContext(ctx, `SELECT id, title, progress::float8, target::float8, due_date FROM perf_goals WHERE tenant_id = $1 AND employee_id = $2 AND status NOT IN ('done', 'completed', 'cancelled', 'archived')
		ORDER BY due_date NULLS LAST, title, id LIMIT 5`, p.TenantID, eid)
	if err != nil {
		return fail(err)
	}
	goals := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var t string
		var prog, target sql.NullFloat64
		var due sql.NullTime
		if err := rows.Scan(&id, &t, &prog, &target, &due); err != nil {
			rows.Close()
			return fail(err)
		}
		m := map[string]any{"id": id, "title": t, "progress": prog.Float64, "target": target.Float64, "due_date": nil}
		if due.Valid {
			m["due_date"] = due.Time.Format("2006-01-02")
		}
		goals = append(goals, m)
	}
	rows.Close()
	tasks["goals"] = goals

	// open expense claims by currency
	rows, err = db.QueryContext(ctx, `SELECT currency, count(*)::int, coalesce(sum(amount_minor), 0)::bigint FROM expense_claims
		WHERE tenant_id = $1 AND employee_id = $2 AND status IN ('submitted', 'manager_approved', 'finance_approved', 'info_requested') GROUP BY currency ORDER BY currency`, p.TenantID, eid)
	if err != nil {
		return fail(err)
	}
	exp := []map[string]any{}
	for rows.Next() {
		var c string
		var n int
		var sum int64
		if err := rows.Scan(&c, &n, &sum); err != nil {
			rows.Close()
			return fail(err)
		}
		exp = append(exp, map[string]any{"currency": c, "open_count": n, "open_minor": sum})
	}
	rows.Close()
	out["expenses"] = exp

	if p.Has(core.PermTeamAccess) {
		var reports, pend int
		if err := db.QueryRowContext(ctx, `SELECT count(*)::int, (SELECT count(*)::int FROM leave_requests r WHERE r.tenant_id = $1 AND r.status = 'pending' AND r.employee_id IN
				(SELECT id FROM employees WHERE tenant_id = $1 AND manager_id = $2 AND status <> 'terminated'))
			FROM employees WHERE tenant_id = $1 AND manager_id = $2 AND status <> 'terminated'`, p.TenantID, eid).Scan(&reports, &pend); err != nil {
			return fail(err)
		}
		out["team"] = map[string]any{"direct_reports": reports, "pending_leave": pend}
	}
	return withCount(core.OK(ctx, out), db)
}
