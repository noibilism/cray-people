package reports_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func previewTotal(t *testing.T, tok, dataset string, cols []string, filters ...map[string]any) (int, int) {
	t.Helper()
	r := send(t, "POST", tok, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": dataset, "columns": cols, "filters": filters}})
	if r.Status != 200 {
		return r.Status, 0
	}
	return 200, int(r.JSON()["total"].(float64))
}

func TestBuilderFilterOperators(t *testing.T) {
	owner := who(t, "cray", "owner")
	f := func(col, op, val string) map[string]any { return map[string]any{"column": col, "op": op, "value": val} }
	cols := []string{"employee_number", "status", "start_date", "first_name", "tenure_years"}
	all := func(fs ...map[string]any) int {
		st, n := previewTotal(t, owner, "employees", cols, fs...)
		require.Equal(t, 200, st, "%v", fs)
		return n
	}
	total := all()
	require.GreaterOrEqual(t, total, 300)
	require.Equal(t, liveHeadcount(t), all(f("status", "neq", "terminated")))
	require.Equal(t, 34, all(f("status", "eq", "TERMINATED")), "text equality ignores case")
	require.Equal(t, total-34, all(f("status", "neq", "terminated")))
	require.Equal(t, total, all(f("status", "in", "active,onboarding,notice,on_leave,leaving,pre_hire,terminated")))
	require.Greater(t, all(f("first_name", "contains", "a")), 20)
	require.Zero(t, all(f("first_name", "contains", "%")), "wildcards are literal")
	require.Zero(t, all(f("first_name", "contains", "_zzz")))
	require.Equal(t, total, all(f("employee_number", "not_null", "")))
	require.Zero(t, all(f("employee_number", "is_null", "")))
	gte, lt := all(f("start_date", "gte", "2025-01-01")), all(f("start_date", "lt", "2025-01-01"))
	require.Equal(t, total, gte+lt)
	require.Equal(t, all(f("start_date", "gt", "2025-12-31"))+all(f("start_date", "lte", "2025-12-31")), total)
	require.Greater(t, all(f("tenure_years", "gt", "1.5")), 20)
	require.Equal(t, total, all(f("tenure_years", "gte", "0"))+all(f("tenure_years", "lt", "0")))
	// two filters combine with AND
	require.Equal(t, 0, all(f("status", "eq", "terminated"), f("status", "eq", "active")))

	for name, fl := range map[string]map[string]any{
		"text gt":      f("status", "gt", "a"),
		"contains int": f("tenure_years", "contains", "1"),
		"in number":    f("tenure_years", "in", "1,2"),
		"too many in":  f("status", "in", "a,b,c,d,e,f,g,h,i,j,k,l,m,n,o,p,q,r,s,t,u,v"),
		"empty value":  f("status", "eq", ""),
		"bad date":     f("start_date", "gte", "01/02/2025"),
		"bad number":   f("tenure_years", "gt", "lots"),
		"empty in":     f("status", "in", " , "),
	} {
		r := send(t, "POST", owner, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": "employees", "columns": cols, "filters": []map[string]any{fl}}})
		require.Equal(t, 422, r.Status, "%s: %s", name, string(r.Body))
	}

	// money, whole number and boolean-like columns on other datasets
	fin := who(t, "cray", "ngozi.amadi")
	st, big := previewTotal(t, fin, "expenses", []string{"number", "amount", "currency", "receipts"}, f("amount", "gt", "100000"))
	require.Equal(t, 200, st)
	st, everything := previewTotal(t, fin, "expenses", []string{"number", "amount", "currency", "receipts"})
	require.Equal(t, 200, st)
	require.Less(t, big, everything)
	st, in := previewTotal(t, fin, "expenses", []string{"number", "amount", "currency", "receipts"}, f("receipts", "in", "0,1"))
	require.Equal(t, 200, st)
	require.Positive(t, in)
	// money columns need a currency to be shown beside them
	r := send(t, "POST", fin, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": "expenses", "columns": []string{"amount"}}})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), `"currency"`)
	// a payroll lines dataset for finance, grouped
	g := send(t, "POST", fin, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": "payroll_lines", "columns": []string{"entity", "net", "gross"}, "group_by": "entity"}})
	require.Equal(t, 200, g.Status, string(g.Body))
	require.NotEmpty(t, g.JSON()["rows"])
	// every dataset the owner may use runs
	for _, d := range get(t, owner, "/admin/reports/datasets").List() {
		m := obj(d)
		require.NotEmpty(t, m["columns"])
		var cs []string
		for _, c := range m["columns"].([]any)[:3] {
			cs = append(cs, obj(c)["key"].(string))
		}
		r := send(t, "POST", owner, "/admin/reports/preview", map[string]any{"definition": map[string]any{"dataset": m["id"], "columns": cs}})
		require.Equal(t, 200, r.Status, "%v: %s", m["id"], string(r.Body))
	}
}

func TestRunListPagesByCursor(t *testing.T) {
	fin := who(t, "cray", "ngozi.amadi")
	for i := 0; i < 3; i++ {
		require.Equal(t, 201, send(t, "POST", fin, "/admin/reports/run", map[string]any{"report_id": "expense-summary"}).Status)
	}
	first := get(t, fin, "/admin/reports/runs?limit=2")
	require.Equal(t, 200, first.Status)
	require.Len(t, first.List(), 2)
	c, _ := obj(first.JSON()["page"])["next_cursor"].(string)
	require.NotEmpty(t, c)
	second := get(t, fin, "/admin/reports/runs?limit=2&cursor="+c)
	require.Equal(t, 200, second.Status)
	require.NotEmpty(t, second.List())
	require.NotEqual(t, obj(first.List()[0])["id"], obj(second.List()[0])["id"])
	require.Equal(t, 422, get(t, fin, "/admin/reports/runs?cursor=forged").Status)
	// the definitions list for a person with a mix of private and shared reports
	require.Equal(t, 200, get(t, fin, "/admin/reports/definitions").Status)
}

// liveHeadcount is the number of employees who are not terminated, counted through the builder.
func liveHeadcount(t *testing.T) int {
	t.Helper()
	_, n := previewTotal(t, who(t, "cray", "owner"), "employees", []string{"employee_number"},
		map[string]any{"column": "status", "op": "neq", "value": "terminated"})
	return n
}
