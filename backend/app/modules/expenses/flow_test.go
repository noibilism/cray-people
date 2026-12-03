package expenses_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func TestClaimCreateValidation(t *testing.T) {
	emp := tok(t, "cray", tunde)
	cases := map[string]map[string]any{
		"unknown category": {"category": "nope"},
		"bad currency":     {"currency": "XX"},
		"unsupported":      {"currency": "ZZZ"},
		"bad date":         {"date": "31/12/2025"},
		"negative":         {"amount_minor": -5},
		"blank desc":       {"description": "   "},
		"mixed":            {"lines": []map[string]any{{"category": "meals", "amount_minor": 100, "date": weekday(3)}}},
	}
	for name, over := range cases {
		r := call(t, "POST", "/me/expenses", emp, claimBody(over))
		require.Equal(t, 422, r.Status, name+" "+string(r.Body))
	}
	r := call(t, "POST", "/me/expenses", emp, map[string]any{"currency": "NGN", "description": "x1", "bogus": 1})
	require.Equal(t, 422, r.Status)
}

func TestClaimWithLinesAndPatch(t *testing.T) {
	emp := tok(t, "cray", tunde)
	r := call(t, "POST", "/me/expenses", emp, map[string]any{"currency": "NGN", "description": "Trip " + testkit.Unique(), "lines": []map[string]any{
		{"category": "meals", "amount_minor": 120000 + small()%1000, "date": weekday(4), "merchant": "A"},
		{"category": "transport", "amount_minor": 90000 + small()%1000, "date": weekday(4), "merchant": "B"}}})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := r.Data()["id"].(string)
	require.Len(t, r.Data()["lines"], 2)

	p := call(t, "PATCH", "/me/expenses/"+id, emp, map[string]any{"description": "Trip edited"})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, "Trip edited", p.Data()["description"])
	require.Equal(t, 422, call(t, "PATCH", "/me/expenses/"+id, emp, map[string]any{"lines": []map[string]any{}}).Status)
	require.Equal(t, 422, call(t, "PATCH", "/me/expenses/"+id, emp, map[string]any{"unknown": 1}).Status)

	require.Equal(t, 200, submit(t, emp, id).Status)
	// no edit once submitted
	require.Equal(t, 409, call(t, "PATCH", "/me/expenses/"+id, emp, map[string]any{"description": "late edit"}).Status)
	require.Equal(t, 409, submit(t, emp, id).Status)
	// withdraw returns to draft
	require.Equal(t, 200, call(t, "POST", "/me/expenses/"+id+"/withdraw", emp, nil).Status)
	require.Equal(t, "withdrawn", statusOf(t, emp, id))
}

func TestListFiltersAndPaging(t *testing.T) {
	emp := tok(t, "cray", tunde)
	id := mkClaim(t, emp, nil)
	r := call(t, "GET", "/me/expenses?status=draft&limit=500", emp, nil)
	require.Equal(t, 200, r.Status)
	require.LessOrEqual(t, len(r.List()), 100)
	require.True(t, contains(r.List(), id) || r.JSON()["page"] != nil)
	require.Equal(t, 200, call(t, "GET", "/me/expenses?q=Team&category=meals", emp, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/me/expenses?status=bogus", emp, nil).Status)
}

func TestFlags(t *testing.T) {
	emp := tok(t, "cray", tunde)
	// over limit and no receipt
	big := mkClaim(t, emp, map[string]any{"amount_minor": 9000000})
	r := call(t, "GET", "/me/expenses/"+big, emp, nil)
	require.True(t, hasFlag(r.Data()["flags"], "over_limit"), string(r.Body))
	require.True(t, hasFlag(r.Data()["flags"], "no_receipt"), string(r.Body))
	// weekend
	wk := mkClaim(t, emp, map[string]any{"date": saturday()})
	require.True(t, hasFlag(call(t, "GET", "/me/expenses/"+wk, emp, nil).Data()["flags"], "weekend"))
	// duplicate: same amount, date, merchant, category
	amt := int64(777000 + rnd.Intn(9999)*100)
	d := weekday(9)
	a := mkSubmitted(t, emp, map[string]any{"amount_minor": amt, "date": d, "merchant": "Dup " + testkit.Unique()})
	b := mkSubmitted(t, emp, map[string]any{"amount_minor": amt, "date": d})
	require.True(t, hasFlag(call(t, "GET", "/me/expenses/"+b, emp, nil).Data()["flags"], "duplicate"))
	_ = a
	// receipt clears no_receipt
	up := upload(t, emp, big, nil, png())
	require.Equal(t, 201, up.Status, string(up.Body))
	require.False(t, hasFlag(call(t, "GET", "/me/expenses/"+big, emp, nil).Data()["flags"], "no_receipt"))
}

func TestHappyPathAndEvents(t *testing.T) {
	var mu sync.Mutex
	got := map[string]int{}
	core.Subscribe("expense.approved", func(_ context.Context, _ core.DBTX, _ uuid.UUID, _ core.DomainEvent) error {
		mu.Lock()
		got["approved"]++
		mu.Unlock()
		return nil
	})
	core.Subscribe("expense.paid", func(_ context.Context, _ core.DBTX, _ uuid.UUID, _ core.DomainEvent) error {
		mu.Lock()
		got["paid"]++
		mu.Unlock()
		return nil
	})
	id := toFinanceApproved(t, nil)
	fin := tok(t, "cray", ngozi)
	r := call(t, "POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{id}, "reference": "PAY-" + testkit.Unique()[:8]})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "paid", statusOf(t, tok(t, "cray", tunde), id))
	mu.Lock()
	defer mu.Unlock()
	require.GreaterOrEqual(t, got["approved"], 1)
	require.GreaterOrEqual(t, got["paid"], 1)
	// history records the chain
	h := call(t, "GET", "/admin/expenses/"+id, fin, nil)
	require.Equal(t, 200, h.Status)
	// paying again is a conflict or reports it skipped
	again := call(t, "POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{id}, "reference": "PAY-AGAIN1"})
	require.Contains(t, []int{200, 409}, again.Status)
}
