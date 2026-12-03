package reports_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// The generated files can hold payroll data: platform admins and impersonation sessions read none of them,
// and every table of this module has forced row level security with a tenant key.
func TestGeneratedFilesAreInvisibleToPlatformAndImpersonation(t *testing.T) {
	testkit.Boot(t)
	fin := who(t, "cray", "ngozi.amadi")
	require.Equal(t, 201, send(t, "POST", fin, "/admin/reports/run", map[string]any{"report_id": "payroll-runs"}).Status)
	tid := testkit.TenantID(t, "cray")
	ctx := context.Background()
	count := func(realm string) (files, runs int) {
		err := core.WithTx(ctx, core.TxOptions{TenantID: tid, Realm: realm}, func(c context.Context, db core.DBTX) error {
			if err := db.QueryRowContext(c, `SELECT count(*) FROM report_run_files`).Scan(&files); err != nil {
				return err
			}
			return db.QueryRowContext(c, `SELECT count(*) FROM report_runs`).Scan(&runs)
		})
		require.NoError(t, err, realm)
		return
	}
	f, r := count(core.RealmTenant)
	require.Positive(t, f)
	require.Positive(t, r)
	for _, realm := range []string{core.RealmPlatform, core.RealmImpersonation} {
		f, _ := count(realm)
		require.Zero(t, f, "%s realm must read no generated files", realm)
	}
	// nothing at all without a tenant context
	err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		var n int
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM report_definitions`).Scan(&n))
		require.Zero(t, n)
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM report_schedules`).Scan(&n))
		require.Zero(t, n)
		return nil
	})
	require.NoError(t, err)

	err = core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity FROM pg_class c WHERE c.relkind = 'r' AND c.relname LIKE 'report\_%' ORDER BY 1`)
		require.NoError(t, err)
		defer rows.Close()
		n := 0
		for rows.Next() {
			var name string
			var on, force bool
			require.NoError(t, rows.Scan(&name, &on, &force))
			require.True(t, on && force, "%s must have forced row level security", name)
			n++
		}
		require.Equal(t, 5, n)
		return rows.Err()
	})
	require.NoError(t, err)
}
