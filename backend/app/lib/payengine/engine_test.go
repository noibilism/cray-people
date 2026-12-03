package payengine

import (
	"errors"
	"math/rand"
	"strings"
	"testing"
	"time"
)

type want struct {
	gross, taxable, paye, ee, er, net, cost int64
}

func (w want) check(t *testing.T, s *Payslip) {
	t.Helper()
	got := want{s.Totals.Gross.Minor, s.Totals.TaxableIncome.Minor, s.Totals.PAYE.Minor,
		s.Totals.EmployeeContributions.Minor, s.Totals.EmployerContributions.Minor, s.Totals.Net.Minor, s.Totals.EmployerCost.Minor}
	if got != w {
		t.Errorf("totals\n got  %+v\n want %+v", got, w)
	}
	checkInvariants(t, s)
}

// Expected values are computed by hand from the rule tables (see README
// worked examples) and cross-checked with an independent reference script.
func TestCountryTables(t *testing.T) {
	e := testEngine(t)
	cases := []struct {
		name string
		in   *PayInput
		want want
	}{
		// ---- Nigeria, 2020 table (CRA) ----
		// N100,000 basic only: pension 8% = 8,000; NHF 2.5% = 2,500.
		// annual gross 1,200,000; CRA = max(200,000, 12,000) + 240,000 = 440,000;
		// taxable = 1,200,000 - 126,000 - 440,000 = 634,000
		// tax = 21,000 + 33,000 + 34,000*15% = 59,100 ; /12 = 4,925.
		{"NG-2020 100k basic", month("NG", "NGN", 2025, 12, 10000000),
			want{10000000, 8950000, 492500, 1050000, 1200000, 8457500, 11200000}},
		// N800,000 (500k basic + 200k housing + 100k transport): tax 1,366,880/yr = 113,906.67 -> 113,907.
		{"NG-2020 800k", month("NG", "NGN", 2025, 12, 50000000, tx("H", 20000000, "NGN", true, true), tx("T", 10000000, "NGN", true, true)),
			want{80000000, 72350000, 11390667, 7650000, 9600000, 60959333, 89600000}},
		// N470,000 with a non-taxable, non-pensionable N20,000 reimbursement-style allowance.
		{"NG-2020 high earner", month("NG", "NGN", 2025, 12, 300000000, tx("H", 100000000, "NGN", true, true), tx("T", 50000000, "NGN", true, true), tx("R", 20000000, "NGN", false, false)),
			want{470000000, 406500000, 73146667, 43500000, 54400000, 353353333, 524400000}},
		// N25,000 basic: tiny tax in the first band (49.58).
		{"NG-2020 low earner", month("NG", "NGN", 2025, 12, 2500000),
			want{2500000, 2237500, 4958, 262500, 300000, 2232542, 2800000}},
		// ---- Nigeria, 2026 table (no CRA, 0% to 800k) ----
		{"NG-2026 100k basic", month("NG", "NGN", 2026, 1, 10000000),
			want{10000000, 8950000, 342500, 1050000, 1200000, 8607500, 11200000}},
		{"NG-2026 800k", month("NG", "NGN", 2026, 1, 50000000, tx("H", 20000000, "NGN", true, true), tx("T", 10000000, "NGN", true, true)),
			want{80000000, 72350000, 11273000, 7650000, 9600000, 61077000, 89600000}},
		{"NG-2026 high earner", month("NG", "NGN", 2026, 1, 300000000, tx("H", 100000000, "NGN", true, true), tx("T", 50000000, "NGN", true, true), tx("R", 20000000, "NGN", false, false)),
			want{470000000, 406500000, 84578333, 43500000, 54400000, 341921667, 524400000}},
		// ---- Ghana ----
		// GHS 2,000: SSNIT 5.5% = 110; taxable 1,890; annual 22,680:
		// 5,880@0 + 1,320@5% (66) + 1,560@10% (156) + 13,920@17.5% (2,436) = 2,658 -> 221.50.
		{"GH 2k", month("GH", "GHS", 2025, 3, 200000),
			want{200000, 189000, 22150, 11000, 26000, 166850, 226000}},
		{"GH 5k", month("GH", "GHS", 2025, 3, 500000),
			want{500000, 472500, 77975, 27500, 65000, 394525, 565000}},
		{"GH 6k (500 taxable housing)", month("GH", "GHS", 2025, 3, 500000, tx("H", 100000, "GHS", true, false)),
			want{600000, 572500, 102975, 27500, 65000, 469525, 665000}},
		{"GH 60k", month("GH", "GHS", 2025, 3, 5000000, tx("H", 1000000, "GHS", true, false)),
			want{6000000, 5725000, 1612033, 275000, 650000, 4112967, 6650000}},
		// ---- Kenya ----
		// KES 100,000: NSSF 480+3,840 = 4,320; SHIF 2,750; AHL 1,500; taxable 91,430;
		// PAYE 22,212.35 - 2,400 relief = 19,812.35.
		{"KE 30k", month("KE", "KES", 2025, 6, 3000000),
			want{3000000, 2692500, 73125, 307500, 225000, 2619375, 3225000}},
		{"KE 100k", month("KE", "KES", 2025, 6, 10000000),
			want{10000000, 9143000, 1981235, 857000, 582000, 7161765, 10582000}},
		{"KE 700k", month("KE", "KES", 2025, 6, 60000000, tx("H", 10000000, "KES", true, false)),
			want{70000000, 66593000, 19631060, 3407000, 1482000, 46961940, 71482000}},
		// ---- Canada ----
		{"CA 3k", month("CA", "CAD", 2025, 6, 300000),
			want{300000, 300000, 21684, 21035, 23015, 257281, 323015}},
		{"CA 6k", month("CA", "CAD", 2025, 6, 600000),
			want{600000, 600000, 70117, 42830, 46444, 487053, 646444}},
		{"CA 25k", month("CA", "CAD", 2025, 6, 2000000, tx("B", 500000, "CAD", true, false)),
			want{2500000, 2500000, 590122, 45897, 49511, 1863981, 2549511}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := mustCalc(t, e, c.in)
			c.want.check(t, s)
			if !s.Mock || !strings.Contains(s.RulesLabel, "MOCK") {
				t.Error("payslip must carry MOCK metadata")
			}
		})
	}
}

func TestLineBreakdownNG(t *testing.T) {
	e := testEngine(t)
	s := mustCalc(t, e, month("NG", "NGN", 2025, 12, 50000000, tx("H", 20000000, "NGN", true, true), tx("T", 10000000, "NGN", true, true)))
	exp := map[string]int64{"BASIC": 50000000, "ALW:H": 20000000, "ALW:T": 10000000,
		"PENSION_EE": 6400000, "PENSION_ER": 8000000, "NHF": 1250000, "NSITF": 800000, "ITF": 800000, "PAYE": 11390667}
	if len(s.Lines) != len(exp) {
		t.Fatalf("lines: %d", len(s.Lines))
	}
	for code, v := range exp {
		if got, ok := s.LineAmount(code); !ok || got.Minor != v {
			t.Errorf("%s: got %v want %d", code, got, v)
		}
	}
	if _, ok := s.LineAmount("NOPE"); ok {
		t.Fatal("unexpected line")
	}
	if s.RulesVersion != "ng-2020-mock" || s.Country != "NG" || s.PayGroup != "monthly" {
		t.Fatalf("metadata %+v", s)
	}
}

func TestKenyaNSSFTiersAndSHIFMinimum(t *testing.T) {
	e := testEngine(t)
	// KES 5,000: below the tier I limit; SHIF 2.75% = 137.50 < 300 minimum.
	s := mustCalc(t, e, month("KE", "KES", 2025, 6, 500000))
	for code, v := range map[string]int64{"NSSF_T1_EE": 30000, "NSSF_T2_EE": 0, "SHIF": 30000, "AHL_EE": 7500} {
		if got, _ := s.LineAmount(code); got.Minor != v {
			t.Errorf("%s got %d want %d", code, got.Minor, v)
		}
	}
	// KES 8,000 exactly: tier I 480, tier II 0.
	s = mustCalc(t, e, month("KE", "KES", 2025, 6, 800000))
	if got, _ := s.LineAmount("NSSF_T1_EE"); got.Minor != 48000 {
		t.Errorf("T1 at LEL got %d", got.Minor)
	}
	if got, _ := s.LineAmount("NSSF_T2_EE"); got.Minor != 0 {
		t.Errorf("T2 at LEL got %d", got.Minor)
	}
	// Personal relief wipes out PAYE for a low earner.
	if s.Totals.PAYE.Minor != 0 {
		t.Errorf("low earner PAYE %d", s.Totals.PAYE.Minor)
	}
}

func TestGhanaTiers(t *testing.T) {
	e := testEngine(t)
	s := mustCalc(t, e, month("GH", "GHS", 2025, 3, 1000000))
	for code, v := range map[string]int64{"SSNIT_T1_EE": 55000, "SSNIT_T1_ER": 80000, "SSNIT_T2_ER": 50000} {
		if got, _ := s.LineAmount(code); got.Minor != v {
			t.Errorf("%s got %d want %d", code, got.Minor, v)
		}
	}
}

func TestCanadaCaps(t *testing.T) {
	e := testEngine(t)
	// A very high earner pays no more than the per-period caps (annual cap / 12, half-up).
	s := mustCalc(t, e, month("CA", "CAD", 2025, 6, 50000000))
	cpp, _ := s.LineAmount("CPP_EE")
	cpp2, _ := s.LineAmount("CPP2_EE")
	ei, _ := s.LineAmount("EI_EE")
	// (7,130,000-350,000)/12 = 565,000 * 5.95% = 33,617.5 -> 33,618
	if cpp.Minor != 33618 {
		t.Errorf("cpp %d", cpp.Minor)
	}
	// 990,000/12 = 82,500 * 4% = 3,300
	if cpp2.Minor != 3300 {
		t.Errorf("cpp2 %d", cpp2.Minor)
	}
	// 6,570,000/12 = 547,500 * 1.64% = 8,979
	if ei.Minor != 8979 {
		t.Errorf("ei %d", ei.Minor)
	}
	checkInvariants(t, s)
}

func TestProrationJoinerAndLeaver(t *testing.T) {
	e := testEngine(t)
	// Joiner on 16 Jan 2026: 16 of 31 days. basic 500,000 -> 258,064.52, housing 200,000 -> 103,225.81.
	in := month("NG", "NGN", 2026, 1, 50000000, tx("H", 20000000, "NGN", true, true))
	in.JoinDate = d(2026, 1, 16)
	s := mustCalc(t, e, in)
	if s.Proration != (Proration{31, 16}) {
		t.Fatalf("proration %+v", s.Proration)
	}
	if b, _ := s.LineAmount("BASIC"); b.Minor != 25806452 {
		t.Errorf("basic %d", b.Minor)
	}
	if h, _ := s.LineAmount("ALW:H"); h.Minor != 10322581 {
		t.Errorf("housing %d", h.Minor)
	}
	want{36129033, 32593549, 4116839, 3535484, 4335483, 28476710, 40464516}.check(t, s)
	if !containsWarning(s, "prorated: 16 of 31") {
		t.Errorf("warnings %v", s.Warnings)
	}

	// Leaver, last day 10 Feb 2025 (28-day month): 10/28 of KES 100,000.
	in = month("KE", "KES", 2025, 2, 10000000)
	in.LeaveDate = d(2025, 2, 10)
	s = mustCalc(t, e, in)
	if s.Proration != (Proration{28, 10}) {
		t.Fatalf("proration %+v", s.Proration)
	}
	want{3571429, 3205358, 201340, 366071, 267857, 3004018, 3839286}.check(t, s)

	// Joiner and leaver in the same month.
	in = month("GH", "GHS", 2025, 3, 310000)
	in.JoinDate, in.LeaveDate = d(2025, 3, 11), d(2025, 3, 20)
	s = mustCalc(t, e, in)
	if s.Proration.DaysWorked != 10 {
		t.Fatalf("days %d", s.Proration.DaysWorked)
	}
	if b, _ := s.LineAmount("BASIC"); b.Minor != 100000 {
		t.Errorf("basic %d", b.Minor)
	}
	// Joined before the period / leaves after: no proration, no warning.
	in = month("GH", "GHS", 2025, 3, 310000)
	in.JoinDate, in.LeaveDate = d(2020, 1, 1), d(2030, 1, 1)
	s = mustCalc(t, e, in)
	if s.Proration.DaysWorked != 31 || len(s.Warnings) != 0 {
		t.Fatalf("unexpected proration %+v %v", s.Proration, s.Warnings)
	}
	// NoProrate allowance is paid in full.
	in = month("GH", "GHS", 2025, 3, 310000, Allowance{Code: "ONE", Amount: M(5000, "GHS"), Taxable: true, NoProrate: true})
	in.JoinDate = d(2025, 3, 16)
	s = mustCalc(t, e, in)
	if a, _ := s.LineAmount("ALW:ONE"); a.Minor != 5000 {
		t.Errorf("no-prorate allowance %d", a.Minor)
	}
	// Not employed during the period.
	in = month("GH", "GHS", 2025, 3, 310000)
	in.JoinDate = d(2025, 4, 1)
	if _, err := e.Calculate(in); !errors.Is(err, ErrNotEmployedInPeriod) {
		t.Errorf("joiner after period: %v", err)
	}
	in = month("GH", "GHS", 2025, 3, 310000)
	in.LeaveDate = d(2025, 2, 28)
	if _, err := e.Calculate(in); !errors.Is(err, ErrNotEmployedInPeriod) {
		t.Errorf("leaver before period: %v", err)
	}
}

func containsWarning(s *Payslip, sub string) bool {
	for _, w := range s.Warnings {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}

func TestBonusesAndOneOffs(t *testing.T) {
	e := testEngine(t)
	in := month("GH", "GHS", 2025, 3, 500000)
	in.Bonuses = []Earning{{Code: "Q1", Label: "Q1 bonus", Amount: M(200000, "GHS"), Taxable: true}}
	in.OneOffAdds = []Earning{{Code: "REIMB", Amount: M(10000, "GHS")}} // non-taxable reimbursement
	s := mustCalc(t, e, in)
	// SSNIT stays on basic only; taxable = 7,000 - 275; gross includes the reimbursement.
	if s.Totals.Gross.Minor != 710000 || s.Totals.TaxableIncome.Minor != 672500 {
		t.Fatalf("gross %d taxable %d", s.Totals.Gross.Minor, s.Totals.TaxableIncome.Minor)
	}
	if s.Totals.PAYE.Minor != 127975 {
		t.Fatalf("paye %d", s.Totals.PAYE.Minor)
	}
	if b, _ := s.LineAmount("BON:Q1"); b.Minor != 200000 {
		t.Fatal("bonus line")
	}
	for _, l := range s.Lines {
		if l.Code == "ADD:REIMB" && l.Label != "REIMB" {
			t.Fatalf("label default %q", l.Label)
		}
	}
	checkInvariants(t, s)

	// A pensionable bonus raises the pension base.
	in = month("NG", "NGN", 2026, 1, 10000000)
	in.Bonuses = []Earning{{Code: "B", Amount: M(5000000, "NGN"), Taxable: true, Pensionable: true}}
	s = mustCalc(t, e, in)
	if p, _ := s.LineAmount("PENSION_EE"); p.Minor != 1200000 { // 8% of 150,000
		t.Fatalf("pension %d", p.Minor)
	}
}

func TestPensionOverrideSkipAndExempt(t *testing.T) {
	e := testEngine(t)
	ten, hund := int64(1000), int64(700)
	in := month("NG", "NGN", 2026, 1, 10000000)
	in.Pension = PensionProfile{EmployeeRateBp: &ten}
	s := mustCalc(t, e, in)
	if p, _ := s.LineAmount("PENSION_EE"); p.Minor != 1000000 {
		t.Fatalf("override pension %d", p.Minor)
	}
	// Below the statutory minimum rate is rejected.
	in.Pension = PensionProfile{EmployeeRateBp: &hund}
	if _, err := e.Calculate(in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("below minimum: %v", err)
	}
	over := int64(10001)
	in.Pension = PensionProfile{EmployerRateBp: &over}
	if _, err := e.Calculate(in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("above 100%%: %v", err)
	}
	// Skip NHF (employee not enrolled) and NSITF.
	in = month("NG", "NGN", 2026, 1, 10000000)
	in.SkipContributions = []string{"NHF", "NSITF"}
	s = mustCalc(t, e, in)
	if _, ok := s.LineAmount("NHF"); ok {
		t.Fatal("NHF should be skipped")
	}
	if _, ok := s.LineAmount("NSITF"); ok {
		t.Fatal("NSITF should be skipped")
	}
	checkInvariants(t, s)
	// Tax exempt.
	in = month("NG", "NGN", 2026, 1, 50000000)
	in.Tax.Exempt = true
	s = mustCalc(t, e, in)
	if s.Totals.PAYE.Minor != 0 {
		t.Fatalf("exempt PAYE %d", s.Totals.PAYE.Minor)
	}
}

func TestRentReliefNG2026(t *testing.T) {
	e := testEngine(t)
	base := func() *PayInput {
		return month("NG", "NGN", 2026, 1, 50000000, tx("H", 20000000, "NGN", true, true), tx("T", 10000000, "NGN", true, true))
	}
	// 20% of N2,400,000 rent = N480,000, under the N500,000 cap: tax falls by 480,000*21%/12 -> 10,553,000.
	in := base()
	in.Tax.RentAnnual = M(240000000, "NGN")
	if s := mustCalc(t, e, in); s.Totals.PAYE.Minor != 10553000 {
		t.Fatalf("rent relief paye %d", s.Totals.PAYE.Minor)
	}
	// Rent of N10m is capped at N500,000 relief.
	in = base()
	in.Tax.RentAnnual = M(1000000000, "NGN")
	capped := mustCalc(t, e, in).Totals.PAYE.Minor
	in.Tax.RentAnnual = M(2500000000, "NGN")
	if again := mustCalc(t, e, in).Totals.PAYE.Minor; again != capped {
		t.Fatalf("cap not applied: %d vs %d", capped, again)
	}
	// 2020 rules have no rent relief.
	in = month("NG", "NGN", 2025, 6, 50000000)
	noRent := mustCalc(t, e, in).Totals.PAYE.Minor
	in.Tax.RentAnnual = M(240000000, "NGN")
	if got := mustCalc(t, e, in).Totals.PAYE.Minor; got != noRent {
		t.Fatalf("2020 table must ignore rent: %d vs %d", got, noRent)
	}
}

func TestLoansAndDeductions(t *testing.T) {
	e := testEngine(t)
	sched, err := BuildLoanSchedule(M(30000000, "NGN"), 3, "2026-01", 0)
	if err != nil {
		t.Fatal(err)
	}
	in := month("NG", "NGN", 2026, 2, 50000000)
	in.Loans = []Loan{{ID: "L1", Label: "Salary advance", Schedule: sched}}
	in.OneOffDeductions = []Deduction{{Code: "UNION", Label: "Union dues", Amount: M(100000, "NGN")}}
	s := mustCalc(t, e, in)
	if l, _ := s.LineAmount("LOAN:L1"); l.Minor != 10000000 {
		t.Fatalf("loan %d", l.Minor)
	}
	if s.Totals.LoanRepayments.Minor != 10000000 || s.Totals.OtherDeductions.Minor != 100000 {
		t.Fatalf("totals %+v", s.Totals)
	}
	// 2026-02: gross 500,000 -> pension 40,000, NHF 12,500; PAYE below.
	checkInvariants(t, s)
	// A month with no installment has no loan line.
	in.PeriodStart, in.PeriodEnd = d(2026, 6, 1), d(2026, 6, 30)
	s = mustCalc(t, e, in)
	if _, ok := s.LineAmount("LOAN:L1"); ok {
		t.Fatal("no installment due")
	}
	// Pre-tax deductions reduce taxable income.
	in = month("NG", "NGN", 2026, 2, 50000000)
	plain := mustCalc(t, e, in)
	in.OneOffDeductions = []Deduction{{Code: "AVC", Amount: M(5000000, "NGN"), PreTax: true}}
	pre := mustCalc(t, e, in)
	if pre.Totals.TaxableIncome.Minor != plain.Totals.TaxableIncome.Minor-5000000 {
		t.Fatalf("pre-tax taxable %d vs %d", pre.Totals.TaxableIncome.Minor, plain.Totals.TaxableIncome.Minor)
	}
	if pre.Totals.PAYE.Minor >= plain.Totals.PAYE.Minor {
		t.Fatal("pre-tax deduction should lower PAYE")
	}
	if pre.Totals.OtherDeductions.Minor != 5000000 {
		t.Fatalf("other deductions %d", pre.Totals.OtherDeductions.Minor)
	}
	checkInvariants(t, pre)
	// A pre-tax deduction larger than taxable pay is capped.
	in.OneOffDeductions = []Deduction{{Code: "AVC", Amount: M(900000000, "NGN"), PreTax: true}}
	capped := mustCalc(t, e, in)
	if capped.Totals.TaxableIncome.Minor != 0 || !containsWarning(capped, "pre-tax deduction AVC reduced") {
		t.Fatalf("capped pretax: %+v %v", capped.Totals, capped.Warnings)
	}
	checkInvariants(t, capped)
}

func TestNegativeNetFloor(t *testing.T) {
	e := testEngine(t)
	build := func() *PayInput {
		in := month("GH", "GHS", 2025, 3, 100000) // GHS 1,000
		in.Loans = []Loan{{ID: "BIG", Schedule: []Installment{{Period: "2025-03", Amount: M(500000, "GHS")}}}}
		in.OneOffDeductions = []Deduction{{Code: "FINE", Amount: M(10000, "GHS")}}
		return in
	}
	s := mustCalc(t, e, build())
	// net before loans: 1,000 - 55 SSNIT - 56.13 PAYE = 888.87: loan capped there, fine deferred in full.
	if l, _ := s.LineAmount("LOAN:BIG"); l.Minor != 88887 {
		t.Fatalf("loan capped to %d", l.Minor)
	}
	if f, _ := s.LineAmount("DED:FINE"); f.Minor != 0 {
		t.Fatalf("fine %d", f.Minor)
	}
	if s.Totals.Net.Minor != 0 {
		t.Fatalf("net %d", s.Totals.Net.Minor)
	}
	if !containsWarning(s, "LOAN:BIG") || !containsWarning(s, "DED:FINE") {
		t.Fatalf("expected deferral warnings, got %v", s.Warnings)
	}
	checkInvariants(t, s)
	// With the explicit flag the full amounts are taken and net goes negative.
	in := build()
	in.AllowNegativeNet = true
	s = mustCalc(t, e, in)
	if s.Totals.Net.Minor >= 0 {
		t.Fatalf("expected negative net, got %d", s.Totals.Net.Minor)
	}
	if s.Totals.Net.Minor != 100000-5500-5613-500000-10000 {
		t.Fatalf("net %d", s.Totals.Net.Minor)
	}
	// Statutory deductions alone exceeding gross is an error unless allowed.
	e2 := &Engine{Rules: mustBook(t, RuleSet{Country: "XX", Currency: "XXX", Version: "v", EffectiveFrom: "2020-01-01",
		Tax: TaxRules{Bands: []Band{{RateBp: 0}}},
		Contributions: []ContributionRule{{Code: "OUCH", Party: PartyEmployee, Base: BaseGross, RateBp: 10000, Category: "levy"},
			{Code: "OUCH2", Party: PartyEmployee, Base: BaseGross, RateBp: 5000, Category: "levy"}}})}
	in = &PayInput{Employee: EmployeeRef{ID: "E"}, Country: "XX", Currency: "XXX", PeriodStart: d(2025, 1, 1), PeriodEnd: d(2025, 1, 31), Basic: M(1000, "XXX")}
	if _, err := e2.Calculate(in); !errors.Is(err, ErrNegativeNet) {
		t.Fatalf("want ErrNegativeNet, got %v", err)
	}
	in.AllowNegativeNet = true
	if s, err := e2.Calculate(in); err != nil || s.Totals.Net.Minor != -500 {
		t.Fatalf("allowed negative: %v %v", s, err)
	}
}

func mustBook(t testing.TB, sets ...RuleSet) *RuleBook {
	t.Helper()
	rb, err := NewRuleBook(sets)
	if err != nil {
		t.Fatal(err)
	}
	return rb
}

func TestInputValidation(t *testing.T) {
	e := testEngine(t)
	ok := func() *PayInput { return month("NG", "NGN", 2026, 1, 10000000) }
	bad := map[string]func(*PayInput){
		"no employee id":   func(in *PayInput) { in.Employee.ID = " " },
		"bad currency":     func(in *PayInput) { in.Currency = "ngn" },
		"zero period":      func(in *PayInput) { in.PeriodStart = time.Time{} },
		"end before start": func(in *PayInput) { in.PeriodEnd = in.PeriodStart.AddDate(0, 0, -1) },
		"periods range":    func(in *PayInput) { in.PeriodsPerYear = 400 },
		"negative periods": func(in *PayInput) { in.PeriodsPerYear = -1 },
		"negative basic":   func(in *PayInput) { in.Basic = M(-1, "NGN") },
		"basic currency":   func(in *PayInput) { in.Basic = M(1, "GHS") },
		"allowance cur":    func(in *PayInput) { in.Allowances = []Allowance{{Code: "A", Amount: M(1, "USD")}} },
		"allowance neg":    func(in *PayInput) { in.Allowances = []Allowance{{Code: "A", Amount: M(-1, "NGN")}} },
		"allowance dup": func(in *PayInput) {
			in.Allowances = []Allowance{{Code: "A"}, {Code: "A"}}
			in.Allowances[0].Amount = M(1, "NGN")
			in.Allowances[1].Amount = M(1, "NGN")
		},
		"allowance nocode": func(in *PayInput) { in.Allowances = []Allowance{{Amount: M(1, "NGN")}} },
		"bonus cur":        func(in *PayInput) { in.Bonuses = []Earning{{Code: "B", Amount: M(1, "USD")}} },
		"bonus dup": func(in *PayInput) {
			in.Bonuses = []Earning{{Code: "B", Amount: M(1, "NGN")}, {Code: "B", Amount: M(1, "NGN")}}
		},
		"add neg":       func(in *PayInput) { in.OneOffAdds = []Earning{{Code: "B", Amount: M(-5, "NGN")}} },
		"deduction cur": func(in *PayInput) { in.OneOffDeductions = []Deduction{{Code: "D", Amount: M(1, "USD")}} },
		"loan cur": func(in *PayInput) {
			in.Loans = []Loan{{ID: "L", Schedule: []Installment{{Period: "2026-01", Amount: M(1, "USD")}}}}
		},
		"loan dup":      func(in *PayInput) { in.Loans = []Loan{{ID: "L"}, {ID: "L"}} },
		"rent cur":      func(in *PayInput) { in.Tax.RentAnnual = M(1, "USD") },
		"rent negative": func(in *PayInput) { in.Tax.RentAnnual = M(-1, "NGN") },
	}
	for name, mut := range bad {
		in := ok()
		mut(in)
		_, err := e.Calculate(in)
		if err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	// rules currency vs pay currency (no FX)
	in := ok()
	in.Currency, in.Basic = "USD", M(100, "USD")
	if _, err := e.Calculate(in); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("NG employee paid in USD: %v", err)
	}
	// unknown country
	in = ok()
	in.Country = "ZA"
	if _, err := e.Calculate(in); !errors.Is(err, ErrNoRules) {
		t.Fatalf("unknown country: %v", err)
	}
	// nil engine / rules
	var nilEngine *Engine
	if _, err := nilEngine.Calculate(ok()); err == nil {
		t.Fatal("nil engine")
	}
	if _, err := (&Engine{}).Calculate(ok()); err == nil {
		t.Fatal("empty engine")
	}
	// overflow on absurd inputs
	in = ok()
	in.Basic = M(1<<62, "NGN")
	in.Allowances = []Allowance{{Code: "A", Amount: M(1<<62, "NGN"), Taxable: true}, {Code: "B", Amount: M(1<<62, "NGN")}}
	if _, err := e.Calculate(in); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow: %v", err)
	}
}

func TestPeriodsPerYearBiweekly(t *testing.T) {
	e := testEngine(t)
	// Canada bi-weekly (26 periods). CAD 2,000 gross per period: annualised 52,000 -> 15% bands only.
	in := month("CA", "CAD", 2025, 6, 200000)
	in.PeriodStart, in.PeriodEnd = d(2025, 6, 1), d(2025, 6, 14)
	in.PeriodsPerYear = 26
	s := mustCalc(t, e, in)
	// CPP: floor 350,000/26 = 13,462; base 186,538 * 5.95% = 11,099.
	if got, _ := s.LineAmount("CPP_EE"); got.Minor != 11099 {
		t.Fatalf("cpp %d", got.Minor)
	}
	// EI: 200,000 * 1.64% = 3,280 (cap 6,570,000/26 = 252,692 not reached).
	if got, _ := s.LineAmount("EI_EE"); got.Minor != 3280 {
		t.Fatalf("ei %d", got.Minor)
	}
	if s.Proration.DaysInPeriod != 14 {
		t.Fatalf("days %d", s.Proration.DaysInPeriod)
	}
	checkInvariants(t, s)
}

func TestRoundingModeAffectsOnlyTies(t *testing.T) {
	rb, _ := DefaultRules()
	up := &Engine{Rules: rb, Rounding: HalfUp}
	ev := &Engine{Rules: rb, Rounding: HalfEven}
	// NG NHF is 2.5% of basic: N1.00 basic -> 2.5 kobo, a true tie. Half-up gives 3, half-even gives 2.
	a := mustCalc(t, up, month("NG", "NGN", 2026, 6, 100))
	b := mustCalc(t, ev, month("NG", "NGN", 2026, 6, 100))
	ahlA, _ := a.LineAmount("NHF")
	ahlB, _ := b.LineAmount("NHF")
	if ahlA.Minor != 3 || ahlB.Minor != 2 {
		t.Fatalf("nhf half-up %d, half-even %d", ahlA.Minor, ahlB.Minor)
	}
	checkInvariants(t, a)
	checkInvariants(t, b)
	// Down mode never exceeds HalfUp in any line.
	dn := &Engine{Rules: rb, Rounding: Down}
	c := mustCalc(t, dn, month("NG", "NGN", 2026, 6, 100))
	if x, _ := c.LineAmount("NHF"); x.Minor != 2 {
		t.Fatalf("down %d", x.Minor)
	}
}

func TestCalculateBatch(t *testing.T) {
	e := testEngine(t)
	good := *month("GH", "GHS", 2025, 3, 500000)
	badIn := *month("GH", "GHS", 2025, 3, 500000)
	badIn.Basic = M(-1, "GHS")
	slips, errs := e.CalculateBatch([]PayInput{good, badIn, good})
	if slips[0] == nil || errs[0] != nil || slips[1] != nil || errs[1] == nil || slips[2] == nil {
		t.Fatalf("batch %v %v", slips, errs)
	}
}

func TestStatutoryMonotonicity(t *testing.T) {
	// Higher pay never yields lower PAYE; net never decreases as basic rises.
	e := testEngine(t)
	for _, c := range []struct {
		country, cur string
		y            int
		m            time.Month
	}{
		{"NG", "NGN", 2025, 6}, {"NG", "NGN", 2026, 6}, {"GH", "GHS", 2025, 6}, {"KE", "KES", 2025, 6}, {"CA", "CAD", 2025, 6},
	} {
		var prevTax, prevNet int64 = -1, -1
		for basic := int64(0); basic <= 500000000; basic += 1234567 {
			s := mustCalc(t, e, month(c.country, c.cur, c.y, c.m, basic))
			if s.Totals.PAYE.Minor < prevTax {
				t.Fatalf("%s basic %d: PAYE decreased %d < %d", c.country, basic, s.Totals.PAYE.Minor, prevTax)
			}
			if s.Totals.Net.Minor < prevNet {
				t.Fatalf("%s basic %d: net decreased %d < %d", c.country, basic, s.Totals.Net.Minor, prevNet)
			}
			prevTax, prevNet = s.Totals.PAYE.Minor, s.Totals.Net.Minor
		}
	}
}

// randomInput builds a valid pseudo-random pay profile.
func randomInput(r *rand.Rand, i int) *PayInput {
	type ct struct {
		country, cur string
		y            int
	}
	cts := []ct{{"NG", "NGN", 2025}, {"NG", "NGN", 2026}, {"GH", "GHS", 2025}, {"KE", "KES", 2025}, {"CA", "CAD", 2025}}
	c := cts[r.Intn(len(cts))]
	m := time.Month(1 + r.Intn(12))
	in := month(c.country, c.cur, c.y, m, int64(r.Intn(500000000)))
	in.Employee.ID = "E" + string(rune('A'+i%26))
	for k := 0; k < r.Intn(4); k++ {
		in.Allowances = append(in.Allowances, Allowance{Code: "A" + string(rune('0'+k)), Amount: M(int64(r.Intn(100000000)), c.cur),
			Taxable: r.Intn(2) == 0, Pensionable: r.Intn(2) == 0, NoProrate: r.Intn(5) == 0})
	}
	if r.Intn(3) == 0 {
		in.Bonuses = []Earning{{Code: "B", Amount: M(int64(r.Intn(100000000)), c.cur), Taxable: true, Pensionable: r.Intn(2) == 0}}
	}
	if r.Intn(3) == 0 {
		in.OneOffDeductions = []Deduction{{Code: "D", Amount: M(int64(r.Intn(50000000)), c.cur), PreTax: r.Intn(2) == 0}}
	}
	if r.Intn(3) == 0 {
		key := periodKey(in.PeriodEnd)
		in.Loans = []Loan{{ID: "L", Schedule: []Installment{{Period: key, Amount: M(int64(r.Intn(200000000)), c.cur)}}}}
	}
	if r.Intn(4) == 0 {
		in.JoinDate = in.PeriodStart.AddDate(0, 0, r.Intn(20))
	}
	if r.Intn(4) == 0 {
		in.LeaveDate = in.PeriodEnd.AddDate(0, 0, -r.Intn(5))
	}
	if r.Intn(10) == 0 {
		in.Tax.RentAnnual = M(int64(r.Intn(900000000)), c.cur)
	}
	return in
}

func TestPropertiesRandomised(t *testing.T) {
	e := testEngine(t)
	r := rand.New(rand.NewSource(42))
	n := 4000
	if testing.Short() {
		n = 400
	}
	for i := 0; i < n; i++ {
		in := randomInput(r, i)
		s, err := e.Calculate(in)
		if err != nil {
			if errors.Is(err, ErrNotEmployedInPeriod) || errors.Is(err, ErrNegativeNet) {
				continue
			}
			t.Fatalf("case %d: %v", i, err)
		}
		checkInvariants(t, s)
		if s.Totals.Net.Minor < 0 {
			t.Fatalf("case %d: negative net %d without AllowNegativeNet", i, s.Totals.Net.Minor)
		}
		if s.Totals.PAYE.Minor < 0 || s.Totals.TaxableIncome.Minor < 0 {
			t.Fatalf("case %d: negative tax figures", i)
		}
	}
}

func FuzzEngine(f *testing.F) {
	f.Add(uint8(0), int64(50000000), int64(10000000), int64(5000000), uint8(31), int64(1000))
	f.Add(uint8(3), int64(0), int64(0), int64(0), uint8(1), int64(0))
	f.Add(uint8(2), int64(1<<62), int64(1<<62), int64(1<<62), uint8(10), int64(1<<40))
	e, err := DefaultEngine()
	if err != nil {
		f.Fatal(err)
	}
	countries := []struct{ c, cur string }{{"NG", "NGN"}, {"GH", "GHS"}, {"KE", "KES"}, {"CA", "CAD"}}
	f.Fuzz(func(t *testing.T, ci uint8, basic, allow, bonus int64, joinDay uint8, loan int64) {
		c := countries[int(ci)%len(countries)]
		in := month(c.c, c.cur, 2026, 1, basic, Allowance{Code: "A", Amount: M(allow, c.cur), Taxable: true, Pensionable: true})
		in.Bonuses = []Earning{{Code: "B", Amount: M(bonus, c.cur), Taxable: true}}
		in.Loans = []Loan{{ID: "L", Schedule: []Installment{{Period: "2026-01", Amount: M(loan, c.cur)}}}}
		in.JoinDate = d(2026, 1, 1+int(joinDay)%31)
		if c.c == "NG" {
			in.PeriodStart, in.PeriodEnd = d(2026, 1, 1), d(2026, 1, 31)
		} else {
			in.PeriodStart, in.PeriodEnd = d(2025, 1, 1), d(2025, 1, 31)
			in.JoinDate = d(2025, 1, 1+int(joinDay)%31)
			in.Loans[0].Schedule[0].Period = "2025-01"
		}
		s, err := e.Calculate(in) // must never panic
		if err != nil {
			return
		}
		checkInvariants(t, s)
		if s.Totals.Net.Minor < 0 {
			t.Fatalf("negative net %d", s.Totals.Net.Minor)
		}
	})
}

func benchInputs(n int) []PayInput {
	r := rand.New(rand.NewSource(7))
	out := make([]PayInput, 0, n)
	for len(out) < n {
		in := randomInput(r, len(out))
		in.JoinDate, in.LeaveDate = time.Time{}, time.Time{}
		out = append(out, *in)
	}
	return out
}

func BenchmarkCalculateSingle(b *testing.B) {
	e := testEngine(b)
	in := month("NG", "NGN", 2026, 1, 50000000, tx("H", 20000000, "NGN", true, true), tx("T", 10000000, "NGN", true, true))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := e.Calculate(in); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCalculate5000(b *testing.B) {
	e := testEngine(b)
	inputs := benchInputs(5000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, errs := e.CalculateBatch(inputs)
		for _, err := range errs {
			if err != nil && !errors.Is(err, ErrNegativeNet) {
				b.Fatal(err)
			}
		}
	}
}

func TestCalculate5000Under100ms(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("timing assertion skipped under -race / -short")
	}
	e := testEngine(t)
	inputs := benchInputs(5000)
	e.CalculateBatch(inputs[:100]) // warm up
	best := time.Hour
	for i := 0; i < 5; i++ {
		start := time.Now()
		e.CalculateBatch(inputs)
		if el := time.Since(start); el < best {
			best = el
		}
	}
	t.Logf("5000 payslips in %v", best)
	if best > 100*time.Millisecond {
		t.Fatalf("5000 payslips took %v (budget 100ms)", best)
	}
}
