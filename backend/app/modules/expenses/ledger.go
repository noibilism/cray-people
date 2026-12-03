package expenses

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// Posting is one side of a journal line. Amounts are positive minor units.
type Posting struct {
	Account     string `json:"account"`
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amount_minor"`
	Side        string `json:"side"` // "debit" or "credit"
}

// Journal is a balanced double entry journal with an idempotency key.
type Journal struct {
	IdempotencyKey string    `json:"idempotency_key"`
	Description    string    `json:"description"`
	Date           time.Time `json:"date"`
	SourceType     string    `json:"source_type"`
	SourceID       string    `json:"source_id"`
	Postings       []Posting `json:"postings"`
}

// Validate checks the journal is postable: key, at least two postings, positive
// amounts, valid sides and currencies, debits equal credits per currency.
func (j Journal) Validate() error {
	if j.IdempotencyKey == "" {
		return errors.New("journal idempotency key required")
	}
	if len(j.Postings) < 2 {
		return errors.New("journal needs at least two postings")
	}
	bal := map[string]int64{}
	for _, p := range j.Postings {
		if p.AmountMinor <= 0 || p.Account == "" || !ValidCurrency(p.Currency) {
			return errors.New("invalid posting")
		}
		switch p.Side {
		case "debit":
			bal[p.Currency] += p.AmountMinor
		case "credit":
			bal[p.Currency] -= p.AmountMinor
		default:
			return errors.New("invalid posting side")
		}
	}
	for c, v := range bal {
		if v != 0 {
			return fmt.Errorf("journal does not balance in %s", c)
		}
	}
	return nil
}

// JournalPoster is the seam to payroll's ledger outbox. Payroll delivers an
// implementation (adapting payroll.PostJournal) with SetJournalPoster. Until then
// the default emits a ledger.journal.requested domain event so nothing is lost.
type JournalPoster interface {
	PostJournal(ctx context.Context, db core.DBTX, entityID uuid.UUID, j Journal) error
}

// JournalPosterFunc adapts a function to JournalPoster.
type JournalPosterFunc func(ctx context.Context, db core.DBTX, entityID uuid.UUID, j Journal) error

// PostJournal implements JournalPoster.
func (f JournalPosterFunc) PostJournal(ctx context.Context, db core.DBTX, entityID uuid.UUID, j Journal) error {
	return f(ctx, db, entityID, j)
}

type eventPoster struct{}

func (eventPoster) PostJournal(ctx context.Context, db core.DBTX, entityID uuid.UUID, j Journal) error {
	if err := j.Validate(); err != nil {
		return err
	}
	eid := entityID
	return core.Emit(ctx, db, core.TenantID(ctx), core.DomainEvent{
		Name: "ledger.journal.requested", EntityID: &eid, ObjectType: j.SourceType, ObjectID: uuid.MustParse(j.SourceID),
		Payload:        map[string]any{"entity_id": entityID.String(), "journal": j},
		IdempotencyKey: j.IdempotencyKey,
	})
}

// PayoutBatch is what a Payer settles: claims of one entity and currency.
type PayoutBatch struct {
	Reference string
	EntityID  uuid.UUID
	Currency  string
	Total     int64
	ClaimIDs  []uuid.UUID
}

// Payer settles a batch of approved claims. Payroll's PayoutProvider is adapted to
// this interface with SetPayer; the default is a labelled mock that always succeeds.
type Payer interface {
	Pay(ctx context.Context, db core.DBTX, b PayoutBatch) (providerRef string, err error)
	Name() string
}

type mockPayer struct{}

func (mockPayer) Name() string { return "mock" }
func (mockPayer) Pay(_ context.Context, _ core.DBTX, b PayoutBatch) (string, error) {
	return "MOCK-" + b.Reference, nil
}

var (
	hookMu sync.RWMutex
	poster JournalPoster = eventPoster{}
	payer  Payer         = mockPayer{}
)

// SetJournalPoster wires the ledger seam (payroll.PostJournal adapter).
func SetJournalPoster(p JournalPoster) {
	hookMu.Lock()
	defer hookMu.Unlock()
	if p == nil {
		poster = eventPoster{}
		return
	}
	poster = p
}

// SetPayer wires the payout provider (payroll PayoutProvider adapter).
func SetPayer(p Payer) {
	hookMu.Lock()
	defer hookMu.Unlock()
	if p == nil {
		payer = mockPayer{}
		return
	}
	payer = p
}

func currentPoster() JournalPoster { hookMu.RLock(); defer hookMu.RUnlock(); return poster }
func currentPayer() Payer          { hookMu.RLock(); defer hookMu.RUnlock(); return payer }

func randBase32(n int) string {
	const alpha = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	out := make([]byte, n)
	for i := range b {
		out[i] = alpha[int(b[i])%len(alpha)]
	}
	return string(out)
}
