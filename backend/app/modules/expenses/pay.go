package expenses

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

type batchOut struct {
	ID          uuid.UUID   `json:"id"`
	Reference   string      `json:"reference"`
	EntityID    uuid.UUID   `json:"entity_id"`
	Currency    string      `json:"currency"`
	Total       int64       `json:"total_minor"`
	Count       int         `json:"claim_count"`
	Provider    string      `json:"provider"`
	ProviderRef string      `json:"payout_ref"`
	ClaimIDs    []uuid.UUID `json:"claim_ids"`
}

type payRow struct {
	ID, EmployeeID, EntityID uuid.UUID
	Currency, Status, Number string
	Amount                   int64
	EmpUserID                *uuid.UUID
}

// batchPay settles finance-approved claims. Claims are locked in id order (no
// deadlocks between concurrent batches); every id must be visible to the caller's
// scope and finance-approved, otherwise nothing is paid.
func batchPay(ctx context.Context, db core.DBTX, tenant uuid.UUID, a actor, scope core.Scope, ids []uuid.UUID, reference string) ([]batchOut, error) {
	sorted := append([]uuid.UUID(nil), ids...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].String() < sorted[j].String() })
	q := &qb{}
	idArr := make([]string, len(sorted))
	for i, id := range sorted {
		idArr[i] = id.String()
	}
	sqlText := `SELECT c.id, c.employee_id, c.entity_id, c.currency, c.status, c.claim_number, c.amount_minor, e.user_id
		FROM expense_claims c JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.employee_id
		WHERE c.tenant_id=` + q.add(tenant) + ` AND c.id = ANY(` + q.add("{"+strings.Join(idArr, ",")+"}") + `::uuid[]) AND ` + q.scope(scope, "e.user_id", "c.entity_id") + `
		ORDER BY c.id FOR UPDATE OF c`
	rows, err := db.QueryContext(ctx, sqlText, q.args...)
	if err != nil {
		return nil, err
	}
	var found []payRow
	for rows.Next() {
		var r payRow
		var u uuid.NullUUID
		if err := rows.Scan(&r.ID, &r.EmployeeID, &r.EntityID, &r.Currency, &r.Status, &r.Number, &r.Amount, &u); err != nil {
			rows.Close()
			return nil, err
		}
		if u.Valid {
			v := u.UUID
			r.EmpUserID = &v
		}
		found = append(found, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(found) != len(sorted) {
		return nil, core.ErrNotFound("Expense claim")
	}
	var invalid []map[string]any
	for _, r := range found {
		if r.EmpUserID != nil && *r.EmpUserID == a.P.UserID {
			return nil, core.ErrForbidden("You cannot pay out your own claim")
		}
		if r.Status != StFinanceApproved {
			invalid = append(invalid, map[string]any{"id": r.ID.String(), "status": r.Status})
		}
	}
	if len(invalid) > 0 {
		return nil, core.ErrConflict("Only finance-approved claims can be paid").WithDetail("invalid", invalid)
	}
	type gk struct {
		entity   uuid.UUID
		currency string
	}
	groups := map[gk][]payRow{}
	var keys []gk
	for _, r := range found {
		k := gk{r.EntityID, r.Currency}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], r)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].entity != keys[j].entity {
			return keys[i].entity.String() < keys[j].entity.String()
		}
		return keys[i].currency < keys[j].currency
	})
	base := reference
	if base == "" {
		base = "EXB-" + time.Now().UTC().Format("20060102") + "-" + randBase32(6)
	}
	var out []batchOut
	for i, k := range keys {
		rs := groups[k]
		var total int64
		cids := make([]uuid.UUID, len(rs))
		for j, r := range rs {
			total += r.Amount
			cids[j] = r.ID
		}
		ref := base
		if len(keys) > 1 {
			ref = fmt.Sprintf("%s-%d", base, i+1)
		}
		pb := PayoutBatch{Reference: ref, EntityID: k.entity, Currency: k.currency, Total: total, ClaimIDs: cids}
		pay := currentPayer()
		providerRef, err := pay.Pay(ctx, db, pb)
		if err != nil {
			return nil, core.ErrConflict("The payout provider rejected the batch").WithDetail("reference", ref)
		}
		var batchID uuid.UUID
		err = db.QueryRowContext(ctx, `INSERT INTO expense_payout_batches (tenant_id, entity_id, reference, currency, total_minor, claim_count, provider, paid_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (tenant_id, reference) DO NOTHING RETURNING id`,
			tenant, k.entity, ref, k.currency, total, len(rs), pay.Name(), a.P.UserID).Scan(&batchID)
		if err == sql.ErrNoRows {
			return nil, core.ErrConflict("That payout reference was already used")
		}
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			if err := cas(ctx, db, tenant, r.ID, []string{StFinanceApproved}, StPaid, `paid_at=now(), payout_batch_id=$5, payout_ref=$6, `, batchID, providerRef); err != nil {
				return nil, err
			}
			if err := addHistory(ctx, db, tenant, r.ID, "paid", StFinanceApproved, StPaid, a.id(), a.Name, "Payout "+ref); err != nil {
				return nil, err
			}
			ent := r.EntityID
			if err := core.Emit(ctx, db, tenant, core.DomainEvent{
				Name: "expense.paid", EntityID: &ent, ObjectType: "expense_claim", ObjectID: r.ID,
				Payload:        map[string]any{"claim_id": r.ID.String(), "employee_id": r.EmployeeID.String(), "payout_ref": providerRef, "amount_minor": r.Amount, "currency": r.Currency, "batch_reference": ref},
				IdempotencyKey: "expense-paid-" + r.ID.String(),
			}); err != nil {
				return nil, err
			}
			l := &locked{ID: r.ID, EntityID: r.EntityID, ClaimNumber: r.Number, EmpUserID: r.EmpUserID}
			audit(ctx, l, "expenses.claim.pay", StFinanceApproved, StPaid, map[string]any{"batch": ref, "amount_minor": r.Amount, "currency": r.Currency})
			notifyClaimant(ctx, l, "expense.paid", "Expense paid", r.Number+" was paid out ("+FormatMoney(r.Amount, r.Currency)+").")
		}
		j := Journal{IdempotencyKey: "expense-batch-" + batchID.String() + "-paid", Description: "Expense reimbursement batch " + ref, Date: time.Now().UTC(),
			SourceType: "expense_payout_batch", SourceID: batchID.String(),
			Postings: []Posting{
				{Account: "expenses:reimbursable", Currency: k.currency, AmountMinor: total, Side: "debit"},
				{Account: "entity:cash:payout", Currency: k.currency, AmountMinor: total, Side: "credit"},
			}}
		if err := currentPoster().PostJournal(ctx, db, k.entity, j); err != nil {
			return nil, err
		}
		ent := k.entity
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.batch.pay", ObjectType: "expense_payout_batch", ObjectID: batchID.String(), EntityID: &ent,
			After: map[string]any{"reference": ref, "currency": k.currency, "total_minor": total, "claims": len(rs), "provider": pay.Name()}})
		out = append(out, batchOut{ID: batchID, Reference: ref, EntityID: k.entity, Currency: k.currency, Total: total, Count: len(rs), Provider: pay.Name(), ProviderRef: providerRef, ClaimIDs: cids})
	}
	return out, nil
}
