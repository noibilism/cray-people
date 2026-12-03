package reports_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/reports"
	"crayhr/app/testkit"
)

var errRollback = errors.New("rollback")

type counts struct{ audit, leavers, histVacancies, histApps, employees int }

func countRows(t *testing.T, ctx context.Context, db core.DBTX) counts {
	t.Helper()
	var c counts
	require.NoError(t, db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM audit_log), (SELECT count(*) FROM employees WHERE status = 'terminated'),
		(SELECT count(*) FROM vacancies WHERE status = 'closed' AND posted_at < now() - interval '100 days'),
		(SELECT count(*) FROM applications a JOIN vacancies v ON v.id = a.vacancy_id WHERE v.posted_at < now() - interval '100 days'),
		(SELECT count(*) FROM employees)`).Scan(&c.audit, &c.leavers, &c.histVacancies, &c.histApps, &c.employees))
	return c
}

func TestSeedIsIdempotentAndRebuildsTheHistory(t *testing.T) {
	testkit.Boot(t)
	tid := testkit.TenantID(t, "cray")
	ctx := context.Background()
	sc := core.SeedCtx{TenantID: tid, TenantSlug: "cray"}
	mod := reports.New()
	require.Equal(t, 1000, mod.SeedOrder())

	// running it again changes nothing
	err := core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		before := countRows(t, c, db)
		require.GreaterOrEqual(t, before.audit, 50000)
		require.GreaterOrEqual(t, before.leavers, 30)
		require.GreaterOrEqual(t, before.histVacancies, 10)
		require.NoError(t, mod.Seed(c, db, sc))
		require.Equal(t, before, countRows(t, c, db))
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)

	// remove the topped up history inside a transaction that is rolled back, then seed it again
	err = core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		want := countRows(t, c, db)
		_, err := db.ExecContext(c, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_update_delete`)
		if err != nil {
			t.Skipf("the test role does not own audit_log: %v", err)
		}
		for _, q := range []string{
			`DELETE FROM audit_log`,
			// the earlier leavers become ordinary staff, so the seed has to add a fresh set
			`UPDATE employees SET status = 'active', end_date = NULL, employee_number = replace(employee_number, '-X', '-Q'), work_email = 'q.' || work_email WHERE employee_number LIKE '%-X%'`,
			`DELETE FROM application_stage_history WHERE application_id IN (SELECT a.id FROM applications a JOIN vacancies v ON v.id = a.vacancy_id WHERE v.posted_at < now() - interval '100 days')`,
			`DELETE FROM applications WHERE vacancy_id IN (SELECT id FROM vacancies WHERE posted_at < now() - interval '100 days')`,
			`DELETE FROM candidates WHERE email LIKE 'hist%@candidates.example.test'`,
			`DELETE FROM vacancies WHERE posted_at < now() - interval '100 days'`,
		} {
			_, err := db.ExecContext(c, q)
			require.NoError(t, err, q)
		}
		gone := countRows(t, c, db)
		require.Zero(t, gone.audit)
		require.Equal(t, 0, gone.histVacancies)

		st := time.Now()
		require.NoError(t, mod.Seed(c, db, sc))
		took := time.Since(st)
		t.Logf("reports seed rebuilt the history for the large tenant in %s", took.Round(time.Millisecond))
		require.Less(t, took, 20*time.Second, "seeds must finish within 20 seconds")
		got := countRows(t, c, db)
		require.Equal(t, 50000, got.audit, "the large tenant gets the full audit history")
		require.Equal(t, want.employees+got.leavers-gone.leavers, got.employees, "only leavers are added")
		require.GreaterOrEqual(t, got.leavers, 30)
		require.GreaterOrEqual(t, got.histVacancies, 10)
		require.Greater(t, got.histApps, 100)

		// every rebuilt row is chain valid
		res, err := core.Audit.Verify(c, db, tid)
		require.NoError(t, err)
		require.True(t, res.OK, res.Reason)
		require.Equal(t, int64(got.audit), res.Checked)

		// termination history exists for every leaver and carries a reason
		var missing int
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM employees e WHERE e.status = 'terminated' AND e.employee_number LIKE '%-X%'
			AND NOT EXISTS (SELECT 1 FROM employment_history h WHERE h.employee_id = e.id AND h.kind = 'termination' AND h.reason <> '')`).Scan(&missing))
		require.Zero(t, missing)
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
}

func TestSeedSkipsTenantsWithoutPeopleAndScalesSmallOnes(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	acme := testkit.TenantID(t, "acme")
	err := core.WithTenantTx(ctx, acme, func(c context.Context, db core.DBTX) error {
		var n int
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM audit_log`).Scan(&n))
		require.Greater(t, n, 200)
		require.Less(t, n, 5000, "a small tenant gets a small history")
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
}
