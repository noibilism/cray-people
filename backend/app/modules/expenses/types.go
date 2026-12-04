package expenses

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// Claim statuses (the state machine in transitions below).
const (
	StDraft           = "draft"
	StSubmitted       = "submitted"
	StManagerApproved = "manager_approved"
	StFinanceApproved = "finance_approved"
	StPaid            = "paid"
	StRejected        = "rejected"
	StInfoRequested   = "info_requested"
	StWithdrawn       = "withdrawn"
)

var allStatuses = []string{StDraft, StSubmitted, StManagerApproved, StFinanceApproved, StPaid, StRejected, StInfoRequested, StWithdrawn}

// queueStatuses are the statuses the finance queue shows by default.
var queueStatuses = []string{StSubmitted, StManagerApproved, StFinanceApproved, StInfoRequested}

// Flag codes computed server side.
const (
	FlagOverLimit        = "over_limit"
	FlagDuplicate        = "duplicate"
	FlagDuplicateReceipt = "duplicate_receipt"
	FlagWeekend          = "weekend"
	FlagNoReceipt        = "no_receipt"
	FlagLate             = "late_submission"
	FlagAlcohol          = "alcohol"
)

var allFlags = map[string]bool{FlagOverLimit: true, FlagDuplicate: true, FlagDuplicateReceipt: true, FlagWeekend: true, FlagNoReceipt: true, FlagLate: true, FlagAlcohol: true}

// transitions is the complete state machine: from -> allowed targets.
var transitions = map[string][]string{
	StDraft:           {StSubmitted, StManagerApproved, StFinanceApproved, StWithdrawn},
	StSubmitted:       {StManagerApproved, StFinanceApproved, StRejected, StInfoRequested, StWithdrawn},
	StManagerApproved: {StFinanceApproved, StRejected, StInfoRequested, StWithdrawn},
	StInfoRequested:   {StSubmitted, StManagerApproved, StFinanceApproved, StRejected, StWithdrawn},
	StFinanceApproved: {StPaid},
	StPaid:            {},
	StRejected:        {},
	StWithdrawn:       {},
}

// CanTransition reports whether from -> to is allowed.
func CanTransition(from, to string) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// IsTerminal reports whether no further transition is possible.
func IsTerminal(st string) bool { return len(transitions[st]) == 0 }

func validStatus(s string) bool {
	for _, v := range allStatuses {
		if v == s {
			return true
		}
	}
	return false
}

// ---- JSON out ----

type lineOut struct {
	ID           uuid.UUID `json:"id"`
	Category     string    `json:"category"`
	CategoryName string    `json:"category_name"`
	Description  string    `json:"description"`
	Merchant     string    `json:"merchant"`
	Date         string    `json:"date"`
	AmountMinor  int64     `json:"amount_minor"`
	Currency     string    `json:"currency"`
}

type receiptOut struct {
	ID          uuid.UUID  `json:"id"`
	LineID      *uuid.UUID `json:"line_id"`
	ContentType string     `json:"content_type"`
	SizeBytes   int        `json:"size_bytes"`
	URL         string     `json:"url"`
	UploadedAt  time.Time  `json:"uploaded_at"`
}

type historyOut struct {
	Action     string    `json:"action"`
	FromStatus string    `json:"from_status,omitempty"`
	ToStatus   string    `json:"to_status,omitempty"`
	At         time.Time `json:"at"`
	By         string    `json:"by"`
	Note       string    `json:"note"`
}

type claimOut struct {
	ID             uuid.UUID  `json:"id"`
	ClaimNumber    string     `json:"claim_number"`
	EmployeeID     uuid.UUID  `json:"employee_id"`
	EmployeeName   string     `json:"employee_name"`
	Department     string     `json:"department"`
	DepartmentPath string     `json:"department_path"`
	EntityID       uuid.UUID  `json:"entity_id"`
	EntityName     string     `json:"entity_name"`
	Category       string     `json:"category"`
	CategoryName   string     `json:"category_name"`
	Merchant       string     `json:"merchant"`
	Description    string     `json:"description"`
	AmountMinor    int64      `json:"amount_minor"`
	Currency       string     `json:"currency"`
	Date           string     `json:"date"`
	Status         string     `json:"status"`
	Flags          []string   `json:"flags"`
	PolicyMessage  string     `json:"policy_message"`
	ReceiptsCount  int        `json:"receipts_count"`
	SubmittedAt    *time.Time `json:"submitted_at"`
	PaidAt         *time.Time `json:"paid_at"`
	CreatedAt      time.Time  `json:"created_at"`
	InfoMessage    string     `json:"info_message,omitempty"`
	RejectReason   string     `json:"reject_reason,omitempty"`
	PayoutRef      string     `json:"payout_ref,omitempty"`
}

type claimDetail struct {
	claimOut
	Lines             []lineOut      `json:"lines"`
	Receipts          []receiptOut   `json:"receipts"`
	History           []historyOut   `json:"history"`
	FlagDetails       map[string]any `json:"flag_details,omitempty"`
	ManagerApprovedAt *time.Time     `json:"manager_approved_at"`
	FinanceApprovedAt *time.Time     `json:"finance_approved_at"`
	ManagerName       string         `json:"manager_name,omitempty"`
	CanEdit           bool           `json:"can_edit"`
}

func splitFlags(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}
