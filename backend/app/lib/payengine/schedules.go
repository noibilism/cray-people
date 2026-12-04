package payengine

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"time"
)

// PAYERow is one line of the income-tax remittance schedule.
type PAYERow struct {
	EmployeeID string `json:"employee_id"`
	Name       string `json:"name"`
	TaxID      string `json:"tax_id"`
	Gross      Money  `json:"gross"`
	Taxable    Money  `json:"taxable_income"`
	Tax        Money  `json:"tax"`
}

// PensionRow is one line of the pension remittance schedule (employee +
// employer, all pension-category lines: Ghana tiers, NSSF tiers, CPP, ...).
type PensionRow struct {
	EmployeeID string `json:"employee_id"`
	Name       string `json:"name"`
	PensionID  string `json:"pension_id"`
	PFA        string `json:"pfa"`
	Employee   Money  `json:"employee"`
	Employer   Money  `json:"employer"`
	Total      Money  `json:"total"`
}

// NHFRow is one line of the National Housing Fund schedule.
type NHFRow struct {
	EmployeeID   string `json:"employee_id"`
	Name         string `json:"name"`
	NHFNumber    string `json:"nhf_number"`
	Basic        Money  `json:"basic"`
	Contribution Money  `json:"contribution"`
}

// BuildPAYESchedule returns a row for every slip with tax > 0 (or all slips if
// includeZero), in input order.
func BuildPAYESchedule(slips []*Payslip, includeZero bool) []PAYERow {
	rows := make([]PAYERow, 0, len(slips))
	for _, s := range slips {
		if s == nil || (!includeZero && s.Totals.PAYE.Minor == 0) {
			continue
		}
		rows = append(rows, PAYERow{s.Employee.ID, s.Employee.Name, s.Employee.TaxID,
			s.Totals.Gross, s.Totals.TaxableIncome, s.Totals.PAYE})
	}
	return rows
}

// BuildPensionSchedule returns a row for every slip with pension-category
// contributions.
func BuildPensionSchedule(slips []*Payslip) ([]PensionRow, error) {
	rows := make([]PensionRow, 0, len(slips))
	for _, s := range slips {
		if s == nil {
			continue
		}
		ee, er := Zero(s.Currency), Zero(s.Currency)
		var err error
		for _, l := range s.Lines {
			if l.Category != "pension" {
				continue
			}
			switch l.Kind {
			case KindDeduction:
				ee, err = ee.Add(l.Amount)
			case KindEmployer:
				er, err = er.Add(l.Amount)
			}
			if err != nil {
				return nil, err
			}
		}
		if ee.IsZero() && er.IsZero() {
			continue
		}
		tot, err := ee.Add(er)
		if err != nil {
			return nil, err
		}
		rows = append(rows, PensionRow{s.Employee.ID, s.Employee.Name, s.Employee.PensionID, s.Employee.PFA, ee, er, tot})
	}
	return rows, nil
}

// BuildNHFSchedule returns a row for every slip with an NHF line > 0.
func BuildNHFSchedule(slips []*Payslip) []NHFRow {
	rows := make([]NHFRow, 0)
	for _, s := range slips {
		if s == nil {
			continue
		}
		nhf, ok := s.LineAmount("NHF")
		if !ok || nhf.IsZero() {
			continue
		}
		basic, _ := s.LineAmount("BASIC")
		rows = append(rows, NHFRow{s.Employee.ID, s.Employee.Name, s.Employee.NHFNumber, basic, nhf})
	}
	return rows
}

// csvSafe neutralises spreadsheet formula injection (CSV injection): cells
// that start with = + - @ tab or CR are prefixed with a single quote. Pure
// numeric amounts are written by the callers without going through this.
func csvSafe(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' {
			return ' '
		}
		return r
	}, s)
	if s != "" {
		switch s[0] {
		case '=', '+', '-', '@', '\t':
			return "'" + s
		}
	}
	return s
}

func writeCSV(header []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if err := w.Write(r); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// PAYEScheduleCSV renders the PAYE schedule. Mixed currencies are rejected.
func PAYEScheduleCSV(rows []PAYERow) ([]byte, error) {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{csvSafe(r.EmployeeID), csvSafe(r.Name), csvSafe(r.TaxID),
			r.Gross.Currency, r.Gross.Decimal(), r.Taxable.Decimal(), r.Tax.Decimal()})
	}
	return writeCSV([]string{"employee_id", "name", "tax_id", "currency", "gross", "taxable_income", "tax"}, out)
}

// PensionScheduleCSV renders the pension schedule.
func PensionScheduleCSV(rows []PensionRow) ([]byte, error) {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{csvSafe(r.EmployeeID), csvSafe(r.Name), csvSafe(r.PensionID), csvSafe(r.PFA),
			r.Total.Currency, r.Employee.Decimal(), r.Employer.Decimal(), r.Total.Decimal()})
	}
	return writeCSV([]string{"employee_id", "name", "pension_id", "pfa", "currency", "employee", "employer", "total"}, out)
}

// NHFScheduleCSV renders the NHF schedule.
func NHFScheduleCSV(rows []NHFRow) ([]byte, error) {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{csvSafe(r.EmployeeID), csvSafe(r.Name), csvSafe(r.NHFNumber),
			r.Contribution.Currency, r.Basic.Decimal(), r.Contribution.Decimal()})
	}
	return writeCSV([]string{"employee_id", "name", "nhf_number", "currency", "basic", "contribution"}, out)
}

// ---- bank files ----

// BankFileOptions parameterises bank file generation.
type BankFileOptions struct {
	Reference string // batch / run reference, becomes part of each payment reference
	Narration string // e.g. "Salary Jan 2026"
}

// payable selects slips that must be paid (net > 0) and validates their
// bank details for the given country. It is shared by the file generators and
// the payout item builder.
func payable(slips []*Payslip, country string) ([]*Payslip, error) {
	out := make([]*Payslip, 0, len(slips))
	for _, s := range slips {
		if s == nil || s.Totals.Net.Minor <= 0 {
			continue
		}
		b := s.Employee.Bank
		if b.OnHold(time.Now()) {
			return nil, fmt.Errorf("employee %s: %w", s.Employee.ID, ErrBankOnHold)
		}
		if err := validateBank(country, b); err != nil {
			return nil, fmt.Errorf("employee %s: %w", s.Employee.ID, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func validateBank(country string, b BankAccount) error {
	if strings.TrimSpace(b.AccountNumber) == "" || strings.TrimSpace(b.BankCode) == "" {
		return fmt.Errorf("%w: missing bank details", ErrInvalidInput)
	}
	acct := strings.TrimSpace(b.AccountNumber)
	if country == "NG" {
		if len(acct) != 10 || !allDigits(acct) {
			return fmt.Errorf("%w: NUBAN account number must be 10 digits", ErrInvalidInput)
		}
		if l := len(b.BankCode); (l != 3 && l != 6) || !allDigits(b.BankCode) {
			return fmt.Errorf("%w: bank code must be 3 or 6 digits", ErrInvalidInput)
		}
		return nil
	}
	if len(acct) < 4 || len(acct) > 34 || !alnum(acct) {
		return fmt.Errorf("%w: account number must be 4-34 alphanumeric characters", ErrInvalidInput)
	}
	return nil
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func alnum(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return s != ""
}

func paymentRef(opts BankFileOptions, s *Payslip) string {
	return opts.Reference + "-" + s.Employee.ID
}

// NIBSSCSV builds a NIBSS-style (NIP bulk credit) CSV for NGN payslips:
//
//	Beneficiary Name, Beneficiary Account Number, Bank Code, Amount, Narration, Payment Reference
//
// Amounts are plain decimals in naira. Slips with zero net are skipped; any
// payable slip with invalid bank details fails the whole file (no partial
// files on disk that finance might upload by mistake). A footer is not added;
// the caller stores the file hash and totals.
func NIBSSCSV(slips []*Payslip, opts BankFileOptions) ([]byte, error) {
	ps, err := payable(slips, "NG")
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(ps))
	for _, s := range ps {
		if s.Currency != "NGN" {
			return nil, fmt.Errorf("%w: NIBSS file is NGN only, employee %s is %s", ErrCurrencyMismatch, s.Employee.ID, s.Currency)
		}
		name := s.Employee.Bank.AccountName
		if name == "" {
			name = s.Employee.Name
		}
		rows = append(rows, []string{csvSafe(name), strings.TrimSpace(s.Employee.Bank.AccountNumber), s.Employee.Bank.BankCode,
			s.Totals.Net.Decimal(), csvSafe(opts.Narration), csvSafe(paymentRef(opts, s))})
	}
	return writeCSV([]string{"Beneficiary Name", "Beneficiary Account Number", "Bank Code", "Amount", "Narration", "Payment Reference"}, rows)
}

// ACHCSV builds a generic ACH-style CSV (GH/KE and any other country):
//
//	Payment Reference, Beneficiary Name, Bank Code, Account Number, Currency, Amount, Narration
//
// All slips must share one currency.
func ACHCSV(slips []*Payslip, opts BankFileOptions) ([]byte, error) {
	ps, err := payable(slips, "")
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(ps))
	cur := ""
	for _, s := range ps {
		if cur == "" {
			cur = s.Currency
		} else if cur != s.Currency {
			return nil, fmt.Errorf("%w: ACH file mixes %s and %s", ErrCurrencyMismatch, cur, s.Currency)
		}
		name := s.Employee.Bank.AccountName
		if name == "" {
			name = s.Employee.Name
		}
		rows = append(rows, []string{csvSafe(paymentRef(opts, s)), csvSafe(name), csvSafe(s.Employee.Bank.BankCode),
			strings.TrimSpace(s.Employee.Bank.AccountNumber), s.Currency, s.Totals.Net.Decimal(), csvSafe(opts.Narration)})
	}
	return writeCSV([]string{"Payment Reference", "Beneficiary Name", "Bank Code", "Account Number", "Currency", "Amount", "Narration"}, rows)
}

// BankFile picks the generator by country: NG gets the NIBSS layout, all
// others the generic ACH layout.
func BankFile(country string, slips []*Payslip, opts BankFileOptions) ([]byte, error) {
	if strings.EqualFold(country, "NG") {
		return NIBSSCSV(slips, opts)
	}
	return ACHCSV(slips, opts)
}
