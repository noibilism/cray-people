package payengine

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ErrUnbalanced is returned when a journal's debits and credits differ.
var ErrUnbalanced = errors.New("payengine: journal is not balanced")

// Side of a posting.
type Side string

const (
	Debit  Side = "debit"
	Credit Side = "credit"
)

// Account names (ARCHITECTURE section 11.1, draft chart).
const (
	AccountNetPayable     = "payroll:payable:net"
	AccountPAYEPayable    = "payroll:payable:paye"
	AccountPensionPayable = "payroll:payable:pension"
	AccountOtherDedPay    = "payroll:payable:deductions"
	AccountStaffLoans     = "payroll:receivable:staff-loans"
)

// ExpenseAccount returns payroll:expense:{pay_group}.
func ExpenseAccount(payGroup string) string { return "payroll:expense:" + slug(payGroup, "default") }

// StatutoryPayable returns payroll:payable:statutory:{code} for statutory
// remittances other than PAYE and pension (NHF, NSITF, ITF, SHIF, AHL, EI...).
func StatutoryPayable(code string) string { return "payroll:payable:statutory:" + slug(code, "other") }

// CashAccount returns entity:cash:{bank}.
func CashAccount(bank string) string { return "entity:cash:" + slug(bank, "main") }

var nonSlug = regexp.MustCompile(`[^a-z0-9_-]+`)

func slug(s, def string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-"), "-")
	if s == "" {
		return def
	}
	return s
}

var accountRe = regexp.MustCompile(`^[a-z0-9_-]+(:[a-zA-Z0-9_-]+)+$`)

// Posting is one side of a double-entry line (amount always positive).
type Posting struct {
	Account string `json:"account"`
	Side    Side   `json:"side"`
	Amount  Money  `json:"amount"`
}

// Journal is a balanced set of postings with an idempotency key, ready for the
// ledger outbox.
type Journal struct {
	IdempotencyKey string    `json:"idempotency_key"`
	EntityID       string    `json:"entity_id"`
	RunID          string    `json:"run_id"`
	Description    string    `json:"description"`
	Date           time.Time `json:"date"`
	Postings       []Posting `json:"postings"`
}

// Validate ensures the journal is postable: key present, at least two
// postings, valid account names, positive amounts, valid currencies, and
// debits == credits for every currency.
func (j *Journal) Validate() error {
	if strings.TrimSpace(j.IdempotencyKey) == "" {
		return invalid("journal idempotency key required")
	}
	if len(j.Postings) < 2 {
		return invalid("journal needs at least two postings")
	}
	type bal struct{ dr, cr int64 }
	by := map[string]*bal{}
	for i, p := range j.Postings {
		if !accountRe.MatchString(p.Account) {
			return invalid("posting %d: bad account name %q", i, p.Account)
		}
		if !ValidCurrency(p.Amount.Currency) {
			return fmt.Errorf("%w: posting %d: %q", ErrInvalidCurrency, i, p.Amount.Currency)
		}
		if p.Amount.Minor <= 0 {
			return invalid("posting %d: amount must be positive", i)
		}
		b := by[p.Amount.Currency]
		if b == nil {
			b = &bal{}
			by[p.Amount.Currency] = b
		}
		var err error
		switch p.Side {
		case Debit:
			b.dr, err = addInt64(b.dr, p.Amount.Minor)
		case Credit:
			b.cr, err = addInt64(b.cr, p.Amount.Minor)
		default:
			return invalid("posting %d: side must be debit or credit", i)
		}
		if err != nil {
			return err
		}
	}
	curs := make([]string, 0, len(by))
	for c := range by {
		curs = append(curs, c)
	}
	sort.Strings(curs)
	for _, c := range curs {
		if b := by[c]; b.dr != b.cr {
			return fmt.Errorf("%w: %s debits %d != credits %d", ErrUnbalanced, c, b.dr, b.cr)
		}
	}
	return nil
}

// Totals returns debit and credit totals per currency.
func (j *Journal) Totals() (debits, credits map[string]int64) {
	debits, credits = map[string]int64{}, map[string]int64{}
	for _, p := range j.Postings {
		if p.Side == Debit {
			debits[p.Amount.Currency] += p.Amount.Minor
		} else {
			credits[p.Amount.Currency] += p.Amount.Minor
		}
	}
	return
}

// JournalOptions parameterises journal building.
type JournalOptions struct {
	EntityID       string
	RunID          string
	PayGroup       string // account suffix; falls back to each slip's PayGroup
	IdempotencyKey string // default: payroll-run-<RunID>-accrual
	Description    string
	Date           time.Time
}

type accKey struct {
	account, currency string
	side              Side
}

// BuildPayrollJournal builds the accrual journal for a run:
//
//	Dr payroll:expense:{pay_group}            gross + employer contributions
//	  Cr payroll:payable:net                  net pay
//	  Cr payroll:payable:paye                 income tax
//	  Cr payroll:payable:pension              employee + employer pension
//	  Cr payroll:payable:statutory:{code}     other employee and employer statutory lines
//	  Cr payroll:payable:deductions           other deductions
//	  Cr payroll:receivable:staff-loans       loan repayments (reduces the asset)
//
// Postings are merged per account and currency and sorted for determinism.
// One journal can carry several currencies; each balances independently.
func BuildPayrollJournal(slips []*Payslip, opts JournalOptions) (*Journal, error) {
	if strings.TrimSpace(opts.RunID) == "" {
		return nil, invalid("run id required")
	}
	acc := map[accKey]int64{}
	var err error
	post := func(account string, side Side, m Money) {
		if err != nil || m.Minor == 0 {
			return
		}
		k := accKey{account, m.Currency, side}
		acc[k], err = addInt64(acc[k], m.Minor)
	}
	for _, s := range slips {
		if s == nil {
			continue
		}
		group := opts.PayGroup
		if group == "" {
			group = s.PayGroup
		}
		t := s.Totals
		post(ExpenseAccount(group), Debit, t.EmployerCost)
		post(AccountNetPayable, Credit, t.Net)
		post(AccountPAYEPayable, Credit, t.PAYE)
		post(AccountStaffLoans, Credit, t.LoanRepayments)
		for _, l := range s.Lines {
			switch {
			case l.Code == "PAYE" || l.Code == "BASIC" || l.Kind == KindEarning:
				// handled above
			case strings.HasPrefix(l.Code, "LOAN:"):
				// handled via totals
			case strings.HasPrefix(l.Code, "DED:"):
				post(AccountOtherDedPay, Credit, l.Amount)
			case l.Category == "pension":
				post(AccountPensionPayable, Credit, l.Amount)
			default:
				post(StatutoryPayable(l.Code), Credit, l.Amount)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	j := &Journal{
		IdempotencyKey: opts.IdempotencyKey, EntityID: opts.EntityID, RunID: opts.RunID,
		Description: opts.Description, Date: opts.Date,
	}
	if j.IdempotencyKey == "" {
		j.IdempotencyKey = "payroll-run-" + opts.RunID + "-accrual"
	}
	if j.Description == "" {
		j.Description = "Payroll accrual " + opts.RunID
	}
	j.Postings = sortedPostings(acc)
	if len(j.Postings) == 0 {
		return nil, invalid("nothing to post")
	}
	if err := j.Validate(); err != nil {
		return nil, err
	}
	return j, nil
}

// BuildPayoutJournal settles net pay for the successfully paid items of a
// payout result: Dr payroll:payable:net, Cr entity:cash:{bank}. Failed items
// stay in payable. The idempotency key defaults to the provider batch ref.
func BuildPayoutJournal(res *PayoutResult, bank string, opts JournalOptions) (*Journal, error) {
	if res == nil {
		return nil, invalid("payout result required")
	}
	if res.Succeeded.Minor <= 0 {
		return nil, invalid("no successful payments to post")
	}
	j := &Journal{
		IdempotencyKey: opts.IdempotencyKey, EntityID: opts.EntityID, RunID: res.RunID,
		Description: opts.Description, Date: opts.Date,
		Postings: []Posting{
			{AccountNetPayable, Debit, res.Succeeded},
			{CashAccount(bank), Credit, res.Succeeded},
		},
	}
	if j.IdempotencyKey == "" {
		j.IdempotencyKey = "payroll-run-" + res.RunID + "-payout-" + res.BatchRef
	}
	if j.Description == "" {
		j.Description = "Payroll payout " + res.RunID
	}
	return j, j.Validate()
}

// ReverseJournal returns the mirror image of j (debits and credits swapped)
// with the given idempotency key, for run reversals.
func ReverseJournal(j *Journal, idempotencyKey string) (*Journal, error) {
	if err := j.Validate(); err != nil {
		return nil, err
	}
	r := *j
	r.IdempotencyKey = idempotencyKey
	r.Description = "Reversal of " + j.Description
	r.Postings = make([]Posting, len(j.Postings))
	for i, p := range j.Postings {
		if p.Side == Debit {
			p.Side = Credit
		} else {
			p.Side = Debit
		}
		r.Postings[i] = p
	}
	return &r, r.Validate()
}

func sortedPostings(acc map[accKey]int64) []Posting {
	out := make([]Posting, 0, len(acc))
	for k, v := range acc {
		out = append(out, Posting{k.account, k.side, Money{v, k.currency}})
	}
	sort.Slice(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if x.Amount.Currency != y.Amount.Currency {
			return x.Amount.Currency < y.Amount.Currency
		}
		if x.Side != y.Side {
			return x.Side == Debit
		}
		return x.Account < y.Account
	})
	return out
}
