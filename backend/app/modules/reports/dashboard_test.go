package reports_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func queryCount(t testing.TB, r *testkit.Resp) int {
	n, err := strconv.Atoi(r.Header.Get("X-Query-Count"))
	require.NoError(t, err, "X-Query-Count header")
	return n
}

func TestAdminDashboardMatchesTheShapeTheFrontendCodesTo(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	st := time.Now()
	r := get(t, hr, "/admin/dashboard")
	elapsed := time.Since(st)
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	require.Regexp(t, `^[A-Z]{3}$`, d["currency"])
	require.EqualValues(t, 6, d["entity_count"])
	require.Len(t, d["entities"], 6)

	k := obj(d["kpis"])
	for _, key := range []string{"headcount", "attrition", "open_vacancies", "time_to_hire", "compliance"} {
		require.Contains(t, k, key)
		require.IsType(t, float64(0), obj(k[key])["value"], key)
	}
	require.EqualValues(t, liveHeadcount(t), obj(k["headcount"])["value"])
	require.Greater(t, obj(k["attrition"])["value"].(float64), 0.0)
	require.EqualValues(t, 14, obj(k["open_vacancies"])["value"])
	require.Greater(t, obj(k["time_to_hire"])["value"].(float64), 0.0)
	require.Less(t, obj(k["compliance"])["value"].(float64), 101.0)
	require.NotContains(t, k, "payroll_cost", "HR has no payroll:read")

	hc := obj(d["headcount"])
	labels, values := hc["labels"].([]any), hc["values"].([]any)
	require.Len(t, labels, 12)
	require.Len(t, values, 12)
	require.Len(t, hc["hires"], 12)
	require.Len(t, hc["exits"], 12)
	// the series is monotone with joiners and leavers
	for i := 1; i < len(values); i++ {
		diff := values[i].(float64) - values[i-1].(float64)
		require.Equal(t, hc["hires"].([]any)[i].(float64)-hc["exits"].([]any)[i].(float64), diff, "month %d", i)
	}
	var sum float64
	for _, e := range d["headcount_by_entity"].([]any) {
		sum += obj(e)["value"].(float64)
	}
	require.EqualValues(t, liveHeadcount(t), sum)

	att := obj(d["attrition_by_department"])
	require.EqualValues(t, 10, att["target"])
	require.NotEmpty(t, att["rows"])
	require.Len(t, d["funnel"], 5)
	f := d["funnel"].([]any)
	for i := 1; i < len(f); i++ {
		require.LessOrEqual(t, obj(f[i])["value"], obj(f[i-1])["value"], "the funnel only narrows")
	}

	comp := obj(d["compliance"])
	rows, cols, vals := comp["rows"].([]any), comp["cols"].([]any), comp["values"].([]any)
	require.NotEmpty(t, rows)
	require.Len(t, vals, len(rows))
	for _, row := range vals {
		require.Len(t, row, len(cols))
	}
	ap := obj(d["approvals"])
	require.Greater(t, ap["total"], ap["breached"].(float64)-1)
	require.LessOrEqual(t, len(ap["items"].([]any)), 8)
	for _, it := range ap["items"].([]any) {
		m := obj(it)
		require.NotEmpty(t, m["id"])
		require.NotEmpty(t, m["type"])
		require.NotEmpty(t, m["employee"])
	}
	for _, key := range []string{"attention", "upcoming"} {
		require.Contains(t, d, key)
	}
	for _, a := range d["attention"].([]any) {
		require.Greater(t, obj(a)["count"], 0.0)
	}
	// no payroll blocks for HR, no provisioning either
	for _, key := range []string{"payroll_by_entity", "payroll_run", "provisioning"} {
		require.NotContains(t, d, key)
	}
	// performance and query budget on the seeded volume
	require.Less(t, elapsed, 1500*time.Millisecond)
	require.LessOrEqual(t, queryCount(t, r), 24, "dashboard query budget")
}

func TestDashboardBlocksFollowPermissions(t *testing.T) {
	fin := obj(get(t, who(t, "cray", "ngozi.amadi"), "/admin/dashboard").Data())
	require.Contains(t, obj(fin["kpis"]), "payroll_cost")
	require.NotContains(t, obj(fin["kpis"]), "headcount")
	pe := obj(fin["payroll_by_entity"])
	require.Len(t, pe["labels"], 12)
	require.NotEmpty(t, pe["series"])
	for _, s := range pe["series"].([]any) {
		require.Len(t, obj(s)["values"], 12)
	}
	run := obj(fin["payroll_run"])
	require.Len(t, run["steps"], 5)
	require.NotEmpty(t, run["title"])
	require.NotContains(t, fin, "headcount")
	require.NotContains(t, fin, "funnel")

	it := obj(get(t, who(t, "cray", "chidi.eze"), "/admin/dashboard").Data())
	require.NotEmpty(t, it["provisioning"])
	for _, p := range it["provisioning"].([]any) {
		require.Contains(t, []any{"healthy", "attention", "degraded"}, obj(p)["status"])
	}
	require.NotContains(t, obj(it["kpis"]), "payroll_cost")
	require.NotContains(t, it, "payroll_run")

	owner := obj(get(t, who(t, "cray", "owner"), "/admin/dashboard").Data())
	for _, key := range []string{"payroll_by_entity", "payroll_run", "provisioning", "funnel", "compliance"} {
		require.Contains(t, owner, key)
	}
}

func TestDashboardFiltersAndValidation(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	ents := get(t, hr, "/admin/dashboard").Data()["entities"].([]any)
	var smallest string
	for _, e := range ents {
		if obj(e)["name"] == "UVA Global" {
			smallest = obj(e)["id"].(string)
		}
	}
	r := get(t, hr, "/admin/dashboard?entity="+smallest)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.EqualValues(t, 11, obj(obj(r.Data()["kpis"])["headcount"])["value"])
	require.Equal(t, "CAD", r.Data()["currency"])

	// a 3 month window
	w := get(t, hr, "/admin/dashboard?from=2026-09-01&to=2026-11-30")
	require.Equal(t, 200, w.Status)
	require.Len(t, obj(w.Data()["headcount"])["labels"], 3)

	for _, bad := range []string{"?entity=nope", "?from=yesterday", "?to=2026-13-40", "?from=2026-05-01&to=2026-01-01", "?from=2020-01-01&to=2026-12-01"} {
		require.Equal(t, 422, get(t, hr, "/admin/dashboard"+bad).Status, bad)
	}
}

func TestPersonalDashboard(t *testing.T) {
	emp := get(t, who(t, "cray", "tunde.bello"), "/me/dashboard")
	require.Equal(t, 200, emp.Status, string(emp.Body))
	d := emp.Data()
	e := obj(d["employee"])
	require.Equal(t, "Tunde Bello", e["name"])
	require.Equal(t, "Kwame Mensah", e["manager"])
	lv := obj(d["leave"])
	require.NotEmpty(t, lv["balances"])
	// The seeded ledger is anchored to the date the database was seeded (usage, carry-over expiry and
	// reversals fall relative to today), so the expected balance is read from the ledger for the current
	// year rather than hard-coded. It is an independent SUM, so the dashboard's own query is still checked.
	first := obj(lv["balances"].([]any)[0])
	require.Equal(t, "annual", first["code"])
	var want float64
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT coalesce(sum(l.days), 0)::float8 FROM leave_ledger l
			JOIN employees e ON e.id = l.employee_id AND e.tenant_id = l.tenant_id
			JOIN leave_types lt ON lt.id = l.leave_type_id AND lt.tenant_id = l.tenant_id
			WHERE e.work_email = 'tunde.bello@cray.test' AND lt.code = 'annual' AND l.period_year = $1`, time.Now().UTC().Year()).Scan(&want)
	}))
	require.Greater(t, want, 0.0, "the seeded employee has annual leave left")
	require.InDelta(t, want, first["balance"], 0.001)
	require.EqualValues(t, 2, lv["pending"])
	require.NotEmpty(t, obj(d["tasks"])["training"])
	require.Nil(t, d["team"], "employees have no team block")
	require.Less(t, queryCount(t, emp), 16)

	mgr := get(t, who(t, "cray", "kwame.mensah"), "/me/dashboard").Data()
	team := obj(mgr["team"])
	require.Greater(t, team["direct_reports"], 0.0)

	// another tenant's admin only ever sees their own tenant
	own := get(t, who(t, "acme", "admin"), "/me/dashboard")
	require.Equal(t, 200, own.Status)
	require.NotContains(t, string(own.Body), "GPay")
	require.NotContains(t, string(own.Body), "Tunde")
	// it never shows anyone else's data
	require.NotContains(t, string(emp.Body), "Kwame Mensah\",\"id")
}

func TestTheLargestReportStaysWithinItsBudget(t *testing.T) {
	owner := who(t, "cray", "owner")
	for _, k := range []string{"leave-balances", "training-compliance", "expense-history", "payroll-runs", "audit-log"} {
		st := time.Now()
		r := get(t, owner, "/admin/reports/library/"+k+"/data?limit=100")
		require.Equal(t, 200, r.Status, k)
		require.Less(t, time.Since(st), 2*time.Second, k)
		// a fixed number of statements however many rows come back: no per row queries
		require.LessOrEqual(t, queryCount(t, r), 8, k)
		small := get(t, owner, "/admin/reports/library/"+k+"/data?limit=1&page=1")
		require.Equal(t, queryCount(t, r), queryCount(t, small), k)
	}
}
