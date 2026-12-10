package career_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/career"
	"crayhr/app/testkit"
)

var errRollback = errors.New("rollback")

// The staging loader maps people and builds plans, and a second run changes nothing. It runs inside a transaction that is rolled
// back, so the shared test tenant is left as it was.
func TestStagingDemoLoadsAndIsIdempotent(t *testing.T) {
	_ = tok(t, tenant, hrEmail) // boots the test app
	tid := testkit.TenantID(t, tenant)
	err := core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		n := func(q string) int {
			var c int
			require.NoError(t, db.QueryRowContext(ctx, q).Scan(&c))
			return c
		}
		_, err := db.ExecContext(ctx, `DELETE FROM career_plans`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `DELETE FROM career_employee_levels`)
		require.NoError(t, err)
		require.NoError(t, career.LoadDemo(ctx, db, uuid.UUID(tid)))
		m, p, g := n(`SELECT count(*) FROM career_employee_levels`), n(`SELECT count(*) FROM career_plans`), n(`SELECT count(*) FROM career_goals`)
		require.Greater(t, m, 0)
		require.Greater(t, p, 0)
		require.Greater(t, g, 0)
		require.Equal(t, 1, n(`SELECT count(*) FROM career_checkins WHERE employee_confirmed_at IS NOT NULL AND manager_confirmed_at IS NULL`))
		require.Equal(t, 1, n(`SELECT count(*) FROM career_settings WHERE plan_due_date > (now() AT TIME ZONE 'UTC')::date`))
		require.NoError(t, career.LoadDemo(ctx, db, uuid.UUID(tid)))
		require.Equal(t, m, n(`SELECT count(*) FROM career_employee_levels`))
		require.Equal(t, p, n(`SELECT count(*) FROM career_plans`))
		// a tenant loaded before v1.1: the top-up adds due date and check-ins in each state, once
		_, err = db.ExecContext(ctx, `DELETE FROM career_checkins`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `DELETE FROM career_settings`)
		require.NoError(t, err)
		require.NoError(t, career.LoadDemo(ctx, db, uuid.UUID(tid)))
		c := n(`SELECT count(*) FROM career_checkins`)
		require.GreaterOrEqual(t, c, 4)
		require.Equal(t, 1, n(`SELECT count(*) FROM career_settings WHERE plan_due_date < (now() AT TIME ZONE 'UTC')::date`))
		require.NoError(t, career.LoadDemo(ctx, db, uuid.UUID(tid)))
		require.Equal(t, c, n(`SELECT count(*) FROM career_checkins`))
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
}
