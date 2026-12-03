package payengine

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ErrSelfApproval is returned by CanApprove when maker == checker.
var ErrSelfApproval = errors.New("payengine: maker-checker violation: approver must differ from creator")

// CanApprove enforces maker-checker: both identities are required and the
// approver must not be the creator (compared case-insensitively, trimmed).
func CanApprove(creator, approver string) error {
	c, a := strings.ToLower(strings.TrimSpace(creator)), strings.ToLower(strings.TrimSpace(approver))
	if c == "" || a == "" {
		return fmt.Errorf("%w: creator and approver ids are required", ErrSelfApproval)
	}
	if c == a {
		return ErrSelfApproval
	}
	return nil
}

// RunTotals aggregates a run for one currency.
type RunTotals struct {
	Currency              string `json:"currency"`
	Employees             int    `json:"employees"`
	Gross                 int64  `json:"gross"`
	TaxableIncome         int64  `json:"taxable_income"`
	PAYE                  int64  `json:"paye"`
	EmployeeContributions int64  `json:"employee_contributions"`
	EmployerContributions int64  `json:"employer_contributions"`
	LoanRepayments        int64  `json:"loan_repayments"`
	OtherDeductions       int64  `json:"other_deductions"`
	TotalDeductions       int64  `json:"total_deductions"`
	Net                   int64  `json:"net"`
	EmployerCost          int64  `json:"employer_cost"`
}

// AggregateRun sums payslips per currency (never across currencies), sorted
// by currency code. Nil slips are ignored.
func AggregateRun(slips []*Payslip) ([]RunTotals, error) {
	by := map[string]*RunTotals{}
	var err error
	add := func(dst *int64, v Money) {
		if err != nil {
			return
		}
		*dst, err = addInt64(*dst, v.Minor)
	}
	for _, s := range slips {
		if s == nil {
			continue
		}
		t := by[s.Currency]
		if t == nil {
			t = &RunTotals{Currency: s.Currency}
			by[s.Currency] = t
		}
		t.Employees++
		add(&t.Gross, s.Totals.Gross)
		add(&t.TaxableIncome, s.Totals.TaxableIncome)
		add(&t.PAYE, s.Totals.PAYE)
		add(&t.EmployeeContributions, s.Totals.EmployeeContributions)
		add(&t.EmployerContributions, s.Totals.EmployerContributions)
		add(&t.LoanRepayments, s.Totals.LoanRepayments)
		add(&t.OtherDeductions, s.Totals.OtherDeductions)
		add(&t.TotalDeductions, s.Totals.TotalDeductions)
		add(&t.Net, s.Totals.Net)
		add(&t.EmployerCost, s.Totals.EmployerCost)
		if err != nil {
			return nil, err
		}
	}
	out := make([]RunTotals, 0, len(by))
	for _, t := range by {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Currency < out[j].Currency })
	return out, nil
}

// EmployeeChange explains how one employee's slip moved between runs.
type EmployeeChange struct {
	EmployeeID string   `json:"employee_id"`
	Name       string   `json:"name"`
	Currency   string   `json:"currency"`
	PrevGross  int64    `json:"prev_gross"`
	CurrGross  int64    `json:"curr_gross"`
	PrevNet    int64    `json:"prev_net"`
	CurrNet    int64    `json:"curr_net"`
	DeltaGross int64    `json:"delta_gross"`
	DeltaNet   int64    `json:"delta_net"`
	Reasons    []string `json:"reasons"`
}

// VarianceEntry is a joiner or leaver.
type VarianceEntry struct {
	EmployeeID string `json:"employee_id"`
	Name       string `json:"name"`
	Currency   string `json:"currency"`
	Gross      int64  `json:"gross"`
	Net        int64  `json:"net"`
}

// CurrencyDelta compares run totals for a currency.
type CurrencyDelta struct {
	Currency          string `json:"currency"`
	PrevEmployees     int    `json:"prev_employees"`
	CurrEmployees     int    `json:"curr_employees"`
	PrevGross         int64  `json:"prev_gross"`
	CurrGross         int64  `json:"curr_gross"`
	PrevNet           int64  `json:"prev_net"`
	CurrNet           int64  `json:"curr_net"`
	PrevEmployerCost  int64  `json:"prev_employer_cost"`
	CurrEmployerCost  int64  `json:"curr_employer_cost"`
	DeltaGross        int64  `json:"delta_gross"`
	DeltaNet          int64  `json:"delta_net"`
	DeltaEmployerCost int64  `json:"delta_employer_cost"`
}

// Variance is the run-over-run comparison.
type Variance struct {
	Joiners []VarianceEntry  `json:"joiners"`
	Leavers []VarianceEntry  `json:"leavers"`
	Changes []EmployeeChange `json:"changes"`
	Totals  []CurrencyDelta  `json:"totals"`
}

// CompareRuns diffs two runs by employee id. Employees only in curr are
// joiners, only in prev are leavers; employees in both with any difference in
// lines, totals or proration appear in Changes with human-readable reasons.
// Output is sorted by employee id for stable results.
func CompareRuns(prev, curr []*Payslip) (*Variance, error) {
	pm := make(map[string]*Payslip, len(prev))
	for _, s := range prev {
		if s != nil {
			pm[s.Employee.ID] = s
		}
	}
	cm := make(map[string]*Payslip, len(curr))
	for _, s := range curr {
		if s != nil {
			cm[s.Employee.ID] = s
		}
	}
	v := &Variance{Joiners: []VarianceEntry{}, Leavers: []VarianceEntry{}, Changes: []EmployeeChange{}}
	ids := make([]string, 0, len(cm)+len(pm))
	for id := range cm {
		ids = append(ids, id)
	}
	for id := range pm {
		if _, ok := cm[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		p, c := pm[id], cm[id]
		switch {
		case p == nil:
			v.Joiners = append(v.Joiners, entryOf(c))
		case c == nil:
			v.Leavers = append(v.Leavers, entryOf(p))
		default:
			if ch := diffSlips(p, c); ch != nil {
				v.Changes = append(v.Changes, *ch)
			}
		}
	}
	pt, err := AggregateRun(prev)
	if err != nil {
		return nil, err
	}
	ct, err := AggregateRun(curr)
	if err != nil {
		return nil, err
	}
	idx := map[string]*CurrencyDelta{}
	var order []string
	get := func(cur string) *CurrencyDelta {
		if d, ok := idx[cur]; ok {
			return d
		}
		d := &CurrencyDelta{Currency: cur}
		idx[cur] = d
		order = append(order, cur)
		return d
	}
	for _, t := range pt {
		d := get(t.Currency)
		d.PrevEmployees, d.PrevGross, d.PrevNet, d.PrevEmployerCost = t.Employees, t.Gross, t.Net, t.EmployerCost
	}
	for _, t := range ct {
		d := get(t.Currency)
		d.CurrEmployees, d.CurrGross, d.CurrNet, d.CurrEmployerCost = t.Employees, t.Gross, t.Net, t.EmployerCost
	}
	sort.Strings(order)
	for _, cur := range order {
		d := idx[cur]
		if d.DeltaGross, err = subInt64(d.CurrGross, d.PrevGross); err != nil {
			return nil, err
		}
		if d.DeltaNet, err = subInt64(d.CurrNet, d.PrevNet); err != nil {
			return nil, err
		}
		if d.DeltaEmployerCost, err = subInt64(d.CurrEmployerCost, d.PrevEmployerCost); err != nil {
			return nil, err
		}
		v.Totals = append(v.Totals, *d)
	}
	return v, nil
}

func subInt64(a, b int64) (int64, error) {
	if b == -1<<63 {
		return 0, ErrOverflow
	}
	return addInt64(a, -b)
}

func entryOf(s *Payslip) VarianceEntry {
	return VarianceEntry{EmployeeID: s.Employee.ID, Name: s.Employee.Name, Currency: s.Currency,
		Gross: s.Totals.Gross.Minor, Net: s.Totals.Net.Minor}
}

func diffSlips(p, c *Payslip) *EmployeeChange {
	var reasons []string
	if p.Currency != c.Currency {
		reasons = append(reasons, fmt.Sprintf("pay currency changed %s -> %s", p.Currency, c.Currency))
	}
	if p.Proration != c.Proration {
		reasons = append(reasons, fmt.Sprintf("proration changed: days worked %d/%d -> %d/%d",
			p.Proration.DaysWorked, p.Proration.DaysInPeriod, c.Proration.DaysWorked, c.Proration.DaysInPeriod))
	}
	if p.RulesVersion != c.RulesVersion {
		reasons = append(reasons, fmt.Sprintf("statutory rules changed %s -> %s", p.RulesVersion, c.RulesVersion))
	}
	pl := make(map[string]Line, len(p.Lines))
	for _, l := range p.Lines {
		pl[l.Code] = l
	}
	seen := make(map[string]bool, len(c.Lines))
	for _, l := range c.Lines {
		seen[l.Code] = true
		old, ok := pl[l.Code]
		switch {
		case !ok:
			reasons = append(reasons, fmt.Sprintf("added %s (%s)", l.Label, l.Amount.Format()))
		case old.Amount.Minor != l.Amount.Minor:
			reasons = append(reasons, fmt.Sprintf("%s changed %s -> %s", l.Label, old.Amount.Format(), l.Amount.Format()))
		}
	}
	for _, l := range p.Lines {
		if !seen[l.Code] {
			reasons = append(reasons, fmt.Sprintf("removed %s (%s)", l.Label, l.Amount.Format()))
		}
	}
	if len(reasons) == 0 && p.Totals.Net == c.Totals.Net && p.Totals.Gross == c.Totals.Gross {
		return nil
	}
	ch := &EmployeeChange{
		EmployeeID: c.Employee.ID, Name: c.Employee.Name, Currency: c.Currency,
		PrevGross: p.Totals.Gross.Minor, CurrGross: c.Totals.Gross.Minor,
		PrevNet: p.Totals.Net.Minor, CurrNet: c.Totals.Net.Minor, Reasons: reasons,
	}
	if p.Currency == c.Currency {
		ch.DeltaGross = c.Totals.Gross.Minor - p.Totals.Gross.Minor
		ch.DeltaNet = c.Totals.Net.Minor - p.Totals.Net.Minor
	}
	return ch
}
