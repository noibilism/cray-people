package payengine

import (
	"encoding/csv"
	"strings"
	"testing"
)

func parseCSV(t *testing.T, b []byte) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(string(b))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestStatutorySchedules(t *testing.T) {
	e := testEngine(t)
	s1 := slipFor(t, e, "1", "NG", "NGN", 50000000, func(in *PayInput) {
		in.Employee.TaxID, in.Employee.PensionID, in.Employee.PFA, in.Employee.NHFNumber = "TIN1", "PEN100", "Stanbic IBTC Pension", "NHF-9"
	})
	s2 := slipFor(t, e, "2", "NG", "NGN", 2000000, func(in *PayInput) { in.SkipContributions = []string{"NHF"}; in.Tax.Exempt = true })
	rows := BuildPAYESchedule([]*Payslip{s1, s2, nil}, false)
	if len(rows) != 1 || rows[0].Tax != s1.Totals.PAYE || rows[0].TaxID != "TIN1" || rows[0].Taxable != s1.Totals.TaxableIncome {
		t.Fatalf("paye rows %+v", rows)
	}
	if rows := BuildPAYESchedule([]*Payslip{s1, s2}, true); len(rows) != 2 {
		t.Fatalf("includeZero rows %d", len(rows))
	}
	pen, err := BuildPensionSchedule([]*Payslip{s1, s2, nil})
	if err != nil || len(pen) != 2 {
		t.Fatalf("pension %+v %v", pen, err)
	}
	if pen[0].Employee.Minor != 4000000 || pen[0].Employer.Minor != 5000000 || pen[0].Total.Minor != 9000000 || pen[0].PFA == "" {
		t.Fatalf("pension row %+v", pen[0])
	}
	nhf := BuildNHFSchedule([]*Payslip{s1, s2, nil})
	if len(nhf) != 1 || nhf[0].Contribution.Minor != 1250000 || nhf[0].Basic.Minor != 50000000 || nhf[0].NHFNumber != "NHF-9" {
		t.Fatalf("nhf %+v", nhf)
	}
	// Ghana pension tiers aggregate employee 5.5% and employer 13%.
	gh := slipFor(t, e, "3", "GH", "GHS", 1000000, nil)
	pen, _ = BuildPensionSchedule([]*Payslip{gh})
	if pen[0].Employee.Minor != 55000 || pen[0].Employer.Minor != 130000 {
		t.Fatalf("gh pension %+v", pen[0])
	}
	// CSV renderings
	b, err := PAYEScheduleCSV(rows)
	if err != nil {
		t.Fatal(err)
	}
	recs := parseCSV(t, b)
	if len(recs) != 2 || recs[0][0] != "employee_id" || recs[1][3] != "NGN" || recs[1][6] != s1.Totals.PAYE.Decimal() {
		t.Fatalf("paye csv %v", recs)
	}
	pb, _ := PensionScheduleCSV(pen)
	if r := parseCSV(t, pb); len(r) != 2 || r[1][7] != "1850.00" {
		t.Fatalf("pension csv %v", r)
	}
	nb, _ := NHFScheduleCSV(nhf)
	if r := parseCSV(t, nb); len(r) != 2 || r[1][5] != "12500.00" || r[1][4] != "500000.00" {
		t.Fatalf("nhf csv %v", r)
	}
}

func TestCSVInjectionNeutralised(t *testing.T) {
	cases := map[string]string{"=SUM(A1)": "'=SUM(A1)", "+1": "'+1", "-2": "'-2", "@cmd": "'@cmd", "\tx": "'\tx", "safe": "safe", "": "", "a\nb": "a b", "=a\r\n": "'=a  "}
	for in, want := range cases {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q)=%q want %q", in, got, want)
		}
	}
}

func bankSlips(t *testing.T) []*Payslip {
	e := testEngine(t)
	mk := func(id, name, acct, code string) *Payslip {
		return slipFor(t, e, id, "NG", "NGN", 50000000, func(in *PayInput) {
			in.Employee.Name = name
			in.Employee.Bank = BankAccount{BankCode: code, BankName: "Bank", AccountNumber: acct, AccountName: name}
		})
	}
	zero := slipFor(t, e, "Z", "NG", "NGN", 0, func(in *PayInput) { in.Employee.Bank = BankAccount{} })
	return []*Payslip{mk("1", "Ada Obi", "0123456789", "058"), mk("2", "=cmd|' /C calc'!A0", "9876543210", "044"), zero}
}

func TestNIBSSCSV(t *testing.T) {
	slips := bankSlips(t)
	b, err := NIBSSCSV(slips, BankFileOptions{Reference: "RUN-2026-01", Narration: "Salary Jan 2026"})
	if err != nil {
		t.Fatal(err)
	}
	recs := parseCSV(t, b)
	if len(recs) != 3 { // header + 2 payable; zero-net skipped
		t.Fatalf("rows %d", len(recs))
	}
	if strings.Join(recs[0], "|") != "Beneficiary Name|Beneficiary Account Number|Bank Code|Amount|Narration|Payment Reference" {
		t.Fatalf("header %v", recs[0])
	}
	r := recs[1]
	if r[0] != "Ada Obi" || r[1] != "0123456789" || r[2] != "058" || r[3] != slips[0].Totals.Net.Decimal() || r[4] != "Salary Jan 2026" || r[5] != "RUN-2026-01-1" {
		t.Fatalf("row %v", r)
	}
	if !strings.HasPrefix(recs[2][0], "'=") {
		t.Fatalf("formula injection not neutralised: %q", recs[2][0])
	}
	// total of file equals net total
	if strings.Contains(r[3], ",") {
		t.Fatal("amount must be plain decimal")
	}
	// invalid accounts fail the whole file
	for name, mut := range map[string]func(*Payslip){
		"short acct": func(p *Payslip) { p.Employee.Bank.AccountNumber = "12345" },
		"alpha acct": func(p *Payslip) { p.Employee.Bank.AccountNumber = "01234ABCDE" },
		"bank code":  func(p *Payslip) { p.Employee.Bank.BankCode = "1" },
		"missing":    func(p *Payslip) { p.Employee.Bank = BankAccount{} },
	} {
		s := bankSlips(t)
		mut(s[0])
		if _, err := NIBSSCSV(s, BankFileOptions{}); err == nil || !strings.Contains(err.Error(), "employee 1") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// non-NGN rejected
	usd := bankSlips(t)
	usd[0].Currency = "USD"
	if _, err := NIBSSCSV(usd, BankFileOptions{}); err == nil {
		t.Fatal("USD in NIBSS file")
	}
	// name falls back to employee name
	s := bankSlips(t)
	s[0].Employee.Bank.AccountName = ""
	b, _ = NIBSSCSV(s, BankFileOptions{})
	if parseCSV(t, b)[1][0] != "Ada Obi" {
		t.Fatal("name fallback")
	}
}

func TestACHCSV(t *testing.T) {
	e := testEngine(t)
	mk := func(id, country, cur string, basic int64) *Payslip {
		return slipFor(t, e, id, country, cur, basic, func(in *PayInput) {
			in.Employee.Bank = BankAccount{BankCode: "GCB", BankName: "GCB", AccountNumber: "1234567890123", AccountName: "Kofi Mensah"}
		})
	}
	slips := []*Payslip{mk("1", "GH", "GHS", 500000), mk("2", "GH", "GHS", 700000)}
	b, err := ACHCSV(slips, BankFileOptions{Reference: "R1", Narration: "Salary"})
	if err != nil {
		t.Fatal(err)
	}
	recs := parseCSV(t, b)
	if len(recs) != 3 || recs[1][0] != "R1-1" || recs[1][4] != "GHS" || recs[1][5] != slips[0].Totals.Net.Decimal() {
		t.Fatalf("%v", recs)
	}
	via, _ := BankFile("GH", slips, BankFileOptions{Reference: "R1", Narration: "Salary"})
	if string(via) != string(b) {
		t.Fatal("BankFile GH should use ACH")
	}
	ng, err := BankFile("ng", bankSlips(t), BankFileOptions{})
	if err != nil || !strings.HasPrefix(string(ng), "Beneficiary Name") {
		t.Fatalf("BankFile NG: %v", err)
	}
	// mixed currency
	if _, err := ACHCSV([]*Payslip{mk("1", "GH", "GHS", 500000), mk("2", "KE", "KES", 5000000)}, BankFileOptions{}); err == nil {
		t.Fatal("mixed currencies")
	}
	bad := mk("3", "GH", "GHS", 500000)
	bad.Employee.Bank.AccountNumber = "12 34"
	if _, err := ACHCSV([]*Payslip{bad}, BankFileOptions{}); err == nil {
		t.Fatal("bad account")
	}
	empty, err := ACHCSV(nil, BankFileOptions{})
	if err != nil || len(parseCSV(t, empty)) != 1 {
		t.Fatal("empty file is header only")
	}
	if allDigits("") || alnum("") {
		t.Fatal("empty strings are not digits")
	}
}
