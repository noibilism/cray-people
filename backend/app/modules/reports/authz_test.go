package reports_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

type route struct{ method, path string }

// adminRoutes lists every reports route with a concrete path (ids need not exist: authorisation comes first).
var adminRoutes = []route{
	{"GET", "/admin/reports/library"}, {"GET", "/admin/reports/library/headcount"}, {"GET", "/admin/reports/library/headcount/data"},
	{"POST", "/admin/reports/run"}, {"GET", "/admin/reports/runs"}, {"GET", "/admin/reports/runs/00000000-0000-0000-0000-000000000001"},
	{"GET", "/admin/reports/runs/00000000-0000-0000-0000-000000000001/download"},
	{"GET", "/admin/reports/datasets"}, {"POST", "/admin/reports/preview"},
	{"GET", "/admin/reports/definitions"}, {"POST", "/admin/reports/definitions"}, {"GET", "/admin/reports/definitions/00000000-0000-0000-0000-000000000001"},
	{"PATCH", "/admin/reports/definitions/00000000-0000-0000-0000-000000000001"}, {"DELETE", "/admin/reports/definitions/00000000-0000-0000-0000-000000000001"},
	{"GET", "/admin/reports/schedules"}, {"POST", "/admin/reports/schedules"}, {"GET", "/admin/reports/schedules/00000000-0000-0000-0000-000000000001"},
	{"PATCH", "/admin/reports/schedules/00000000-0000-0000-0000-000000000001"}, {"DELETE", "/admin/reports/schedules/00000000-0000-0000-0000-000000000001"},
	{"POST", "/admin/reports/schedules/00000000-0000-0000-0000-000000000001/run"}, {"GET", "/admin/reports/schedules/00000000-0000-0000-0000-000000000001/runs"},
}

var auditRoutes = []route{
	{"GET", "/admin/reports/audit"}, {"GET", "/admin/reports/audit/verify"}, {"GET", "/admin/reports/audit/export"}, {"GET", "/admin/audit/export"},
}

func TestAuthorisationMatrix(t *testing.T) {
	employee := who(t, "cray", "tunde.bello")
	manager := who(t, "cray", "kwame.mensah")
	it := who(t, "cray", "chidi.eze") // admin, but no reports:read, audit:read
	hr := who(t, "cray", "amina.okafor")
	fin := who(t, "cray", "ngozi.amadi") // reports:read, no audit:read

	for _, rt := range append(append([]route{}, adminRoutes...), auditRoutes...) {
		name := fmt.Sprintf("%s %s", rt.method, rt.path)
		// anonymous
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: rt.method, Path: rt.path}).Status, "anon "+name)
		for label, tok := range map[string]string{"employee": employee, "manager": manager} {
			r := send(t, rt.method, tok, rt.path, nil)
			require.Equal(t, 403, r.Status, "%s %s: %s", label, name, string(r.Body))
		}
	}
	for _, rt := range adminRoutes {
		r := send(t, rt.method, it, rt.path, nil)
		require.Equal(t, 403, r.Status, "it %s %s", rt.method, rt.path)
	}
	for _, rt := range auditRoutes {
		// finance and IT hold no audit:read
		for label, tok := range map[string]string{"finance": fin, "it": it} {
			require.Equal(t, 403, send(t, rt.method, tok, rt.path, nil).Status, "%s %s", label, rt.path)
		}
	}
	// the dashboards: dashboard:read for the admin one, any employee for the personal one
	require.Equal(t, 403, get(t, employee, "/admin/dashboard").Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/admin/dashboard"}).Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/me/dashboard"}).Status)
	require.Equal(t, 200, get(t, employee, "/me/dashboard").Status)
	require.Equal(t, 200, get(t, it, "/admin/dashboard").Status)
	// HR may use reports and the audit viewer
	require.Equal(t, 200, get(t, hr, "/admin/reports/library").Status)
	require.Equal(t, 200, get(t, hr, "/admin/reports/audit?limit=5").Status)
}

func TestPayrollReportsNeedPayrollRead(t *testing.T) {
	hr := who(t, "cray", "amina.okafor") // reports:read but not payroll:read
	fin := who(t, "cray", "ngozi.amadi") // payroll:read
	owner := who(t, "cray", "owner")

	hrKeys := keys(get(t, hr, "/admin/reports/library").List(), "key")
	finKeys := keys(get(t, fin, "/admin/reports/library").List(), "key")
	ownerKeys := keys(get(t, owner, "/admin/reports/library").List(), "key")
	for _, k := range []string{"payroll-runs", "payroll-cost-by-department", "statutory-remittance"} {
		require.False(t, contains(hrKeys, k), "HR must not see %s", k)
		require.True(t, contains(finKeys, k), "finance sees %s", k)
		require.True(t, contains(ownerKeys, k))
		require.Equal(t, 404, get(t, hr, "/admin/reports/library/"+k).Status)
		require.Equal(t, 404, get(t, hr, "/admin/reports/library/"+k+"/data").Status)
		r := send(t, "POST", hr, "/admin/reports/run", map[string]any{"report_id": k})
		require.Equal(t, 404, r.Status, string(r.Body))
		require.Equal(t, 200, get(t, fin, "/admin/reports/library/"+k+"/data?limit=3").Status)
	}
	// finance has no people:read, so people reports are hidden from it
	require.False(t, contains(finKeys, "headcount"))
	require.Equal(t, 404, get(t, fin, "/admin/reports/library/headcount/data").Status)

	// the builder: payroll dataset hidden, and pay columns refused in any dataset
	ds := get(t, hr, "/admin/reports/datasets")
	require.Equal(t, 200, ds.Status)
	require.False(t, contains(keys(ds.List(), "id"), "payroll_lines"))
	require.True(t, contains(keys(get(t, fin, "/admin/reports/datasets").List(), "id"), "payroll_lines"))
	r := send(t, "POST", hr, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": "payroll_lines", "columns": []string{"employee", "net"}}})
	require.Equal(t, 422, r.Status, string(r.Body))
	r = send(t, "POST", hr, "/admin/reports/definitions", map[string]any{"name": "hr salary " + testkit.Unique(), "definition": map[string]any{"dataset": "payroll_lines", "columns": []string{"net"}}})
	require.Equal(t, 422, r.Status, string(r.Body))
	// a report with pay columns hides them from callers without payroll:read
	exp := get(t, hr, "/admin/reports/library/audit-log/data?limit=3")
	require.Equal(t, 200, exp.Status)
	require.NotContains(t, string(exp.Body), `"paye"`)
}

func TestImpersonationAndPlatformNeverReachReports(t *testing.T) {
	plat := testkit.Platform(t)
	for _, rt := range append(append([]route{}, adminRoutes...), auditRoutes...) {
		r := testkit.Do(t, testkit.Req{Method: rt.method, Path: rt.path, Token: plat.Access, Tenant: "cray"})
		require.Contains(t, []int{401, 403}, r.Status, "platform token on %s %s -> %d", rt.method, rt.path, r.Status)
	}
	r := testkit.Do(t, testkit.Req{Path: "/admin/dashboard", Token: plat.Access, Tenant: "cray"})
	require.Contains(t, []int{401, 403}, r.Status)
}
