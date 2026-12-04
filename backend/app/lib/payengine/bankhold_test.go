package payengine

import (
	"context"
	"errors"
	"testing"
	"time"
)

func today() time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// The bank hold is enforced at the provider seam as well: a batch or a bank file that carries an account which is
// not effective yet is refused, whatever provider is behind it.
func TestBankOnHoldIsRefusedByBatchesAndBankFiles(t *testing.T) {
	b := testBatch(t, 3)
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	// effective today and in the past are payable
	b.Items[0].Bank.EffectiveFrom = today()
	b.Items[1].Bank.EffectiveFrom = today().AddDate(0, 0, -5)
	if _, err := NewMockProvider().Pay(context.Background(), b); err != nil {
		t.Fatalf("effective accounts must be payable: %v", err)
	}
	// effective tomorrow is not
	b.Items[2].Bank.EffectiveFrom = today().AddDate(0, 0, 1)
	b.IdempotencyKey = "idem-2"
	if err := b.Validate(); !errors.Is(err, ErrBankOnHold) {
		t.Fatalf("Validate: %v", err)
	}
	if _, err := NewMockProvider().Pay(context.Background(), b); !errors.Is(err, ErrBankOnHold) {
		t.Fatalf("mock provider: %v", err)
	}

	e := testEngine(t)
	s := slipFor(t, e, "held", "NG", "NGN", 50000000, nil)
	s.Employee.Bank = BankAccount{BankCode: "044", AccountNumber: "0123456789", AccountName: "Held Person"}
	if _, err := BankFile("NG", []*Payslip{s}, BankFileOptions{Reference: "R", Narration: "N"}); err != nil {
		t.Fatalf("no hold: %v", err)
	}
	s.Employee.Bank.EffectiveFrom = today().AddDate(0, 0, 2)
	if _, err := BankFile("NG", []*Payslip{s}, BankFileOptions{Reference: "R", Narration: "N"}); !errors.Is(err, ErrBankOnHold) {
		t.Fatalf("bank file: %v", err)
	}
	if _, err := BankFile("GH", []*Payslip{s}, BankFileOptions{Reference: "R", Narration: "N"}); !errors.Is(err, ErrBankOnHold) {
		t.Fatalf("ach file: %v", err)
	}
	s.Employee.Bank.EffectiveFrom = today()
	if _, err := BankFile("NG", []*Payslip{s}, BankFileOptions{Reference: "R", Narration: "N"}); err != nil {
		t.Fatalf("effective today: %v", err)
	}
}

func TestBankAccountOnHoldBoundary(t *testing.T) {
	b := BankAccount{EffectiveFrom: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)}
	if !b.OnHold(time.Date(2026, 12, 8, 23, 59, 0, 0, time.UTC)) {
		t.Fatal("the day before must be held")
	}
	if b.OnHold(time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)) || b.OnHold(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("the effective day and later must be payable")
	}
	if (BankAccount{}).OnHold(time.Now()) {
		t.Fatal("no hold date means no hold")
	}
}
