package modules_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

type outboxRow struct {
	Key, Source string
	SourceID    uuid.UUID
	Postings    []struct {
		Account, Side, Currency string
		Amount                  int64
	}
}

func outboxRows(t *testing.T, tenant uuid.UUID, where string, arg any) []outboxRow {
	t.Helper()
	var out []outboxRow
	require.NoError(t, core.WithTenantTx(context.Background(), tenant, func(ctx context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(ctx, `SELECT idempotency_key, source_type, coalesce(source_id,'00000000-0000-0000-0000-000000000000'), payload->'journal'->'postings'
			FROM ledger_outbox WHERE tenant_id=$1 AND `+where, tenant, arg)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r outboxRow
			var raw []byte
			if err := rows.Scan(&r.Key, &r.Source, &r.SourceID, &raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &r.Postings); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	}))
	return out
}

func balanced(t *testing.T, r outboxRow) {
	t.Helper()
	require.GreaterOrEqual(t, len(r.Postings), 2)
	var dr, cr int64
	for _, p := range r.Postings {
		require.Positive(t, p.Amount)
		switch p.Side {
		case "debit":
			dr += p.Amount
		case "credit":
			cr += p.Amount
		default:
			t.Fatalf("unknown side %q", p.Side)
		}
	}
	require.Equal(t, dr, cr, "journal %s must balance", r.Key)
}

// Expense approval and payout must reach payroll's ledger outbox through the wiring in wire.go,
// not the default event-only poster.
func TestExpenseJournalsReachLedgerOutbox(t *testing.T) {
	testkit.Boot(t)
	tenant := testkit.TenantID(t, "cray")
	call := func(method, path, tok string, body any) *testkit.Resp {
		// money moving routes need an Idempotency-Key (SEC-003)
		return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: tok, Body: body, Headers: map[string]string{"Idempotency-Key": "w-" + testkit.Unique() + "-key"}})
	}
	emp := testkit.Demo(t, "cray", "tunde.bello@cray.test").Access
	mgr := testkit.Demo(t, "cray", "kwame.mensah@cray.test").Access
	fin := testkit.Demo(t, "cray", "ngozi.amadi@cray.test").Access

	day := time.Now().UTC().AddDate(0, 0, -5)
	for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		day = day.AddDate(0, 0, -1)
	}
	amount := int64(150000)
	r := call("POST", "/me/expenses", emp, map[string]any{"category": "meals", "amount_minor": amount, "currency": "NGN",
		"date": day.Format("2006-01-02"), "description": "Wiring check " + testkit.Unique(), "merchant": "Chicken Republic"})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := r.Data()["id"].(string)
	require.Equal(t, 200, call("POST", "/me/expenses/"+id+"/submit", emp, nil).Status)
	require.Equal(t, 200, call("POST", "/team/expenses/"+id+"/approve", mgr, nil).Status)
	a := call("POST", "/admin/expenses/"+id+"/approve", fin, nil)
	require.Equal(t, 200, a.Status, string(a.Body))

	acc := outboxRows(t, tenant, "idempotency_key=$2", "expense-"+id+"-approved")
	require.Len(t, acc, 1, "accrual journal queued in ledger_outbox")
	require.Equal(t, "expense_claim", acc[0].Source)
	require.Equal(t, id, acc[0].SourceID.String())
	balanced(t, acc[0])
	var credit int64
	for _, p := range acc[0].Postings {
		if p.Side == "credit" {
			require.Equal(t, "expenses:reimbursable", p.Account)
			credit += p.Amount
		}
	}
	require.Equal(t, amount, credit)

	ref := "WIRE-" + testkit.Unique()[:8]
	p := call("POST", "/admin/expenses/batch-pay", fin, map[string]any{"ids": []string{id}, "reference": ref})
	require.Equal(t, 200, p.Status, string(p.Body))
	pay := outboxRows(t, tenant, "source_type='expense_payout_batch' AND payload->'journal'->>'description'=$2", "Expense reimbursement batch "+ref)
	require.Len(t, pay, 1, "payout journal queued in ledger_outbox")
	balanced(t, pay[0])
	require.Equal(t, amount, pay[0].Postings[0].Amount)
}
