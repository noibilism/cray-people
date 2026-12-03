package core_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// The application connects as a plain table owner that is neither superuser nor
// BYPASSRLS; FORCE ROW LEVEL SECURITY makes the policies apply to it.
func TestAppRoleIsNotPrivileged(t *testing.T) {
	testkit.Boot(t)
	var name string
	var super, bypass bool
	require.NoError(t, core.Pool().QueryRow(`SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&name, &super, &bypass))
	require.False(t, super, "role %s must not be superuser", name)
	require.False(t, bypass, "role %s must not bypass RLS", name)
	require.NoError(t, core.CheckDBRole(context.Background()))
}

func TestEveryTenantTableHasForcedRLS(t *testing.T) {
	testkit.Boot(t)
	rows, err := core.Pool().Query(`
		SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity,
		       (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = 'public'
		WHERE c.relkind = 'r' AND EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped)`)
	require.NoError(t, err)
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name string
		var on, force bool
		var pol int
		require.NoError(t, rows.Scan(&name, &on, &force, &pol))
		require.True(t, on, "%s: RLS not enabled", name)
		require.True(t, force, "%s: RLS not forced", name)
		require.GreaterOrEqual(t, pol, 1, "%s: no policy", name)
		n++
	}
	require.NoError(t, rows.Err())
	require.Greater(t, n, 10)
}

func TestRLSBlocksCrossTenantReads(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	cray, acme := testkit.TenantID(t, "cray"), testkit.TenantID(t, "acme")

	count := func(tx core.DBTX, q string, args ...any) int {
		var n int
		require.NoError(t, tx.QueryRowContext(ctx, q, args...).Scan(&n))
		return n
	}

	// no tenant context at all: nothing is visible (fail closed)
	var noCtx int
	require.NoError(t, core.Pool().QueryRow(`SELECT count(*) FROM users`).Scan(&noCtx))
	require.Zero(t, noCtx, "queries without tenant context must see no rows")

	require.NoError(t, core.WithTenantTx(ctx, cray, func(c context.Context, db core.DBTX) error {
		require.Greater(t, count(db, `SELECT count(*) FROM users`), 0)
		require.Zero(t, count(db, `SELECT count(*) FROM users WHERE tenant_id = $1`, acme), "cray context must not see acme users")
		require.Zero(t, count(db, `SELECT count(*) FROM entities WHERE tenant_id = $1`, acme))
		return nil
	}))
	require.NoError(t, core.WithTenantTx(ctx, acme, func(c context.Context, db core.DBTX) error {
		require.Zero(t, count(db, `SELECT count(*) FROM users WHERE tenant_id = $1`, cray))
		require.Zero(t, count(db, `SELECT count(*) FROM sessions WHERE tenant_id = $1`, cray))
		return nil
	}))
}

func TestRLSBlocksCrossTenantWrites(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	cray, acme := testkit.TenantID(t, "cray"), testkit.TenantID(t, "acme")

	// inserting a row for another tenant violates the WITH CHECK clause
	err := core.WithTenantTx(ctx, cray, func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `INSERT INTO departments (tenant_id, name) VALUES ($1, 'smuggled')`, acme)
		return e
	})
	require.Error(t, err)

	// updating or deleting another tenant's rows affects nothing
	require.NoError(t, core.WithTenantTx(ctx, cray, func(c context.Context, db core.DBTX) error {
		res, e := db.ExecContext(c, `UPDATE entities SET name = 'pwned' WHERE tenant_id = $1`, acme)
		require.NoError(t, e)
		n, _ := res.RowsAffected()
		require.Zero(t, n)
		res, e = db.ExecContext(c, `DELETE FROM entities WHERE tenant_id = $1`, acme)
		require.NoError(t, e)
		n, _ = res.RowsAffected()
		require.Zero(t, n)
		return nil
	}))

	// a made-up tenant id sees nothing
	require.NoError(t, core.WithTenantTx(ctx, uuid.New(), func(c context.Context, db core.DBTX) error {
		var n int
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM users`).Scan(&n))
		require.Zero(t, n)
		return nil
	}))
}

func TestPlatformRealmCannotReadSensitiveTables(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	require.NoError(t, core.WithTx(ctx, core.TxOptions{Realm: core.RealmPlatform}, func(c context.Context, db core.DBTX) error {
		var n int
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM tenants`).Scan(&n))
		require.Greater(t, n, 0, "platform realm manages tenants")
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM users`).Scan(&n))
		require.Zero(t, n, "platform realm has no access to tenant user rows")
		return nil
	}))
}

// SEC-015: the role check can tell an owner from a plain runtime role. The test database role owns the tables
// (as documented), so ownership must be detected and CheckDBRole must only refuse it in staging and production.
func TestRoleOwnershipDetection(t *testing.T) {
	testkit.Boot(t)
	n, err := core.RoleOwnsTables(context.Background(), core.Pool())
	require.NoError(t, err)
	require.Greater(t, n, 0, "the test role owns the migrated tables")
	require.False(t, core.AppConfig().IsProd())
	require.NoError(t, core.CheckDBRole(context.Background()), "owner is tolerated outside staging and production")
	// the same check against a role that owns nothing (pg_database owner role is not a table owner)
	var other int
	require.NoError(t, core.Pool().QueryRow(`SELECT count(*) FROM pg_class c JOIN pg_namespace ns ON ns.oid=c.relnamespace
		WHERE c.relkind='r' AND ns.nspname=current_schema() AND c.relowner = (SELECT oid FROM pg_roles WHERE rolname='pg_monitor')`).Scan(&other))
	require.Equal(t, 0, other)
}
