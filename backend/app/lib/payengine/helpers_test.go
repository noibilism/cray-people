package payengine

import (
	"math/rand"
	"testing"
	"time"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

func testEngine(t testing.TB) *Engine {
	t.Helper()
	e, err := DefaultEngine()
	if err != nil {
		t.Fatalf("default engine: %v", err)
	}
	return e
}

type alw = Allowance

func tx(code string, minor int64, cur string, taxable, pensionable bool) Allowance {
	return Allowance{Code: code, Label: code, Amount: M(minor, cur), Taxable: taxable, Pensionable: pensionable}
}

// month builds a full-month input for the given country.
func month(country, cur string, y int, m time.Month, basic int64, a ...Allowance) *PayInput {
	start := d(y, m, 1)
	end := start.AddDate(0, 1, -1)
	return &PayInput{
		Employee: EmployeeRef{ID: "E1", Name: "Ada Obi", TaxID: "TIN-1",
			Bank: BankAccount{BankCode: "058", BankName: "GTBank", AccountNumber: "0123456789", AccountName: "Ada Obi"}},
		Country: country, Currency: cur, PayGroup: "monthly",
		PeriodStart: start, PeriodEnd: end,
		Basic: M(basic, cur), Allowances: a,
	}
}

func mustCalc(t testing.TB, e *Engine, in *PayInput) *Payslip {
	t.Helper()
	s, err := e.Calculate(in)
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	return s
}

// checkInvariants asserts the properties that must hold for every slip.
func checkInvariants(t testing.TB, s *Payslip) {
	t.Helper()
	tot := s.Totals
	if tot.Net.Minor+tot.TotalDeductions.Minor != tot.Gross.Minor {
		t.Fatalf("net %d + deductions %d != gross %d", tot.Net.Minor, tot.TotalDeductions.Minor, tot.Gross.Minor)
	}
	if tot.EmployerCost.Minor != tot.Gross.Minor+tot.EmployerContributions.Minor {
		t.Fatalf("employer cost mismatch")
	}
	var earn, ded, er int64
	for _, l := range s.Lines {
		if l.Amount.Currency != s.Currency {
			t.Fatalf("line %s currency %s", l.Code, l.Amount.Currency)
		}
		if l.Amount.Minor < 0 {
			t.Fatalf("line %s negative", l.Code)
		}
		switch l.Kind {
		case KindEarning:
			earn += l.Amount.Minor
		case KindDeduction:
			ded += l.Amount.Minor
		case KindEmployer:
			er += l.Amount.Minor
		}
	}
	if earn != tot.Gross.Minor || ded != tot.TotalDeductions.Minor || er != tot.EmployerContributions.Minor {
		t.Fatalf("lines do not add to totals: earn %d/%d ded %d/%d er %d/%d", earn, tot.Gross.Minor, ded, tot.TotalDeductions.Minor, er, tot.EmployerContributions.Minor)
	}
}

func mustDate(t testing.TB, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func newRand(seed int64) *rand.Rand { return rand.New(rand.NewSource(seed)) }
