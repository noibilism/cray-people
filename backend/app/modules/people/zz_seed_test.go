package people_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// Runs last (file name order): re-seeding must not duplicate anything and must stay fast.
func TestSeedIsIdempotentAndFast(t *testing.T) {
	testkit.Boot(t)
	count := func(slug string) map[string]int {
		out := map[string]int{}
		tid := testkit.TenantID(t, slug)
		require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
			for k, q := range map[string]string{
				"employees": `SELECT count(*) FROM employees`,
				"profiles":  `SELECT count(*) FROM employee_profiles`,
				"banks":     `SELECT count(*) FROM employee_bank_accounts`,
				"docs":      `SELECT count(*) FROM employee_documents WHERE storage_key LIKE '%/seed-%'`,
				"blobs":     `SELECT count(*) FROM employee_document_blobs`,
				"seedhist":  `SELECT count(*) FROM employment_history WHERE actor_name IN ('System (seed)', 'Amina Okafor') AND changes <> '{}'::jsonb`,
			} {
				var n int
				if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
					return err
				}
				out[k] = n
			}
			return nil
		}))
		return out
	}
	// one pass first: people created by other tests are backfilled with profiles and bank rows
	require.NoError(t, core.RunSeed(context.Background()))
	before := map[string]map[string]int{"cray": count("cray"), "acme": count("acme")}
	require.Equal(t, 268, seeded(t, "cray"))
	require.Equal(t, 12, seeded(t, "acme"))
	start := time.Now()
	require.NoError(t, core.RunSeed(context.Background()))
	require.Less(t, time.Since(start), 20*time.Second)
	after := map[string]map[string]int{"cray": count("cray"), "acme": count("acme")}
	require.Equal(t, before, after)
	require.Equal(t, 268, seeded(t, "cray"))
	require.Equal(t, 12, seeded(t, "acme"))
}

// seeded counts the people the foundation seed owns (numbers CRY-0001..0268 and ACM-0001..0012).
func seeded(t *testing.T, slug string) int {
	tid := testkit.TenantID(t, slug)
	var n int
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM employees WHERE employee_number ~ '^(CRY|ACM)-[0-9]{4}$' AND substring(employee_number from 5)::int <= CASE WHEN employee_number LIKE 'CRY%' THEN 268 ELSE 12 END`).Scan(&n)
	}))
	return n
}
