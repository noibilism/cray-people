// Package ledger is the payroll module's ledger seam (ARCHITECTURE.md section 11).
//
// It is independent of app/core: plain types, a Provider interface, the NoopLedger default and the
// LedgerTrackProvider HTTP adapter. The payroll module writes balanced journals to the ledger_outbox table
// (transactionally with the business change) and a worker hands them to the configured Provider.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Errors returned by providers. Anything not wrapped in ErrRejected is retried by the worker.
var (
	// ErrRejected marks a permanent failure (the ledger refused the journal): retrying cannot help.
	ErrRejected = errors.New("ledger: journal rejected")
	// ErrNotConfigured means the provider has no endpoint or credentials.
	ErrNotConfigured = errors.New("ledger: provider not configured")
	// ErrInvalidJournal is returned for structurally invalid or unbalanced journals.
	ErrInvalidJournal = errors.New("ledger: invalid journal")
)

// Side of a posting.
type Side string

// Posting sides.
const (
	Debit  Side = "debit"
	Credit Side = "credit"
)

// Posting is one leg of a journal; Amount is in minor units and always positive.
type Posting struct {
	Account  string `json:"account"`
	Side     Side   `json:"side"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Journal is a balanced double-entry journal with an idempotency key.
type Journal struct {
	IdempotencyKey string            `json:"idempotency_key"`
	Reference      string            `json:"reference,omitempty"` // business reference, e.g. the payroll run id
	Description    string            `json:"description,omitempty"`
	Date           time.Time         `json:"date"`
	Postings       []Posting         `json:"postings"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

var (
	accountRe  = regexp.MustCompile(`^[a-z0-9_-]+(:[a-zA-Z0-9_-]+)+$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Validate checks structure and that debits equal credits per currency.
func (j Journal) Validate() error {
	if strings.TrimSpace(j.IdempotencyKey) == "" {
		return fmt.Errorf("%w: idempotency key required", ErrInvalidJournal)
	}
	if len(j.Postings) < 2 {
		return fmt.Errorf("%w: at least two postings required", ErrInvalidJournal)
	}
	type bal struct{ dr, cr int64 }
	by := map[string]*bal{}
	for i, p := range j.Postings {
		if !accountRe.MatchString(p.Account) {
			return fmt.Errorf("%w: posting %d has a bad account name", ErrInvalidJournal, i)
		}
		if !currencyRe.MatchString(p.Currency) {
			return fmt.Errorf("%w: posting %d has a bad currency", ErrInvalidJournal, i)
		}
		if p.Amount <= 0 {
			return fmt.Errorf("%w: posting %d amount must be positive", ErrInvalidJournal, i)
		}
		b := by[p.Currency]
		if b == nil {
			b = &bal{}
			by[p.Currency] = b
		}
		switch p.Side {
		case Debit:
			b.dr += p.Amount
		case Credit:
			b.cr += p.Amount
		default:
			return fmt.Errorf("%w: posting %d side must be debit or credit", ErrInvalidJournal, i)
		}
	}
	cur := make([]string, 0, len(by))
	for c := range by {
		cur = append(cur, c)
	}
	sort.Strings(cur)
	for _, c := range cur {
		if by[c].dr != by[c].cr {
			return fmt.Errorf("%w: %s debits %d != credits %d", ErrInvalidJournal, c, by[c].dr, by[c].cr)
		}
	}
	return nil
}

// Ref identifies the ledger of one entity: one LedgerTrack ledger per entity.
type Ref struct {
	TenantID   string
	TenantSlug string
	EntityID   string
	EntityCode string
}

var nonName = regexp.MustCompile(`[^a-z0-9_-]+`)

// LedgerName is "t-{tenant_slug}-e-{entity_code}", lower case, safe characters only.
func (r Ref) LedgerName() string {
	clean := func(s string) string { return strings.Trim(nonName.ReplaceAllString(strings.ToLower(s), "-"), "-") }
	return "t-" + clean(r.TenantSlug) + "-e-" + clean(r.EntityCode)
}

// PostResult is what a provider returns for a posted (or replayed) journal.
type PostResult struct {
	ID       string // ledger transaction id
	Replayed bool   // the provider recognised the idempotency key
}

// Balance of one account in one currency, in minor units.
type Balance struct {
	Account  string
	Currency string
	Input    int64
	Output   int64
	Balance  int64
}

// Provider posts journals to a ledger backend. Implementations must be safe for concurrent use and
// honour Journal.IdempotencyKey so retries never double-post.
type Provider interface {
	Name() string
	PostJournal(ctx context.Context, ref Ref, j Journal) (PostResult, error)
	GetBalance(ctx context.Context, ref Ref, account, currency string) (Balance, error)
	// Reverse posts the mirror image of a previously posted journal (by ledger transaction id).
	Reverse(ctx context.Context, ref Ref, journalID, idempotencyKey string) (PostResult, error)
}

// NoopLedger is the default provider: it accepts and validates journals, keeps nothing and answers zero balances.
type NoopLedger struct{}

// Name implements Provider.
func (NoopLedger) Name() string { return "noop" }

// PostJournal validates and acknowledges the journal.
func (NoopLedger) PostJournal(_ context.Context, ref Ref, j Journal) (PostResult, error) {
	if err := j.Validate(); err != nil {
		return PostResult{}, fmt.Errorf("%w: %v", ErrRejected, err)
	}
	return PostResult{ID: "noop:" + j.IdempotencyKey}, nil
}

// GetBalance always returns zero.
func (NoopLedger) GetBalance(_ context.Context, _ Ref, account, currency string) (Balance, error) {
	return Balance{Account: account, Currency: currency}, nil
}

// Reverse acknowledges the reversal.
func (NoopLedger) Reverse(_ context.Context, _ Ref, journalID, idempotencyKey string) (PostResult, error) {
	if strings.TrimSpace(journalID) == "" || strings.TrimSpace(idempotencyKey) == "" {
		return PostResult{}, fmt.Errorf("%w: journal id and idempotency key required", ErrRejected)
	}
	return PostResult{ID: "noop-reversal:" + idempotencyKey}, nil
}

var _ Provider = NoopLedger{}
