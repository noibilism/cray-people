package recruitment_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func deptIDByCode(t *testing.T, token, code string) (id, path string) {
	t.Helper()
	for _, x := range call(t, "GET", "/admin/departments?limit=200", token, nil).List() {
		if m := x.(map[string]any); m["code"] == code {
			return m["id"].(string), m["path"].(string)
		}
	}
	t.Fatalf("department %s not found", code)
	return "", ""
}

func TestVacancyDepartmentIDRollUpAndDeleteGuard(t *testing.T) {
	h := tok(t, "cray", hr)
	fin, _ := deptIDByCode(t, h, "FIN")
	ap, apPath := deptIDByCode(t, h, "FIN-ACC-AP")

	v := newVacancy(t, h, false, map[string]any{"department": "", "department_id": ap})
	d := call(t, "GET", "/admin/recruitment/vacancies/"+v, h, nil).Data()
	require.Equal(t, ap, d["department_id"])
	require.Equal(t, apPath, d["department_path"])
	require.Equal(t, "Accounts Payable", d["department"], "the department text is filled in from the department")

	has := func(qs string) bool {
		r := call(t, "GET", "/admin/recruitment/vacancies?limit=100&"+qs, h, nil)
		require.Equal(t, 200, r.Status, string(r.Body))
		for _, x := range r.List() {
			if x.(map[string]any)["id"] == v {
				return true
			}
		}
		return false
	}
	require.True(t, has("department="+ap))
	require.True(t, has("department="+fin), "the parent includes the vacancy of its descendant")
	require.False(t, has("department="+fin+"&include_descendants=false"))
	require.True(t, has("department="+ap+"&include_descendants=false"))

	// bad ids
	bad := call(t, "POST", "/admin/recruitment/vacancies", h, map[string]any{"title": uniq("T"), "department_id": "00000000-0000-0000-0000-000000000001", "location": "Lagos", "description": "x", "requirements": "y"})
	require.Equal(t, 422, bad.Status, string(bad.Body))

	// a department with a vacancy cannot be deleted; the answer says why
	del := call(t, "DELETE", "/admin/departments/"+ap, h, nil)
	require.Equal(t, 409, del.Status, string(del.Body))
	require.Contains(t, string(del.Body), "in_use")
}
