package payengine

import (
	"errors"
	"time"
)

// Input / calculation errors.
var (
	ErrInvalidInput        = errors.New("payengine: invalid input")
	ErrNegativeNet         = errors.New("payengine: net pay would be negative")
	ErrNotEmployedInPeriod = errors.New("payengine: employee not employed during period")
	// ErrBankOnHold is returned for a payment to an account that is not effective yet (payment-fraud control: a
	// changed account waits for its hold to lapse). Bank files and PayoutBatch.Validate (so every provider) enforce it.
	ErrBankOnHold = errors.New("payengine: bank account is on hold and cannot be paid yet")
)

// Line kinds.
const (
	KindEarning   = "earning"
	KindDeduction = "deduction"
	KindEmployer  = "employer" // employer-side cost, not deducted from the employee
)

// BankAccount is the payout destination. AccountNumber is sensitive: the PDF
// renderer masks it and nothing in this package logs it.
type BankAccount struct {
	BankCode      string `json:"bank_code"`
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
	// EffectiveFrom is the first day the account may be paid (zero: no hold). It is not stored on slips.
	EffectiveFrom time.Time `json:"-"`
}

// OnHold reports whether the account may not be paid at t yet.
func (b BankAccount) OnHold(t time.Time) bool {
	return !b.EffectiveFrom.IsZero() && b.EffectiveFrom.After(t)
}

// EmployeeRef identifies the employee on slips and statutory schedules.
type EmployeeRef struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	TaxID     string      `json:"tax_id,omitempty"`
	PensionID string      `json:"pension_id,omitempty"` // RSA PIN / SSNIT / NSSF number
	PFA       string      `json:"pfa,omitempty"`
	NHFNumber string      `json:"nhf_number,omitempty"`
	Bank      BankAccount `json:"bank"`
}

// Allowance is a recurring pay component. It is prorated by calendar days
// unless NoProrate is set.
type Allowance struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Amount      Money  `json:"amount"`
	Taxable     bool   `json:"taxable"`
	Pensionable bool   `json:"pensionable"`
	NoProrate   bool   `json:"no_prorate,omitempty"`
}

// Earning is a non-prorated one-off addition (bonus, arrears, reimbursement).
type Earning struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Amount      Money  `json:"amount"`
	Taxable     bool   `json:"taxable"`
	Pensionable bool   `json:"pensionable"`
}

// Deduction is a one-off or recurring non-statutory deduction. PreTax
// deductions reduce taxable income (e.g. voluntary pension).
type Deduction struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Amount Money  `json:"amount"`
	PreTax bool   `json:"pre_tax,omitempty"`
}

// Installment is one scheduled loan repayment for a "YYYY-MM" period.
type Installment struct {
	Period string `json:"period"`
	Amount Money  `json:"amount"`
}

// Loan is an employee loan with its repayment schedule.
type Loan struct {
	ID       string        `json:"id"`
	Label    string        `json:"label"`
	Schedule []Installment `json:"schedule"`
}

// PensionProfile lets an employee deviate from the default rates for
// Overridable contributions. Rates below the rule's MinRateBp are rejected.
type PensionProfile struct {
	EmployeeRateBp *int64 `json:"employee_rate_bp,omitempty"`
	EmployerRateBp *int64 `json:"employer_rate_bp,omitempty"`
}

// TaxProfile holds employee-level tax attributes.
type TaxProfile struct {
	Exempt     bool  `json:"exempt,omitempty"`      // no income tax (e.g. diplomatic / below-threshold override)
	RentAnnual Money `json:"rent_annual,omitempty"` // annual rent paid, for rent relief where the rules have it
}

// PayInput is the pay profile for one employee and one period.
type PayInput struct {
	Employee EmployeeRef `json:"employee"`
	Country  string      `json:"country"`
	Currency string      `json:"currency"`
	PayGroup string      `json:"pay_group,omitempty"`

	// Period is inclusive on both ends; only the calendar date is used.
	PeriodStart    time.Time `json:"period_start"`
	PeriodEnd      time.Time `json:"period_end"`
	PeriodsPerYear int       `json:"periods_per_year,omitempty"` // default 12

	// JoinDate / LeaveDate drive calendar-day proration; zero means none.
	JoinDate  time.Time `json:"join_date,omitempty"`
	LeaveDate time.Time `json:"leave_date,omitempty"` // last day worked

	Basic      Money       `json:"basic"` // full-period basic
	Allowances []Allowance `json:"allowances,omitempty"`
	Bonuses    []Earning   `json:"bonuses,omitempty"`
	OneOffAdds []Earning   `json:"one_off_adds,omitempty"`

	OneOffDeductions []Deduction `json:"one_off_deductions,omitempty"`
	Loans            []Loan      `json:"loans,omitempty"`

	Pension           PensionProfile `json:"pension,omitempty"`
	Tax               TaxProfile     `json:"tax,omitempty"`
	SkipContributions []string       `json:"skip_contributions,omitempty"` // rule codes not applicable to this employee (e.g. NHF)

	// AllowNegativeNet disables the floor that defers loans and other
	// deductions when pay is insufficient.
	AllowNegativeNet bool `json:"allow_negative_net,omitempty"`
}

// Line is one payslip row.
type Line struct {
	Code     string `json:"code"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Category string `json:"category,omitempty"` // pension, housing, insurance, levy, tax, loan, other
	Amount   Money  `json:"amount"`
}

// Totals are the payslip headline numbers (all in the pay currency).
type Totals struct {
	Gross                 Money `json:"gross"`
	TaxableIncome         Money `json:"taxable_income"` // taxable pay for the period after deductible contributions and pre-tax deductions
	PAYE                  Money `json:"paye"`
	EmployeeContributions Money `json:"employee_contributions"`
	EmployerContributions Money `json:"employer_contributions"`
	LoanRepayments        Money `json:"loan_repayments"`
	OtherDeductions       Money `json:"other_deductions"`
	TotalDeductions       Money `json:"total_deductions"` // PAYE + employee contributions + loans + other
	Net                   Money `json:"net"`
	EmployerCost          Money `json:"employer_cost"` // gross + employer contributions
}

// Proration records how the period was prorated.
type Proration struct {
	DaysInPeriod int `json:"days_in_period"`
	DaysWorked   int `json:"days_worked"`
}

// Payslip is the engine output.
type Payslip struct {
	Employee    EmployeeRef `json:"employee"`
	Country     string      `json:"country"`
	Currency    string      `json:"currency"`
	PayGroup    string      `json:"pay_group,omitempty"`
	PeriodStart time.Time   `json:"period_start"`
	PeriodEnd   time.Time   `json:"period_end"`
	Proration   Proration   `json:"proration"`

	Lines    []Line   `json:"lines"`
	Totals   Totals   `json:"totals"`
	Warnings []string `json:"warnings,omitempty"`

	RulesVersion string `json:"rules_version"`
	Mock         bool   `json:"mock"`
	RulesLabel   string `json:"rules_label"`
}

// LineAmount returns the amount of the first line with the given code.
func (p *Payslip) LineAmount(code string) (Money, bool) {
	for i := range p.Lines {
		if p.Lines[i].Code == code {
			return p.Lines[i].Amount, true
		}
	}
	return Money{}, false
}
