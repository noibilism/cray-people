package expenses_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExpenseDepartmentFilterRollsUp(t *testing.T) {
	fin := tok(t, "cray", ngozi)
	all := call(t, "GET", "/admin/expenses/history?limit=100", fin, nil)
	require.Equal(t, 200, all.Status, string(all.Body))

	// find a claim filed under a sub department (by its path), then resolve its department and parent
	depts := call(t, "GET", "/admin/departments?limit=200", fin, nil).List()
	var child, parent, claimID string
	for _, x := range all.List() {
		m := x.(map[string]any)
		path, _ := m["department_path"].(string)
		if !strings.Contains(path, " / ") {
			continue
		}
		for _, d := range depts {
			dm := d.(map[string]any)
			if dm["path"] == path && dm["parent_id"] != nil {
				child, parent, claimID = dm["id"].(string), dm["parent_id"].(string), m["id"].(string)
			}
		}
		if child != "" {
			break
		}
	}
	require.NotEmpty(t, child, "seeded claims include one filed under a sub department")

	in := func(qs string) bool {
		r := call(t, "GET", "/admin/expenses/history?limit=100&"+qs, fin, nil)
		require.Equal(t, 200, r.Status, string(r.Body))
		return contains(r.List(), claimID)
	}
	require.True(t, in("department="+child))
	require.True(t, in("department="+parent), "the parent includes its sub department by default")
	require.True(t, in("department="+parent+"&include_descendants=true"))
	require.False(t, in("department="+parent+"&include_descendants=false"), "exact match excludes it")
	require.True(t, in("department="+child+"&include_descendants=false"))

	r := call(t, "GET", "/admin/expenses/history?limit=100&department="+child, fin, nil)
	for _, x := range r.List() {
		require.NotEmpty(t, x.(map[string]any)["department_path"])
	}
	require.Equal(t, 422, call(t, "GET", "/admin/expenses/history?department=nope", fin, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/expenses/history?include_descendants=maybe", fin, nil).Status)
}
