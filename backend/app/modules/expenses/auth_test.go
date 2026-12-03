package expenses_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

const zero = "00000000-0000-0000-0000-000000000001"

func TestAuthMatrix(t *testing.T) {
	type route struct{ m, p string }
	me := []route{{"GET", "/expense-policy"}, {"GET", "/me/expenses"}, {"POST", "/me/expenses"}, {"GET", "/me/expenses/" + zero}, {"PATCH", "/me/expenses/" + zero},
		{"POST", "/me/expenses/" + zero + "/submit"}, {"POST", "/me/expenses/" + zero + "/withdraw"}, {"POST", "/me/expenses/" + zero + "/receipts"},
		{"GET", "/me/expenses/" + zero + "/receipts/" + zero}, {"DELETE", "/me/expenses/" + zero + "/receipts/" + zero}}
	team := []route{{"GET", "/team/expenses"}, {"GET", "/team/expenses/" + zero}, {"GET", "/team/expenses/" + zero + "/receipts/" + zero},
		{"POST", "/team/expenses/" + zero + "/approve"}, {"POST", "/team/expenses/" + zero + "/reject"}, {"POST", "/team/expenses/" + zero + "/request-info"}}
	approve := []route{{"GET", "/admin/expenses"}, {"POST", "/admin/expenses/batch-pay"}, {"POST", "/admin/expenses/" + zero + "/approve"},
		{"POST", "/admin/expenses/" + zero + "/reject"}, {"POST", "/admin/expenses/" + zero + "/request-info"}}
	read := []route{{"GET", "/admin/expenses/history"}, {"GET", "/admin/expenses/stats"}, {"GET", "/admin/expenses/" + zero}, {"GET", "/admin/expenses/" + zero + "/receipts/" + zero}}
	policy := []route{{"GET", "/admin/expenses/policy"}, {"PATCH", "/admin/expenses/policy"}, {"GET", "/admin/expenses/categories"}, {"POST", "/admin/expenses/categories"},
		{"PATCH", "/admin/expenses/categories/" + zero}}

	emp, mgr, fin, hr, it := tok(t, "cray", tunde), tok(t, "cray", kwame), tok(t, "cray", ngozi), tok(t, "cray", amina), tok(t, "cray", chidi)
	for _, r := range append(append(append(append(me, team...), approve...), read...), policy...) {
		require.Equal(t, http.StatusUnauthorized, call(t, r.m, r.p, "", nil).Status, "anonymous "+r.m+" "+r.p)
	}
	for _, r := range team {
		require.Equal(t, http.StatusForbidden, call(t, r.m, r.p, emp, nil).Status, "employee on "+r.m+" "+r.p)
	}
	for _, r := range append(append(append([]route{}, approve...), read...), policy...) {
		require.Equal(t, http.StatusForbidden, call(t, r.m, r.p, emp, nil).Status, "employee on "+r.m+" "+r.p)
		require.Equal(t, http.StatusForbidden, call(t, r.m, r.p, mgr, nil).Status, "manager on "+r.m+" "+r.p)
		require.Equal(t, http.StatusForbidden, call(t, r.m, r.p, it, nil).Status, "it admin on "+r.m+" "+r.p)
	}
	// HR may read but never approve or edit policy; finance may do everything here
	for _, r := range append(append([]route{}, approve...), policy...) {
		require.Equal(t, http.StatusForbidden, call(t, r.m, r.p, hr, nil).Status, "hr on "+r.m+" "+r.p)
	}
	for _, r := range []route{{"GET", "/admin/expenses/history"}, {"GET", "/admin/expenses/stats"}} {
		require.Equal(t, 200, call(t, r.m, r.p, hr, nil).Status, "hr on "+r.p)
		require.Equal(t, 200, call(t, r.m, r.p, fin, nil).Status, "finance on "+r.p)
	}
	for _, r := range []route{{"GET", "/admin/expenses"}, {"GET", "/admin/expenses/policy"}, {"GET", "/admin/expenses/categories"}} {
		require.Equal(t, 200, call(t, r.m, r.p, fin, nil).Status, "finance on "+r.p)
	}
	require.Equal(t, 200, call(t, "GET", "/expense-policy", emp, nil).Status)
}
