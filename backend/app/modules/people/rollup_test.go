package people_test

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// deptByCode finds a department through the hierarchy API.
func deptByCode(t *testing.T, tok, code string) map[string]any {
	t.Helper()
	r := get(t, tok, "/admin/departments?limit=200")
	require.Equal(t, 200, r.Status, string(r.Body))
	for _, x := range r.List() {
		m := x.(map[string]any)
		if m["code"] == code {
			return m
		}
	}
	t.Fatalf("department %s not found", code)
	return nil
}

func TestDepartmentFilterRollsUpDescendantsByDefault(t *testing.T) {
	hr := hrTok(t)
	fin := deptByCode(t, hr, "FIN")
	acc := deptByCode(t, hr, "FIN-ACC")
	ap := deptByCode(t, hr, "FIN-ACC-AP")
	finID, accID, apID := str(fin, "id"), str(acc, "id"), str(ap, "id")

	ids := func(path string) map[string]bool {
		r := get(t, hr, path)
		require.Equal(t, 200, r.Status, string(r.Body))
		out := map[string]bool{}
		for _, x := range r.List() {
			out[str(x.(map[string]any), "id")] = true
		}
		return out
	}
	exact := ids("/admin/people?limit=100&department=" + finID + "&include_descendants=false")
	rolled := ids("/admin/people?limit=100&department=" + finID)
	explicit := ids("/admin/people?limit=100&department=" + finID + "&include_descendants=true")
	require.Equal(t, rolled, explicit, "include_descendants defaults to true")
	require.Greater(t, len(rolled), len(exact), "the parent includes its sub departments")
	for id := range exact {
		require.True(t, rolled[id])
	}
	// a leaf is the same either way
	require.Equal(t, ids("/admin/people?limit=100&department="+apID+"&include_descendants=false"), ids("/admin/people?limit=100&department="+apID))
	// a middle node includes its own children, but never its siblings or parent
	accRolled := ids("/admin/people?limit=100&department=" + accID)
	require.Subset(t, keys(rolled), keys(accRolled))
	require.Subset(t, keys(accRolled), keys(ids("/admin/people?limit=100&department="+accID+"&include_descendants=false")))

	// every row of the rolled up list lives somewhere under Finance and carries its path
	r := get(t, hr, "/admin/people?limit=100&department="+finID)
	for _, x := range r.List() {
		m := x.(map[string]any)
		p := str(m, "department_path")
		require.True(t, p == "Finance" || len(p) > len("Finance / ") && p[:len("Finance / ")] == "Finance / ", p)
	}
	// by name (the UI sends names) behaves like by id
	byName := ids("/admin/people?limit=100&department=" + url.QueryEscape("Finance"))
	require.Equal(t, rolled, byName)
	require.Equal(t, 422, get(t, hr, "/admin/people?include_descendants=maybe").Status)
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
