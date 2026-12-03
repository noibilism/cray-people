package payengine

import (
	"errors"
	"strings"
	"testing"
)

func TestLoanSchedule(t *testing.T) {
	// interest-free: 100,000.00 over 3 months -> 33,333.34 / 33,333.33 / 33,333.33
	s, err := BuildLoanSchedule(M(10000000, "NGN"), 3, "2025-11", 0)
	if err != nil {
		t.Fatal(err)
	}
	wantP := []string{"2025-11", "2025-12", "2026-01"}
	wantA := []int64{3333334, 3333333, 3333333}
	for i := range s {
		if s[i].Period != wantP[i] || s[i].Amount.Minor != wantA[i] {
			t.Errorf("%d: %+v", i, s[i])
		}
	}
	// flat 12% p.a. over 6 months on 600,000.00: interest = 36,000.00, total 636,000.00 / 6 = 106,000.00
	s, err = BuildLoanSchedule(M(60000000, "NGN"), 6, "2026-01", 1200)
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, i := range s {
		sum += i.Amount.Minor
		if i.Amount.Minor != 10600000 {
			t.Errorf("installment %d", i.Amount.Minor)
		}
	}
	if sum != 63600000 {
		t.Fatalf("sum %d", sum)
	}
	bal, err := LoanBalance(s, "NGN", "2026-04")
	if err != nil || bal.Minor != 3*10600000 {
		t.Fatalf("balance %v %v", bal, err)
	}
	for name, f := range map[string]func() error{
		"n=0":       func() error { _, e := BuildLoanSchedule(M(1, "NGN"), 0, "2026-01", 0); return e },
		"n too big": func() error { _, e := BuildLoanSchedule(M(1, "NGN"), 601, "2026-01", 0); return e },
		"principal": func() error { _, e := BuildLoanSchedule(M(0, "NGN"), 1, "2026-01", 0); return e },
		"interest":  func() error { _, e := BuildLoanSchedule(M(1, "NGN"), 1, "2026-01", -1); return e },
		"period":    func() error { _, e := BuildLoanSchedule(M(1, "NGN"), 1, "2026-13", 0); return e },
		"overflow":  func() error { _, e := BuildLoanSchedule(M(1<<62, "NGN"), 2, "2026-01", 100000); return e },
	} {
		if f() == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	for _, p := range []string{"", "2026", "26-01", "2026-1", "abcd-ef", "2026-00"} {
		if _, err := NextPeriod(p, 1); err == nil {
			t.Errorf("NextPeriod(%q) should fail", p)
		}
	}
	if p, _ := NextPeriod("2025-12", 1); p != "2026-01" {
		t.Fatal("year rollover")
	}
	if p, _ := NextPeriod("2026-01", -1); p != "2025-12" {
		t.Fatal("negative rollover")
	}
	if _, err := NextPeriod("0000-01", -5); err == nil {
		t.Fatal("out of range")
	}
	if _, err := LoanBalance([]Installment{{Period: "2026-01", Amount: M(1<<62, "NGN")}, {Period: "2026-02", Amount: M(1<<62, "NGN")}, {Period: "2026-03", Amount: M(1<<62, "NGN")}}, "NGN", "2026-01"); err == nil {
		t.Fatal("balance overflow")
	}
}

func TestCanApprove(t *testing.T) {
	cases := []struct {
		c, a string
		ok   bool
	}{
		{"u1", "u2", true},
		{"u1", "u1", false},
		{" U1 ", "u1", false},
		{"", "u1", false},
		{"u1", "  ", false},
	}
	for _, c := range cases {
		err := CanApprove(c.c, c.a)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrSelfApproval)) {
			t.Errorf("%q/%q: %v", c.c, c.a, err)
		}
	}
}

func slipFor(t *testing.T, e *Engine, id, country, cur string, basic int64, mut func(*PayInput)) *Payslip {
	t.Helper()
	y := 2026
	if country != "NG" {
		y = 2025
	}
	in := month(country, cur, y, 1, basic)
	in.Employee.ID, in.Employee.Name = id, "Name "+id
	if mut != nil {
		mut(in)
	}
	return mustCalc(t, e, in)
}

func TestAggregateRunPerCurrency(t *testing.T) {
	e := testEngine(t)
	slips := []*Payslip{
		slipFor(t, e, "1", "NG", "NGN", 50000000, nil),
		slipFor(t, e, "2", "NG", "NGN", 10000000, nil),
		slipFor(t, e, "3", "GH", "GHS", 500000, nil),
		nil,
	}
	tot, err := AggregateRun(slips)
	if err != nil {
		t.Fatal(err)
	}
	if len(tot) != 2 || tot[0].Currency != "GHS" || tot[1].Currency != "NGN" {
		t.Fatalf("%+v", tot)
	}
	ngn := tot[1]
	if ngn.Employees != 2 || ngn.Gross != 60000000 {
		t.Fatalf("ngn %+v", ngn)
	}
	if ngn.Net+ngn.TotalDeductions != ngn.Gross {
		t.Fatal("aggregate invariant")
	}
	if ngn.Net != slips[0].Totals.Net.Minor+slips[1].Totals.Net.Minor {
		t.Fatal("net sum")
	}
	if tot[0].Employees != 1 || tot[0].Gross != 500000 {
		t.Fatalf("ghs %+v", tot[0])
	}
	// overflow
	big := &Payslip{Currency: "NGN"}
	big.Totals.Gross = M(1<<62, "NGN")
	if _, err := AggregateRun([]*Payslip{big, big, big}); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow: %v", err)
	}
}

func TestCompareRuns(t *testing.T) {
	e := testEngine(t)
	loan := func(period string) func(*PayInput) {
		return func(in *PayInput) {
			in.Loans = []Loan{{ID: "L1", Label: "Advance", Schedule: []Installment{{Period: period, Amount: M(500000, "NGN")}}}}
		}
	}
	prev := []*Payslip{
		slipFor(t, e, "A", "NG", "NGN", 50000000, nil),             // unchanged
		slipFor(t, e, "B", "NG", "NGN", 40000000, nil),             // raise
		slipFor(t, e, "C", "NG", "NGN", 30000000, nil),             // leaver
		slipFor(t, e, "D", "NG", "NGN", 20000000, nil),             // gets bonus
		slipFor(t, e, "F", "NG", "NGN", 20000000, loan("2026-01")), // loan ends
		slipFor(t, e, "G", "NG", "NGN", 25000000, nil),             // prorated this month
		slipFor(t, e, "H", "GH", "GHS", 300000, nil),
	}
	curr := []*Payslip{
		slipFor(t, e, "A", "NG", "NGN", 50000000, nil),
		slipFor(t, e, "B", "NG", "NGN", 45000000, nil),
		slipFor(t, e, "D", "NG", "NGN", 20000000, func(in *PayInput) {
			in.Bonuses = []Earning{{Code: "XMAS", Label: "Christmas bonus", Amount: M(5000000, "NGN"), Taxable: true}}
		}),
		slipFor(t, e, "E", "NG", "NGN", 35000000, nil), // joiner
		slipFor(t, e, "F", "NG", "NGN", 20000000, nil),
		slipFor(t, e, "G", "NG", "NGN", 25000000, func(in *PayInput) { in.LeaveDate = d(2026, 1, 15) }),
		slipFor(t, e, "H", "GH", "GHS", 300000, nil),
	}
	v, err := CompareRuns(prev, curr)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Joiners) != 1 || v.Joiners[0].EmployeeID != "E" {
		t.Fatalf("joiners %+v", v.Joiners)
	}
	if len(v.Leavers) != 1 || v.Leavers[0].EmployeeID != "C" {
		t.Fatalf("leavers %+v", v.Leavers)
	}
	byID := map[string]EmployeeChange{}
	for _, c := range v.Changes {
		byID[c.EmployeeID] = c
	}
	if _, ok := byID["A"]; ok {
		t.Fatal("unchanged employee must not appear")
	}
	if _, ok := byID["H"]; ok {
		t.Fatal("unchanged GH employee must not appear")
	}
	b := byID["B"]
	if b.DeltaGross != 5000000 || !hasReason(b, "Basic salary changed 400,000.00 -> 450,000.00") {
		t.Fatalf("B %+v", b)
	}
	if b.DeltaNet != b.CurrNet-b.PrevNet || b.DeltaNet <= 0 {
		t.Fatalf("B net delta %+v", b)
	}
	if !hasReason(byID["D"], "added Christmas bonus (50,000.00)") {
		t.Fatalf("D %+v", byID["D"])
	}
	if !hasReason(byID["F"], "removed Advance (5,000.00)") {
		t.Fatalf("F %+v", byID["F"])
	}
	if !hasReason(byID["G"], "proration changed: days worked 31/31 -> 15/31") {
		t.Fatalf("G %+v", byID["G"])
	}
	// per-currency totals
	if len(v.Totals) != 2 || v.Totals[0].Currency != "GHS" || v.Totals[1].Currency != "NGN" {
		t.Fatalf("totals %+v", v.Totals)
	}
	ngn := v.Totals[1]
	if ngn.PrevEmployees != 6 || ngn.CurrEmployees != 6 || ngn.DeltaNet != ngn.CurrNet-ngn.PrevNet || ngn.DeltaGross != ngn.CurrGross-ngn.PrevGross {
		t.Fatalf("ngn totals %+v", ngn)
	}
	if v.Totals[0].DeltaNet != 0 || v.Totals[0].DeltaEmployerCost != 0 {
		t.Fatalf("ghs totals %+v", v.Totals[0])
	}
	// sorted by employee id
	for i := 1; i < len(v.Changes); i++ {
		if v.Changes[i-1].EmployeeID > v.Changes[i].EmployeeID {
			t.Fatal("changes not sorted")
		}
	}
}

func hasReason(c EmployeeChange, sub string) bool {
	for _, r := range c.Reasons {
		if strings.Contains(r, sub) {
			return true
		}
	}
	return false
}

func TestCompareRunsCurrencyAndRulesChange(t *testing.T) {
	e := testEngine(t)
	prev := []*Payslip{slipFor(t, e, "A", "NG", "NGN", 50000000, func(in *PayInput) {
		in.PeriodStart, in.PeriodEnd = d(2025, 12, 1), d(2025, 12, 31)
	})}
	curr := []*Payslip{slipFor(t, e, "A", "NG", "NGN", 50000000, nil)}
	v, err := CompareRuns(prev, curr)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Changes) != 1 || !hasReason(v.Changes[0], "statutory rules changed ng-2020-mock -> ng-2026-mock") {
		t.Fatalf("%+v", v.Changes)
	}
	// currency change: reasons, no deltas
	p2 := &Payslip{Employee: EmployeeRef{ID: "Z"}, Currency: "NGN"}
	c2 := &Payslip{Employee: EmployeeRef{ID: "Z"}, Currency: "USD"}
	v, _ = CompareRuns([]*Payslip{p2}, []*Payslip{c2})
	if len(v.Changes) != 1 || !hasReason(v.Changes[0], "pay currency changed NGN -> USD") || v.Changes[0].DeltaNet != 0 {
		t.Fatalf("%+v", v.Changes)
	}
	// empty runs
	v, err = CompareRuns(nil, nil)
	if err != nil || len(v.Joiners) != 0 || len(v.Totals) != 0 {
		t.Fatalf("empty %+v %v", v, err)
	}
	// overflow in totals deltas
	hi := &Payslip{Employee: EmployeeRef{ID: "H"}, Currency: "NGN"}
	hi.Totals.Gross = M(1<<62, "NGN")
	lo := &Payslip{Employee: EmployeeRef{ID: "L"}, Currency: "NGN"}
	lo.Totals.Net = M(-(1 << 62), "NGN")
	if _, err := CompareRuns([]*Payslip{lo, lo}, []*Payslip{hi, hi, hi}); err == nil {
		t.Fatal("expected overflow")
	}
	if _, err := subInt64(1, -1<<63); err == nil {
		t.Fatal("subInt64 minint")
	}
}
