package expenses

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// locked is a claim row locked FOR UPDATE inside the request transaction.
type locked struct {
	ID, EmployeeID, EntityID uuid.UUID
	Status, Currency         string
	Amount                   int64
	Flags                    []string
	InfoFrom                 string
	ManagerApprovedBy        *uuid.UUID
	ClaimNumber              string
	EmpUserID                *uuid.UUID
	EmpManagerID             *uuid.UUID
	EmpName                  string
	Description              string
}

func lockClaim(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (*locked, error) {
	var l locked
	var flags string
	var infoFrom sql.NullString
	var mab, usr, mgr uuid.NullUUID
	err := db.QueryRowContext(ctx, `SELECT c.id, c.employee_id, c.entity_id, c.status, c.currency, c.amount_minor, array_to_string(c.flags, ','), c.info_from,
			c.manager_approved_by, c.claim_number, c.description, e.user_id, e.manager_id, e.first_name || ' ' || e.last_name
		FROM expense_claims c JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.employee_id
		WHERE c.tenant_id=$1 AND c.id=$2 FOR UPDATE OF c`, tenant, id).
		Scan(&l.ID, &l.EmployeeID, &l.EntityID, &l.Status, &l.Currency, &l.Amount, &flags, &infoFrom, &mab, &l.ClaimNumber, &l.Description, &usr, &mgr, &l.EmpName)
	if err != nil {
		return nil, err
	}
	l.Flags = splitFlags(flags)
	l.InfoFrom = infoFrom.String
	if mab.Valid {
		v := mab.UUID
		l.ManagerApprovedBy = &v
	}
	if usr.Valid {
		v := usr.UUID
		l.EmpUserID = &v
	}
	if mgr.Valid {
		v := mgr.UUID
		l.EmpManagerID = &v
	}
	return &l, nil
}

// cas performs a compare-and-swap status update; set is extra assignments using $5...
func cas(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, from []string, to, set string, args ...any) error {
	sqlText := fmt.Sprintf(`UPDATE expense_claims SET status=$3, %s version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2 AND status = ANY($4::text[])`, set)
	all := append([]any{tenant, id, to, "{" + strings.Join(from, ",") + "}"}, args...)
	res, err := db.ExecContext(ctx, sqlText, all...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.ErrConflict("The claim changed while you were working on it. Reload and try again.")
	}
	return nil
}

func invalidState(l *locked, action string) error {
	return core.ErrConflict(fmt.Sprintf("A claim that is %s cannot be %s.", strings.ReplaceAll(l.Status, "_", " "), action)).WithDetail("status", l.Status)
}

type actor struct {
	P    *core.Principal
	Name string
}

func (a actor) id() *uuid.UUID { u := a.P.UserID; return &u }

func audit(ctx context.Context, l *locked, action string, before, after string, extra map[string]any) {
	ent := l.EntityID
	meta := map[string]any{"claim_number": l.ClaimNumber}
	for k, v := range extra {
		meta[k] = v
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: action, ObjectType: "expense_claim", ObjectID: l.ID.String(), EntityID: &ent,
		Before: map[string]any{"status": before}, After: map[string]any{"status": after}, Meta: meta})
}

func notifyClaimant(ctx context.Context, l *locked, kind, title, body string) {
	if l.EmpUserID == nil {
		return
	}
	_ = core.Notify(ctx, *l.EmpUserID, kind, title, body, "/expenses")
}

// ---- submit / withdraw (employee) ----

func submitClaim(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, l *locked) (string, error) {
	if l.Status != StDraft && l.Status != StInfoRequested {
		return "", invalidState(l, "submitted")
	}
	var lines int
	var latest time.Time
	if err := db.QueryRowContext(ctx, `SELECT count(*), coalesce(max(expense_date), now()::date) FROM expense_claim_lines WHERE tenant_id=$1 AND claim_id=$2`, tenant, l.ID).Scan(&lines, &latest); err != nil {
		return "", err
	}
	if lines == 0 {
		return "", core.ErrValidation(map[string]string{"lines": "add at least one expense line"})
	}
	if latest.After(time.Now().UTC().Add(36 * time.Hour)) {
		return "", core.ErrValidation(map[string]string{"date": "cannot be in the future"})
	}
	target := StSubmitted
	action := "submitted"
	if l.Status == StInfoRequested {
		action = "resubmitted"
		if l.InfoFrom == "finance" && l.ManagerApprovedBy != nil {
			target = StManagerApproved
		}
	}
	if err := cas(ctx, db, tenant, l.ID, []string{l.Status}, target, `submitted_at=coalesce(submitted_at, now()), info_from=NULL, info_message='', `); err != nil {
		return "", err
	}
	if err := addHistory(ctx, db, tenant, l.ID, action, l.Status, target, a.id(), a.Name, ""); err != nil {
		return "", err
	}
	audit(ctx, l, "expenses.claim.submit", l.Status, target, nil)
	prev := l.Status
	l.Status = target
	if _, err := refreshFlags(ctx, db, tenant, l.ID, true); err != nil {
		return "", err
	}
	if err := reloadFlags(ctx, db, tenant, l); err != nil {
		return "", err
	}
	// notify the manager that a claim is waiting
	if target == StSubmitted && l.EmpManagerID != nil {
		var mu uuid.NullUUID
		if err := db.QueryRowContext(ctx, `SELECT user_id FROM employees WHERE tenant_id=$1 AND id=$2`, tenant, *l.EmpManagerID).Scan(&mu); err == nil && mu.Valid {
			_ = core.Notify(ctx, mu.UUID, "expense.pending", "Expense claim to approve", l.EmpName+" submitted "+l.ClaimNumber+" ("+FormatMoney(l.Amount, l.Currency)+")", "/expenses?tab=team")
		}
	}
	_ = prev
	if err := autoAdvance(ctx, db, tenant, a, l); err != nil {
		return "", err
	}
	return l.Status, nil
}

func reloadFlags(ctx context.Context, db core.DBTX, tenant uuid.UUID, l *locked) error {
	var flags string
	if err := db.QueryRowContext(ctx, `SELECT array_to_string(flags, ',') FROM expense_claims WHERE tenant_id=$1 AND id=$2`, tenant, l.ID).Scan(&flags); err != nil {
		return err
	}
	l.Flags = splitFlags(flags)
	return nil
}

// autoAdvance skips the manager step when the employee has no manager and the
// finance step when the amount is under the configured threshold and nothing is flagged.
func autoAdvance(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, l *locked) error {
	if l.Status == StSubmitted && l.EmpManagerID == nil {
		if err := cas(ctx, db, tenant, l.ID, []string{StSubmitted}, StManagerApproved, ``); err != nil {
			return err
		}
		if err := addHistory(ctx, db, tenant, l.ID, "manager_step_skipped", StSubmitted, StManagerApproved, nil, "System", "No line manager is assigned"); err != nil {
			return err
		}
		l.Status = StManagerApproved
	}
	if l.Status == StManagerApproved && len(l.Flags) == 0 {
		st, err := loadSettings(ctx, db, tenant)
		if err != nil {
			return err
		}
		if th, ok := st.FinanceSkipBelow[l.Currency]; ok && th > 0 && l.Amount <= th {
			if err := cas(ctx, db, tenant, l.ID, []string{StManagerApproved}, StFinanceApproved, `finance_approved_at=now(), `); err != nil {
				return err
			}
			if err := addHistory(ctx, db, tenant, l.ID, "finance_auto_approved", StManagerApproved, StFinanceApproved, nil, "System", "Below the finance review threshold of "+FormatMoney(th, l.Currency)); err != nil {
				return err
			}
			l.Status = StFinanceApproved
			return onFinanceApproved(ctx, db, tenant, l)
		}
	}
	return nil
}

func withdrawClaim(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, l *locked) error {
	switch l.Status {
	case StDraft, StSubmitted, StManagerApproved, StInfoRequested:
	default:
		return invalidState(l, "withdrawn")
	}
	if err := cas(ctx, db, tenant, l.ID, []string{l.Status}, StWithdrawn, ``); err != nil {
		return err
	}
	if err := addHistory(ctx, db, tenant, l.ID, "withdrawn", l.Status, StWithdrawn, a.id(), a.Name, ""); err != nil {
		return err
	}
	audit(ctx, l, "expenses.claim.withdraw", l.Status, StWithdrawn, nil)
	// a withdrawn claim no longer counts as a duplicate of anything
	_, err := refreshFlags(ctx, db, tenant, l.ID, true)
	return err
}

// ---- approvals ----

// roleKind is who is acting: the line manager or finance.
type roleKind string

const (
	roleManager roleKind = "manager"
	roleFinance roleKind = "finance"
)

func managerApprove(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, l *locked) error {
	if l.Status != StSubmitted {
		return invalidState(l, "approved by a manager")
	}
	if l.EmpUserID != nil && *l.EmpUserID == a.P.UserID {
		return core.ErrForbidden("You cannot approve your own claim")
	}
	if err := cas(ctx, db, tenant, l.ID, []string{StSubmitted}, StManagerApproved, `manager_approved_by=$5, manager_approved_at=now(), `, a.P.UserID); err != nil {
		return err
	}
	if err := addHistory(ctx, db, tenant, l.ID, "manager_approved", StSubmitted, StManagerApproved, a.id(), a.Name, ""); err != nil {
		return err
	}
	audit(ctx, l, "expenses.claim.manager_approve", StSubmitted, StManagerApproved, nil)
	notifyClaimant(ctx, l, "expense.manager_approved", "Expense approved by your manager", l.ClaimNumber+" now goes to finance.")
	l.Status = StManagerApproved
	l.ManagerApprovedBy = a.id()
	if err := reloadFlags(ctx, db, tenant, l); err != nil {
		return err
	}
	return autoAdvance(ctx, db, tenant, a, l)
}

func financeApprove(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, l *locked) error {
	if l.EmpUserID != nil && *l.EmpUserID == a.P.UserID {
		return core.ErrForbidden("You cannot approve your own claim")
	}
	st, err := loadSettings(ctx, db, tenant)
	if err != nil {
		return err
	}
	action := "finance_approved"
	switch l.Status {
	case StManagerApproved:
		if st.DistinctApprovers && l.ManagerApprovedBy != nil && *l.ManagerApprovedBy == a.P.UserID {
			return core.ErrForbidden("A different person must give the finance approval")
		}
	case StSubmitted:
		if !st.AllowFinanceOverride {
			return core.ErrConflict("The claim is waiting for the line manager's approval").WithDetail("status", l.Status)
		}
		action = "finance_override"
	default:
		return invalidState(l, "approved by finance")
	}
	from := l.Status
	if err := cas(ctx, db, tenant, l.ID, []string{from}, StFinanceApproved, `finance_approved_by=$5, finance_approved_at=now(), `, a.P.UserID); err != nil {
		return err
	}
	note := ""
	if action == "finance_override" {
		note = "Approved by finance before the line manager"
	}
	if err := addHistory(ctx, db, tenant, l.ID, action, from, StFinanceApproved, a.id(), a.Name, note); err != nil {
		return err
	}
	audit(ctx, l, "expenses.claim.finance_approve", from, StFinanceApproved, map[string]any{"override": action == "finance_override"})
	l.Status = StFinanceApproved
	return onFinanceApproved(ctx, db, tenant, l)
}

// onFinanceApproved emits expense.approved and posts the accrual journal.
func onFinanceApproved(ctx context.Context, db core.DBTX, tenant uuid.UUID, l *locked) error {
	ent := l.EntityID
	if err := core.Emit(ctx, db, tenant, core.DomainEvent{
		Name: "expense.approved", EntityID: &ent, ObjectType: "expense_claim", ObjectID: l.ID,
		Payload:        map[string]any{"claim_id": l.ID.String(), "employee_id": l.EmployeeID.String(), "amount_minor": l.Amount, "currency": l.Currency, "entity_id": l.EntityID.String()},
		IdempotencyKey: "expense-approved-" + l.ID.String(),
	}); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT cat.code, sum(l.amount_minor) FROM expense_claim_lines l JOIN expense_categories cat ON cat.tenant_id=l.tenant_id AND cat.id=l.category_id
		WHERE l.tenant_id=$1 AND l.claim_id=$2 GROUP BY cat.code ORDER BY cat.code`, tenant, l.ID)
	if err != nil {
		return err
	}
	var posts []Posting
	for rows.Next() {
		var code string
		var amt int64
		if err := rows.Scan(&code, &amt); err != nil {
			rows.Close()
			return err
		}
		posts = append(posts, Posting{Account: "expense:" + code, Currency: l.Currency, AmountMinor: amt, Side: "debit"})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	posts = append(posts, Posting{Account: "expenses:reimbursable", Currency: l.Currency, AmountMinor: l.Amount, Side: "credit"})
	j := Journal{IdempotencyKey: "expense-" + l.ID.String() + "-approved", Description: "Expense claim " + l.ClaimNumber + " approved", Date: time.Now().UTC(),
		SourceType: "expense_claim", SourceID: l.ID.String(), Postings: posts}
	if err := currentPoster().PostJournal(ctx, db, l.EntityID, j); err != nil {
		return err
	}
	notifyClaimant(ctx, l, "expense.approved", "Expense approved", l.ClaimNumber+" was approved and will be paid out.")
	return nil
}

func rejectClaim(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, l *locked, role roleKind, reason string) error {
	allowed := []string{StSubmitted}
	if role == roleFinance {
		allowed = []string{StSubmitted, StManagerApproved, StInfoRequested}
	}
	ok := false
	for _, s := range allowed {
		ok = ok || s == l.Status
	}
	if !ok {
		return invalidState(l, "rejected")
	}
	if l.EmpUserID != nil && *l.EmpUserID == a.P.UserID {
		return core.ErrForbidden("You cannot reject your own claim")
	}
	from := l.Status
	if err := cas(ctx, db, tenant, l.ID, []string{from}, StRejected, `reject_reason=$5, rejected_by=$6, rejected_at=now(), `, reason, a.P.UserID); err != nil {
		return err
	}
	if err := addHistory(ctx, db, tenant, l.ID, string(role)+"_rejected", from, StRejected, a.id(), a.Name, reason); err != nil {
		return err
	}
	audit(ctx, l, "expenses.claim.reject", from, StRejected, map[string]any{"by": string(role)})
	notifyClaimant(ctx, l, "expense.rejected", "Expense rejected", l.ClaimNumber+": "+reason)
	_, err := refreshFlags(ctx, db, tenant, l.ID, true)
	return err
}

func requestInfo(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, l *locked, role roleKind, message string) error {
	allowed := []string{StSubmitted}
	if role == roleFinance {
		allowed = []string{StSubmitted, StManagerApproved}
	}
	ok := false
	for _, s := range allowed {
		ok = ok || s == l.Status
	}
	if !ok {
		return invalidState(l, "sent back for information")
	}
	if l.EmpUserID != nil && *l.EmpUserID == a.P.UserID {
		return core.ErrForbidden("You cannot review your own claim")
	}
	from := l.Status
	if err := cas(ctx, db, tenant, l.ID, []string{from}, StInfoRequested, `info_from=$5, info_message=$6, `, string(role), message); err != nil {
		return err
	}
	if err := addHistory(ctx, db, tenant, l.ID, string(role)+"_info_requested", from, StInfoRequested, a.id(), a.Name, message); err != nil {
		return err
	}
	audit(ctx, l, "expenses.claim.request_info", from, StInfoRequested, map[string]any{"by": string(role)})
	notifyClaimant(ctx, l, "expense.info_requested", "More information needed", l.ClaimNumber+": "+message)
	return nil
}
