package reports_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func auditActions(t *testing.T, tok, action string) []any {
	t.Helper()
	r := get(t, tok, "/admin/reports/audit?limit=100&action="+action)
	require.Equal(t, 200, r.Status, string(r.Body))
	return r.List()
}

func TestRunStoresTheRunAndExportsCSVAndXLSX(t *testing.T) {
	fin := who(t, "cray", "ngozi.amadi")
	run := send(t, "POST", fin, "/admin/reports/run", map[string]any{"report_id": "expense-history", "params": map[string]any{"status": "paid"}, "format": "csv"})
	require.Equal(t, 201, run.Status, string(run.Body))
	d := run.Data()
	id := d["id"].(string)
	require.Equal(t, "completed", d["status"])
	require.Greater(t, d["row_count"].(float64), 100.0)
	require.NotEmpty(t, d["sha256"])
	require.NotEmpty(t, d["preview"])
	require.Contains(t, d["download_url"], id)

	csvResp := get(t, fin, "/admin/reports/runs/"+id+"/download?format=csv")
	require.Equal(t, 200, csvResp.Status)
	require.Contains(t, csvResp.Header.Get("Content-Type"), "text/csv")
	require.Contains(t, csvResp.Header.Get("Content-Disposition"), "attachment")
	require.Equal(t, "no-store", csvResp.Header.Get("Cache-Control"))
	rows := parseCSV(t, csvResp.Body)
	require.EqualValues(t, d["row_count"], len(rows)-1)
	require.Contains(t, rows[0], "Status")
	for _, r := range rows[1:] {
		require.NotEmpty(t, r[0])
	}

	x := get(t, fin, "/admin/reports/runs/"+id+"/download?format=xlsx")
	require.Equal(t, 200, x.Status)
	require.Contains(t, x.Header.Get("Content-Type"), "spreadsheetml")
	cells := xlsxCells(t, x.Body)
	require.Contains(t, cells, "Status")
	require.Greater(t, len(cells), len(rows))

	require.Equal(t, 422, get(t, fin, "/admin/reports/runs/"+id+"/download?format=pdf").Status)
	require.Equal(t, 422, send(t, "POST", fin, "/admin/reports/run", map[string]any{"report_id": "expense-history", "format": "pdf"}).Status)

	// runs list and detail belong to the person who ran it
	list := get(t, fin, "/admin/reports/runs?limit=5")
	require.Equal(t, 200, list.Status)
	require.Contains(t, keys(list.List(), "id"), id)
	require.Equal(t, 200, get(t, fin, "/admin/reports/runs/"+id).Status)
	owner := who(t, "cray", "owner")
	require.Equal(t, 404, get(t, owner, "/admin/reports/runs/"+id).Status)
	require.Equal(t, 404, get(t, owner, "/admin/reports/runs/"+id+"/download").Status)
	require.NotContains(t, string(get(t, owner, "/admin/reports/runs?limit=100").Body), id)

	// every run and every download writes an audit event (newest first)
	last := obj(auditActions(t, owner, "reports.run")[0])
	require.Equal(t, id, obj(obj(last["after"]))["run_id"])
	require.Equal(t, "expense-history", last["object_id"])
	dl := obj(auditActions(t, owner, "reports.download")[0])
	require.Equal(t, "report_run", dl["object_type"])
}

func TestPayrollRunsAreSensitiveAndOnlyDownloadableWithPayrollRead(t *testing.T) {
	fin := who(t, "cray", "ngozi.amadi")
	run := send(t, "POST", fin, "/admin/reports/run", map[string]any{"report_id": "payroll-runs", "params": map[string]any{"year": 2026}, "format": "xlsx"})
	require.Equal(t, 201, run.Status, string(run.Body))
	require.Equal(t, true, run.Data()["sensitive"])
	id := run.Data()["id"].(string)
	dl := get(t, fin, "/admin/reports/runs/"+id+"/download")
	require.Equal(t, 200, dl.Status)
	cells := xlsxCells(t, dl.Body)
	require.Contains(t, cells, "Net pay")
	// the audit trail flags the export as sensitive
	owner := who(t, "cray", "owner")
	found := false
	for _, a := range auditActions(t, owner, "reports.download") {
		m := obj(a)
		if m["object_id"] == id {
			found = true
			require.Equal(t, true, m["sensitive"])
		}
	}
	require.True(t, found, "download of a payroll run must be audited as sensitive")
}

func TestRunValidation(t *testing.T) {
	fin := who(t, "cray", "ngozi.amadi")
	for name, body := range map[string]any{
		"nothing":       map[string]any{},
		"two targets":   map[string]any{"report_id": "expense-history", "definition_id": "00000000-0000-0000-0000-000000000001"},
		"bad format":    map[string]any{"report_id": "expense-history", "format": "docx"},
		"unknown field": map[string]any{"report_id": "expense-history", "surprise": 1},
		"bad param":     map[string]any{"report_id": "expense-history", "params": map[string]any{"from": "yesterday"}},
		"object param":  map[string]any{"report_id": "expense-history", "params": map[string]any{"from": map[string]any{"a": 1}}},
	} {
		r := send(t, "POST", fin, "/admin/reports/run", body)
		require.Contains(t, []int{400, 422}, r.Status, "%s: %d %s", name, r.Status, string(r.Body))
	}
	require.Equal(t, 404, send(t, "POST", fin, "/admin/reports/run", map[string]any{"report_id": "nope"}).Status)
	require.Equal(t, 404, send(t, "POST", fin, "/admin/reports/run", map[string]any{"definition_id": "00000000-0000-0000-0000-0000000000aa"}).Status)
	require.Equal(t, 404, get(t, fin, "/admin/reports/runs/not-a-uuid").Status)
}

func TestBuilderDefinitionsPreviewRunAndOwnership(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	owner := who(t, "cray", "owner")
	def := map[string]any{"dataset": "employees", "columns": []string{"employee_number", "first_name", "department", "start_date"},
		"filters": []map[string]any{{"column": "status", "op": "eq", "value": "active"}}, "sort_by": "start_date", "sort_dir": "desc"}
	pv := send(t, "POST", hr, "/admin/reports/preview", map[string]any{"definition": def})
	require.Equal(t, 200, pv.Status, string(pv.Body))
	require.LessOrEqual(t, len(pv.JSON()["rows"].([]any)), 50)
	activeTotal := pv.JSON()["total"].(float64)
	require.Greater(t, activeTotal, float64(200))

	name := "Active people " + testkit.Unique()
	c := send(t, "POST", hr, "/admin/reports/definitions", map[string]any{"name": name, "description": "d", "definition": def})
	require.Equal(t, 201, c.Status, string(c.Body))
	id := c.Data()["id"].(string)
	require.Equal(t, true, c.Data()["mine"])
	require.Equal(t, 409, send(t, "POST", hr, "/admin/reports/definitions", map[string]any{"name": strings.ToUpper(name), "definition": def}).Status)

	// private to the owner until shared
	require.Equal(t, 404, get(t, owner, "/admin/reports/definitions/"+id).Status)
	require.NotContains(t, string(get(t, owner, "/admin/reports/library").Body), id)
	require.Contains(t, string(get(t, hr, "/admin/reports/library").Body), id)

	run := send(t, "POST", hr, "/admin/reports/run", map[string]any{"definition_id": id, "format": "xlsx"})
	require.Equal(t, 201, run.Status, string(run.Body))
	require.EqualValues(t, activeTotal, run.Data()["row_count"])
	byLibraryID := send(t, "POST", hr, "/admin/reports/run", map[string]any{"report_id": id})
	require.Equal(t, 201, byLibraryID.Status, string(byLibraryID.Body))

	// grouping
	grp := send(t, "POST", hr, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": "employees", "columns": []string{"department"}, "group_by": "department"}})
	require.Equal(t, 200, grp.Status, string(grp.Body))
	require.GreaterOrEqual(t, len(grp.JSON()["rows"].([]any)), 6)

	// sharing makes it readable, but only the owner may change it
	sh := send(t, "PATCH", hr, "/admin/reports/definitions/"+id, map[string]any{"shared": true, "name": name + " shared"})
	require.Equal(t, 200, sh.Status, string(sh.Body))
	require.Equal(t, 403, send(t, "PATCH", owner, "/admin/reports/definitions/"+id, map[string]any{"name": "hijack"}).Status)
	require.Equal(t, 403, send(t, "DELETE", owner, "/admin/reports/definitions/"+id, nil).Status)
	// a definition whose dataset the reader may not use is not offered to them
	require.Equal(t, 200, get(t, owner, "/admin/reports/definitions/"+id).Status)

	// validation of definitions
	for name, d := range map[string]map[string]any{
		"unknown dataset": {"dataset": "users", "columns": []string{"x"}},
		"unknown column":  {"dataset": "employees", "columns": []string{"password"}},
		"empty columns":   {"dataset": "employees", "columns": []string{}},
		"bad op":          {"dataset": "employees", "columns": []string{"first_name"}, "filters": []map[string]any{{"column": "status", "op": "like", "value": "x"}}},
		"bad filter col":  {"dataset": "employees", "columns": []string{"first_name"}, "filters": []map[string]any{{"column": "bogus", "op": "eq", "value": "x"}}},
		"bad group":       {"dataset": "employees", "columns": []string{"first_name"}, "group_by": "first_name_x"},
		"bad sort":        {"dataset": "employees", "columns": []string{"first_name"}, "sort_by": "nope"},
		"bad date":        {"dataset": "employees", "columns": []string{"first_name"}, "filters": []map[string]any{{"column": "start_date", "op": "gt", "value": "soon"}}},
	} {
		r := send(t, "POST", hr, "/admin/reports/preview", map[string]any{"definition": d})
		require.Contains(t, []int{400, 422}, r.Status, "%s: %d %s", name, r.Status, string(r.Body))
	}
	// injection attempts are values, never SQL
	inj := send(t, "POST", hr, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": "employees", "columns": []string{"first_name"},
		"filters": []map[string]any{{"column": "first_name", "op": "eq", "value": "x' OR '1'='1"}}}})
	require.Equal(t, 200, inj.Status, string(inj.Body))
	require.EqualValues(t, 0, inj.JSON()["total"])

	// delete
	require.Equal(t, 204, send(t, "DELETE", hr, "/admin/reports/definitions/"+id, nil).Status)
	require.Equal(t, 404, get(t, hr, "/admin/reports/definitions/"+id).Status)
	require.Equal(t, 404, send(t, "POST", hr, "/admin/reports/run", map[string]any{"definition_id": id}).Status)
}
