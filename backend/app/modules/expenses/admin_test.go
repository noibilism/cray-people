package expenses_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestAdminQueueHistoryFilters(t *testing.T) {
	fin := tok(t, "cray", ngozi)
	id := mkSubmitted(t, tok(t, "cray", tunde), map[string]any{"amount_minor": 9100000 + int64(rnd.Intn(9000))*100})
	q := call(t, "GET", "/admin/expenses?limit=100", fin, nil)
	require.Equal(t, 200, q.Status, string(q.Body))
	require.LessOrEqual(t, len(q.List()), 100)
	require.NotNil(t, q.JSON()["page"])

	h := call(t, "GET", "/admin/expenses/history?limit=100&status=submitted&flag=over_limit", fin, nil)
	require.Equal(t, 200, h.Status, string(h.Body))
	for _, it := range h.List() {
		m := it.(map[string]any)
		require.Equal(t, "submitted", m["status"])
		require.True(t, hasFlag(m["flags"], "over_limit"))
	}
	for _, qs := range []string{"?category=meals", "?currency=NGN", "?q=lunch", "?from=2025-01-01&to=2025-12-31", "?sort=amount&dir=desc", "?page=2&limit=5"} {
		require.Equal(t, 200, call(t, "GET", "/admin/expenses/history"+qs, fin, nil).Status, qs)
	}
	for _, qs := range []string{"?status=zzz", "?entity=nope", "?employee_id=nope", "?flag=zzz", "?from=yesterday", "?limit=-1", "?currency=ZZZ"} {
		require.Equal(t, 422, call(t, "GET", "/admin/expenses/history"+qs, fin, nil).Status, qs)
	}
	d := call(t, "GET", "/admin/expenses/"+id, fin, nil)
	require.Equal(t, 200, d.Status)
	require.NotEmpty(t, d.Data()["history"])
	require.Equal(t, 404, call(t, "GET", "/admin/expenses/"+zero, fin, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/expenses/bad", fin, nil).Status)
}

func TestStats(t *testing.T) {
	fin := tok(t, "cray", ngozi)
	r := call(t, "GET", "/admin/expenses/stats", fin, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	for _, k := range []string{"by_category", "by_month"} {
		require.Contains(t, d, k)
	}
	require.Equal(t, 200, call(t, "GET", "/admin/expenses/stats?currency=USD&from=2025-01-01&to=2025-06-30", fin, nil).Status)
	for _, qs := range []string{"?from=x", "?to=x", "?entity=x", "?currency=QQQ"} {
		require.Equal(t, 422, call(t, "GET", "/admin/expenses/stats"+qs, fin, nil).Status, qs)
	}
	// acme sees its own
	require.Equal(t, 200, call(t, "GET", "/admin/expenses/stats", tok(t, "acme", adminA), nil).Status)
}

func TestPolicyEditorAndCategories(t *testing.T) {
	fin := tok(t, "cray", ngozi)
	p := call(t, "GET", "/admin/expenses/policy", fin, nil)
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, 200, call(t, "GET", "/admin/expenses/policy?currency=ALL", fin, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/expenses/policy?currency=QQQ", fin, nil).Status)

	// validation
	bad := []map[string]any{
		{"limits": []map[string]any{{"category": "nope", "per_claim_minor": 100}}},
		{"limits": []map[string]any{{"category": "meals"}}},
		{"limits": []map[string]any{{"category": "meals", "per_claim_minor": -1}}},
		{"currency": "QQQ"},
		{"finance_skip_below": map[string]int64{"QQQ": 5}},
		{"submission_window_days": -4},
		{"unknown": true},
	}
	for i, b := range bad {
		require.Equal(t, 422, call(t, "PATCH", "/admin/expenses/policy", fin, b).Status, "case %d", i)
	}
	// set and clear a limit on a throw-away category so seeded limits stay intact
	code := "t" + testkit.Unique()[:8]
	c := call(t, "POST", "/admin/expenses/categories", fin, map[string]any{"code": code, "name": "Test " + code, "sort_order": 50})
	require.Equal(t, 201, c.Status, string(c.Body))
	cid := c.Data()["id"].(string)
	require.Equal(t, 409, call(t, "POST", "/admin/expenses/categories", fin, map[string]any{"code": code, "name": "Again"}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/expenses/categories", fin, map[string]any{"code": "Bad Code!", "name": "x"}).Status)

	set := call(t, "PATCH", "/admin/expenses/policy", fin, map[string]any{"limits": []map[string]any{{"category": code, "per_claim_minor": 150000, "per_month_minor": 400000}}})
	require.Equal(t, 200, set.Status, string(set.Body))
	// the new limit now drives the flag
	emp := tok(t, "cray", tunde)
	over := mkClaim(t, emp, map[string]any{"category": code, "amount_minor": 200000})
	require.True(t, hasFlag(call(t, "GET", "/me/expenses/"+over, emp, nil).Data()["flags"], "over_limit"))
	ok := mkClaim(t, emp, map[string]any{"category": code, "amount_minor": 100000 + int64(rnd.Intn(40))*100})
	require.False(t, hasFlag(call(t, "GET", "/me/expenses/"+ok, emp, nil).Data()["flags"], "over_limit"))
	// clear it with null
	require.Equal(t, 200, call(t, "PATCH", "/admin/expenses/policy", fin, map[string]any{"limits": []map[string]any{{"category": code, "per_claim_minor": nil, "per_month_minor": nil}}}).Status)
	// settings, restored afterwards
	o := p.Data()
	t.Cleanup(func() {
		call(t, "PATCH", "/admin/expenses/policy", fin, map[string]any{"allow_finance_override": o["allow_finance_override"], "distinct_approvers": o["distinct_approvers"], "submission_window_days": o["submission_window_days"]})
	})
	require.Equal(t, 200, call(t, "PATCH", "/admin/expenses/policy", fin, map[string]any{"allow_finance_override": true, "distinct_approvers": false, "submission_window_days": 90}).Status)

	// category patch and deactivate
	pc := call(t, "PATCH", "/admin/expenses/categories/"+cid, fin, map[string]any{"name": "Renamed", "active": false})
	require.Equal(t, 200, pc.Status, string(pc.Body))
	require.Equal(t, 422, call(t, "POST", "/me/expenses", emp, claimBody(map[string]any{"category": code})).Status)
	require.Equal(t, 404, call(t, "PATCH", "/admin/expenses/categories/"+zero, fin, map[string]any{"name": "x"}).Status)
	require.Equal(t, 404, call(t, "PATCH", "/admin/expenses/categories/"+cid, tok(t, "acme", adminA), map[string]any{"name": "x"}).Status)
	require.Equal(t, 422, call(t, "PATCH", "/admin/expenses/categories/"+cid, fin, map[string]any{"name": ""}).Status)
	list := call(t, "GET", "/admin/expenses/categories", fin, nil)
	require.Equal(t, 200, list.Status)
	require.Contains(t, string(list.Body), "Renamed")

	// policy changes are audited
	require.Greater(t, count(t, "cray", `SELECT count(*) FROM audit_log WHERE action LIKE 'expenses.%'`), 0)
}

func TestEmployeePolicyEndpoint(t *testing.T) {
	r := call(t, "GET", "/expense-policy", tok(t, "cray", tunde), nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), "meals")
	require.Equal(t, 200, call(t, "GET", "/expense-policy?currency=USD", tok(t, "cray", tunde), nil).Status)
	require.Equal(t, 422, call(t, "GET", "/expense-policy?currency=QQQ", tok(t, "cray", tunde), nil).Status)
	// a principal with no employee record still gets the tenant policy
	require.Equal(t, 200, call(t, "GET", "/expense-policy", tok(t, "acme", adminA), nil).Status)
}
