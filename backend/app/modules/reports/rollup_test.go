package reports_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func deptID(t *testing.T, tok, code string) string {
	t.Helper()
	r := get(t, tok, "/admin/departments?limit=200")
	require.Equal(t, 200, r.Status, string(r.Body))
	for _, x := range r.List() {
		if m := obj(x); m["code"] == code {
			return m["id"].(string)
		}
	}
	t.Fatalf("department %s not found", code)
	return ""
}

func rowsOf(t *testing.T, tok, path string) (map[string]float64, float64) {
	t.Helper()
	by := map[string]float64{}
	var total float64
	for page := 1; page < 20; page++ {
		r := get(t, tok, path+"&page="+strconv.Itoa(page))
		require.Equal(t, 200, r.Status, string(r.Body))
		for _, x := range r.List() {
			m := obj(x)
			n, _ := m["headcount"].(float64)
			by[m["department"].(string)] += n
			total += n
		}
		if len(r.List()) < 100 {
			break
		}
	}
	return by, total
}

func TestDepartmentRollUpInReports(t *testing.T) {
	owner := who(t, "cray", "owner")
	fin := deptID(t, owner, "FIN")
	acc := deptID(t, owner, "FIN-ACC")
	base := "/admin/reports/library/headcount/data?limit=500"

	all, allTotal := rowsOf(t, owner, base)
	// group labels are full paths, so the sub departments are distinguishable
	require.Contains(t, all, "Finance / Accounts")
	require.Contains(t, all, "Finance / Accounts / Accounts Payable")

	exact, exactTotal := rowsOf(t, owner, base+"&department="+fin+"&include_descendants=false")
	rolled, rolledTotal := rowsOf(t, owner, base+"&department="+fin)
	require.Equal(t, []string{"Finance"}, keysOf(exact), "exact match is only the department itself")
	require.Greater(t, rolledTotal, exactTotal, "default includes sub departments")
	require.Less(t, rolledTotal, allTotal)
	for d := range rolled {
		require.True(t, d == "Finance" || strings.HasPrefix(d, "Finance / "), d)
	}
	// the roll up equals the sum of the unfiltered rows under Finance
	var want float64
	for d, n := range all {
		if d == "Finance" || strings.HasPrefix(d, "Finance / ") {
			want += n
		}
	}
	require.Equal(t, want, rolledTotal, "all=%v rolled=%v", all, rolled)
	// middle node
	accRows, accTotal := rowsOf(t, owner, base+"&department="+acc)
	require.Contains(t, accRows, "Finance / Accounts")
	require.Less(t, accTotal, rolledTotal)

	// dept_level rolls the grouping up to a chosen level without changing the total
	lvl1, lvl1Total := rowsOf(t, owner, base+"&dept_level=1")
	require.Equal(t, allTotal, lvl1Total)
	require.Contains(t, lvl1, "Finance")
	for d := range lvl1 {
		require.NotContains(t, d, " / ")
	}
	lvl2, lvl2Total := rowsOf(t, owner, base+"&dept_level=2")
	require.Equal(t, allTotal, lvl2Total)
	require.Contains(t, lvl2, "Finance / Accounts")
	require.NotContains(t, lvl2, "Finance / Accounts / Accounts Payable")
	require.Equal(t, 422, get(t, owner, base+"&dept_level=x").Status)
	require.Equal(t, 422, get(t, owner, base+"&department=not-a-department").Status)
}

func keysOf(m map[string]float64) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}
