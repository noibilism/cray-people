package core_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func TestMigrationInfo(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	v, err := core.MigrationVersion(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, v, 900, "content migration applied")
	n, err := core.PendingMigrations(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	all, err := core.AllMigrations()
	require.NoError(t, err)
	last := -1
	for _, m := range all {
		require.Greater(t, m.Version, last, "migrations are strictly ordered")
		last = m.Version
	}
	require.NotNil(t, core.CoreMigrations())
	// re-running is a no-op
	require.NoError(t, core.Migrate(ctx))
	// the catalogue is seeded and contains the contract permissions
	cat := core.PermissionCatalogue()
	require.NotEmpty(t, cat)
	names := map[string]bool{}
	for _, p := range cat {
		names[p.Key] = true
	}
	for _, k := range []string{"settings", "audit:read", "people:read", "payroll:run", "content:manage", "me:access", "team:access"} {
		require.True(t, names[k], k)
	}
	require.True(t, core.IsAdminPermission("settings"))
	require.False(t, core.IsAdminPermission("me:access"))
	require.True(t, core.IsValidPermission("settings"))
	require.False(t, core.IsValidPermission("bogus:thing"))
}

func TestExportedHelpers(t *testing.T) {
	testkit.Boot(t)
	require.True(t, core.IsUnsafeMethod("PATCH"))
	require.False(t, core.IsUnsafeMethod("GET"))
	require.NotNil(t, core.RawJSON([]byte(`{"a":1}`)))
	require.NotNil(t, core.AppConfigRequired())
	require.NoError(t, func() error { core.ForgetTenant(testkit.TenantID(t, "cray")); return nil }())
	c := core.Cookie("x", "v", 60, "/", true)
	require.NotNil(t, c)
	require.Nil(t, core.PlatformFrom(context.Background()))
	require.Nil(t, core.PrincipalFrom(context.Background()))
}

func TestNotifyAndStandaloneAudit(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	email, pw := testkit.NewUser(t, "cray")
	tk := testkit.Login(t, "cray", email, pw)
	me := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: tk.Access})
	uid := uuid.MustParse(me.JSON()["user"].(map[string]any)["id"].(string))
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		return core.Notify(c, uid, "test", "Hello", "Body", "/x")
	}))
	l := testkit.Do(t, testkit.Req{Path: "/me/notifications?unread=true", Token: tk.Access})
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Contains(t, string(l.Body), "Hello")
	id := l.List()[0].(map[string]any)["id"].(string)
	require.Less(t, testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/notifications/" + id + "/read", Token: tk.Access, Body: map[string]any{}}).Status, 300)
	l = testkit.Do(t, testkit.Req{Path: "/me/notifications?unread=true", Token: tk.Access})
	require.NotContains(t, string(l.Body), id)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Path: "/me/notifications?cursor=garbage", Token: tk.Access}).Status)

	// notification pagination by cursor
	require.NoError(t, core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		for i := 0; i < 3; i++ {
			if e := core.Notify(c, uid, "test", "N", "", ""); e != nil {
				return e
			}
		}
		return nil
	}))
	p1 := testkit.Do(t, testkit.Req{Path: "/me/notifications?limit=2", Token: tk.Access})
	next, _ := p1.JSON()["page"].(map[string]any)["next_cursor"].(string)
	require.NotEmpty(t, next)
	p2 := testkit.Do(t, testkit.Req{Path: "/me/notifications?limit=2&cursor=" + next, Token: tk.Access})
	require.Equal(t, 200, p2.Status, string(p2.Body))
	require.NotEqual(t, p1.List()[0].(map[string]any)["id"], p2.List()[0].(map[string]any)["id"])
}

func TestAuditFiltersAndTamperProtection(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	tid := testkit.TenantID(t, "cray")
	o := owner(t)
	for _, q := range []string{"?result=denied", "?actor_type=user", "?object_type=department", "?sensitive=true", "?from=2020-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", "?q=dept", "?limit=3"} {
		r := testkit.Do(t, testkit.Req{Path: "/admin/audit" + q, Token: o.Access})
		require.Contains(t, []int{200, 422}, r.Status, q+": "+string(r.Body))
	}
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Path: "/admin/audit?from=yesterday", Token: o.Access}).Status)

	// append-only: UPDATE, DELETE and TRUNCATE are refused by the database even for the table owner
	err := core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `UPDATE audit_log SET action = 'forged'`)
		return e
	})
	require.Error(t, err)
	err = core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `DELETE FROM audit_log`)
		return e
	})
	require.Error(t, err)
	_, err = core.Pool().ExecContext(ctx, `TRUNCATE audit_log`)
	require.Error(t, err)

	// the chain verifies, and a recorded event extends it
	var before core.VerifyResult
	require.NoError(t, core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		var e error
		before, e = core.Audit.Verify(c, db, tid)
		return e
	}))
	require.True(t, before.OK)
	require.NoError(t, core.Audit.Record(ctx, core.AuditEvent{TenantID: tid, Action: "test.chain.extend", ActorType: core.ActorSystem, Meta: map[string]any{"k": "v"}}))
	var after core.VerifyResult
	require.NoError(t, core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		var e error
		after, e = core.Audit.Verify(c, db, tid)
		return e
	}))
	require.True(t, after.OK)
	require.Greater(t, after.HeadSeq, before.HeadSeq)
	require.NotEqual(t, before.HeadHash, after.HeadHash)
}

func TestAuditChainDetectsTampering(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	slug := "tamper" + testkit.Unique()
	pt := testkit.Platform(t)
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants", Token: pt.Access, Body: map[string]any{"name": "Tamper", "slug": slug, "plan_id": "starter"}})
	require.Equal(t, 201, r.Status, string(r.Body))
	tid := testkit.TenantID(t, slug)
	for i := 0; i < 3; i++ {
		require.NoError(t, core.Audit.Record(ctx, core.AuditEvent{TenantID: tid, Action: "test.tamper", ActorType: core.ActorSystem}))
	}
	// an attacker with owner level access disables the trigger and edits a row inside a transaction: Verify must flag it
	owner, err := core.OwnerPool()
	require.NoError(t, err)
	tx, err := owner.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `SELECT set_config('app.realm','system',true), set_config('app.tenant_id',$1,true)`, tid.String())
	require.NoError(t, err)
	if _, err = tx.ExecContext(ctx, `ALTER TABLE audit_log DISABLE TRIGGER USER`); err != nil {
		t.Skipf("cannot disable triggers with this role: %v", err)
	}
	_, err = tx.ExecContext(ctx, `UPDATE audit_log SET action='edited' WHERE tenant_id=$1 AND seq=2`, tid)
	require.NoError(t, err)
	res, err := core.Audit.Verify(ctx, tx, tid)
	require.NoError(t, err)
	require.False(t, res.OK, "an edited row breaks the hash chain")
	require.EqualValues(t, 2, res.BrokenSeq)
}

func TestSystemTxFailsClosedWithoutContext(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	// DBFor outside any transaction must not hand out a usable connection
	require.Error(t, core.DBFor(ctx).QueryRowContext(ctx, `SELECT 1`).Scan(new(int)))
	_, err := core.DBFor(ctx).ExecContext(ctx, `SELECT 1`)
	require.Error(t, err)
	_, err = core.DBFor(ctx).QueryContext(ctx, `SELECT 1`)
	require.Error(t, err)
}
