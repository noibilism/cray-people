package reports_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

// Tenant B must never see tenant A's runs, definitions, schedules, audit rows or numbers.
func TestCrossTenantIsolation(t *testing.T) {
	fin := who(t, "cray", "ngozi.amadi")
	hr := who(t, "cray", "amina.okafor")
	acme := who(t, "acme", "admin")

	run := send(t, "POST", fin, "/admin/reports/run", map[string]any{"report_id": "payroll-runs", "format": "csv"})
	require.Equal(t, 201, run.Status, string(run.Body))
	runID := run.Data()["id"].(string)
	def := send(t, "POST", hr, "/admin/reports/definitions", map[string]any{"name": "cray only " + testkit.Unique(), "shared": true,
		"definition": map[string]any{"dataset": "employees", "columns": []string{"first_name"}}})
	require.Equal(t, 201, def.Status, string(def.Body))
	defID := def.Data()["id"].(string)
	sch := send(t, "POST", fin, "/admin/reports/schedules", map[string]any{"report_id": "expense-summary", "frequency": "daily", "time": "08:00"})
	require.Equal(t, 201, sch.Status)
	schID := sch.Data()["id"].(string)

	for _, p := range []string{"/admin/reports/runs/" + runID, "/admin/reports/runs/" + runID + "/download", "/admin/reports/definitions/" + defID, "/admin/reports/schedules/" + schID, "/admin/reports/schedules/" + schID + "/runs"} {
		require.Equal(t, 404, get(t, acme, p).Status, p)
	}
	require.Equal(t, 404, send(t, "POST", acme, "/admin/reports/run", map[string]any{"definition_id": defID}).Status)
	require.Equal(t, 404, send(t, "POST", acme, "/admin/reports/schedules/"+schID+"/run", nil).Status)
	require.Equal(t, 404, send(t, "PATCH", acme, "/admin/reports/definitions/"+defID, map[string]any{"name": "x"}).Status)
	require.Equal(t, 404, send(t, "DELETE", acme, "/admin/reports/definitions/"+defID, nil).Status)
	// a definition id from another tenant cannot be scheduled either
	require.Equal(t, 404, send(t, "POST", acme, "/admin/reports/schedules", map[string]any{"definition_id": defID, "frequency": "daily", "time": "08:00"}).Status)

	for _, p := range []string{"/admin/reports/library", "/admin/reports/definitions", "/admin/reports/schedules", "/admin/reports/runs"} {
		b := string(get(t, acme, p).Body)
		for _, id := range []string{runID, defID, schID} {
			require.NotContains(t, b, id, p)
		}
	}

	// numbers: acme has its own small population, never cray's 268
	d := get(t, acme, "/admin/dashboard")
	require.Equal(t, 200, d.Status)
	hc := obj(obj(d.Data()["kpis"])["headcount"])["value"].(float64)
	require.Less(t, hc, 50.0)
	require.NotContains(t, string(d.Body), "Bloc MFB")
	require.NotContains(t, string(d.Body), "GPay")
	h := get(t, acme, "/admin/reports/library/headcount/data?limit=100")
	require.Equal(t, 200, h.Status, string(h.Body))
	require.NotContains(t, string(h.Body), "GPay")
	require.NotContains(t, string(get(t, acme, "/admin/reports/library/expense-history/data?limit=100").Body), "Tunde")

	// the audit viewer and its export only show the caller's tenant
	a := get(t, acme, "/admin/reports/audit?limit=100")
	require.Equal(t, 200, a.Status)
	require.NotContains(t, string(a.Body), "amina.okafor")
	require.NotContains(t, string(get(t, acme, "/admin/reports/audit/export").Body), "amina.okafor")
	// filtering by another tenant's actor or entity id finds nothing
	crayList := get(t, hr, "/admin/reports/audit?limit=1&action=reports.run").List()
	require.NotEmpty(t, crayList)
	actor := obj(crayList[0])["actor_id"].(string)
	require.Empty(t, get(t, acme, "/admin/reports/audit?actor="+actor).List())
	// a tenant filter that names the other tenant's entity id is a plain filter, still tenant scoped
	ents := get(t, hr, "/admin/dashboard").Data()["entities"].([]any)
	require.Empty(t, get(t, acme, "/admin/reports/library/headcount/data?entity="+obj(ents[0])["id"].(string)).List())
	require.Empty(t, get(t, acme, "/admin/reports/audit?entity="+obj(ents[0])["id"].(string)).List())
}
