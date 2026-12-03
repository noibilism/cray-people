package expenses_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
)

func wipeExpenses(t *testing.T, slug string) {
	t.Helper()
	inTenant(t, slug, func(c context.Context, db core.DBTX, _ uuid.UUID) {
		for _, tbl := range []string{"expense_history", "expense_receipts", "expense_claim_lines", "expense_claims", "expense_payout_batches"} {
			_, err := db.ExecContext(c, "DELETE FROM "+tbl)
			require.NoError(t, err, tbl)
		}
	})
}

// Rebuild both tenants from nothing, then check the shape the frontend pages were built against.
func TestSeedShapeAndIdempotency(t *testing.T) {
	tok(t, "cray", owner)
	wipeExpenses(t, "cray")
	wipeExpenses(t, "acme")
	start := time.Now()
	require.NoError(t, core.RunSeed(context.Background()))
	require.Less(t, time.Since(start), 20*time.Second)

	shape := func() []int {
		return []int{
			count(t, "cray", `SELECT count(*) FROM expense_claims`),
			count(t, "cray", `SELECT count(*) FROM expense_claims WHERE created_at > $1`, time.Now().AddDate(-1, 0, 0)),
			count(t, "cray", `SELECT count(*) FROM expense_claims WHERE status IN ('submitted','manager_approved') AND created_at > now()-interval '30 days' AND payout_batch_id IS NULL`),
			count(t, "cray", `SELECT count(*) FROM expense_claims WHERE status IN ('submitted','manager_approved') AND cardinality(flags)>0`),
			count(t, "cray", `SELECT count(*) FROM expense_claims WHERE status='finance_approved'`),
			count(t, "cray", `SELECT count(*) FROM expense_claims WHERE status='info_requested'`),
			count(t, "acme", `SELECT count(*) FROM expense_claims`),
		}
	}
	got := shape()
	require.Greater(t, got[0], 2000)
	require.InDelta(t, 1300, got[1], 150)
	require.Equal(t, []int{23, 4, 9, 3}, got[2:6])
	require.Greater(t, got[6], 10)
	require.Equal(t, 0, count(t, "cray", `SELECT count(*) FROM expense_claims c WHERE NOT EXISTS (SELECT 1 FROM expense_claim_lines l WHERE l.claim_id=c.id)`))
	require.Equal(t, 0, count(t, "cray", `SELECT count(*) FROM expense_claims c WHERE amount_minor <> (SELECT sum(amount_minor) FROM expense_claim_lines l WHERE l.claim_id=c.id)`))
	require.Greater(t, count(t, "cray", `SELECT count(*) FROM expense_claims WHERE currency <> 'NGN'`), 0)

	// the seeded queue is what finance sees
	q := call(t, "GET", "/admin/expenses?limit=100", tok(t, "cray", ngozi), nil)
	require.Equal(t, 200, q.Status)

	// second run adds nothing
	require.NoError(t, core.RunSeed(context.Background()))
	require.Equal(t, got, shape())
}
