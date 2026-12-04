package payroll

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
	"crayhr/app/modules/payroll/ledger"
)

func TestRunStateMachineTable(t *testing.T) {
	all := []string{StatusDraft, StatusCalculated, StatusSubmitted, StatusApproved, StatusPaid, StatusReversed}
	allowed := map[string][]string{
		StatusDraft:      {StatusCalculated},
		StatusCalculated: {StatusDraft, StatusCalculated, StatusSubmitted},
		StatusSubmitted:  {StatusDraft, StatusApproved},
		StatusApproved:   {StatusPaid, StatusReversed},
		StatusPaid:       {StatusReversed},
	}
	for _, from := range all {
		for _, to := range all {
			want := false
			for _, a := range allowed[from] {
				want = want || a == to
			}
			require.Equal(t, want, ValidTransition(from, to), "%s -> %s", from, to)
		}
	}
	require.False(t, ValidTransition("bogus", StatusDraft))
}

func TestPeriodsAndPayDates(t *testing.T) {
	for _, p := range []string{"2026-01", "2026-12", "1999-06"} {
		require.True(t, ValidPeriod(p), p)
	}
	for _, p := range []string{"", "2026-1", "2026-13", "2026-00", "26-01", "2026-01-01", "abcd-ef"} {
		require.False(t, ValidPeriod(p), p)
	}
	s, e, err := periodBounds("2028-02")
	require.NoError(t, err)
	require.Equal(t, "2028-02-01", s.Format("2006-01-02"))
	require.Equal(t, "2028-02-29", e.Format("2006-01-02"), "leap year")
	_, _, err = periodBounds("nope")
	require.Error(t, err)
	for _, c := range []struct {
		period string
		day    int
		want   string
	}{{"2026-02", 31, "2026-02-28"}, {"2026-04", 31, "2026-04-30"}, {"2026-05", 25, "2026-05-25"}, {"2026-05", 0, "2026-05-01"}} {
		d, err := payDateFor(c.period, c.day)
		require.NoError(t, err)
		require.Equal(t, c.want, d.Format("2006-01-02"))
	}
	_, err = payDateFor("x", 1)
	require.Error(t, err)
	lo, hi, ok := yearRange("2026")
	require.True(t, ok)
	require.Equal(t, "2026-01", lo)
	require.Equal(t, "2026-12", hi)
	for _, y := range []string{"", "26", "20x6", "20266"} {
		_, _, ok := yearRange(y)
		require.False(t, ok, y)
	}
}

func TestEngineErrMapping(t *testing.T) {
	require.NoError(t, engineErr(nil))
	cases := []struct {
		err  error
		code int
	}{
		{payengine.ErrSelfApproval, 403}, {payengine.ErrIdempotencyConflict, 409}, {payengine.ErrInvalidInput, 422},
		{fmt.Errorf("wrap: %w", payengine.ErrCurrencyMismatch), 422}, {payengine.ErrNoRules, 422}, {payengine.ErrNotEmployedInPeriod, 422},
		{errors.New("boom"), 500},
	}
	for _, c := range cases {
		ae := core.AsAppError(engineErr(c.err))
		require.NotNil(t, ae, c.err)
		require.Equal(t, c.code, ae.Status, c.err.Error())
	}
	require.Equal(t, 500, core.AsAppError(internal(errors.New("x"))).Status)
	require.Equal(t, 422, core.AsAppError(validation("f", "bad")).Status)
	require.Equal(t, 404, core.AsAppError(notFound("Thing")).Status)
	require.EqualValues(t, 12345, moneyOut(payengine.M(12345, "NGN")))
}

func TestBackoffGrowsAndCaps(t *testing.T) {
	require.Equal(t, 30*time.Second, Backoff(0))
	require.Equal(t, 30*time.Second, Backoff(1))
	require.Equal(t, time.Minute, Backoff(2))
	require.Equal(t, 2*time.Minute, Backoff(3))
	require.Equal(t, time.Hour, Backoff(50))
	prev := time.Duration(0)
	for i := 1; i < 12; i++ {
		d := Backoff(i)
		require.GreaterOrEqual(t, d, prev)
		require.LessOrEqual(t, d, time.Hour)
		prev = d
	}
}

func TestBuildInstalments(t *testing.T) {
	s, err := BuildInstalments(1000, 300, 0, "NGN", "2026-11")
	require.NoError(t, err)
	require.Len(t, s, 4)
	require.Equal(t, "2026-11", s[0].Period)
	require.Equal(t, "2027-02", s[3].Period, "periods roll over the year end")
	var sum int64
	for _, i := range s {
		sum += i.Amount.Minor
	}
	require.EqualValues(t, 1000, sum)
	require.EqualValues(t, 100, s[3].Amount.Minor)
	si, err := BuildInstalments(1200000, 100000, 1200, "NGN", "2026-01")
	require.NoError(t, err)
	require.Len(t, si, 12)
	var total int64
	for _, i := range si {
		total += i.Amount.Minor
	}
	require.Greater(t, total, int64(1200000), "interest is added to the repayments")
	for _, c := range [][2]int64{{0, 1}, {1, 0}, {-5, 1}} {
		_, err := BuildInstalments(c[0], c[1], 0, "NGN", "2026-01")
		require.Error(t, err)
	}
	_, err = BuildInstalments(1000000, 1, 0, "NGN", "2026-01")
	require.Error(t, err, "more than 600 instalments is refused")
}

func TestPayslipLocking(t *testing.T) {
	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	require.False(t, slipLocked(StatusPaid, day("2026-11-25"), now))
	require.False(t, slipLocked(StatusPaid, day("2026-12-03"), now), "open on the pay day itself")
	require.True(t, slipLocked(StatusPaid, day("2026-12-04"), now))
	require.True(t, slipLocked(StatusApproved, day("2026-11-25"), now), "unpaid runs stay locked")
}

func TestFileHelpers(t *testing.T) {
	require.Equal(t, "'=1+1", csvSafe("=1+1"))
	require.Equal(t, "'+5", csvSafe("+5"))
	require.Equal(t, "'-x", csvSafe("-x"))
	require.Equal(t, "'@sum", csvSafe("@sum"))
	require.Equal(t, "plain", csvSafe("plain"))
	require.Equal(t, "", csvSafe(""))
	require.Equal(t, "application/json", contentTypeFor("json"))
	require.Equal(t, "application/zip", contentTypeFor("zip"))
	require.Contains(t, contentTypeFor("csv"), "text/csv")
	require.True(t, contains([]string{"a", "b"}, "b"))
	require.False(t, contains(nil, "b"))
	require.Nil(t, mustHex("zz"))
	require.Equal(t, []byte{0xab}, mustHex("ab"))
	t.Setenv("PAYROLL_STORAGE_DIR", "/tmp/payroll-x")
	require.Equal(t, "/tmp/payroll-x", storageRoot())
	t.Setenv("PAYROLL_STORAGE_DIR", "")
	require.Equal(t, "storage/app", storageRoot())
	j := &payengine.Journal{IdempotencyKey: "k", Description: "=cmd", Postings: []payengine.Posting{{Account: "=evil", Side: payengine.Debit, Amount: payengine.M(1, "NGN")}, {Account: "b", Side: payengine.Credit, Amount: payengine.M(1, "NGN")}}}
	b, err := journalCSV(j)
	require.NoError(t, err)
	require.Contains(t, string(b), "'=evil", "journal CSV neutralises formula injection")
	require.Equal(t, 6, len(fileKinds))
}

func TestSeedHelpersAreDeterministicAndPlausible(t *testing.T) {
	for _, cur := range []string{"NGN", "KES", "GHS", "CAD", "GBP", "XXX"} {
		for _, g := range []string{"G1", "G2", "G5", "G6", "G8", ""} {
			lo, hi, step := grossRange(cur, g)
			require.Less(t, lo, hi, cur+g)
			v := seedGross(cur, g, "EMP-1")
			require.Equal(t, v, seedGross(cur, g, "EMP-1"))
			require.GreaterOrEqual(t, v, lo*100-step*100)
			require.LessOrEqual(t, v, hi*100)
			require.Zero(t, v%(step*100))
		}
	}
	for _, c := range []string{"NG", "KE", "GH", "CA"} {
		code, name, acct := bankFor(c, "E1")
		require.NotEmpty(t, code)
		require.NotEmpty(t, name)
		if c == "NG" {
			require.Len(t, acct, 10)
		}
		tax, pen, _, _ := idsFor(c, "E1")
		if c != "CA" {
			require.NotEmpty(t, tax)
			require.NotEmpty(t, pen)
		}
	}
	require.Len(t, numDigits("x", 12), 12)
	require.Equal(t, int64(10000), seedScale(0))
	require.Less(t, seedScale(35), int64(9000))
	require.Equal(t, "2027-01", periodAdd("2026-11", 2))
	require.Equal(t, "2025-12", periodAdd("2026-02", -2))
	j := &payengine.Journal{IdempotencyKey: "k", Postings: []payengine.Posting{{Account: payengine.AccountNetPayable, Side: payengine.Debit, Amount: payengine.M(5, "NGN")}, {Account: payengine.CashAccount("main"), Side: payengine.Credit, Amount: payengine.M(5, "NGN")}}}
	m := mirrorSeed(j)
	require.Equal(t, "k-reversal", m.IdempotencyKey)
	require.Equal(t, payengine.Credit, m.Postings[0].Side)
	empty := &payengine.Journal{}
	require.Same(t, empty, mirrorSeed(empty), "an invalid journal is returned unchanged")
}

func TestDeductedByLoan(t *testing.T) {
	l1, l2 := uuid.New(), uuid.New()
	line := func(code string, amt int64) payengine.Line {
		return payengine.Line{Code: code, Amount: payengine.M(amt, "NGN")}
	}
	got := deductedByLoan([]*payengine.Payslip{
		{Lines: []payengine.Line{line("LOAN:"+l1.String(), 100), line("PAYE", 50)}},
		{Lines: []payengine.Line{line("LOAN:"+l1.String(), 25), line("LOAN:"+l2.String(), 10), line("LOAN:not-a-uuid", 7), line("LOAN:"+l2.String(), 0)}},
	})
	require.Equal(t, map[uuid.UUID]int64{l1: 125, l2: 10}, got)
}

func TestMirrorJournalSwapsSides(t *testing.T) {
	j := ledgerJournal{IdempotencyKey: "abc", Description: "orig", Reference: "run-1"}
	j.Postings = []ledger.Posting{{Account: "acct-1", Side: "debit", Amount: 500, Currency: "NGN"}, {Account: "acct-2", Side: "credit", Amount: 500, Currency: "NGN"}}
	m := mirrorJournal(j)
	require.Equal(t, "abc-reversal", m.IdempotencyKey)
	require.Equal(t, payengine.Credit, m.Postings[0].Side)
	require.Equal(t, payengine.Debit, m.Postings[1].Side)
	require.Contains(t, m.Description, "Reversal of orig")
}

func TestSliceHelpers(t *testing.T) {
	require.Equal(t, []string{}, nonNilStrings(nil))
	require.Equal(t, []string{"a"}, nonNilStrings([]string{"a"}))
	require.Equal(t, `%50\%%`, like(" 50% "))
	id := uuid.MustParse("12345678-1234-1234-1234-123456789abc")
	require.Equal(t, "12345678", shortID(id))
	require.True(t, validCode("ABC_def-1", 40))
	require.False(t, validCode("", 40))
	require.False(t, validCode("a b", 40))
	require.False(t, validCode("abcdef", 3))
	require.Equal(t, "ALPHA_BETA", slugCode("Alpha  Beta!"))
	require.Equal(t, "ITEM", slugCode("!!!"))
}

func TestResolveLines(t *testing.T) {
	ent := uuid.New()
	other := uuid.New()
	mk := func(code, kind, calc string, basic bool, entity *uuid.UUID) compOut {
		return compOut{ID: uuid.New(), Code: code, Name: code, Kind: kind, Calc: calc, IsBasic: basic, Status: "active", EntityID: entity, Taxable: true, Prorate: true}
	}
	basic, house := mk("BASIC", "earning", calcFixed, true, nil), mk("HOUSE", "earning", calcPercentBasic, false, nil)
	coop, tax := mk("COOP", "deduction", calcPercentGross, false, nil), mk("ONLY", "earning", calcFixed, false, &other)
	comps := compMap{basic.ID: basic, house.ID: house, coop.ID: coop, tax.ID: tax}
	lines := []payLine{{Component: basic.ID, AmountMinor: 100000}, {Component: house.ID, PercentBp: 5000}, {Component: coop.ID, PercentBp: 1000}, {Component: tax.ID, AmountMinor: 777}}

	r, err := resolveLines(lines, comps, ent, "NGN")
	require.NoError(t, err)
	require.EqualValues(t, 150000, r.Gross) // basic 100000 + 50% of basic; the other entity's component is skipped
	require.EqualValues(t, 100000, r.Basic.Minor)
	require.Len(t, r.Allowances, 1)
	require.Len(t, r.Deductions, 1)
	require.EqualValues(t, 15000, r.Deductions[0].Amount.Minor) // 10% of gross

	// archiving a component stops it being paid; losing basic pay is an error, not a silent zero
	house.Status = "archived"
	comps[house.ID] = house
	r, err = resolveLines(lines, comps, ent, "NGN")
	require.NoError(t, err)
	require.EqualValues(t, 100000, r.Gross)
	basic.Status = "archived"
	comps[basic.ID] = basic
	_, err = resolveLines(lines, comps, ent, "NGN")
	require.Error(t, err)
}

func TestMulBpNoOverflow(t *testing.T) {
	require.Equal(t, int64(0), mulBp(0, 5000))
	require.Equal(t, int64(500), mulBp(1000, 5000))
	require.Equal(t, int64(3333), mulBp(10000, 3333))
	big := int64(4503599627370496)
	require.Equal(t, big, mulBp(big, 10000))
	require.Equal(t, big/2, mulBp(big, 5000))
	require.True(t, mulBp(big, 9999) > 0)
}
