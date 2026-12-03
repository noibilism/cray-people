package payengine

import (
	"context"
	"errors"
	"testing"
	"time"
)

func runSlips(t *testing.T) []*Payslip {
	e := testEngine(t)
	return []*Payslip{
		slipFor(t, e, "1", "NG", "NGN", 50000000, func(in *PayInput) {
			in.Allowances = []Allowance{tx("H", 20000000, "NGN", true, true)}
			in.Loans = []Loan{{ID: "L1", Schedule: []Installment{{Period: "2026-01", Amount: M(1000000, "NGN")}}}}
			in.OneOffDeductions = []Deduction{{Code: "UNION", Amount: M(50000, "NGN")}, {Code: "AVC", Amount: M(200000, "NGN"), PreTax: true}}
		}),
		slipFor(t, e, "2", "NG", "NGN", 30000000, nil),
		slipFor(t, e, "3", "GH", "GHS", 800000, nil),
		slipFor(t, e, "4", "KE", "KES", 10000000, nil),
		slipFor(t, e, "5", "CA", "CAD", 600000, nil),
	}
}

func TestPayrollJournalBalancedPerCurrency(t *testing.T) {
	slips := runSlips(t)
	j, err := BuildPayrollJournal(slips, JournalOptions{EntityID: "ent-1", RunID: "RUN1", PayGroup: "Monthly Staff", Date: d(2026, 1, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Validate(); err != nil {
		t.Fatal(err)
	}
	dr, cr := j.Totals()
	if len(dr) != 4 {
		t.Fatalf("currencies %v", dr)
	}
	for cur, v := range dr {
		if cr[cur] != v {
			t.Fatalf("%s unbalanced %d vs %d", cur, v, cr[cur])
		}
	}
	if j.IdempotencyKey != "payroll-run-RUN1-accrual" || j.EntityID != "ent-1" {
		t.Fatalf("meta %+v", j)
	}
	find := func(account, cur string, side Side) int64 {
		for _, p := range j.Postings {
			if p.Account == account && p.Amount.Currency == cur && p.Side == side {
				return p.Amount.Minor
			}
		}
		return -1
	}
	// NGN: expense = employer cost; net payable = sum of net; PAYE payable = sum of PAYE.
	wantExp := slips[0].Totals.EmployerCost.Minor + slips[1].Totals.EmployerCost.Minor
	if got := find("payroll:expense:monthly-staff", "NGN", Debit); got != wantExp {
		t.Fatalf("expense %d want %d", got, wantExp)
	}
	if got := find(AccountNetPayable, "NGN", Credit); got != slips[0].Totals.Net.Minor+slips[1].Totals.Net.Minor {
		t.Fatalf("net payable %d", got)
	}
	if got := find(AccountPAYEPayable, "NGN", Credit); got != slips[0].Totals.PAYE.Minor+slips[1].Totals.PAYE.Minor {
		t.Fatalf("paye payable %d", got)
	}
	// pension payable = employee 8% + employer 10% of both employees' pensionable pay
	if got := find(AccountPensionPayable, "NGN", Credit); got != 7000000*0+(70000000+30000000)*18/100 {
		t.Fatalf("pension payable %d", got)
	}
	if find(AccountStaffLoans, "NGN", Credit) != 1000000 {
		t.Fatal("loan receivable")
	}
	if find(AccountOtherDedPay, "NGN", Credit) != 250000 {
		t.Fatalf("other deductions %d", find(AccountOtherDedPay, "NGN", Credit))
	}
	if find(StatutoryPayable("NHF"), "NGN", Credit) <= 0 || find(StatutoryPayable("NSITF"), "NGN", Credit) <= 0 {
		t.Fatal("statutory payables missing")
	}
	if find(StatutoryPayable("SHIF"), "KES", Credit) <= 0 {
		t.Fatal("SHIF payable")
	}
	// deterministic order
	j2, _ := BuildPayrollJournal(slips, JournalOptions{EntityID: "ent-1", RunID: "RUN1", PayGroup: "Monthly Staff", Date: d(2026, 1, 31)})
	for i := range j.Postings {
		if j.Postings[i] != j2.Postings[i] {
			t.Fatal("non-deterministic postings")
		}
	}
	// pay group falls back to each slip's pay group, and an explicit idempotency key wins
	j3, err := BuildPayrollJournal(slips[:1], JournalOptions{RunID: "R", IdempotencyKey: "custom", Description: "d"})
	if err != nil || j3.IdempotencyKey != "custom" || j3.Description != "d" || find2(j3, "payroll:expense:monthly") == 0 {
		t.Fatalf("%v %+v", err, j3)
	}
}

func find2(j *Journal, account string) int64 {
	for _, p := range j.Postings {
		if p.Account == account {
			return p.Amount.Minor
		}
	}
	return 0
}

func TestJournalValidateFailures(t *testing.T) {
	ok := func() Journal {
		return Journal{IdempotencyKey: "k", Postings: []Posting{
			{"payroll:expense:x", Debit, M(100, "NGN")}, {AccountNetPayable, Credit, M(100, "NGN")}}}
	}
	j := ok()
	if err := j.Validate(); err != nil {
		t.Fatal(err)
	}
	mut := map[string]func(*Journal){
		"no key":    func(j *Journal) { j.IdempotencyKey = " " },
		"one post":  func(j *Journal) { j.Postings = j.Postings[:1] },
		"bad acct":  func(j *Journal) { j.Postings[0].Account = "Bad Account" },
		"no colon":  func(j *Journal) { j.Postings[0].Account = "plain" },
		"bad cur":   func(j *Journal) { j.Postings[0].Amount.Currency = "ngn" },
		"zero amt":  func(j *Journal) { j.Postings[0].Amount.Minor = 0 },
		"neg amt":   func(j *Journal) { j.Postings[0].Amount.Minor = -5 },
		"bad side":  func(j *Journal) { j.Postings[0].Side = "left" },
		"unbal":     func(j *Journal) { j.Postings[1].Amount.Minor = 99 },
		"cross-cur": func(j *Journal) { j.Postings[1].Amount.Currency = "GHS" },
		"overflow": func(j *Journal) {
			j.Postings = []Posting{{"a:b", Debit, M(1<<62, "NGN")}, {"a:b", Debit, M(1<<62, "NGN")}, {"a:b", Debit, M(1<<62, "NGN")}, {"a:c", Credit, M(1, "NGN")}}
		},
	}
	for name, f := range mut {
		j := ok()
		j.Postings = append([]Posting(nil), j.Postings...)
		f(&j)
		if err := j.Validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	j = ok()
	j.Postings[1].Amount.Minor = 99
	if err := j.Validate(); !errors.Is(err, ErrUnbalanced) {
		t.Fatalf("want ErrUnbalanced, got %v", err)
	}
	// each currency must balance on its own
	j = Journal{IdempotencyKey: "k", Postings: []Posting{
		{"a:b", Debit, M(100, "NGN")}, {"a:c", Credit, M(100, "NGN")}, {"a:c", Credit, M(40, "GHS")}, {"a:b", Debit, M(40, "GHS")}}}
	if err := j.Validate(); err != nil {
		t.Fatalf("balanced per currency: %v", err)
	}
	j.Postings[2].Amount.Minor = 41
	if err := j.Validate(); !errors.Is(err, ErrUnbalanced) {
		t.Fatalf("GHS unbalanced: %v", err)
	}
}

func TestBuildPayrollJournalErrors(t *testing.T) {
	if _, err := BuildPayrollJournal(runSlips(t), JournalOptions{}); err == nil {
		t.Fatal("run id required")
	}
	if _, err := BuildPayrollJournal(nil, JournalOptions{RunID: "R"}); err == nil {
		t.Fatal("nothing to post")
	}
	if _, err := BuildPayrollJournal([]*Payslip{nil}, JournalOptions{RunID: "R"}); err == nil {
		t.Fatal("nothing to post (nil slip)")
	}
	big := &Payslip{Currency: "NGN"}
	big.Totals.EmployerCost = M(1<<62, "NGN")
	if _, err := BuildPayrollJournal([]*Payslip{big, big, big}, JournalOptions{RunID: "R"}); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow: %v", err)
	}
}

func TestPayoutJournalAndReversal(t *testing.T) {
	m := &MockProvider{PartialFailure: true, FailEvery: 2}
	b := testBatch(t, 4)
	res, err := m.Pay(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	j, err := BuildPayoutJournal(res, "GTBank Main", JournalOptions{EntityID: "e", Date: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if j.Postings[0].Account != AccountNetPayable || j.Postings[0].Side != Debit || j.Postings[1].Account != "entity:cash:gtbank-main" ||
		j.Postings[0].Amount != res.Succeeded {
		t.Fatalf("%+v", j.Postings)
	}
	if j.IdempotencyKey != "payroll-run-RUN1-payout-"+res.BatchRef {
		t.Fatalf("key %s", j.IdempotencyKey)
	}
	rev, err := ReverseJournal(j, "rev-1")
	if err != nil {
		t.Fatal(err)
	}
	if rev.Postings[0].Side != Credit || rev.Postings[1].Side != Debit || rev.IdempotencyKey != "rev-1" || j.Postings[0].Side != Debit {
		t.Fatalf("reversal %+v (original mutated? %+v)", rev.Postings, j.Postings)
	}
	if _, err := BuildPayoutJournal(nil, "b", JournalOptions{}); err == nil {
		t.Fatal("nil result")
	}
	if _, err := BuildPayoutJournal(&PayoutResult{Succeeded: Zero("NGN")}, "b", JournalOptions{}); err == nil {
		t.Fatal("nothing succeeded")
	}
	bad := &Journal{}
	if _, err := ReverseJournal(bad, "x"); err == nil {
		t.Fatal("invalid journal cannot be reversed")
	}
	if ExpenseAccount("") != "payroll:expense:default" || CashAccount("") != "entity:cash:main" || StatutoryPayable("A_B") != "payroll:payable:statutory:a_b" {
		t.Fatal("account helpers")
	}
}

func TestJournalBalanceRandomised(t *testing.T) {
	e := testEngine(t)
	r := newRand(99)
	for run := 0; run < 200; run++ {
		var slips []*Payslip
		for i := 0; i < 1+r.Intn(8); i++ {
			s, err := e.Calculate(randomInput(r, i))
			if err == nil {
				slips = append(slips, s)
			}
		}
		if len(slips) == 0 {
			continue
		}
		var nonzero bool
		for _, s := range slips {
			if s.Totals.EmployerCost.Minor > 0 {
				nonzero = true
			}
		}
		if !nonzero {
			continue
		}
		j, err := BuildPayrollJournal(slips, JournalOptions{RunID: "R", PayGroup: "g"})
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		dr, cr := j.Totals()
		for cur, v := range dr {
			if cr[cur] != v {
				t.Fatalf("run %d %s: %d != %d", run, cur, v, cr[cur])
			}
		}
	}
}
