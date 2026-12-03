package payengine

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func testBatch(t *testing.T, n int) PayoutBatch {
	t.Helper()
	e := testEngine(t)
	var slips []*Payslip
	for i := 0; i < n; i++ {
		slips = append(slips, slipFor(t, e, string(rune('a'+i)), "NG", "NGN", 50000000+int64(i)*100000, nil))
	}
	b, err := PayoutBatchFromSlips(slips, "RUN1", "idem-1", "NGN", "Salary")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMockProviderAllSuccess(t *testing.T) {
	m := NewMockProvider()
	b := testBatch(t, 5)
	r, err := m.Pay(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != BatchCompleted || len(r.Items) != 5 || r.Replayed || r.Provider != "mock" || m.Name() != "mock" {
		t.Fatalf("%+v", r)
	}
	if r.Total != r.Succeeded || !r.Failed.IsZero() {
		t.Fatalf("amounts %+v", r)
	}
	for _, it := range r.Items {
		if it.Status != ItemSuccess || it.ProviderRef == "" {
			t.Fatalf("item %+v", it)
		}
	}
	if len(r.FailedRefs()) != 0 {
		t.Fatal("no failures expected")
	}
	// deterministic across instances
	r2, _ := NewMockProvider().Pay(context.Background(), b)
	if r2.BatchRef != r.BatchRef || r2.Items[3].ProviderRef != r.Items[3].ProviderRef {
		t.Fatal("not deterministic")
	}
	got, err := m.GetBatch(context.Background(), r.BatchRef)
	if err != nil || got.BatchRef != r.BatchRef {
		t.Fatalf("get %v %v", got, err)
	}
	if _, err := m.GetBatch(context.Background(), "nope"); !errors.Is(err, ErrBatchNotFound) {
		t.Fatal("not found")
	}
}

func TestMockProviderIdempotency(t *testing.T) {
	m := NewMockProvider()
	b := testBatch(t, 3)
	r1, _ := m.Pay(context.Background(), b)
	r2, err := m.Pay(context.Background(), b)
	if err != nil || !r2.Replayed || r2.BatchRef != r1.BatchRef {
		t.Fatalf("replay %+v %v", r2, err)
	}
	// mutating the returned copy cannot corrupt the store
	r2.Items[0].Status = ItemFailed
	r3, _ := m.Pay(context.Background(), b)
	if r3.Items[0].Status != ItemSuccess {
		t.Fatal("store aliasing")
	}
	other := b
	other.Items = append([]PayoutItem(nil), b.Items...)
	other.Items[0].Amount.Minor++
	if _, err := m.Pay(context.Background(), other); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflict: %v", err)
	}
}

func TestMockProviderPartialFailure(t *testing.T) {
	m := &MockProvider{PartialFailure: true, FailEvery: 3}
	b := testBatch(t, 7)
	r, err := m.Pay(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != BatchPartial {
		t.Fatalf("status %s", r.Status)
	}
	// items at index 2 and 5 fail
	for i, it := range r.Items {
		wantFail := i%3 == 2
		if (it.Status == ItemFailed) != wantFail {
			t.Errorf("item %d status %s", i, it.Status)
		}
		if wantFail && (it.FailureCode == "" || it.ProviderRef != "") {
			t.Errorf("failed item fields %+v", it)
		}
	}
	if got := r.FailedRefs(); len(got) != 2 {
		t.Fatalf("failed refs %v", got)
	}
	sum, _ := r.Succeeded.Add(r.Failed)
	if sum != r.Total {
		t.Fatal("succeeded+failed != total")
	}
	// default FailEvery = 4
	m2 := &MockProvider{PartialFailure: true}
	r2, _ := m2.Pay(context.Background(), b)
	if len(r2.FailedRefs()) != 1 {
		t.Fatalf("default every: %v", r2.FailedRefs())
	}
	// targeted failures, and all-fail => failed
	b1 := testBatch(t, 2)
	m3 := &MockProvider{FailRefs: map[string]string{b1.Items[0].Ref: "ACCOUNT_CLOSED", b1.Items[1].Ref: "INVALID_ACCOUNT"}}
	r3, _ := m3.Pay(context.Background(), b1)
	if r3.Status != BatchFailed || r3.Items[0].FailureCode != "ACCOUNT_CLOSED" || !r3.Succeeded.IsZero() {
		t.Fatalf("%+v", r3)
	}
}

func TestMockProviderValidationAndContext(t *testing.T) {
	m := NewMockProvider()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Pay(ctx, testBatch(t, 1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("ctx: %v", err)
	}
	if _, err := m.GetBatch(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ctx get: %v", err)
	}
	good := testBatch(t, 2)
	mut := map[string]func(*PayoutBatch){
		"no key":     func(b *PayoutBatch) { b.IdempotencyKey = "" },
		"bad cur":    func(b *PayoutBatch) { b.Currency = "ngn" },
		"no items":   func(b *PayoutBatch) { b.Items = nil },
		"dup ref":    func(b *PayoutBatch) { b.Items = []PayoutItem{b.Items[0], b.Items[0]} },
		"empty ref":  func(b *PayoutBatch) { b.Items = []PayoutItem{{Amount: M(1, "NGN")}} },
		"item cur":   func(b *PayoutBatch) { b.Items = []PayoutItem{{Ref: "x", Amount: M(1, "GHS")}} },
		"zero money": func(b *PayoutBatch) { b.Items = []PayoutItem{{Ref: "x", Amount: M(0, "NGN")}} },
	}
	for name, f := range mut {
		b := good
		b.Items = append([]PayoutItem(nil), good.Items...)
		f(&b)
		if _, err := m.Pay(context.Background(), b); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	// overflow when totalling
	big := PayoutBatch{IdempotencyKey: "k", Currency: "NGN", Items: []PayoutItem{
		{Ref: "a", Amount: M(1<<62, "NGN")}, {Ref: "b", Amount: M(1<<62, "NGN")}}}
	if _, err := m.Pay(context.Background(), big); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow: %v", err)
	}
	// PayoutBatchFromSlips skips other currencies, zero net and nils
	e := testEngine(t)
	slips := []*Payslip{nil, slipFor(t, e, "z", "NG", "NGN", 0, nil), slipFor(t, e, "g", "GH", "GHS", 100000, nil)}
	if _, err := PayoutBatchFromSlips(slips, "R", "k", "NGN", "x"); err == nil {
		t.Fatal("empty batch must fail validation")
	}
}

func TestMockProviderConcurrent(t *testing.T) {
	m := NewMockProvider()
	b := testBatch(t, 4)
	var wg sync.WaitGroup
	refs := make(chan string, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := m.Pay(context.Background(), b)
			if err != nil {
				t.Error(err)
				return
			}
			refs <- r.BatchRef
		}()
	}
	wg.Wait()
	close(refs)
	first := ""
	for r := range refs {
		if first == "" {
			first = r
		}
		if r != first {
			t.Fatal("different batch refs for the same key")
		}
	}
}

func TestCrayProviderNotConfigured(t *testing.T) {
	var p PayoutProvider = CrayProvider{}
	if _, err := p.Pay(context.Background(), PayoutBatch{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatal("pay")
	}
	if _, err := p.GetBatch(context.Background(), "x"); !errors.Is(err, ErrNotConfigured) {
		t.Fatal("get")
	}
	if p.Name() != "cray" {
		t.Fatal("name")
	}
}
