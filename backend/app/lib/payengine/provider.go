package payengine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Provider errors.
var (
	ErrNotConfigured       = errors.New("payengine: payout provider not configured")
	ErrIdempotencyConflict = errors.New("payengine: idempotency key reused with a different batch")
	ErrBatchNotFound       = errors.New("payengine: batch not found")
)

// Item and batch states.
type ItemStatus string
type BatchStatus string

const (
	ItemSuccess ItemStatus = "success"
	ItemFailed  ItemStatus = "failed"

	BatchCompleted BatchStatus = "completed" // every item succeeded
	BatchPartial   BatchStatus = "partial"   // some failed
	BatchFailed    BatchStatus = "failed"    // all failed
)

// PayoutItem is one salary payment.
type PayoutItem struct {
	Ref        string      `json:"ref"` // unique within the batch (payment reference)
	EmployeeID string      `json:"employee_id"`
	Name       string      `json:"name"`
	Amount     Money       `json:"amount"`
	Bank       BankAccount `json:"bank"`
	Narration  string      `json:"narration,omitempty"`
}

// PayoutBatch is submitted to a provider. IdempotencyKey makes Pay safe to
// retry: the same key and payload returns the original result, the same key
// with a different payload is ErrIdempotencyConflict.
type PayoutBatch struct {
	IdempotencyKey string       `json:"idempotency_key"`
	RunID          string       `json:"run_id"`
	Currency       string       `json:"currency"`
	Items          []PayoutItem `json:"items"`
}

// ItemResult is the outcome for one item.
type ItemResult struct {
	Ref            string     `json:"ref"`
	EmployeeID     string     `json:"employee_id"`
	Amount         Money      `json:"amount"`
	Status         ItemStatus `json:"status"`
	ProviderRef    string     `json:"provider_ref,omitempty"`
	FailureCode    string     `json:"failure_code,omitempty"`
	FailureMessage string     `json:"failure_message,omitempty"`
}

// PayoutResult is the outcome of a batch.
type PayoutResult struct {
	BatchRef       string       `json:"batch_ref"`
	IdempotencyKey string       `json:"idempotency_key"`
	RunID          string       `json:"run_id"`
	Provider       string       `json:"provider"`
	Status         BatchStatus  `json:"status"`
	Items          []ItemResult `json:"items"`
	Total          Money        `json:"total"`
	Succeeded      Money        `json:"succeeded"`
	Failed         Money        `json:"failed"`
	Replayed       bool         `json:"replayed"` // true when served from the idempotency store
}

// PayoutProvider is the seam between payroll and money movement. The mock is
// the default; Cray rails plug in later without touching payroll.
type PayoutProvider interface {
	Name() string
	Pay(ctx context.Context, batch PayoutBatch) (*PayoutResult, error)
	GetBatch(ctx context.Context, batchRef string) (*PayoutResult, error)
}

// Validate checks a batch before sending.
func (b PayoutBatch) Validate() error {
	if strings.TrimSpace(b.IdempotencyKey) == "" {
		return invalid("idempotency key required")
	}
	if !ValidCurrency(b.Currency) {
		return fmt.Errorf("%w: %q", ErrInvalidCurrency, b.Currency)
	}
	if len(b.Items) == 0 {
		return invalid("batch has no items")
	}
	refs := make(map[string]bool, len(b.Items))
	for _, it := range b.Items {
		if it.Ref == "" || refs[it.Ref] {
			return invalid("item ref %q empty or duplicated", it.Ref)
		}
		refs[it.Ref] = true
		if it.Bank.OnHold(time.Now()) {
			return fmt.Errorf("%w: item %s", ErrBankOnHold, it.Ref)
		}
		if it.Amount.Currency != b.Currency {
			return fmt.Errorf("%w: item %s is %s, batch is %s", ErrCurrencyMismatch, it.Ref, it.Amount.Currency, b.Currency)
		}
		if it.Amount.Minor <= 0 {
			return invalid("item %s amount must be positive", it.Ref)
		}
	}
	return nil
}

func (b PayoutBatch) fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%d\n", b.IdempotencyKey, b.RunID, b.Currency, len(b.Items))
	for _, it := range b.Items {
		fmt.Fprintf(h, "%s|%s|%d|%s|%s|%s\n", it.Ref, it.EmployeeID, it.Amount.Minor, it.Bank.BankCode, it.Bank.AccountNumber, it.Narration)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// PayoutBatchFromSlips builds a batch for all slips with net > 0 in one
// currency; item refs are "<ref>-<employee id>".
func PayoutBatchFromSlips(slips []*Payslip, runID, idempotencyKey, currency, narration string) (PayoutBatch, error) {
	b := PayoutBatch{IdempotencyKey: idempotencyKey, RunID: runID, Currency: currency}
	for _, s := range slips {
		if s == nil || s.Currency != currency || s.Totals.Net.Minor <= 0 {
			continue
		}
		b.Items = append(b.Items, PayoutItem{
			Ref: runID + "-" + s.Employee.ID, EmployeeID: s.Employee.ID, Name: s.Employee.Name,
			Amount: s.Totals.Net, Bank: s.Employee.Bank, Narration: narration,
		})
	}
	return b, b.Validate()
}

// ---- MockProvider ----

// MockProvider is a deterministic in-memory provider. All items succeed unless
// failure simulation is on: with PartialFailure set, every FailEvery-th item
// (positions FailEvery-1, 2*FailEvery-1, ...; default 4) fails with
// INSUFFICIENT_FUNDS_AT_BENEFICIARY_BANK, and any ref listed in FailRefs fails
// with its mapped code. Safe for concurrent use.
type MockProvider struct {
	PartialFailure bool
	FailEvery      int
	FailRefs       map[string]string

	mu      sync.Mutex
	byKey   map[string]*stored
	byBatch map[string]*PayoutResult
}

type stored struct {
	fingerprint string
	result      *PayoutResult
}

// NewMockProvider returns an all-success mock.
func NewMockProvider() *MockProvider { return &MockProvider{} }

func (m *MockProvider) Name() string { return "mock" }

func shortHash(s string, n int) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:n]
}

func cloneResult(r *PayoutResult) *PayoutResult {
	c := *r
	c.Items = append([]ItemResult(nil), r.Items...)
	return &c
}

// Pay implements PayoutProvider.
func (m *MockProvider) Pay(ctx context.Context, batch PayoutBatch) (*PayoutResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := batch.Validate(); err != nil {
		return nil, err
	}
	fp := batch.fingerprint()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byKey == nil {
		m.byKey = map[string]*stored{}
		m.byBatch = map[string]*PayoutResult{}
	}
	if s, ok := m.byKey[batch.IdempotencyKey]; ok {
		if s.fingerprint != fp {
			return nil, ErrIdempotencyConflict
		}
		r := cloneResult(s.result)
		r.Replayed = true
		return r, nil
	}
	every := m.FailEvery
	if every <= 0 {
		every = 4
	}
	res := &PayoutResult{
		BatchRef: "mock_" + shortHash(batch.IdempotencyKey, 16), IdempotencyKey: batch.IdempotencyKey,
		RunID: batch.RunID, Provider: m.Name(),
		Total: Zero(batch.Currency), Succeeded: Zero(batch.Currency), Failed: Zero(batch.Currency),
		Items: make([]ItemResult, 0, len(batch.Items)),
	}
	var err error
	nOK, nFail := 0, 0
	for i, it := range batch.Items {
		ir := ItemResult{Ref: it.Ref, EmployeeID: it.EmployeeID, Amount: it.Amount}
		code, fail := m.FailRefs[it.Ref]
		if !fail && m.PartialFailure && i%every == every-1 {
			code, fail = "INSUFFICIENT_FUNDS_AT_BENEFICIARY_BANK", true
		}
		if fail {
			ir.Status, ir.FailureCode, ir.FailureMessage = ItemFailed, code, "simulated failure: "+code
			nFail++
			if res.Failed, err = res.Failed.Add(it.Amount); err != nil {
				return nil, err
			}
		} else {
			ir.Status, ir.ProviderRef = ItemSuccess, "mp_"+shortHash(batch.IdempotencyKey+"|"+it.Ref, 12)
			nOK++
			if res.Succeeded, err = res.Succeeded.Add(it.Amount); err != nil {
				return nil, err
			}
		}
		if res.Total, err = res.Total.Add(it.Amount); err != nil {
			return nil, err
		}
		res.Items = append(res.Items, ir)
	}
	switch {
	case nFail == 0:
		res.Status = BatchCompleted
	case nOK == 0:
		res.Status = BatchFailed
	default:
		res.Status = BatchPartial
	}
	m.byKey[batch.IdempotencyKey] = &stored{fingerprint: fp, result: res}
	m.byBatch[res.BatchRef] = res
	return cloneResult(res), nil
}

// GetBatch implements PayoutProvider.
func (m *MockProvider) GetBatch(ctx context.Context, batchRef string) (*PayoutResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.byBatch[batchRef]
	if !ok {
		return nil, ErrBatchNotFound
	}
	return cloneResult(r), nil
}

// FailedRefs lists the refs of failed items, sorted (handy for retry batches).
func (r *PayoutResult) FailedRefs() []string {
	var out []string
	for _, it := range r.Items {
		if it.Status == ItemFailed {
			out = append(out, it.Ref)
		}
	}
	sort.Strings(out)
	return out
}

// ---- CrayProvider ----

// CrayProvider is the placeholder for Cray payment rails. Until configured
// every call returns ErrNotConfigured (the API maps this to "not_configured").
type CrayProvider struct{}

func (CrayProvider) Name() string { return "cray" }

func (CrayProvider) Pay(context.Context, PayoutBatch) (*PayoutResult, error) {
	return nil, ErrNotConfigured
}

func (CrayProvider) GetBatch(context.Context, string) (*PayoutResult, error) {
	return nil, ErrNotConfigured
}

var (
	_ PayoutProvider = (*MockProvider)(nil)
	_ PayoutProvider = CrayProvider{}
)
