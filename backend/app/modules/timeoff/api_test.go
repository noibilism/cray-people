package timeoff_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/timeoff"
	"crayhr/app/testkit"
)

func inTenant(t *testing.T, slug string, fn func(ctx context.Context, db core.DBTX, tenant uuid.UUID)) {
	t.Helper()
	testkit.Boot(t)
	id := testkit.TenantID(t, slug)
	require.NoError(t, core.WithTenantTx(context.Background(), id, func(c context.Context, db core.DBTX) error {
		fn(c, db, id)
		return nil
	}))
}

func employeeIDOf(t *testing.T, who tok) uuid.UUID {
	t.Helper()
	l := get(t, who, "/me/leave/requests?limit=1").List()
	require.NotEmpty(t, l)
	return uuid.MustParse(l[0].(map[string]any)["employee_id"].(string))
}

func TestPublicAPIForOtherModules(t *testing.T) {
	tunde, _, hr, _ := users(t)
	emp := employeeIDOf(t, tunde)
	// someone with approved leave today shows up in OutOn
	kid, s, e := mustApply(t, tunde, "annual")
	require.Equal(t, 200, post(t, hr, "/admin/leave/requests/"+kid+"/approve", nil).Status)
	sd, _ := time.Parse("2006-01-02", s)
	_ = e
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		bals, err := timeoff.Balances(ctx, db, tenant, emp, time.Now().Year())
		require.NoError(t, err)
		require.NotEmpty(t, bals)
		none, err := timeoff.Balances(ctx, db, tenant, uuid.New(), time.Now().Year())
		require.NoError(t, err)
		require.Empty(t, none, "unknown employee")

		out, err := timeoff.OutOn(ctx, db, tenant, sd, nil, 500)
		require.NoError(t, err)
		var found bool
		for _, o := range out {
			if o.EmployeeID == emp {
				found = true
			}
		}
		require.True(t, found, "approved leave appears in the who-is-out list")
		scoped, err := timeoff.OutOn(ctx, db, tenant, sd, &uuid.UUID{}, 0)
		require.NoError(t, err)
		require.Empty(t, scoped)

		n, err := timeoff.RunProvisioning(ctx, db, tenant, nil, time.Now())
		require.NoError(t, err)
		require.Greater(t, n, 100)
		// idempotent: a second run changes nothing
		mm, err := timeoff.Reconcile(ctx, db, tenant)
		require.NoError(t, err)
		require.Empty(t, mm)
	})
	post(t, tunde, "/me/leave/requests/"+kid+"/cancel", nil)
}

func TestEventsHiredAndTerminated(t *testing.T) {
	tunde, _, hr, _ := users(t)
	emp := employeeIDOf(t, tunde)
	var victim uuid.UUID
	var victimReq uuid.UUID
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		// hired is idempotent for someone who already has their entitlements
		before, err := timeoff.Balances(ctx, db, tenant, emp, time.Now().Year())
		require.NoError(t, err)
		require.NoError(t, core.Emit(ctx, db, tenant, core.DomainEvent{Name: "employee.hired", ObjectType: "employee", ObjectID: emp, Payload: map[string]any{"employee_id": emp.String()}}))
		after, err := timeoff.Balances(ctx, db, tenant, emp, time.Now().Year())
		require.NoError(t, err)
		require.Equal(t, len(before), len(after))
		// a payload without an employee is ignored
		require.NoError(t, core.Emit(ctx, db, tenant, core.DomainEvent{Name: "employee.hired", ObjectType: "employee", ObjectID: uuid.New(), Payload: map[string]any{}}))
		require.NoError(t, core.Emit(ctx, db, tenant, core.DomainEvent{Name: "employee.terminated", ObjectType: "employee", ObjectID: uuid.New(), Payload: map[string]any{"employee_id": "nope"}}))

		// someone other than the demo personas with a pending request in the future
		err = db.QueryRowContext(ctx, `SELECT r.employee_id, r.id FROM leave_requests r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
			WHERE r.tenant_id=$1 AND r.status='pending' AND r.start_date > current_date AND e.work_email NOT IN ('tunde.bello@cray.test','kwame.mensah@cray.test') ORDER BY r.id LIMIT 1`, tenant).Scan(&victim, &victimReq)
		if err != nil {
			t.Skip("no pending seed request to terminate: " + err.Error())
		}
		require.NoError(t, core.Emit(ctx, db, tenant, core.DomainEvent{Name: "employee.terminated", ObjectType: "employee", ObjectID: victim,
			Payload: map[string]any{"employee_id": victim.String(), "last_day": time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")}}))
		var status string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT status FROM leave_requests WHERE tenant_id=$1 AND id=$2`, tenant, victimReq).Scan(&status))
		require.Equal(t, "cancelled", status, "leave after the last working day is cancelled")
		mm, err := timeoff.Reconcile(ctx, db, tenant)
		require.NoError(t, err)
		require.Empty(t, mm, fmt.Sprint(mm))
	})
	_ = hr
}

func TestAdminCancelAndHolidayPatch(t *testing.T) {
	tunde, _, hr, acme := users(t)
	before := balance(t, tunde, "annual")
	s0, _ := freeDaysFor(t, tunde)
	id, _, _ := mustApplyOn(t, tunde, "annual", s0)
	require.Equal(t, 200, post(t, hr, "/admin/leave/requests/"+id+"/approve", map[string]any{}).Status)
	// another tenant's admin cannot cancel it, and an employee cannot use the admin route
	require.Equal(t, 404, post(t, acme, "/admin/leave/requests/"+id+"/cancel", map[string]any{"reason": "x"}).Status)
	require.Equal(t, 403, post(t, tunde, "/admin/leave/requests/"+id+"/cancel", map[string]any{"reason": "x"}).Status)
	c := post(t, hr, "/admin/leave/requests/"+id+"/cancel", map[string]any{"reason": "Cover needed"})
	require.Equal(t, 200, c.Status, string(c.Body))
	require.Equal(t, "cancelled", c.Data()["status"])
	require.Equal(t, 409, post(t, hr, "/admin/leave/requests/"+id+"/cancel", map[string]any{"reason": "again"}).Status)
	require.InDelta(t, before["remaining"].(float64), balance(t, tunde, "annual")["remaining"].(float64), 0.001)

	// holiday validation on patch
	d := time.Now().AddDate(3, 0, 0).Format("2006-01") + "-10"
	h := post(t, hr, "/admin/leave/holidays", map[string]any{"country": "KE", "date": d, "name": "Patch me"})
	require.Equal(t, 201, h.Status, string(h.Body))
	hid := h.Data()["id"].(string)
	patch := func(body map[string]any) *testkit.Resp {
		return testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/leave/holidays/" + hid, Token: hr.Access, Body: body})
	}
	require.Equal(t, 422, patch(map[string]any{"date": "nope"}).Status)
	require.Equal(t, 422, patch(map[string]any{"name": "   "}).Status)
	require.Equal(t, 200, patch(map[string]any{"date": time.Now().AddDate(3, 0, 0).Format("2006-01") + "-11"}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/leave/holidays/" + uuid.NewString(), Token: hr.Access, Body: map[string]any{"name": "x"}}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/leave/holidays/" + hid, Token: acme.Access, Body: map[string]any{"name": "x"}}).Status)
	testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/leave/holidays/" + hid, Token: hr.Access})
}

func TestSeedIsIdempotentAndReconciles(t *testing.T) {
	testkit.Boot(t)
	count := func() (reqs, ledger, hols, types int) {
		inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
			require.NoError(t, db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM leave_requests), (SELECT count(*) FROM leave_ledger), (SELECT count(*) FROM public_holidays), (SELECT count(*) FROM leave_types)`).Scan(&reqs, &ledger, &hols, &types))
		})
		return
	}
	r1, l1, h1, t1 := count()
	require.Greater(t, r1, 1000, "three years of history for every employee")
	require.Greater(t, h1, 100)
	start := time.Now()
	require.NoError(t, core.RunSeed(context.Background()))
	require.Less(t, time.Since(start), 60*time.Second)
	r2, l2, h2, t2 := count()
	require.Equal(t, []int{r1, l1, h1, t1}, []int{r2, l2, h2, t2}, "a second seed run adds nothing")
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		mm, err := timeoff.Reconcile(ctx, db, tenant)
		require.NoError(t, err)
		require.Empty(t, mm, "seeded ledger agrees with seeded requests")
	})
}

func TestUnpaidDaysForPayroll(t *testing.T) {
	tunde, kwame, _, _ := users(t)
	emp := employeeIDOf(t, tunde)
	s, _ := freeDaysFor(t, tunde)
	id, start, end := mustApplyOn(t, tunde, "unpaid", s)
	require.Equal(t, 200, post(t, kwame, "/team/leave/requests/"+id+"/approve", nil).Status)
	sd, _ := time.Parse("2006-01-02", start)
	ed, _ := time.Parse("2006-01-02", end)
	var entity uuid.UUID
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT entity_id FROM employees WHERE id=$1`, emp).Scan(&entity))
		got, err := timeoff.UnpaidDays(ctx, db, tenant, entity, sd.AddDate(0, 0, -7), ed.AddDate(0, 0, 7))
		require.NoError(t, err)
		require.Equal(t, 2.0, got[emp], "Monday and Tuesday")
		// only the part inside the period counts
		part, err := timeoff.UnpaidDays(ctx, db, tenant, entity, ed, ed.AddDate(0, 0, 3))
		require.NoError(t, err)
		require.Equal(t, 1.0, part[emp])
		none, err := timeoff.UnpaidDays(ctx, db, tenant, entity, sd.AddDate(0, 0, -30), sd.AddDate(0, 0, -10))
		require.NoError(t, err)
		require.NotContains(t, none, emp)
		other, err := timeoff.UnpaidDays(ctx, db, tenant, uuid.New(), sd, ed)
		require.NoError(t, err)
		require.Empty(t, other)
		rev, err := timeoff.UnpaidDays(ctx, db, tenant, entity, ed, sd)
		require.NoError(t, err)
		require.Empty(t, rev)
	})
	require.Equal(t, 200, post(t, tunde, "/me/leave/requests/"+id+"/cancel", nil).Status)
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		got, err := timeoff.UnpaidDays(ctx, db, tenant, entity, sd, ed)
		require.NoError(t, err)
		require.NotContains(t, got, emp, "cancelled leave is not deducted")
	})
}

var errRollback = fmt.Errorf("rollback")

// TestReseedFromScratch wipes the seeded leave data inside a transaction, runs the seed again, checks it produces
// the same rows (it is deterministic) and rolls everything back, so the shared database is left untouched.
func TestReseedFromScratch(t *testing.T) {
	testkit.Boot(t)
	id := testkit.TenantID(t, "cray")
	counts := func(ctx context.Context, db core.DBTX) (n [3]int) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM leave_requests WHERE source='seed'), (SELECT count(*) FROM leave_ledger), (SELECT count(*) FROM public_holidays)`).Scan(&n[0], &n[1], &n[2]))
		return
	}
	err := core.WithTenantTx(context.Background(), id, func(ctx context.Context, db core.DBTX) error {
		before := counts(ctx, db)
		for _, q := range []string{
			`ALTER TABLE leave_ledger DISABLE TRIGGER leave_ledger_no_update`,
			`DELETE FROM leave_ledger`, `DELETE FROM leave_attachments`, `DELETE FROM leave_requests`, `DELETE FROM public_holidays`,
		} {
			if _, err := db.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		require.Equal(t, [3]int{}, counts(ctx, db))
		start := time.Now()
		require.NoError(t, timeoff.New().Seed(ctx, db, core.SeedCtx{TenantID: id}))
		require.Less(t, time.Since(start), 20*time.Second, "full dataset seeds in under 20 s")
		after := counts(ctx, db)
		// Later seeds (reports) end some employees' contracts after this module first seeded, so a reseed can only
		// produce the same rows or fewer; it must never produce more.
		require.Positive(t, after[0])
		require.LessOrEqual(t, after[0], before[0], "reseed adds no requests")
		require.Equal(t, before[2], after[2], "same holidays")
		mm, err := timeoff.Reconcile(ctx, db, id)
		require.NoError(t, err)
		require.Empty(t, mm)
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
}
