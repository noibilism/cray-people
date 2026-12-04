package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
	"crayhr/app/lib/payengine"
)

var (
	engineOnce    sync.Once
	theEngine     *payengine.Engine
	engineInitErr error
)

func engine() (*payengine.Engine, error) {
	engineOnce.Do(func() { theEngine, engineInitErr = payengine.DefaultEngine() })
	return theEngine, engineInitErr
}

// runInfo is the part of a run the calculation needs.
type runInfo struct {
	ID          uuid.UUID
	EntityID    uuid.UUID
	PayGroupID  uuid.UUID
	Period      string
	Currency    string
	Status      string
	PayDate     time.Time
	CreatedBy   uuid.UUID
	CalcVersion int
	Country     string // entity country
	EntityCode  string
	EntityName  string
	GroupCode   string
	GroupName   string
	PayoutState string
}

type member struct {
	empID       uuid.UUID
	number      string
	name        string
	dept        string
	deptID      string // department id as text, empty when none
	country     string
	start       time.Time
	end         *time.Time
	currency    string
	structureID *uuid.UUID
	payEnc      string
	// bank is the account a payout may use on the run's reference day, from the shared bankacct source of truth
	// (nil when none); pending is a changed account still on hold; bankState is the line's bank_state.
	bank      *bankacct.Account
	pending   *bankacct.Account
	bankState string
}

type structure struct {
	basicPct int
	allowPct int
	comps    []Component
}

type calcOpts struct {
	Actor        uuid.UUID
	GrossScaleBp int64 // 10000 = 100%; used by the seed to model past salaries
	Now          time.Time
}

// CalcSummary is the outcome of a calculation.
type CalcSummary struct {
	Employees   int
	Issues      int
	Flagged     int
	Totals      payengine.RunTotals
	PrevRunID   *uuid.UUID
	RulesVers   []string
	Mock        bool
	LineRecords int
}

type issue struct {
	empID   *uuid.UUID
	code    string
	message string
}

type lineRec struct {
	empID                                                                     uuid.UUID
	name, number, dept, deptID                                                string
	basic, allow, bonus, gross, tax, penEE, penER, nhf, statOther, loans, oth int64
	totalDed, net, cost                                                       int64
	prevNet                                                                   *int64
	note                                                                      string
	slip                                                                      []byte
	bankEnc                                                                   *string
	bankName, last4                                                           string
	bank                                                                      bankLine
}

func loadMembers(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, start, end time.Time) ([]member, error) {
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.employee_number, e.first_name || ' ' || e.last_name, coalesce(d.name,''), coalesce(e.department_id::text,''), e.country, e.start_date, e.end_date,
			p.currency, p.structure_id, p.pay_enc
		FROM payroll_pay_profiles p
		JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
		LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		WHERE p.tenant_id=$1 AND p.pay_group_id=$2 AND p.status='active' AND e.entity_id=$3
		  AND e.start_date <= $5 AND (e.end_date IS NULL OR e.end_date >= $4)
		  AND NOT (e.status='terminated' AND e.end_date IS NULL)
		ORDER BY e.last_name, e.first_name, e.id`, tenant, r.PayGroupID, r.EntityID, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.empID, &m.number, &m.name, &m.dept, &m.deptID, &m.country, &m.start, &m.end, &m.currency, &m.structureID, &m.payEnc); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return attachBanks(ctx, db, tenant, r, out)
}

func loadStructures(ctx context.Context, db core.DBTX, tenant uuid.UUID) (map[uuid.UUID]structure, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, basic_percent, allowances_percent, components FROM payroll_structures WHERE tenant_id=$1`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]structure{}
	for rows.Next() {
		var id uuid.UUID
		var s structure
		var raw []byte
		if err := rows.Scan(&id, &s.basicPct, &s.allowPct, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &s.comps)
		out[id] = s
	}
	return out, rows.Err()
}

// SplitSalary divides a monthly gross into basic pay and allowance lines per the structure.
// A nil structure pays everything as basic.
func splitSalary(gross payengine.Money, st *structure) (payengine.Money, []payengine.Allowance, error) {
	if st == nil || st.allowPct == 0 {
		return gross, nil, nil
	}
	basic, err := gross.MulDiv(int64(st.basicPct), 100, payengine.HalfUp)
	if err != nil {
		return basic, nil, err
	}
	rest, err := gross.Sub(basic)
	if err != nil {
		return basic, nil, err
	}
	comps := st.comps
	if len(comps) == 0 {
		comps = defaultComponents
	}
	w := make([]int64, len(comps))
	for i, c := range comps {
		w[i] = c.Weight
	}
	parts, err := rest.Allocate(w)
	if err != nil {
		return basic, nil, err
	}
	out := make([]payengine.Allowance, 0, len(comps))
	for i, c := range comps {
		out = append(out, payengine.Allowance{Code: c.Code, Label: c.Label, Amount: parts[i], Taxable: c.Taxable, Pensionable: c.Pensionable})
	}
	return basic, out, nil
}

type inputRow struct {
	id      uuid.UUID
	empID   uuid.UUID
	kind    string
	code    string
	label   string
	amount  int64
	taxable bool
	preTax  bool
}

type recurRow struct {
	empID       uuid.UUID
	kind        string
	code, name  string
	amount      int64
	percentBp   int64 // deductions by percent: hundredths of a percent
	method      string
	taxable     bool
	pensionable bool
	preTax      bool
	currency    string
}

type loanDue struct {
	loanID uuid.UUID
	label  string
	amount int64
}

func loadRunInputs(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID) (map[uuid.UUID][]inputRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, employee_id, kind, code, label, amount_minor, taxable, pre_tax FROM payroll_run_inputs WHERE tenant_id=$1 AND run_id=$2 ORDER BY created_at, id`, tenant, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]inputRow{}
	for rows.Next() {
		var i inputRow
		if err := rows.Scan(&i.id, &i.empID, &i.kind, &i.code, &i.label, &i.amount, &i.taxable, &i.preTax); err != nil {
			return nil, err
		}
		out[i.empID] = append(out[i.empID], i)
	}
	return out, rows.Err()
}

func loadRecurring(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo) (map[uuid.UUID][]recurRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT ri.employee_id, ri.kind,
			coalesce(b.code, d.code), coalesce(b.name, d.name), coalesce(ri.amount_minor, b.amount_minor, d.amount_minor, 0),
			coalesce((d.percent * 100)::bigint, 0), coalesce(d.method, 'fixed'), coalesce(b.taxable, true), coalesce(b.pensionable, false), coalesce(d.pre_tax, false),
			coalesce(b.currency, d.currency)
		FROM payroll_recurring_items ri
		JOIN employees e ON e.tenant_id=ri.tenant_id AND e.id=ri.employee_id
		LEFT JOIN payroll_bonuses b ON b.tenant_id=ri.tenant_id AND b.id=ri.bonus_id AND b.status='active'
		LEFT JOIN payroll_deductions d ON d.tenant_id=ri.tenant_id AND d.id=ri.deduction_id AND d.status='active'
		WHERE ri.tenant_id=$1 AND ri.status='active' AND e.entity_id=$2 AND ri.start_period <= $3 AND (ri.end_period IS NULL OR ri.end_period >= $3)
		  AND (b.id IS NOT NULL OR d.id IS NOT NULL)
		ORDER BY ri.created_at, ri.id`, tenant, r.EntityID, r.Period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]recurRow{}
	for rows.Next() {
		var x recurRow
		if err := rows.Scan(&x.empID, &x.kind, &x.code, &x.name, &x.amount, &x.percentBp, &x.method, &x.taxable, &x.pensionable, &x.preTax, &x.currency); err != nil {
			return nil, err
		}
		out[x.empID] = append(out[x.empID], x)
	}
	return out, rows.Err()
}

func loadLoansDue(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo) (map[uuid.UUID][]loanDue, error) {
	rows, err := db.QueryContext(ctx, `SELECT l.employee_id, l.id, l.label, sum(i.amount_minor - i.deducted_minor)::bigint
		FROM payroll_loan_installments i
		JOIN payroll_loans l ON l.tenant_id=i.tenant_id AND l.id=i.loan_id AND l.status='active'
		JOIN employees e ON e.tenant_id=l.tenant_id AND e.id=l.employee_id
		WHERE i.tenant_id=$1 AND i.status IN ('pending','partial') AND i.period <= $2 AND e.entity_id=$3 AND l.currency=$4
		GROUP BY l.employee_id, l.id, l.label HAVING sum(i.amount_minor - i.deducted_minor) > 0
		ORDER BY l.employee_id, l.id`, tenant, r.Period, r.EntityID, r.Currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]loanDue{}
	for rows.Next() {
		var emp uuid.UUID
		var d loanDue
		if err := rows.Scan(&emp, &d.loanID, &d.label, &d.amount); err != nil {
			return nil, err
		}
		out[emp] = append(out[emp], d)
	}
	return out, rows.Err()
}

// sanitizeSlip returns a copy safe to persist: no tax or pension ids, no full account number.
func sanitizeSlip(s *payengine.Payslip, last4 string) *payengine.Payslip {
	c := *s
	c.Employee.TaxID, c.Employee.PensionID, c.Employee.NHFNumber = "", "", ""
	if last4 != "" {
		c.Employee.Bank.AccountNumber = "******" + last4
	} else {
		c.Employee.Bank.AccountNumber = ""
	}
	return &c
}

func lineFromSlip(m member, s *payengine.Payslip) lineRec {
	l := lineRec{empID: m.empID, name: m.name, number: m.number, dept: m.dept, deptID: m.deptID}
	for _, ln := range s.Lines {
		a := ln.Amount.Minor
		switch {
		case ln.Code == "BASIC":
			l.basic += a
		case strings.HasPrefix(ln.Code, "ALW:"):
			l.allow += a
		case strings.HasPrefix(ln.Code, "BON:"), strings.HasPrefix(ln.Code, "ADD:"):
			l.bonus += a
		case ln.Kind == payengine.KindDeduction && ln.Category == "pension":
			l.penEE += a
		case ln.Kind == payengine.KindEmployer && ln.Category == "pension":
			l.penER += a
		case ln.Kind == payengine.KindDeduction && ln.Code == "NHF":
			l.nhf += a
		case ln.Kind == payengine.KindDeduction && ln.Category != "tax" && ln.Category != "loan" && ln.Category != "other":
			l.statOther += a
		}
	}
	t := s.Totals
	l.gross, l.tax, l.loans, l.oth = t.Gross.Minor, t.PAYE.Minor, t.LoanRepayments.Minor, t.OtherDeductions.Minor
	l.totalDed, l.net, l.cost = t.TotalDeductions.Minor, t.Net.Minor, t.EmployerCost.Minor
	return l
}

// CalculateRun builds payslips for every member of the run, replaces the run's lines and issues, computes the
// variance against the previous approved or paid run and updates the run totals. The caller holds the run
// row lock and validates the status.
func calculateRun(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, o calcOpts) (*CalcSummary, error) {
	eng, err := engine()
	if err != nil {
		return nil, err
	}
	pStart, pEnd, err := periodBounds(r.Period)
	if err != nil {
		return nil, err
	}
	members, err := loadMembers(ctx, db, tenant, r, pStart, pEnd)
	if err != nil {
		return nil, err
	}
	structs, err := loadStructures(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	comps, err := loadComponentMap(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	inputs, err := loadRunInputs(ctx, db, tenant, r.ID)
	if err != nil {
		return nil, err
	}
	recurring, err := loadRecurring(ctx, db, tenant, r)
	if err != nil {
		return nil, err
	}
	loans, err := loadLoansDue(ctx, db, tenant, r)
	if err != nil {
		return nil, err
	}
	bens, err := benefitDeductions().DeductionsFor(ctx, db, tenant, r.EntityID, r.Period, r.Currency)
	if err != nil {
		return nil, fmt.Errorf("benefit deductions: %w", err)
	}
	benBy := map[uuid.UUID][]BenefitDeduction{}
	for _, b := range bens {
		benBy[b.EmployeeID] = append(benBy[b.EmployeeID], b)
	}
	scale := o.GrossScaleBp
	if scale == 0 {
		scale = 10000
	}
	cur := r.Currency
	var issues []issue
	addIssue := func(id uuid.UUID, code, msg string) {
		e := id
		issues = append(issues, issue{&e, code, msg})
	}
	inputsList := make([]payengine.PayInput, 0, len(members))
	used := make([]member, 0, len(members))
	for _, m := range members {
		if m.currency != cur {
			addIssue(m.empID, "currency_mismatch", fmt.Sprintf("%s is paid in %s but the run currency is %s", m.name, m.currency, cur))
			continue
		}
		sec, err := decryptSecrets(tenant, m.payEnc)
		if err != nil {
			return nil, fmt.Errorf("decrypt pay profile: %w", err)
		}
		gross := sec.GrossMinor
		if scale != 10000 {
			gross = mulBp(gross, scale)
		}
		var st *structure
		if m.structureID != nil {
			if s, ok := structs[*m.structureID]; ok {
				st = &s
			}
		}
		var basic payengine.Money
		var allowances []payengine.Allowance
		var lineDeds []payengine.Deduction
		if len(sec.Lines) > 0 {
			// pay made of components: basic, allowances and deductions come from the lines
			rp, rerr := resolveLines(sec.Lines, comps, r.EntityID, cur)
			if rerr != nil {
				addIssue(m.empID, "invalid_salary", m.name+": basic pay is missing or its component is no longer in use")
				continue
			}
			basic, allowances, lineDeds, gross = rp.Basic, rp.Allowances, rp.Deductions, rp.Gross
		} else {
			var serr error
			basic, allowances, serr = splitSalary(payengine.M(gross, cur), st)
			if serr != nil {
				addIssue(m.empID, "invalid_salary", m.name+": "+serr.Error())
				continue
			}
		}
		in := payengine.PayInput{
			Employee: payengine.EmployeeRef{ID: m.empID.String(), Name: m.name, TaxID: sec.TaxID, PensionID: sec.PensionID, PFA: sec.PFA, NHFNumber: sec.NHFNumber,
				Bank: slipBank(m.bank)},
			Country: m.country, Currency: cur, PayGroup: r.GroupCode,
			PeriodStart: pStart, PeriodEnd: pEnd, PeriodsPerYear: 12,
			JoinDate: m.start, Basic: basic, Allowances: allowances,
			Pension:           payengine.PensionProfile{EmployeeRateBp: sec.PensionEmployeeBp, EmployerRateBp: sec.PensionEmployerBp},
			SkipContributions: sec.SkipContributions,
		}
		if m.end != nil {
			in.LeaveDate = *m.end
		}
		if sec.RentAnnualMinor > 0 {
			in.Tax.RentAnnual = payengine.M(sec.RentAnnualMinor, cur)
		}
		codes := map[string]int{}
		uniq := func(prefix, code string) string {
			c := prefix + code
			codes[c]++
			if codes[c] > 1 {
				return fmt.Sprintf("%s-%d", c, codes[c])
			}
			return c
		}
		for _, d := range lineDeds {
			d.Code = uniq("C-", d.Code)
			in.OneOffDeductions = append(in.OneOffDeductions, d)
		}
		for _, x := range recurring[m.empID] {
			if x.currency != cur {
				addIssue(m.empID, "currency_mismatch", fmt.Sprintf("recurring item %s is in %s, run currency is %s", x.code, x.currency, cur))
				continue
			}
			if x.kind == "bonus" {
				in.Bonuses = append(in.Bonuses, payengine.Earning{Code: uniq("R", x.code), Label: x.name, Amount: payengine.M(x.amount, cur), Taxable: x.taxable, Pensionable: x.pensionable})
				continue
			}
			amt := x.amount
			if x.method == "percent" {
				amt = mulBp(gross, x.percentBp)
			}
			if amt > 0 {
				in.OneOffDeductions = append(in.OneOffDeductions, payengine.Deduction{Code: uniq("R", x.code), Label: x.name, Amount: payengine.M(amt, cur), PreTax: x.preTax})
			}
		}
		for _, x := range inputs[m.empID] {
			code := x.code
			if x.kind == "addition" {
				in.OneOffAdds = append(in.OneOffAdds, payengine.Earning{Code: uniq("", code), Label: x.label, Amount: payengine.M(x.amount, cur), Taxable: x.taxable})
			} else {
				in.OneOffDeductions = append(in.OneOffDeductions, payengine.Deduction{Code: uniq("", code), Label: x.label, Amount: payengine.M(x.amount, cur), PreTax: x.preTax})
			}
		}
		for _, b := range benBy[m.empID] {
			if b.Currency != cur || b.Amount <= 0 {
				continue
			}
			in.OneOffDeductions = append(in.OneOffDeductions, payengine.Deduction{Code: uniq("BEN-", b.Code), Label: b.Label, Amount: payengine.M(b.Amount, cur), PreTax: b.PreTax})
		}
		for _, l := range loans[m.empID] {
			in.Loans = append(in.Loans, payengine.Loan{ID: l.loanID.String(), Label: l.label,
				Schedule: []payengine.Installment{{Period: r.Period, Amount: payengine.M(l.amount, cur)}}})
		}
		inputsList = append(inputsList, in)
		used = append(used, m)
	}

	slips, errs := eng.CalculateBatch(inputsList)
	recs := make([]lineRec, 0, len(slips))
	good := make([]*payengine.Payslip, 0, len(slips))
	rulesSeen := map[string]bool{}
	mock := false
	for i, s := range slips {
		m := used[i]
		if errs[i] != nil {
			code := "calculation_failed"
			switch {
			case errors.Is(errs[i], payengine.ErrNoRules):
				code = "no_rules"
			case errors.Is(errs[i], payengine.ErrNegativeNet):
				code = "negative_net"
			case errors.Is(errs[i], payengine.ErrNotEmployedInPeriod):
				continue // joined after / left before the period: simply not in this run
			}
			addIssue(m.empID, code, core.Truncate(m.name+": "+errs[i].Error(), 400))
			continue
		}
		rulesSeen[s.RulesVersion] = true
		mock = mock || s.Mock
		rec := lineFromSlip(m, s)
		stored := sanitizeSlip(s, bankLast4(m.bank))
		b, err := json.Marshal(stored)
		if err != nil {
			return nil, err
		}
		rec.slip = b
		var berr error
		if rec.bankEnc, rec.bankName, rec.last4, rec.bank, berr = lineBank(tenant, m); berr != nil {
			return nil, berr
		}
		recs = append(recs, rec)
		good = append(good, s)
	}

	sum := &CalcSummary{Employees: len(recs), Issues: len(issues), Mock: mock}
	for v := range rulesSeen {
		sum.RulesVers = append(sum.RulesVers, v)
	}
	sort.Strings(sum.RulesVers)

	// ---- variance against the previous approved or paid run of the same entity and pay group ----
	variance := map[string]any{}
	var prevID *uuid.UUID
	var prevPeriod string
	{
		var id uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id, period FROM payroll_runs WHERE tenant_id=$1 AND entity_id=$2 AND pay_group_id=$3 AND period < $4 AND status IN ('approved','paid') AND id <> $5
			ORDER BY period DESC LIMIT 1`, tenant, r.EntityID, r.PayGroupID, r.Period, r.ID).Scan(&id, &prevPeriod)
		if err == nil {
			prevID = &id
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	flagged := 0
	if prevID != nil {
		prevSlips, prevNet, err := loadPrevSlips(ctx, db, tenant, *prevID)
		if err != nil {
			return nil, err
		}
		v, err := payengine.CompareRuns(prevSlips, good)
		if err != nil {
			return nil, err
		}
		changes := map[string]payengine.EmployeeChange{}
		for _, c := range v.Changes {
			changes[c.EmployeeID] = c
		}
		joiners := map[string]bool{}
		for _, j := range v.Joiners {
			joiners[j.EmployeeID] = true
		}
		thr := int64(10)
		if s, err := loadSettings(ctx, db, tenant); err == nil {
			thr = int64(s.VariancePct)
		}
		for i := range recs {
			id := recs[i].empID.String()
			switch {
			case joiners[id]:
				recs[i].note = "New in this run (joiner or newly paid)"
			default:
				if pn, ok := prevNet[recs[i].empID]; ok {
					p := pn
					recs[i].prevNet = &p
					if c, ok := changes[id]; ok {
						recs[i].note = core.Truncate(strings.Join(c.Reasons, "; "), 600)
					}
					if pn > 0 {
						d := recs[i].net - pn
						if d < 0 {
							d = -d
						}
						if d*100 >= pn*thr {
							flagged++
						}
					} else if recs[i].net > 0 {
						flagged++
					}
				}
			}
		}
		type leaver struct {
			EmployeeID string `json:"employee_id"`
			Name       string `json:"name"`
			NetMinor   int64  `json:"net_minor"`
		}
		var leavers []leaver
		for _, l := range v.Leavers {
			leavers = append(leavers, leaver{l.EmployeeID, l.Name, l.Net})
		}
		variance["prev_run_id"] = prevID.String()
		variance["prev_period"] = prevPeriod
		variance["leavers"] = leavers
		variance["joiners"] = len(v.Joiners)
		variance["totals"] = v.Totals
		flagged += len(v.Joiners) + len(v.Leavers)
	}
	sum.Flagged = flagged
	sum.PrevRunID = prevID

	// ---- persist ----
	if _, err := db.ExecContext(ctx, `DELETE FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2`, tenant, r.ID); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM payroll_run_issues WHERE tenant_id=$1 AND run_id=$2`, tenant, r.ID); err != nil {
		return nil, err
	}
	if err := insertLines(ctx, db, tenant, r.ID, cur, recs); err != nil {
		return nil, err
	}
	if len(issues) > 0 {
		ids := make([]*string, len(issues))
		codes, msgs := make([]string, len(issues)), make([]string, len(issues))
		for i, is := range issues {
			if is.empID != nil {
				s := is.empID.String()
				ids[i] = &s
			}
			codes[i], msgs[i] = is.code, is.message
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO payroll_run_issues (tenant_id, run_id, employee_id, code, message)
			SELECT $1, $2, e::uuid, c, m FROM unnest($3::text[], $4::text[], $5::text[]) AS t(e, c, m)`, tenant, r.ID, ids, codes, msgs); err != nil {
			return nil, err
		}
	}
	totals, err := payengine.AggregateRun(good)
	if err != nil {
		return nil, err
	}
	var t payengine.RunTotals
	for _, x := range totals {
		if x.Currency == cur {
			t = x
		}
	}
	sum.Totals = t
	vj, _ := json.Marshal(variance)
	var penEE, penER int64
	for _, l := range recs {
		penEE += l.penEE
		penER += l.penER
	}
	var prev any
	if prevID != nil {
		prev = *prevID
	}
	if _, err := db.ExecContext(ctx, `UPDATE payroll_runs SET employee_count=$3, total_gross_minor=$4, total_net_minor=$5, total_deductions_minor=$6, total_paye_minor=$7,
			total_pension_ee_minor=$8, total_pension_er_minor=$9, employer_cost_minor=$10, flagged_count=$11, issue_count=$12, calc_version=calc_version+1,
			rules_versions=$13, mock=$14, prev_run_id=$15, variance=$16::jsonb, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenant, r.ID, sum.Employees, t.Gross, t.Net, t.TotalDeductions, t.PAYE, penEE, penER, t.EmployerCost, flagged, len(issues),
		nonNilStrings(sum.RulesVers), mock, prev, string(vj)); err != nil {
		return nil, err
	}
	return sum, nil
}

func loadPrevSlips(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID) ([]*payengine.Payslip, map[uuid.UUID]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT employee_id, net_minor, slip FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2`, tenant, runID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []*payengine.Payslip
	net := map[uuid.UUID]int64{}
	for rows.Next() {
		var emp uuid.UUID
		var n int64
		var raw []byte
		if err := rows.Scan(&emp, &n, &raw); err != nil {
			return nil, nil, err
		}
		var s payengine.Payslip
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, nil, err
		}
		out = append(out, &s)
		net[emp] = n
	}
	return out, net, rows.Err()
}

// insertLines writes payroll_lines in chunks with one multi-array INSERT per chunk.
func insertLines(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID, cur string, recs []lineRec) error {
	const chunk = 500
	for off := 0; off < len(recs); off += chunk {
		end := off + chunk
		if end > len(recs) {
			end = len(recs)
		}
		part := recs[off:end]
		n := len(part)
		emp, name, num, dept := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
		deptID := make([]string, n)
		basic, allow, bonus, gross, tax := make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n)
		penEE, penER, nhf, stat, loans, oth := make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n)
		ded, net, cost := make([]int64, n), make([]int64, n), make([]int64, n)
		prev := make([]*int64, n)
		note, slip := make([]string, n), make([]string, n)
		bankEnc := make([]*string, n)
		bankName, last4 := make([]string, n), make([]string, n)
		bAcct, bEff, bState, bPFrom, bPL4, bPName := make([]string, n), make([]string, n), make([]string, n), make([]string, n), make([]string, n), make([]string, n)
		for i, l := range part {
			emp[i], name[i], num[i], dept[i] = l.empID.String(), l.name, l.number, l.dept
			deptID[i] = l.deptID
			basic[i], allow[i], bonus[i], gross[i], tax[i] = l.basic, l.allow, l.bonus, l.gross, l.tax
			penEE[i], penER[i], nhf[i], stat[i], loans[i], oth[i] = l.penEE, l.penER, l.nhf, l.statOther, l.loans, l.oth
			ded[i], net[i], cost[i] = l.totalDed, l.net, l.cost
			prev[i], note[i], slip[i] = l.prevNet, l.note, string(l.slip)
			bankEnc[i], bankName[i], last4[i] = l.bankEnc, l.bankName, l.last4
			bAcct[i], bEff[i], bState[i], bPFrom[i], bPL4[i], bPName[i] = l.bank.accountID, l.bank.effective, l.bank.state, l.bank.pendingFrom, l.bank.pendingLast4, l.bank.pendingName
		}
		_, err := db.ExecContext(ctx, `INSERT INTO payroll_lines (tenant_id, run_id, employee_id, employee_name, employee_number, department, currency,
				basic_minor, allowances_minor, bonus_minor, gross_minor, tax_minor, pension_employee_minor, pension_employer_minor, nhf_minor, statutory_other_minor,
				loans_minor, other_deductions_minor, total_deductions_minor, net_minor, employer_cost_minor, prev_net_minor, change_note, slip, bank_enc, bank_name, bank_last4, pay_status, department_id,
				bank_account_id, bank_effective_from, bank_state, bank_pending_from, bank_pending_last4, bank_pending_name)
			SELECT $1, $2, t.emp::uuid, t.name, t.num, t.dept, $3, t.basic, t.allow, t.bonus, t.gross, t.tax, t.pee, t.per, t.nhf, t.stat, t.loans, t.oth, t.ded, t.net, t.cost,
				t.prev, t.note, t.slip::jsonb, t.bank, t.bname, t.l4, CASE WHEN t.net = 0 THEN 'success' ELSE 'pending' END, nullif(t.did,'')::uuid,
				nullif(t.bacct,'')::uuid, nullif(t.beff,'')::date, t.bstate, nullif(t.bpf,'')::date, t.bpl4, t.bpn
			FROM unnest($4::text[], $5::text[], $6::text[], $7::text[], $8::bigint[], $9::bigint[], $10::bigint[], $11::bigint[], $12::bigint[],
				$13::bigint[], $14::bigint[], $15::bigint[], $16::bigint[], $17::bigint[], $18::bigint[], $19::bigint[], $20::bigint[], $21::bigint[],
				$22::bigint[], $23::text[], $24::text[], $25::text[], $26::text[], $27::text[], $28::text[],
				$29::text[], $30::text[], $31::text[], $32::text[], $33::text[], $34::text[])
			AS t(emp, name, num, dept, basic, allow, bonus, gross, tax, pee, per, nhf, stat, loans, oth, ded, net, cost, prev, note, slip, bank, bname, l4, did, bacct, beff, bstate, bpf, bpl4, bpn)`,
			tenant, runID, cur, emp, name, num, dept, basic, allow, bonus, gross, tax, penEE, penER, nhf, stat, loans, oth, ded, net, cost, prev, note, slip, bankEnc, bankName, last4, deptID, bAcct, bEff, bState, bPFrom, bPL4, bPName)
		if err != nil {
			return err
		}
	}
	return nil
}
