package payengine

import (
	"fmt"
	"strings"
	"time"
)

// Engine calculates payslips from pay profiles using versioned rule tables.
// It is stateless and safe for concurrent use.
//
// Assumptions (see README): tax is annualised from the period's own taxable
// pay (no year-to-date true-up); thresholds and caps are divided evenly across
// periods; recurring pay is prorated by calendar days; every intermediate
// amount is rounded to the minor unit with Rounding (default HalfUp).
type Engine struct {
	Rules    *RuleBook
	Rounding Rounding
}

// NewEngine builds an engine over the given rule book.
func NewEngine(rb *RuleBook) *Engine { return &Engine{Rules: rb, Rounding: HalfUp} }

// DefaultEngine builds an engine over the embedded MOCK rules.
func DefaultEngine() (*Engine, error) {
	rb, err := DefaultRules()
	if err != nil {
		return nil, err
	}
	return NewEngine(rb), nil
}

type calc struct {
	mode Rounding
	err  error
}

func (c *calc) add(a, b int64) int64 {
	if c.err != nil {
		return 0
	}
	s, err := addInt64(a, b)
	if err != nil {
		c.err = err
	}
	return s
}

func (c *calc) sub(a, b int64) int64 { return c.add(a, -b) }

func (c *calc) md(a, num, den int64) int64 {
	if c.err != nil {
		return 0
	}
	r, err := mulDiv(a, num, den, c.mode)
	if err != nil {
		c.err = err
	}
	return r
}

func dateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func daysBetween(a, b time.Time) int { return int(b.Sub(a) / (24 * time.Hour)) }

func periodKey(t time.Time) string {
	return fmt.Sprintf("%04d-%02d", t.Year(), int(t.Month()))
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, a...))
}

func skipped(list []string, code string) bool {
	for _, s := range list {
		if s == code {
			return true
		}
	}
	return false
}

// Validate checks structural validity of an input (also called by Calculate).
func (in *PayInput) Validate() error {
	if strings.TrimSpace(in.Employee.ID) == "" {
		return invalid("employee id required")
	}
	if !ValidCurrency(in.Currency) {
		return fmt.Errorf("%w: %q", ErrInvalidCurrency, in.Currency)
	}
	if in.PeriodStart.IsZero() || in.PeriodEnd.IsZero() || dateOf(in.PeriodEnd).Before(dateOf(in.PeriodStart)) {
		return invalid("period start/end invalid")
	}
	if in.PeriodsPerYear < 0 || in.PeriodsPerYear > 366 {
		return invalid("periods_per_year out of range")
	}
	cur := in.Currency
	chk := func(what string, m Money, allowEmptyZero bool) error {
		if allowEmptyZero && m.Currency == "" && m.Minor == 0 {
			return nil
		}
		if m.Currency != cur {
			return fmt.Errorf("%w: %s is %s, pay currency is %s", ErrCurrencyMismatch, what, m.Currency, cur)
		}
		if m.Minor < 0 {
			return invalid("%s must not be negative", what)
		}
		return nil
	}
	if err := chk("basic", in.Basic, false); err != nil {
		return err
	}
	seen := map[string]bool{}
	uniq := func(kind, code string) error {
		if strings.TrimSpace(code) == "" {
			return invalid("%s code required", kind)
		}
		k := kind + ":" + code
		if seen[k] {
			return invalid("duplicate %s code %q", kind, code)
		}
		seen[k] = true
		return nil
	}
	for _, a := range in.Allowances {
		if err := uniq("allowance", a.Code); err != nil {
			return err
		}
		if err := chk("allowance "+a.Code, a.Amount, false); err != nil {
			return err
		}
	}
	for _, a := range in.Bonuses {
		if err := uniq("bonus", a.Code); err != nil {
			return err
		}
		if err := chk("bonus "+a.Code, a.Amount, false); err != nil {
			return err
		}
	}
	for _, a := range in.OneOffAdds {
		if err := uniq("addition", a.Code); err != nil {
			return err
		}
		if err := chk("addition "+a.Code, a.Amount, false); err != nil {
			return err
		}
	}
	for _, d := range in.OneOffDeductions {
		if err := uniq("deduction", d.Code); err != nil {
			return err
		}
		if err := chk("deduction "+d.Code, d.Amount, false); err != nil {
			return err
		}
	}
	for _, l := range in.Loans {
		if err := uniq("loan", l.ID); err != nil {
			return err
		}
		for _, s := range l.Schedule {
			if err := chk("loan "+l.ID+" installment", s.Amount, false); err != nil {
				return err
			}
		}
	}
	if err := chk("rent_annual", in.Tax.RentAnnual, true); err != nil {
		return err
	}
	return nil
}

// Calculate produces the payslip for one employee and period.
func (e *Engine) Calculate(in *PayInput) (*Payslip, error) {
	if e == nil || e.Rules == nil {
		return nil, fmt.Errorf("%w: engine has no rules", ErrNoRules)
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	rs, err := e.Rules.Select(in.Country, in.PeriodEnd)
	if err != nil {
		return nil, err
	}
	if rs.Currency != in.Currency {
		return nil, fmt.Errorf("%w: %s rules are in %s, pay currency is %s (no FX in payroll v1)",
			ErrCurrencyMismatch, rs.Country, rs.Currency, in.Currency)
	}
	cur := in.Currency
	P := int64(in.PeriodsPerYear)
	if P == 0 {
		P = 12
	}

	// ---- proration by calendar days ----
	ps, pe := dateOf(in.PeriodStart), dateOf(in.PeriodEnd)
	daysIn := daysBetween(ps, pe) + 1
	ws, we := ps, pe
	if !in.JoinDate.IsZero() && dateOf(in.JoinDate).After(ws) {
		ws = dateOf(in.JoinDate)
	}
	if !in.LeaveDate.IsZero() && dateOf(in.LeaveDate).Before(we) {
		we = dateOf(in.LeaveDate)
	}
	worked := daysBetween(ws, we) + 1
	if worked <= 0 {
		return nil, ErrNotEmployedInPeriod
	}
	prorated := worked < daysIn

	c := &calc{mode: e.Rounding}
	pr := func(v int64) int64 {
		if !prorated {
			return v
		}
		return c.md(v, int64(worked), int64(daysIn))
	}

	slip := &Payslip{
		Employee: in.Employee, Country: rs.Country, Currency: cur, PayGroup: in.PayGroup,
		PeriodStart: ps, PeriodEnd: pe,
		Proration:    Proration{DaysInPeriod: daysIn, DaysWorked: worked},
		RulesVersion: rs.Version, Mock: rs.Mock, RulesLabel: rs.Label,
	}
	nLines := 4 + len(in.Allowances) + len(in.Bonuses) + len(in.OneOffAdds) + len(rs.Contributions) + len(in.Loans) + len(in.OneOffDeductions)
	slip.Lines = make([]Line, 0, nLines)
	emit := func(code, label, kind, cat string, minor int64) {
		slip.Lines = append(slip.Lines, Line{Code: code, Label: label, Kind: kind, Category: cat, Amount: Money{minor, cur}})
	}

	// ---- earnings ----
	var gross, taxableGross, pensionable int64
	basic := pr(in.Basic.Minor)
	emit("BASIC", "Basic salary", KindEarning, "earning", basic)
	gross, taxableGross, pensionable = basic, basic, basic
	for _, a := range in.Allowances {
		amt := a.Amount.Minor
		if !a.NoProrate {
			amt = pr(amt)
		}
		emit("ALW:"+a.Code, labelOr(a.Label, a.Code), KindEarning, "earning", amt)
		gross = c.add(gross, amt)
		if a.Taxable {
			taxableGross = c.add(taxableGross, amt)
		}
		if a.Pensionable {
			pensionable = c.add(pensionable, amt)
		}
	}
	earn := func(prefix string, list []Earning) {
		for _, a := range list {
			emit(prefix+a.Code, labelOr(a.Label, a.Code), KindEarning, "earning", a.Amount.Minor)
			gross = c.add(gross, a.Amount.Minor)
			if a.Taxable {
				taxableGross = c.add(taxableGross, a.Amount.Minor)
			}
			if a.Pensionable {
				pensionable = c.add(pensionable, a.Amount.Minor)
			}
		}
	}
	earn("BON:", in.Bonuses)
	earn("ADD:", in.OneOffAdds)
	if c.err != nil {
		return nil, c.err
	}

	// ---- statutory contributions ----
	var empContrib, erContrib, deductibleEmp int64
	empAnnualByCode := map[string]int64(nil)
	for i := range rs.Contributions {
		cr := &rs.Contributions[i]
		if skipped(in.SkipContributions, cr.Code) {
			continue
		}
		rate := cr.RateBp
		if cr.Overridable {
			ov := in.Pension.EmployerRateBp
			if cr.Party == PartyEmployee {
				ov = in.Pension.EmployeeRateBp
			}
			if ov != nil {
				if *ov < cr.MinRateBp || *ov > 10000 {
					return nil, invalid("%s rate %d bp outside allowed range [%d,10000]", cr.Code, *ov, cr.MinRateBp)
				}
				rate = *ov
			}
		}
		var base int64
		switch cr.Base {
		case BaseBasic:
			base = basic
		case BasePensionable:
			base = pensionable
		case BaseGross:
			base = gross
		case BaseTaxable:
			base = taxableGross
		}
		if cr.BaseFloorAnnual > 0 || cr.BaseCapAnnual > 0 {
			floor := c.md(cr.BaseFloorAnnual, 1, P)
			base = c.sub(base, floor)
			if base < 0 {
				base = 0
			}
			if cr.BaseCapAnnual > 0 {
				width := c.sub(c.md(cr.BaseCapAnnual, 1, P), floor)
				if base > width {
					base = width
				}
			}
		}
		amt := c.md(base, rate, 10000)
		if cr.MinAmount > 0 && base > 0 && amt < cr.MinAmount {
			amt = cr.MinAmount
		}
		if cr.Party == PartyEmployee {
			emit(cr.Code, cr.Label, KindDeduction, cr.Category, amt)
			empContrib = c.add(empContrib, amt)
			if cr.Deductible {
				deductibleEmp = c.add(deductibleEmp, amt)
			}
			if len(rs.Tax.Credits) > 0 {
				if empAnnualByCode == nil {
					empAnnualByCode = map[string]int64{}
				}
				empAnnualByCode[cr.Code] = c.md(amt, P, 1)
			}
		} else {
			emit(cr.Code, cr.Label, KindEmployer, cr.Category, amt)
			erContrib = c.add(erContrib, amt)
		}
	}
	if c.err != nil {
		return nil, c.err
	}

	// ---- pre-tax deductions (capped so taxable pay cannot go below zero) ----
	var preTax int64
	room := c.sub(taxableGross, deductibleEmp)
	if room < 0 {
		room = 0
	}
	type appliedDed struct {
		d   *Deduction
		amt int64
	}
	var posts []appliedDed
	for i := range in.OneOffDeductions {
		d := &in.OneOffDeductions[i]
		if !d.PreTax {
			posts = append(posts, appliedDed{d, d.Amount.Minor})
			continue
		}
		amt := d.Amount.Minor
		if amt > room-preTax && !in.AllowNegativeNet {
			amt = room - preTax
			slip.Warnings = append(slip.Warnings, fmt.Sprintf("pre-tax deduction %s reduced to %s (limited by taxable pay)", d.Code, Money{amt, cur}))
		}
		emit("DED:"+d.Code, labelOr(d.Label, d.Code), KindDeduction, "other", amt)
		preTax = c.add(preTax, amt)
	}
	taxable := c.sub(c.sub(taxableGross, deductibleEmp), preTax)
	if taxable < 0 {
		taxable = 0
	}

	// ---- income tax ----
	var paye int64
	if !in.Tax.Exempt {
		paye = e.incomeTax(c, rs, taxableGross, c.add(deductibleEmp, preTax), in.Tax.RentAnnual.Minor, empAnnualByCode, P)
	}
	if c.err != nil {
		return nil, c.err
	}
	taxName := rs.Tax.Name
	if taxName == "" {
		taxName = "Income tax"
	}
	emit("PAYE", taxName, KindDeduction, "tax", paye)

	// ---- net floor and post-tax deductions ----
	remaining := c.sub(c.sub(c.sub(gross, empContrib), preTax), paye)
	if c.err != nil {
		return nil, c.err
	}
	if remaining < 0 && !in.AllowNegativeNet {
		return nil, fmt.Errorf("%w: statutory deductions exceed gross pay for %s", ErrNegativeNet, in.Employee.ID)
	}
	take := func(code, label, cat string, want int64) int64 {
		amt := want
		if !in.AllowNegativeNet && amt > remaining {
			amt = remaining
			slip.Warnings = append(slip.Warnings, fmt.Sprintf("%s: %s of %s deferred, insufficient net pay", code, Money{want - amt, cur}, Money{want, cur}))
		}
		emit(code, label, KindDeduction, cat, amt)
		remaining = c.sub(remaining, amt)
		return amt
	}
	key := periodKey(pe)
	var loans, other int64
	for i := range in.Loans {
		l := &in.Loans[i]
		var due int64
		for _, s := range l.Schedule {
			if s.Period == key {
				due = c.add(due, s.Amount.Minor)
			}
		}
		if due == 0 {
			continue
		}
		loans = c.add(loans, take("LOAN:"+l.ID, labelOr(l.Label, "Loan "+l.ID), "loan", due))
	}
	for _, p := range posts {
		other = c.add(other, take("DED:"+p.d.Code, labelOr(p.d.Label, p.d.Code), "other", p.amt))
	}
	other = c.add(other, preTax)
	if c.err != nil {
		return nil, c.err
	}

	// ---- totals ----
	totalDed := c.add(c.add(c.add(paye, empContrib), loans), other)
	net := c.sub(gross, totalDed)
	cost := c.add(gross, erContrib)
	if c.err != nil {
		return nil, c.err
	}
	slip.Totals = Totals{
		Gross: Money{gross, cur}, TaxableIncome: Money{taxable, cur}, PAYE: Money{paye, cur},
		EmployeeContributions: Money{empContrib, cur}, EmployerContributions: Money{erContrib, cur},
		LoanRepayments: Money{loans, cur}, OtherDeductions: Money{other, cur},
		TotalDeductions: Money{totalDed, cur}, Net: Money{net, cur}, EmployerCost: Money{cost, cur},
	}
	if prorated {
		slip.Warnings = append(slip.Warnings, fmt.Sprintf("prorated: %d of %d calendar days", worked, daysIn))
	}
	return slip, nil
}

func labelOr(l, def string) string {
	if l != "" {
		return l
	}
	return def
}

// incomeTax annualises the period's taxable pay, applies reliefs, bands and
// credits, and returns the tax for one period.
func (e *Engine) incomeTax(c *calc, rs *RuleSet, taxableGross, deductions, rentAnnual int64, empAnnual map[string]int64, P int64) int64 {
	annualGross := c.md(taxableGross, P, 1)
	annualDed := c.md(deductions, P, 1)
	relief := int64(0)
	if cr := rs.Tax.ConsolidatedRelief; cr != nil {
		pct := c.md(annualGross, cr.GrossPctBp, 10000)
		if pct < cr.FixedAnnual {
			pct = cr.FixedAnnual
		}
		relief = c.add(pct, c.md(annualGross, cr.ExtraGrossPctBp, 10000))
	}
	if rr := rs.Tax.RentRelief; rr != nil && rentAnnual > 0 {
		r := c.md(rentAnnual, rr.PctBp, 10000)
		if rr.CapAnnual > 0 && r > rr.CapAnnual {
			r = rr.CapAnnual
		}
		relief = c.add(relief, r)
	}
	ti := c.sub(c.sub(annualGross, annualDed), relief)
	if ti < 0 {
		ti = 0
	}
	var tax, prev int64
	for _, b := range rs.Tax.Bands {
		if ti <= prev {
			break
		}
		upper := ti
		if b.UpToAnnual != 0 && b.UpToAnnual < ti {
			upper = b.UpToAnnual
		}
		tax = c.add(tax, c.md(upper-prev, b.RateBp, 10000))
		prev = upper
	}
	var credits int64
	for i := range rs.Tax.Credits {
		cr := &rs.Tax.Credits[i]
		switch cr.Kind {
		case CreditFlat:
			credits = c.add(credits, cr.Amount)
		case CreditBaseAtRate:
			credits = c.add(credits, c.md(cr.Amount, cr.RateBp, 10000))
		case CreditContribAtRate:
			var sum int64
			for _, code := range cr.Codes {
				sum = c.add(sum, empAnnual[code])
			}
			credits = c.add(credits, c.md(sum, cr.RateBp, 10000))
		}
	}
	tax = c.sub(tax, credits)
	if tax < 0 {
		tax = 0
	}
	return c.md(tax, 1, P)
}

// CalculateBatch runs Calculate for every input. It never stops on a failed
// employee: errs[i] is non-nil where slips[i] is nil.
func (e *Engine) CalculateBatch(inputs []PayInput) (slips []*Payslip, errs []error) {
	slips = make([]*Payslip, len(inputs))
	errs = make([]error, len(inputs))
	for i := range inputs {
		slips[i], errs[i] = e.Calculate(&inputs[i])
	}
	return slips, errs
}
