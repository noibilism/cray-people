package reports

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// The admin dashboard is computed live from the owning modules' tables: each block is a single
// grouped query, scoped to the entities the caller's grant for that block covers. A block whose
// permission the caller lacks is omitted rather than empty, so the payload never hints at data the
// caller may not see. Nothing is materialised.

const (
	attritionTargetPct = 10.0 // annual attrition target drawn on the department chart
	approvalSLADays    = 3    // a pending approval older than this has breached its SLA
	maxDashMonths      = 24
	maxHeatCourses     = 8
	maxHeatDepts       = 12
)

type dash struct {
	ctx    context.Context
	db     core.DBTX
	p      *core.Principal
	tenant uuid.UUID
	entity *uuid.UUID
	// department filter (people, attrition and training sections) and the level group by department charts roll up to
	deptID    *uuid.UUID
	deptExact bool      // include_descendants=false
	deptLevel int       // 1 = top level departments (default), 0 = full path, n = first n levels
	from      time.Time // first day of the first month shown
	to        time.Time // last day of the range
	months    int
	today     time.Time
}

// scoped starts a query builder for perm, or nil when the caller lacks it.
func (d *dash) scoped(perm string) *qb {
	sc, ok := d.p.ScopeFor(perm)
	if !ok {
		return nil
	}
	return newQB(d.tenant, sc, d.p.Has(payPerm), map[string]any{"dept_level": d.deptLevel})
}

// ent narrows col to the dashboard's entity filter.
func (d *dash) ent(q *qb, col string) string {
	if d.entity == nil {
		return ""
	}
	return " AND " + col + " = " + q.arg(*d.entity)
}

// dept narrows col (an employees.department_id column) to the dashboard's department filter and, unless
// include_descendants=false, everything below it.
func (d *dash) dept(q *qb, col string) string {
	if d.deptID == nil {
		return ""
	}
	return " AND " + core.DeptFilterSQL(col, q.arg(*d.deptID), !d.deptExact)
}

type kpiVal struct {
	Value float64   `json:"value"`
	Delta *float64  `json:"delta,omitempty"`
	Sub   string    `json:"sub,omitempty"`
	Spark []float64 `json:"spark,omitempty"`
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func pct(change, base float64) *float64 {
	if base == 0 {
		return nil
	}
	v := round1(change * 100 / base)
	return &v
}

// AdminDashboard handles GET /admin/dashboard?entity=&from=&to=.
func AdminDashboard(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	cdb := &countingDB{DBTX: core.DBFor(ctx)}
	d := &dash{ctx: ctx, db: cdb, p: p, tenant: p.TenantID, today: nowFn().UTC().Truncate(24 * time.Hour)}
	q := ctx.Request()
	if s := q.Query("entity"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"entity": "must be a UUID"}))
		}
		d.entity = &id
	}
	d.deptLevel = 1
	if s := q.Query("department"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"department": "must be a UUID"}))
		}
		d.deptID = &id
	}
	incl, err := core.IncludeDescendants(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d.deptExact = !incl
	if s := q.Query("dept_level"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > core.MaxDepartmentDepth {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"dept_level": "must be 0 (full path) to 8"}))
		}
		d.deptLevel = n
	}
	to, from := d.today, time.Date(d.today.Year(), d.today.Month()-11, 1, 0, 0, 0, 0, time.UTC)
	for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if s := q.Query(name); s != "" {
			t, err := time.Parse("2006-01-02", s)
			if err != nil {
				return core.Fail(ctx, core.ErrValidation(map[string]string{name: "must be YYYY-MM-DD"}))
			}
			*dst = t
		}
	}
	if to.Before(from) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"to": "must not be before from"}))
	}
	d.from = time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	d.to = to
	d.months = (to.Year()-d.from.Year())*12 + int(to.Month()-d.from.Month()) + 1
	if d.months > maxDashMonths {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"from": fmt.Sprintf("the range may span at most %d months", maxDashMonths)}))
	}

	out := map[string]any{"updated_at": nowFn().UTC(), "kpis": map[string]any{}}
	kpis := out["kpis"].(map[string]any)
	steps := []func() error{
		func() error { return d.entities(out) },
		func() error {
			return d.cachedStep("people", []string{"people:read"}, out, kpis, d.people)
		},
		func() error { return d.cachedStep("recruiting", []string{"recruit:read"}, out, kpis, d.recruiting) },
		func() error { return d.cachedStep("compliance", []string{"learning:manage"}, out, kpis, d.compliance) },
		func() error { return d.cachedStep("payroll", []string{"payroll:read"}, out, kpis, d.payroll) },
		func() error { return d.approvals(out) },
		func() error { return d.attention(out) },
		func() error { return d.provisioning(out) },
		func() error { return d.upcoming(out) },
	}
	for _, s := range steps {
		if err := s(); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	if out["entity_count"] == nil {
		out["entity_count"] = 0
	}
	return withCount(core.OK(ctx, out), cdb)
}

// entities fills the entity list (for the filter) and the display currency.
func (d *dash) entities(out map[string]any) error {
	q := d.scoped("dashboard:read")
	if q == nil {
		out["currency"] = "NGN"
		return nil
	}
	rows, err := d.db.QueryContext(d.ctx, `SELECT id, name, currency FROM entities WHERE tenant_id = $1 AND `+q.entityScope("id")+` ORDER BY name, id`, q.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	list := []map[string]string{}
	count := map[string]int{}
	cur := ""
	for rows.Next() {
		var id uuid.UUID
		var name, c string
		if err := rows.Scan(&id, &name, &c); err != nil {
			return err
		}
		list = append(list, map[string]string{"id": id.String(), "name": name, "currency": c})
		count[c]++
		if d.entity != nil && *d.entity == id {
			cur = c
		}
	}
	if cur == "" {
		best := 0
		keys := make([]string, 0, len(count))
		for k := range count {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if count[k] > best {
				best, cur = count[k], k
			}
		}
	}
	if cur == "" {
		cur = "NGN"
	}
	out["entities"], out["entity_count"], out["currency"] = list, len(list), cur
	return rows.Err()
}

func (d *dash) monthLabels() []string {
	out := make([]string, d.months)
	for i := range out {
		out[i] = d.from.AddDate(0, i, 0).Format("Jan 06")
	}
	return out
}

// people fills headcount, movement, attrition and the by-entity and by-department charts.
func (d *dash) people(out map[string]any, kpis map[string]any) error {
	q := d.scoped("people:read")
	if q == nil {
		return nil
	}
	sc := q.entityScope("e.entity_id") + d.ent(q, "e.entity_id") + d.dept(q, "e.department_id")
	var cur int
	if err := d.db.QueryRowContext(d.ctx, `SELECT count(*)::int FROM employees e WHERE e.tenant_id = $1 AND `+sc+` AND e.status <> 'terminated'`, q.args...).Scan(&cur); err != nil {
		return err
	}

	// monthly series: closing headcount, joiners, leavers
	q2 := d.scoped("people:read")
	sc2 := q2.entityScope("e.entity_id") + d.ent(q2, "e.entity_id") + d.dept(q2, "e.department_id")
	fromArg, nArg := q2.arg(d.from), q2.arg(d.months-1)
	rows, err := d.db.QueryContext(d.ctx, `WITH m AS (
			SELECT (date_trunc('month', `+fromArg+`::date) + make_interval(months => g))::date AS ms FROM generate_series(0, `+nArg+`::int) g
		)
		SELECT count(*) FILTER (WHERE e.start_date <= (m.ms + interval '1 month - 1 day')::date AND (e.end_date IS NULL OR e.end_date > (m.ms + interval '1 month - 1 day')::date))::int,
			count(*) FILTER (WHERE e.start_date >= m.ms AND e.start_date < (m.ms + interval '1 month')::date)::int,
			count(*) FILTER (WHERE e.end_date >= m.ms AND e.end_date < (m.ms + interval '1 month')::date )::int
		FROM m LEFT JOIN employees e ON e.tenant_id = $1 AND `+sc2+`
		GROUP BY m.ms ORDER BY m.ms`, q2.args...)
	if err != nil {
		return err
	}
	var values, hires, exits []float64
	for rows.Next() {
		var h, j, l int
		if err := rows.Scan(&h, &j, &l); err != nil {
			rows.Close()
			return err
		}
		values, hires, exits = append(values, float64(h)), append(hires, float64(j)), append(exits, float64(l))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	out["headcount"] = map[string]any{"labels": d.monthLabels(), "values": values, "hires": hires, "exits": exits}

	var joined, left, sumHC float64
	spark := make([]float64, len(values))
	for i, v := range values {
		joined += hires[i]
		left += exits[i]
		sumHC += v
		if v > 0 {
			spark[i] = round1(exits[i] * 100 / v)
		}
	}
	hc := kpiVal{Value: float64(cur), Sub: fmt.Sprintf("%d joined, %d left in range", int(joined), int(left)), Spark: values}
	if n := len(values); n >= 2 {
		hc.Delta = pct(values[n-1]-values[n-2], values[n-2])
	}
	kpis["headcount"] = hc
	att := kpiVal{Sub: fmt.Sprintf("%d leavers in range", int(left)), Spark: spark}
	if sumHC > 0 {
		att.Value = round1(left * 100 / (sumHC / float64(len(values))))
	}
	kpis["attrition"] = att

	// headcount by entity
	q3 := d.scoped("people:read")
	sc3 := q3.entityScope("e.entity_id") + d.ent(q3, "e.entity_id") + d.dept(q3, "e.department_id")
	rows, err = d.db.QueryContext(d.ctx, `SELECT en.name, count(*)::int FROM employees e JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
		WHERE e.tenant_id = $1 AND `+sc3+` AND e.status <> 'terminated' GROUP BY en.name ORDER BY 2 DESC, 1`, q3.args...)
	if err != nil {
		return err
	}
	byEntity := []map[string]any{}
	for rows.Next() {
		var n string
		var c int
		if err := rows.Scan(&n, &c); err != nil {
			rows.Close()
			return err
		}
		byEntity = append(byEntity, map[string]any{"name": n, "value": c})
	}
	rows.Close()
	out["headcount_by_entity"] = byEntity

	// attrition by department over the range
	q4 := d.scoped("people:read")
	sc4 := q4.entityScope("e.entity_id") + d.ent(q4, "e.entity_id") + d.dept(q4, "e.department_id")
	f, t := q4.arg(d.from), q4.arg(d.to)
	rows, err = d.db.QueryContext(d.ctx, `SELECT `+q4.deptLabel("dp")+`,
			count(*) FILTER (WHERE e.status = 'terminated' AND e.end_date >= `+f+`::date AND e.end_date <= `+t+`::date)::float8,
			count(*) FILTER (WHERE e.start_date <= `+f+`::date AND (e.end_date IS NULL OR e.end_date > `+f+`::date))::float8,
			count(*) FILTER (WHERE e.start_date <= `+t+`::date AND (e.end_date IS NULL OR e.end_date > `+t+`::date))::float8
		FROM employees e LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
		WHERE e.tenant_id = $1 AND `+sc4+` GROUP BY 1`, q4.args...)
	if err != nil {
		return err
	}
	type dr struct {
		name string
		v    float64
	}
	var drs []dr
	for rows.Next() {
		var n string
		var l, h0, h1 float64
		if err := rows.Scan(&n, &l, &h0, &h1); err != nil {
			rows.Close()
			return err
		}
		if avg := (h0 + h1) / 2; avg > 0 {
			drs = append(drs, dr{n, round1(l * 100 / avg)})
		}
	}
	rows.Close()
	sort.Slice(drs, func(i, j int) bool {
		if drs[i].v != drs[j].v {
			return drs[i].v > drs[j].v
		}
		return drs[i].name < drs[j].name
	})
	if len(drs) > 10 {
		drs = drs[:10]
	}
	list := make([]map[string]any, len(drs))
	for i, r := range drs {
		list[i] = map[string]any{"name": r.name, "value": r.v}
	}
	out["attrition_by_department"] = map[string]any{"target": attritionTargetPct, "rows": list}
	return nil
}

// recruiting fills open vacancies, time to hire and the funnel.
func (d *dash) recruiting(out map[string]any, kpis map[string]any) error {
	q := d.scoped("recruit:read")
	if q == nil {
		return nil
	}
	sc := q.entityScope("v.entity_id") + d.ent(q, "v.entity_id")
	var open, openings int
	if err := d.db.QueryRowContext(d.ctx, `SELECT count(*)::int, coalesce(sum(v.openings), 0)::int FROM vacancies v WHERE v.tenant_id = $1 AND `+sc+` AND v.status = 'open'`, q.args...).Scan(&open, &openings); err != nil {
		return err
	}
	kpis["open_vacancies"] = kpiVal{Value: float64(open), Sub: fmt.Sprintf("%d openings", openings)}

	q2 := d.scoped("recruit:read")
	sc2 := q2.entityScope("v.entity_id") + d.ent(q2, "v.entity_id")
	f, t := q2.arg(d.from), q2.arg(d.to)
	rows, err := d.db.QueryContext(d.ctx, `WITH reach AS (
			SELECT h.application_id, max(st.position) AS maxpos FROM application_stage_history h
			JOIN recruitment_stages st ON st.tenant_id = h.tenant_id AND st.key = h.to_stage AND st.kind <> 'rejected'
			WHERE h.tenant_id = $1 GROUP BY h.application_id
		), pos AS (SELECT key, position FROM recruitment_stages WHERE tenant_id = $1)
		SELECT count(*)::int,
			count(*) FILTER (WHERE coalesce(r.maxpos, 0) >= coalesce((SELECT position FROM pos WHERE key = 'screening'), 20))::int,
			count(*) FILTER (WHERE coalesce(r.maxpos, 0) >= coalesce((SELECT position FROM pos WHERE key = 'interview'), 30))::int,
			count(*) FILTER (WHERE coalesce(r.maxpos, 0) >= coalesce((SELECT position FROM pos WHERE key = 'offer'), 40))::int,
			count(*) FILTER (WHERE a.stage_key = 'hired' OR a.hired_at IS NOT NULL)::int,
			coalesce(avg(extract(epoch FROM a.hired_at - a.applied_at) / 86400) FILTER (WHERE a.hired_at IS NOT NULL), 0)::float8,
			count(*) FILTER (WHERE a.hired_at IS NOT NULL)::int
		FROM applications a JOIN vacancies v ON v.tenant_id = a.tenant_id AND v.id = a.vacancy_id
		LEFT JOIN reach r ON r.application_id = a.id
		WHERE a.tenant_id = $1 AND `+sc2+` AND a.applied_at >= `+f+`::date AND a.applied_at < (`+t+`::date + 1)`, q2.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var ap, sc, iv, of, hi, nh int
		var avg float64
		if err := rows.Scan(&ap, &sc, &iv, &of, &hi, &avg, &nh); err != nil {
			return err
		}
		out["funnel"] = []map[string]any{{"name": "Applied", "value": ap}, {"name": "Screening", "value": sc}, {"name": "Interview", "value": iv}, {"name": "Offer", "value": of}, {"name": "Hired", "value": hi}}
		kpis["time_to_hire"] = kpiVal{Value: round1(avg), Sub: fmt.Sprintf("days, %d hires", nh)}
	}
	return rows.Err()
}

// compliance fills the training compliance KPI and heatmap.
func (d *dash) compliance(out map[string]any, kpis map[string]any) error {
	q := d.scoped("learning:manage")
	if q == nil {
		return nil
	}
	sc := q.entityScope("e.entity_id") + d.ent(q, "e.entity_id") + d.dept(q, "e.department_id")
	today := q.arg(d.today)
	rows, err := d.db.QueryContext(d.ctx, `SELECT `+q.deptLabel("dp")+`, c.title, count(*)::int,
			count(*) FILTER (WHERE `+validCompletion+`)::int, count(*) FILTER (WHERE NOT `+validCompletion+` AND x.due_date < `+today+`::date)::int
		FROM learn_enrolments x
		JOIN learn_courses c ON c.tenant_id = x.tenant_id AND c.id = x.course_id
		JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id
		LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id
		WHERE x.tenant_id = $1 AND x.mandatory AND c.status = 'published' AND e.status IN ('active', 'on_leave', 'notice') AND `+sc+`
		GROUP BY 1, 2`, q.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type cell struct{ n, ok int }
	cells := map[[2]string]cell{}
	deptN, courseN := map[string]int{}, map[string]int{}
	var tot, okAll, overdue int
	for rows.Next() {
		var dept, course string
		var n, ok, od int
		if err := rows.Scan(&dept, &course, &n, &ok, &od); err != nil {
			return err
		}
		cells[[2]string{dept, course}] = cell{n, ok}
		deptN[dept] += n
		courseN[course] += n
		tot, okAll, overdue = tot+n, okAll+ok, overdue+od
	}
	if err := rows.Err(); err != nil {
		return err
	}
	top := func(m map[string]int, limit int) []string {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if m[keys[i]] != m[keys[j]] {
				return m[keys[i]] > m[keys[j]]
			}
			return keys[i] < keys[j]
		})
		if len(keys) > limit {
			keys = keys[:limit]
		}
		sort.Strings(keys)
		return keys
	}
	depts, courses := top(deptN, maxHeatDepts), top(courseN, maxHeatCourses)
	vals := make([][]float64, len(depts))
	for i, dn := range depts {
		vals[i] = make([]float64, len(courses))
		for j, cn := range courses {
			if c, ok := cells[[2]string{dn, cn}]; ok && c.n > 0 {
				vals[i][j] = math.Round(float64(c.ok) * 100 / float64(c.n))
			}
		}
	}
	out["compliance"] = map[string]any{"rows": depts, "cols": courses, "values": vals}
	k := kpiVal{Sub: fmt.Sprintf("%d overdue", overdue)}
	if tot > 0 {
		k.Value = round1(float64(okAll) * 100 / float64(tot))
	}
	kpis["compliance"] = k
	return nil
}

// payroll fills the payroll cost KPI, cost by entity and the current run stepper. All of it needs payroll:read.
func (d *dash) payroll(out map[string]any, kpis map[string]any) error {
	q := d.scoped("payroll:read")
	if q == nil {
		return nil
	}
	cur, _ := out["currency"].(string)
	sc := q.entityScope("r.entity_id") + d.ent(q, "r.entity_id")
	curArg := q.arg(cur)
	fromP, toP := q.arg(d.from.Format("2006-01")), q.arg(d.to.Format("2006-01"))
	rows, err := d.db.QueryContext(d.ctx, `SELECT r.period, en.name, sum(r.employer_cost_minor)::bigint
		FROM payroll_runs r JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
		WHERE r.tenant_id = $1 AND `+sc+` AND r.status = 'paid' AND r.currency = `+curArg+` AND r.period >= `+fromP+` AND r.period <= `+toP+`
		GROUP BY r.period, en.name ORDER BY r.period, en.name`, q.args...)
	if err != nil {
		return err
	}
	periodTot := map[string]int64{}
	series := map[string]map[string]int64{}
	var names []string
	for rows.Next() {
		var per, en string
		var v int64
		if err := rows.Scan(&per, &en, &v); err != nil {
			rows.Close()
			return err
		}
		periodTot[per] += v
		if series[en] == nil {
			series[en] = map[string]int64{}
			names = append(names, en)
		}
		series[en][per] = v
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	labels := make([]string, d.months)
	periods := make([]string, d.months)
	for i := range labels {
		m := d.from.AddDate(0, i, 0)
		periods[i], labels[i] = m.Format("2006-01"), m.Format("Jan 06")
	}
	sort.Strings(names)
	ser := make([]map[string]any, 0, len(names))
	for _, n := range names {
		vals := make([]int64, len(periods))
		for i, per := range periods {
			vals[i] = series[n][per]
		}
		ser = append(ser, map[string]any{"name": n, "values": vals})
	}
	out["payroll_by_entity"] = map[string]any{"labels": labels, "series": ser, "currency": cur}
	spark := make([]float64, len(periods))
	last, prev := -1, -1
	for i, per := range periods {
		spark[i] = float64(periodTot[per])
		if periodTot[per] > 0 {
			prev, last = last, i
		}
	}
	k := kpiVal{Spark: spark}
	if last >= 0 {
		k.Value = spark[last]
		k.Sub = "employer cost, " + periods[last] + " (" + cur + ")"
		if prev >= 0 {
			k.Delta = pct(spark[last]-spark[prev], spark[prev])
		}
	}
	kpis["payroll_cost"] = k
	return d.payrollRun(out)
}

var payrollSteps = []string{"Draft", "Calculated", "Submitted", "Approved", "Paid"}

func (d *dash) payrollRun(out map[string]any) error {
	q := d.scoped("payroll:read")
	sc := q.entityScope("r.entity_id") + d.ent(q, "r.entity_id")
	row := d.db.QueryRowContext(d.ctx, `SELECT r.id, r.period, en.name, r.status, r.pay_date, r.employee_count, r.issue_count, r.created_at, r.calculated_at, r.submitted_at, r.approved_at, r.paid_at
		FROM payroll_runs r JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
		WHERE r.tenant_id = $1 AND `+sc+` AND r.status NOT IN ('reversed')
		ORDER BY (r.status = 'paid'), CASE r.status WHEN 'submitted' THEN 0 WHEN 'approved' THEN 1 WHEN 'calculated' THEN 2 ELSE 3 END, r.period DESC, r.pay_date DESC, r.id LIMIT 1`, q.args...)
	var id uuid.UUID
	var period, entity, status string
	var pay time.Time
	var n, issues int
	var created time.Time
	var calc, sub, appr, paid sql.NullTime
	if err := row.Scan(&id, &period, &entity, &status, &pay, &n, &issues, &created, &calc, &sub, &appr, &paid); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	at := []sql.NullTime{{Time: created, Valid: true}, calc, sub, appr, paid}
	idx := map[string]int{"draft": 0, "calculated": 1, "submitted": 2, "approved": 3, "paid": 4}[status]
	steps := make([]map[string]any, len(payrollSteps))
	for i, l := range payrollSteps {
		s := map[string]any{"label": l, "date": nil}
		if i <= idx && at[i].Valid {
			s["date"] = at[i].Time.UTC().Format("2 Jan")
		}
		steps[i] = s
	}
	sub2 := fmt.Sprintf("%d employees, pay date %s", n, pay.Format("2 Jan 2006"))
	if issues > 0 {
		sub2 += fmt.Sprintf(", %d open issues", issues)
	}
	out["payroll_run"] = map[string]any{"title": "Payroll " + period + ", " + entity, "subtitle": sub2, "current": idx, "steps": steps, "href": "/admin/payroll/runs/" + id.String()}
	return nil
}

type approvalItem struct {
	ID, Type, Employee, Dept, Entity, Href string
	Since                                  time.Time
}

func waitingText(since, now time.Time) string {
	h := int(now.Sub(since).Hours())
	if h < 0 {
		h = 0
	}
	if h < 48 {
		return strconv.Itoa(h) + "h"
	}
	return strconv.Itoa(h/24) + "d"
}

// approvals gathers what is waiting on the caller from each module they manage.
func (d *dash) approvals(out map[string]any) error {
	now := nowFn().UTC()
	type src struct {
		perm, typ, href, sql string
	}
	nameCols := `e.first_name || ' ' || e.last_name, coalesce(dp.path, ''), en.name`
	joins := `JOIN employees e ON e.tenant_id = X.tenant_id AND e.id = X.employee_id
		JOIN entities en ON en.tenant_id = e.tenant_id AND en.id = e.entity_id
		LEFT JOIN department_paths dp ON dp.tenant_id = e.tenant_id AND dp.id = e.department_id`
	srcs := []src{
		{"timeoff:manage", "Leave request", "/admin/people/", `SELECT X.id::text, e.id::text, ` + nameCols + `, X.created_at FROM leave_requests X ` + strings.ReplaceAll(joins, "X.", "X.") +
			` WHERE X.tenant_id = $1 AND X.status = 'pending' AND %s`},
		{"expenses:approve", "Expense claim", "/admin/expenses", `SELECT X.id::text, e.id::text, ` + nameCols + `, coalesce(X.submitted_at, X.created_at) FROM expense_claims X ` + joins +
			` WHERE X.tenant_id = $1 AND X.status IN ('submitted', 'manager_approved', 'finance_approved') AND %s`},
		{"people:write", "Profile change", "/admin/people/", `SELECT X.id::text, e.id::text, ` + nameCols + `, X.created_at FROM change_requests X ` + joins +
			` WHERE X.tenant_id = $1 AND X.status = 'pending' AND %s`},
		{"integrations:manage", "Access request", "/admin/integrations/activity", `SELECT X.id::text, e.id::text, ` + nameCols + `, X.created_at FROM integration_actions X ` + joins +
			` WHERE X.tenant_id = $1 AND X.status = 'awaiting_approval' AND %s`},
	}
	var items []approvalItem
	total, breached := 0, 0
	for _, s := range srcs {
		q := d.scoped(s.perm)
		if q == nil {
			continue
		}
		cond := q.entityScope("e.entity_id") + d.ent(q, "e.entity_id")
		rows, err := d.db.QueryContext(d.ctx, fmt.Sprintf(s.sql, cond)+` ORDER BY 6, 1 LIMIT 200`, q.args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it approvalItem
			var eid string
			if err := rows.Scan(&it.ID, &eid, &it.Employee, &it.Dept, &it.Entity, &it.Since); err != nil {
				rows.Close()
				return err
			}
			it.Type, it.Href = s.typ, s.href
			if strings.HasSuffix(s.href, "/") {
				it.Href += eid
			}
			items = append(items, it)
			total++
			if now.Sub(it.Since) > approvalSLADays*24*time.Hour {
				breached++
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	// payroll runs awaiting a decision
	if q := d.scoped("payroll:approve"); q != nil {
		sc := q.entityScope("r.entity_id") + d.ent(q, "r.entity_id")
		rows, err := d.db.QueryContext(d.ctx, `SELECT r.id::text, en.name, r.period, coalesce(r.submitted_at, r.created_at) FROM payroll_runs r JOIN entities en ON en.tenant_id = r.tenant_id AND en.id = r.entity_id
			WHERE r.tenant_id = $1 AND `+sc+` AND r.status = 'submitted' ORDER BY 4, 1 LIMIT 50`, q.args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it approvalItem
			var per string
			if err := rows.Scan(&it.ID, &it.Entity, &per, &it.Since); err != nil {
				rows.Close()
				return err
			}
			it.Type, it.Employee, it.Href = "Payroll run", "Payroll "+per, "/admin/payroll/runs/"+it.ID
			items = append(items, it)
			total++
			if now.Sub(it.Since) > approvalSLADays*24*time.Hour {
				breached++
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Since.Before(items[j].Since) })
	if len(items) > 8 {
		items = items[:8]
	}
	list := make([]map[string]any, len(items))
	for i, it := range items {
		list[i] = map[string]any{"id": it.ID, "type": it.Type, "employee": it.Employee, "department": nilIfEmpty(it.Dept), "entity": nilIfEmpty(it.Entity),
			"waiting": waitingText(it.Since, now), "breached": now.Sub(it.Since) > approvalSLADays*24*time.Hour, "href": it.Href}
	}
	out["approvals"] = map[string]any{"total": total, "breached": breached, "items": list}
	return nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type attn struct {
	Key, Label, Detail, Href string
	Count                    int
}

// attention lists things that need action, only those with a non-zero count.
func (d *dash) attention(out map[string]any) error {
	var list []attn
	add := func(perm, key, label, detail, href, query, entCol string) error {
		q := d.scoped(perm)
		if q == nil {
			return nil
		}
		cond := q.entityScope(entCol) + d.ent(q, entCol)
		query = strings.ReplaceAll(query, "%s", cond)
		if strings.Contains(query, "%today") {
			query = strings.ReplaceAll(query, "%today", q.arg(d.today)+"::date")
		}
		var n int
		if err := d.db.QueryRowContext(d.ctx, query, q.args...).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			list = append(list, attn{key, label, detail, href, n})
		}
		return nil
	}
	checks := []struct{ perm, key, label, detail, href, query, col string }{
		{"payroll:read", "payroll_issues", "Payroll runs with open issues", "Resolve before approval", "/admin/payroll",
			`SELECT count(*)::int FROM payroll_runs r WHERE r.tenant_id = $1 AND %s AND r.issue_count > 0 AND r.status IN ('draft', 'calculated', 'submitted')`, "r.entity_id"},
		{"expenses:approve", "flagged_expenses", "Flagged expense claims", "Policy flags awaiting a decision", "/admin/expenses",
			`SELECT count(*)::int FROM expense_claims c WHERE c.tenant_id = $1 AND %s AND cardinality(c.flags) > 0 AND c.status IN ('submitted', 'manager_approved', 'finance_approved', 'info_requested')`, "c.entity_id"},
		{"people:read", "expiring_documents", "Documents expiring within 30 days", "Right to work, contracts and certificates", "/admin/people",
			`SELECT count(*)::int FROM employee_documents x JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id WHERE x.tenant_id = $1 AND %s AND x.deleted_at IS NULL AND x.expires_at IS NOT NULL AND x.expires_at <= %today + 30 AND e.status <> 'terminated'`, "e.entity_id"},
		{"people:read", "probation_ending", "Probation ends within 14 days", "Confirm or extend", "/admin/people",
			`SELECT count(*)::int FROM employees e WHERE e.tenant_id = $1 AND %s AND e.status <> 'terminated' AND e.probation_end >= %today AND e.probation_end <= %today + 14`, "e.entity_id"},
		{"learning:manage", "overdue_training", "Overdue mandatory training", "Assignments past their due date", "/admin/courses",
			`SELECT count(*)::int FROM learn_enrolments x JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id WHERE x.tenant_id = $1 AND %s AND x.mandatory AND NOT ` + validCompletion + ` AND x.due_date < %today AND e.status IN ('active', 'on_leave', 'notice')`, "e.entity_id"},
		{"integrations:manage", "failed_provisioning", "Failed or manual provisioning tasks", "Joiner and leaver access", "/admin/integrations/activity",
			`SELECT count(*)::int FROM integration_actions x LEFT JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id WHERE x.tenant_id = $1 AND %s AND x.status IN ('failed', 'manual')`, "e.entity_id"},
		{"assets:manage", "unreturned_assets", "Assets held by people who have left", "Recover before final pay", "/admin/assets",
			`SELECT count(*)::int FROM assets a JOIN employees e ON e.tenant_id = a.tenant_id AND e.id = a.assigned_employee_id WHERE a.tenant_id = $1 AND %s AND a.retired_at IS NULL AND e.status = 'terminated'`, "a.entity_id"},
	}
	for _, c := range checks {
		if err := add(c.perm, c.key, c.label, c.detail, c.href, c.query, c.col); err != nil {
			return err
		}
	}
	res := make([]map[string]any, len(list))
	for i, a := range list {
		res[i] = map[string]any{"key": a.Key, "label": a.Label, "detail": a.Detail, "count": a.Count, "href": a.Href}
	}
	out["attention"] = res
	return nil
}

// provisioning reports per provider health from the last 90 days of integration actions.
func (d *dash) provisioning(out map[string]any) error {
	q := d.scoped("integrations:manage")
	if q == nil {
		return nil
	}
	cond := q.entityScope("e.entity_id") + d.ent(q, "e.entity_id")
	rows, err := d.db.QueryContext(d.ctx, `SELECT x.provider, count(*) FILTER (WHERE x.status = 'failed')::int, count(*) FILTER (WHERE x.status = 'manual')::int,
			count(*) FILTER (WHERE x.status IN ('pending', 'awaiting_approval'))::int, count(*) FILTER (WHERE x.status = 'done')::int
		FROM integration_actions x LEFT JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id
		WHERE x.tenant_id = $1 AND `+cond+` AND x.created_at > now() - interval '90 days' GROUP BY x.provider ORDER BY x.provider`, q.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var prov string
		var failed, manual, pending, done int
		if err := rows.Scan(&prov, &failed, &manual, &pending, &done); err != nil {
			return err
		}
		status := "healthy"
		switch {
		case failed > 0:
			status = "degraded"
		case manual > 0:
			status = "attention"
		}
		list = append(list, map[string]any{"provider": prov, "name": providerName(prov), "status": status,
			"detail": fmt.Sprintf("%d done, %d pending, %d failed, %d manual", done, pending, failed, manual)})
	}
	out["provisioning"] = list
	return rows.Err()
}

var providerNames = map[string]string{"aws_iam": "AWS IAM", "github": "GitHub", "gitlab": "GitLab", "google_workspace": "Google Workspace", "microsoft_365": "Microsoft 365", "jira": "Jira", "notion": "Notion", "slack": "Slack", "zoho_books": "Zoho Books", "zoom": "Zoom"}

func providerName(k string) string {
	if n, ok := providerNames[k]; ok {
		return n
	}
	if k == "" {
		return "Unknown"
	}
	parts := strings.FieldsFunc(k, func(r rune) bool { return r == '_' || r == '-' })
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

type upc struct {
	Date          time.Time
	Title, Detail string
	Count         int
	Kind          string
}

// upcoming lists dated events in the next 30 days.
func (d *dash) upcoming(out map[string]any) error {
	var list []upc
	run := func(perm, col, query string, build func(*sql.Rows) (upc, error)) error {
		q := d.scoped(perm)
		if q == nil {
			return nil
		}
		cond := q.entityScope(col) + d.ent(q, col)
		query = strings.ReplaceAll(query, "%s", cond)
		if strings.Contains(query, "%today") {
			query = strings.ReplaceAll(query, "%today", q.arg(d.today)+"::date")
		}
		rows, err := d.db.QueryContext(d.ctx, query, q.args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			u, err := build(rows)
			if err != nil {
				return err
			}
			list = append(list, u)
		}
		return rows.Err()
	}
	if err := run("payroll:read", "r.entity_id", `SELECT r.pay_date, count(*)::int FROM payroll_runs r WHERE r.tenant_id = $1 AND %s AND r.status <> 'paid' AND r.status <> 'reversed'
			AND r.pay_date >= %today AND r.pay_date <= %today + 30 GROUP BY 1`, func(r *sql.Rows) (upc, error) {
		u := upc{Title: "Pay day", Kind: "payroll"}
		err := r.Scan(&u.Date, &u.Count)
		u.Detail = plural(u.Count, "payroll run", "payroll runs")
		return u, err
	}); err != nil {
		return err
	}
	if err := run("people:read", "e.entity_id", `SELECT e.start_date, count(*)::int FROM employees e WHERE e.tenant_id = $1 AND %s AND e.status <> 'terminated' AND e.start_date >= %today AND e.start_date <= %today + 30 GROUP BY 1`,
		func(r *sql.Rows) (upc, error) {
			u := upc{Title: "Joiners start", Kind: "joiner"}
			err := r.Scan(&u.Date, &u.Count)
			u.Detail = plural(u.Count, "new starter", "new starters")
			return u, err
		}); err != nil {
		return err
	}
	if err := run("people:read", "e.entity_id", `SELECT e.probation_end, count(*)::int FROM employees e WHERE e.tenant_id = $1 AND %s AND e.status <> 'terminated' AND e.probation_end >= %today AND e.probation_end <= %today + 30 GROUP BY 1`,
		func(r *sql.Rows) (upc, error) {
			u := upc{Title: "Probation ends", Kind: "probation"}
			err := r.Scan(&u.Date, &u.Count)
			u.Detail = plural(u.Count, "person", "people")
			return u, err
		}); err != nil {
		return err
	}
	if err := run("learning:manage", "e.entity_id", `SELECT x.due_date, count(*)::int FROM learn_enrolments x JOIN employees e ON e.tenant_id = x.tenant_id AND e.id = x.employee_id
			WHERE x.tenant_id = $1 AND %s AND x.mandatory AND x.status <> 'completed' AND e.status IN ('active', 'on_leave', 'notice') AND x.due_date >= %today AND x.due_date <= %today + 30 GROUP BY 1`,
		func(r *sql.Rows) (upc, error) {
			u := upc{Title: "Mandatory training due", Kind: "training"}
			err := r.Scan(&u.Date, &u.Count)
			u.Detail = plural(u.Count, "assignment", "assignments")
			return u, err
		}); err != nil {
		return err
	}
	if q := d.scoped("performance:manage"); q != nil {
		today := q.arg(d.today)
		rows, err := d.db.QueryContext(d.ctx, `SELECT x.due, x.what FROM (
				SELECT self_review_due AS due, name || ': self reviews due' AS what FROM perf_cycles WHERE tenant_id = $1 AND status = 'open'
				UNION ALL SELECT manager_review_due, name || ': manager reviews due' FROM perf_cycles WHERE tenant_id = $1 AND status = 'open'
				UNION ALL SELECT calibration_due, name || ': calibration due' FROM perf_cycles WHERE tenant_id = $1 AND status = 'open') x
			WHERE x.due >= `+today+`::date AND x.due <= `+today+`::date + 30 ORDER BY 1, 2`, q.args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			u := upc{Kind: "performance"}
			if err := rows.Scan(&u.Date, &u.Title); err != nil {
				rows.Close()
				return err
			}
			list = append(list, u)
		}
		rows.Close()
	}
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].Date.Equal(list[j].Date) {
			return list[i].Date.Before(list[j].Date)
		}
		return list[i].Title < list[j].Title
	})
	if len(list) > 12 {
		list = list[:12]
	}
	res := make([]map[string]any, len(list))
	for i, u := range list {
		m := map[string]any{"date": u.Date.Format("2006-01-02"), "title": u.Title, "kind": u.Kind}
		if u.Detail != "" {
			m["detail"] = u.Detail
		}
		if u.Count > 0 {
			m["count"] = u.Count
		}
		res[i] = m
	}
	out["upcoming"] = res
	return nil
}
