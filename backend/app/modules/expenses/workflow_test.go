package expenses_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/expenses"
	"crayhr/app/testkit"
)

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from, to string
		ok       bool
	}{
		{"draft", "submitted", true}, {"draft", "paid", false}, {"submitted", "manager_approved", true},
		{"submitted", "finance_approved", true}, {"submitted", "info_requested", true}, {"info_requested", "submitted", true},
		{"manager_approved", "finance_approved", true}, {"manager_approved", "paid", false}, {"finance_approved", "paid", true},
		{"finance_approved", "rejected", false}, {"paid", "draft", false}, {"rejected", "submitted", false}, {"withdrawn", "draft", false},
		{"nonsense", "paid", false},
	}
	for _, c := range cases {
		require.Equal(t, c.ok, expenses.CanTransition(c.from, c.to), c.from+"->"+c.to)
	}
	for _, s := range []string{"paid", "rejected", "withdrawn"} {
		require.True(t, expenses.IsTerminal(s), s)
	}
	require.False(t, expenses.IsTerminal("draft"))
}

func TestRejectAndRequestInfoLoop(t *testing.T) {
	emp, mgr := tok(t, "cray", tunde), tok(t, "cray", kwame)
	id := mkSubmitted(t, emp, nil)
	require.Equal(t, 422, call(t, "POST", "/team/expenses/"+id+"/reject", mgr, map[string]any{}).Status)
	require.Equal(t, 422, call(t, "POST", "/team/expenses/"+id+"/reject", mgr, map[string]any{"reason": "  "}).Status)
	require.Equal(t, 422, call(t, "POST", "/team/expenses/"+id+"/request-info", mgr, map[string]any{}).Status)

	r := call(t, "POST", "/team/expenses/"+id+"/request-info", mgr, map[string]any{"message": "Please attach the receipt"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "info_requested", statusOf(t, emp, id))
	// claimant fixes and resubmits
	require.Equal(t, 200, call(t, "PATCH", "/me/expenses/"+id, emp, map[string]any{"description": "Lunch with receipt"}).Status)
	require.Equal(t, 200, submit(t, emp, id).Status)
	require.Equal(t, "submitted", statusOf(t, emp, id))
	rj := call(t, "POST", "/team/expenses/"+id+"/reject", mgr, map[string]any{"reason": "Not a business expense"})
	require.Equal(t, 200, rj.Status, string(rj.Body))
	require.Equal(t, "rejected", statusOf(t, emp, id))
	// terminal
	require.Equal(t, 409, call(t, "POST", "/team/expenses/"+id+"/approve", mgr, nil).Status)
	require.Equal(t, 409, submit(t, emp, id).Status)
	require.Equal(t, 409, call(t, "POST", "/admin/expenses/"+id+"/approve", tok(t, "cray", ngozi), nil).Status)
}

func TestFinanceOverrideAndOwnClaim(t *testing.T) {
	fin := tok(t, "cray", ngozi)
	// finance override from submitted (default setting allows it or returns a clear conflict)
	id := mkSubmitted(t, tok(t, "cray", tunde), nil)
	r := call(t, "POST", "/admin/expenses/"+id+"/approve", fin, nil)
	require.Contains(t, []int{200, 409}, r.Status, string(r.Body))

	// a finance user cannot approve their own claim
	own := mkSubmitted(t, fin, nil)
	r = call(t, "POST", "/admin/expenses/"+own+"/approve", fin, nil)
	require.Equal(t, 403, r.Status, string(r.Body))
	require.Equal(t, 403, call(t, "POST", "/team/expenses/"+own+"/approve", tok(t, "cray", ngozi), nil).Status)
}

func TestManagerOnlySeesDirectReports(t *testing.T) {
	emp, mgr := tok(t, "cray", tunde), tok(t, "cray", kwame)
	id := mkSubmitted(t, emp, nil)
	l := call(t, "GET", "/team/expenses?limit=100", mgr, nil)
	require.Equal(t, 200, l.Status)
	require.True(t, contains(l.List(), id))
	require.Equal(t, 200, call(t, "GET", "/team/expenses/"+id, mgr, nil).Status)
	// Kwame's own claims are not in his team queue and Tunde cannot see Kwame's claim
	own := mkSubmitted(t, mgr, nil)
	require.False(t, contains(call(t, "GET", "/team/expenses?limit=100", mgr, nil).List(), own))
	require.Equal(t, 404, call(t, "GET", "/me/expenses/"+own, emp, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/team/expenses/"+own, mgr, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/team/expenses/"+own+"/approve", mgr, nil).Status)
}

func TestIDORAndCrossTenant(t *testing.T) {
	emp := tok(t, "cray", tunde)
	id := mkClaim(t, emp, nil)
	// another employee in the same tenant
	other := tok(t, "cray", chidi)
	for _, c := range []struct{ m, p string }{{"GET", "/me/expenses/" + id}, {"PATCH", "/me/expenses/" + id}, {"POST", "/me/expenses/" + id + "/submit"},
		{"POST", "/me/expenses/" + id + "/withdraw"}, {"GET", "/me/expenses/" + id + "/receipts/" + zero}} {
		require.Equal(t, 404, call(t, c.m, c.p, other, map[string]any{"description": "hijack"}).Status, c.m+" "+c.p)
	}
	// other tenant
	acme := tok(t, "acme", janeAc)
	require.Equal(t, 404, call(t, "GET", "/me/expenses/"+id, acme, nil).Status)
	acmeFin := tok(t, "acme", adminA)
	for _, p := range []string{"/admin/expenses/" + id, "/admin/expenses/" + id + "/receipts/" + zero} {
		require.Equal(t, 404, call(t, "GET", p, acmeFin, nil).Status, p)
	}
	require.Equal(t, 404, call(t, "POST", "/admin/expenses/"+id+"/approve", acmeFin, nil).Status)
	// bad ids
	require.Equal(t, 404, call(t, "GET", "/me/expenses/not-a-uuid", emp, nil).Status)
	// listing never leaks
	require.False(t, contains(call(t, "GET", "/admin/expenses/history?limit=100", acmeFin, nil).List(), id))
}

func TestIdempotentSubmitAndCreate(t *testing.T) {
	emp := tok(t, "cray", tunde)
	body := claimBody(nil)
	key := "idem-" + testkit.Unique()
	h := map[string]string{"Idempotency-Key": key}
	a := testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/expenses", Token: emp, Body: body, Headers: h, IP: "10.9.9.9"})
	b := testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/expenses", Token: emp, Body: body, Headers: h, IP: "10.9.9.9"})
	require.Equal(t, 201, a.Status)
	require.Equal(t, a.Data()["id"], b.Data()["id"])
}

func TestConcurrentApproveAndPay(t *testing.T) {
	emp := tok(t, "cray", tunde)
	mgr, fin := tok(t, "cray", kwame), tok(t, "cray", ngozi)
	id := mkSubmitted(t, emp, nil)
	var ok, conflict int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := call(t, "POST", "/team/expenses/"+id+"/approve", mgr, nil)
			switch r.Status {
			case 200:
				atomic.AddInt32(&ok, 1)
			case 409:
				atomic.AddInt32(&conflict, 1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, ok)
	require.EqualValues(t, 5, conflict)

	id2 := toFinanceApproved(t, nil)
	var paid, rest int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := call(t, "POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{id2}, "reference": "PAYREF-" + testkit.Unique()[:6]})
			if r.Status == 200 {
				atomic.AddInt32(&paid, 1)
			} else {
				atomic.AddInt32(&rest, 1)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, "paid", statusOf(t, emp, id2))
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM expense_history WHERE claim_id=$1 AND to_status='paid'`, id2))
}

func TestBatchPayValidation(t *testing.T) {
	fin := tok(t, "cray", ngozi)
	require.Equal(t, 422, call(t, "POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{}}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{"x"}}).Status)
	draft := mkClaim(t, tok(t, "cray", tunde), nil)
	r := call(t, "POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{draft}, "reference": "PAYREF-" + testkit.Unique()[:6]})
	require.Contains(t, []int{404, 409, 422}, r.Status, string(r.Body))
	require.Equal(t, "draft", statusOf(t, tok(t, "cray", tunde), draft))
	// multiple in one batch
	a, b := toFinanceApproved(t, nil), toFinanceApproved(t, nil)
	r = call(t, "POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{a, b}, "reference": "BATCH-" + testkit.Unique()[:6]})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "paid", statusOf(t, tok(t, "cray", tunde), a))
	require.Equal(t, "paid", statusOf(t, tok(t, "cray", tunde), b))
}

func TestAdminRejectAndRequestInfo(t *testing.T) {
	fin, emp := tok(t, "cray", ngozi), tok(t, "cray", tunde)
	a := mkSubmitted(t, emp, nil)
	require.Equal(t, 422, call(t, "POST", "/admin/expenses/"+a+"/reject", fin, map[string]any{}).Status)
	require.Equal(t, 422, call(t, "POST", "/admin/expenses/"+a+"/request-info", fin, map[string]any{}).Status)
	require.Equal(t, 200, call(t, "POST", "/admin/expenses/"+a+"/request-info", fin, map[string]any{"message": "Which project was this for?"}).Status)
	require.Equal(t, "info_requested", statusOf(t, emp, a))
	require.Equal(t, 200, submit(t, emp, a).Status)
	r := call(t, "POST", "/admin/expenses/"+a+"/reject", fin, map[string]any{"reason": "Personal expense"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "rejected", statusOf(t, emp, a))
	require.Equal(t, 404, call(t, "POST", "/admin/expenses/"+zero+"/reject", fin, map[string]any{"reason": "nothing"}).Status)
}

func TestFinanceSkipThreshold(t *testing.T) {
	fin := tok(t, "cray", ngozi)
	orig := call(t, "GET", "/admin/expenses/policy", fin, nil).Data()["finance_skip_below"]
	require.Equal(t, 200, call(t, "PATCH", "/admin/expenses/policy", fin, map[string]any{"finance_skip_below": map[string]int64{"NGN": 100000000}}).Status)
	t.Cleanup(func() {
		call(t, "PATCH", "/admin/expenses/policy", fin, map[string]any{"finance_skip_below": orig})
	})
	id := mkSubmitted(t, tok(t, "cray", tunde), nil)
	require.Equal(t, 200, call(t, "POST", "/team/expenses/"+id+"/approve", tok(t, "cray", kwame), nil).Status)
	require.Equal(t, "finance_approved", statusOf(t, tok(t, "cray", tunde), id))
	// flagged claims still need finance
	flagged := mkSubmitted(t, tok(t, "cray", tunde), map[string]any{"amount_minor": 9000000, "date": saturday()})
	require.Equal(t, 200, call(t, "POST", "/team/expenses/"+flagged+"/approve", tok(t, "cray", kwame), nil).Status)
	require.Equal(t, "manager_approved", statusOf(t, tok(t, "cray", tunde), flagged))
}

func TestMultiCurrencyClaim(t *testing.T) {
	emp := tok(t, "cray", tunde)
	r := call(t, "POST", "/me/expenses", emp, claimBody(map[string]any{"currency": "usd", "amount_minor": 4500, "category": "transport"}))
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, "USD", r.Data()["currency"])
	id := r.Data()["id"].(string)
	require.Equal(t, 200, submit(t, emp, id).Status)
	require.Equal(t, 200, call(t, "GET", "/admin/expenses/history?currency=USD&limit=100", tok(t, "cray", ngozi), nil).Status)
}

func TestPatchReplacesLines(t *testing.T) {
	emp := tok(t, "cray", tunde)
	id := mkClaim(t, emp, nil)
	p := call(t, "PATCH", "/me/expenses/"+id, emp, map[string]any{"lines": []map[string]any{
		{"category": "meals", "amount_minor": 110000, "date": weekday(6)}, {"category": "transport", "amount_minor": 70000, "date": weekday(6)}}})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Len(t, p.Data()["lines"], 2)
	require.EqualValues(t, 180000, p.Data()["amount_minor"])
	// currency-only and category change on a single line claim
	one := mkClaim(t, emp, nil)
	require.Equal(t, 200, call(t, "PATCH", "/me/expenses/"+one, emp, map[string]any{"category": "transport", "amount_minor": 123400}).Status)
	require.Equal(t, 422, call(t, "PATCH", "/me/expenses/"+id, emp, map[string]any{"category": "meals"}).Status, "category with multiple lines is ambiguous")
	require.Equal(t, 422, call(t, "PATCH", "/me/expenses/"+one, emp, map[string]any{"category": "nope"}).Status)
	require.Equal(t, 422, call(t, "PATCH", "/me/expenses/"+one, emp, map[string]any{"date": "bad"}).Status)
}

func TestJournalSeamAndPayerSeam(t *testing.T) {
	var mu sync.Mutex
	var journals []expenses.Journal
	expenses.SetJournalPoster(expenses.JournalPosterFunc(func(_ context.Context, _ core.DBTX, _ uuid.UUID, j expenses.Journal) error {
		mu.Lock()
		journals = append(journals, j)
		mu.Unlock()
		return j.Validate()
	}))
	t.Cleanup(func() { expenses.SetJournalPoster(nil); expenses.SetPayer(nil) })
	id := toFinanceApproved(t, nil)
	mu.Lock()
	require.NotEmpty(t, journals)
	require.NoError(t, journals[len(journals)-1].Validate())
	mu.Unlock()

	fp := &fakePayer{}
	expenses.SetPayer(fp)
	r := call(t, "POST", "/admin/expenses/batch-pay", tok(t, "cray", ngozi), map[string]any{"ids": []string{id}, "reference": "SEAM-" + testkit.Unique()[:6]})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, 1, fp.calls)
	require.Equal(t, "paid", statusOf(t, tok(t, "cray", tunde), id))

	// a failing provider leaves the claim approved and unpaid
	expenses.SetPayer(&fakePayer{fail: true})
	id2 := toFinanceApproved(t, nil)
	r = call(t, "POST", "/admin/expenses/batch-pay", tok(t, "cray", ngozi), map[string]any{"ids": []string{id2}, "reference": "FAIL-" + testkit.Unique()[:6]})
	require.GreaterOrEqual(t, r.Status, 400, string(r.Body))
	require.Equal(t, "finance_approved", statusOf(t, tok(t, "cray", tunde), id2))
}

type fakePayer struct {
	calls int
	fail  bool
}

func (f *fakePayer) Name() string { return "fake" }
func (f *fakePayer) Pay(_ context.Context, _ core.DBTX, b expenses.PayoutBatch) (string, error) {
	f.calls++
	if f.fail {
		return "", errors.New("provider down")
	}
	return "FAKE-" + b.Reference, nil
}

func TestJournalValidate(t *testing.T) {
	d := func(acc string, amt int64, side, cur string) expenses.Posting {
		return expenses.Posting{Account: acc, AmountMinor: amt, Side: side, Currency: cur}
	}
	cases := []struct {
		name string
		j    expenses.Journal
		ok   bool
	}{
		{"balanced", expenses.Journal{IdempotencyKey: "k", Postings: []expenses.Posting{d("a", 5, "debit", "NGN"), d("b", 5, "credit", "NGN")}}, true},
		{"no key", expenses.Journal{Postings: []expenses.Posting{d("a", 5, "debit", "NGN"), d("b", 5, "credit", "NGN")}}, false},
		{"one posting", expenses.Journal{IdempotencyKey: "k", Postings: []expenses.Posting{d("a", 5, "debit", "NGN")}}, false},
		{"unbalanced", expenses.Journal{IdempotencyKey: "k", Postings: []expenses.Posting{d("a", 5, "debit", "NGN"), d("b", 4, "credit", "NGN")}}, false},
		{"per currency", expenses.Journal{IdempotencyKey: "k", Postings: []expenses.Posting{d("a", 5, "debit", "NGN"), d("b", 5, "credit", "USD")}}, false},
		{"bad side", expenses.Journal{IdempotencyKey: "k", Postings: []expenses.Posting{d("a", 5, "left", "NGN"), d("b", 5, "credit", "NGN")}}, false},
		{"zero amount", expenses.Journal{IdempotencyKey: "k", Postings: []expenses.Posting{d("a", 0, "debit", "NGN"), d("b", 0, "credit", "NGN")}}, false},
		{"bad currency", expenses.Journal{IdempotencyKey: "k", Postings: []expenses.Posting{d("a", 5, "debit", "QQQ"), d("b", 5, "credit", "QQQ")}}, false},
	}
	for _, c := range cases {
		if c.ok {
			require.NoError(t, c.j.Validate(), c.name)
		} else {
			require.Error(t, c.j.Validate(), c.name)
		}
	}
}
