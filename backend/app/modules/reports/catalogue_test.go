package reports_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

var requiredReports = []string{
	"headcount", "headcount-movement", "joiners-leavers", "attrition", "payroll-runs", "payroll-cost-by-department", "statutory-remittance",
	"expense-history", "expense-summary", "leave-balances", "leave-liability", "absence-by-department", "benefits-enrolment", "recruitment-funnel",
	"time-to-hire", "training-compliance", "performance-completion", "survey-participation", "asset-register", "assets-unreturned",
	"provisioning-activity", "policy-acknowledgement", "audit-log",
}

func TestCatalogueCoversTheRequiredReportsAndEveryOneRuns(t *testing.T) {
	owner := who(t, "cray", "owner")
	lib := get(t, owner, "/admin/reports/library")
	require.Equal(t, 200, lib.Status, string(lib.Body))
	var got []string
	for _, it := range lib.List() {
		if obj(it)["kind"] == "system" {
			got = append(got, obj(it)["key"].(string))
		}
	}
	for _, k := range requiredReports {
		require.True(t, contains(got, k), "catalogue is missing %s", k)
	}
	for _, it := range lib.List() {
		m := obj(it)
		if m["kind"] == "saved" {
			continue
		}
		require.NotEmpty(t, m["title"])
		require.NotEmpty(t, m["module"])
		require.NotEmpty(t, m["permission"])
		require.NotEmpty(t, m["columns"], m["key"])
		require.Contains(t, m, "params")
	}
	for _, k := range got {
		st := time.Now()
		r := get(t, owner, "/admin/reports/library/"+k+"/data?limit=100")
		require.Equal(t, 200, r.Status, "%s: %s", k, string(r.Body))
		require.Less(t, time.Since(st), 3*time.Second, k)
		body := r.JSON()
		require.NotEmpty(t, body["columns"], k)
		require.LessOrEqual(t, len(r.List()), 100)
		detail := get(t, owner, "/admin/reports/library/"+k)
		require.Equal(t, 200, detail.Status)
		require.Equal(t, k, detail.Data()["key"])
	}
}

func TestReportDataHasContentOnTheSeededVolume(t *testing.T) {
	owner := who(t, "cray", "owner")
	for k, min := range map[string]int{
		"headcount": 20, "payroll-runs": 150, "expense-history": 300, "leave-balances": 200, "recruitment-funnel": 10,
		"joiners-leavers": 12, "attrition": 6, "statutory-remittance": 30, "training-compliance": 20, "asset-register": 100,
	} {
		r := get(t, owner, "/admin/reports/library/"+k+"/data?limit=5")
		require.Equal(t, 200, r.Status, k)
		require.GreaterOrEqual(t, totalOf(r), min, "%s total", k)
	}
	// three years of payroll history for the run history report
	r := get(t, owner, "/admin/reports/library/payroll-runs/data?limit=100&status=paid")
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Greater(t, totalOf(r), 100)
}

func TestHeadcountReportMatchesTheDashboard(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	r := get(t, hr, "/admin/reports/library/headcount/data?limit=100")
	require.Equal(t, 200, r.Status, string(r.Body))
	hc := headcountTotal(r)
	d := get(t, hr, "/admin/dashboard")
	require.Equal(t, 200, d.Status)
	require.Equal(t, hc, obj(obj(d.Data()["kpis"])["headcount"])["value"])
	require.EqualValues(t, liveHeadcount(t), hc)
}

func TestPagingSortingAndParameterValidation(t *testing.T) {
	owner := who(t, "cray", "owner")
	p1 := get(t, owner, "/admin/reports/library/expense-history/data?limit=10&page=1")
	p2 := get(t, owner, "/admin/reports/library/expense-history/data?limit=10&page=2")
	require.Equal(t, 200, p1.Status, string(p1.Body))
	require.Equal(t, 200, p2.Status)
	require.Len(t, p1.List(), 10)
	require.NotEqual(t, string(mustJSON(t, p1.List()[0])), string(mustJSON(t, p2.List()[0])))
	asc := get(t, owner, "/admin/reports/library/expense-history/data?limit=5&sort=amount")
	desc := get(t, owner, "/admin/reports/library/expense-history/data?limit=5&sort=-amount")
	require.Equal(t, 200, asc.Status, string(asc.Body))
	require.LessOrEqual(t, obj(asc.List()[0])["amount"].(float64), obj(desc.List()[0])["amount"].(float64))
	// the limit is capped at 100
	big := get(t, owner, "/admin/reports/library/expense-history/data?limit=5000")
	require.LessOrEqual(t, len(big.List()), 100)

	for _, bad := range []string{
		"/admin/reports/library/expense-history/data?sort=password",
		"/admin/reports/library/expense-history/data?from=not-a-date",
		"/admin/reports/library/expense-history/data?status=bogus",
		"/admin/reports/library/expense-history/data?employee=%27%3B+DROP+TABLE+users%3B--",
		"/admin/reports/library/expense-history/data?nosuchparam=1",
		"/admin/reports/library/expense-history/data?page=0",
		"/admin/reports/library/expense-history/data?cursor=abc",
	} {
		r := get(t, owner, bad)
		require.Contains(t, []int{400, 422}, r.Status, "%s -> %d %s", bad, r.Status, string(r.Body))
	}
	require.Equal(t, 404, get(t, owner, "/admin/reports/library/does-not-exist/data").Status)
	require.True(t, strings.HasPrefix(string(mustJSON(t, "x")), `"`))
}

func TestEntityFilterNarrowsTheResult(t *testing.T) {
	owner := who(t, "cray", "owner")
	all := get(t, owner, "/admin/reports/library/headcount/data?limit=100")
	first := obj(all.List()[0])
	ents := get(t, owner, "/admin/dashboard").Data()["entities"].([]any)
	require.Len(t, ents, 6)
	one := obj(ents[0])["id"].(string)
	r := get(t, owner, "/admin/reports/library/headcount/data?limit=100&entity="+one)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Less(t, headcountTotal(r), headcountTotal(all))
	_ = first
}

func headcountTotal(r *testkit.Resp) float64 {
	tot, _ := r.JSON()["totals"].([]any)
	return obj(tot[0])["headcount"].(float64)
}
