package payroll_test

import (
	"context"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/payroll"
)

func TestVarianceFlagsLargeChanges(t *testing.T) {
	a := who(t)
	f := entityFx(t, "ERL")
	id := newRun(t, a.owner.Access, f, "2031-11")
	emp := scalar[string](t, `SELECT e.id::text FROM payroll_pay_profiles p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
		WHERE p.tenant_id=$1 AND e.entity_id=$2 AND e.status='active' AND e.start_date < '2026-01-01' ORDER BY e.employee_number LIMIT 1`, tenantID(t), f.entity)
	ok(t, post(t, runPath(id, "/inputs"), a.owner.Access, map[string]any{"employee_id": emp, "kind": "addition", "label": "Retention bonus", "amount_minor": 90000000, "code": "RET"}), 201)
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	v := ok(t, get(t, runPath(id, "/variance"), a.fin.Access), 200)
	sum := v.JSON()["summary"].(map[string]any)
	require.EqualValues(t, 10, num(sum, "threshold_pct"))
	flagged, seen := 0, false
	for _, r := range v.List() {
		m := r.(map[string]any)
		if m["flagged"] == true {
			flagged++
			require.GreaterOrEqual(t, math.Abs(m["delta_pct"].(float64)), 10.0)
			require.NotEmpty(t, str(m, "note"))
		}
		if str(m, "employee_id") == emp {
			require.Equal(t, true, m["flagged"])
			seen = true
		}
	}
	require.True(t, seen, "the employee with the retention bonus is flagged")
	require.GreaterOrEqual(t, flagged, 1)
	require.GreaterOrEqual(t, num(sum, "flagged"), int64(1))
	run := ok(t, get(t, runPath(id, ""), a.fin.Access), 200)
	require.GreaterOrEqual(t, num(run.Data(), "flagged_count"), int64(1))
	ok(t, get(t, runPath(id, "/variance"), a.emp.Access), 403)
	ok(t, get(t, runPath(id, "/variance"), a.acme.Access), 404)
}

func TestCalculationIssuesBlockSubmission(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	emp := scalar[string](t, `SELECT e.id::text FROM payroll_pay_profiles p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
		WHERE p.tenant_id=$1 AND e.entity_id=$2 AND e.status='active' ORDER BY e.employee_number LIMIT 1`, tenantID(t), f.entity)
	exec(t, `UPDATE payroll_pay_profiles SET currency='USD' WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), emp)
	t.Cleanup(func() {
		exec(t, `UPDATE payroll_pay_profiles SET currency='CAD' WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), emp)
	})
	id := newRun(t, a.owner.Access, f, "2031-02")
	c := ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	require.EqualValues(t, 1, num(c.Data(), "issue_count"))
	require.Contains(t, string(c.Body), "currency_mismatch")
	require.EqualValues(t, payableCount(t, f, "2031-02")-1, num(c.Data(), "employee_count"), "the employee with the issue is left out")
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 409)
}

func TestPayNeedsValidBankDetails(t *testing.T) {
	a := who(t)
	_, id := approvedRun(t, a, "UVA", "2031-03")
	// a line whose stored bank details are unusable (no bank code) stops the payout and the file for the whole run
	exec(t, `UPDATE payroll_lines SET slip=jsonb_set(slip, '{employee,bank,bank_code}', '""') WHERE tenant_id=$1 AND id=(SELECT id FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND net_minor>0 LIMIT 1)`, tenantID(t), id)
	r := ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 422)
	require.Contains(t, string(r.Body), "bank")
	ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 422)
	require.Equal(t, "approved", status(t, a.fin.Access, id))
}

func TestEntityScopedFinanceSeesOnlyItsEntity(t *testing.T) {
	a := who(t)
	uva, gacc := entityFx(t, "UVA"), entityFx(t, "GACCEL")
	uid := uuid.MustParse(scalar[string](t, `SELECT id::text FROM users WHERE tenant_id=$1 AND email='ngozi.amadi@cray.test'`, tenantID(t)))
	var roleID uuid.UUID
	tdb(t, func(ctx ctxT, db dbT) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT ur.role_id FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id WHERE ur.tenant_id=$1 AND ur.user_id=$2 AND r.key='finance' LIMIT 1`, tenantID(t), uid).Scan(&roleID))
		_, err := db.ExecContext(ctx, `UPDATE user_roles SET entity_id=$3 WHERE tenant_id=$1 AND user_id=$2 AND role_id=$4`, tenantID(t), uid, uva.entity, roleID)
		require.NoError(t, err)
	})
	core.InvalidateUser(uid)
	t.Cleanup(func() {
		exec(t, `UPDATE user_roles SET entity_id=NULL WHERE tenant_id=$1 AND user_id=$2 AND role_id=$3`, tenantID(t), uid, roleID)
		core.InvalidateUser(uid)
	})
	id := newRun(t, a.owner.Access, uva, "2031-04")
	gid := newRun(t, a.owner.Access, gacc, "2031-04")
	t.Cleanup(func() { freshPeriod(t, gacc, "2031-04") })
	l := ok(t, get(t, "/admin/payroll/runs?limit=100", a.fin.Access), 200)
	require.Contains(t, string(l.Body), id)
	require.NotContains(t, string(l.Body), gid)
	ok(t, get(t, runPath(gid, ""), a.fin.Access), 404)
	ok(t, get(t, runPath(gid, "/lines"), a.fin.Access), 404)
	ok(t, get(t, runPath(gid, "/variance"), a.fin.Access), 404)
	ok(t, get(t, runPath(gid, "/files/paye"), a.fin.Access), 404)
	ok(t, get(t, runPath(id, ""), a.fin.Access), 200)
	pg := ok(t, get(t, "/admin/payroll/pay-groups?limit=100", a.fin.Access), 200)
	require.NotContains(t, string(pg.Body), gacc.group.String())
	pr := ok(t, get(t, "/admin/payroll/profiles?limit=100", a.fin.Access), 200)
	for _, r := range pr.List() {
		require.NotEqual(t, gacc.entity.String(), str(r.(map[string]any), "entity"))
	}
	emp := scalar[string](t, `SELECT e.id::text FROM employees e WHERE e.tenant_id=$1 AND e.entity_id=$2 LIMIT 1`, tenantID(t), gacc.entity)
	ok(t, get(t, "/admin/payroll/profiles/"+emp, a.fin.Access), 404)
}

func TestSeedRebuildsFromScratch(t *testing.T) {
	a := who(t)
	wipe := func(slug string) uuid.UUID {
		tid := testTenant(t, slug)
		require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			for _, q := range []string{
				`DELETE FROM payroll_run_journals WHERE tenant_id=$1`, `DELETE FROM payroll_runs WHERE tenant_id=$1`, `DELETE FROM ledger_outbox WHERE tenant_id=$1`,
				`DELETE FROM payroll_loans WHERE tenant_id=$1`, `DELETE FROM payroll_recurring_items WHERE tenant_id=$1`, `DELETE FROM payroll_bonuses WHERE tenant_id=$1`,
				`DELETE FROM payroll_deductions WHERE tenant_id=$1`, `DELETE FROM payroll_pay_profiles WHERE tenant_id=$1`, `DELETE FROM payroll_pay_scales WHERE tenant_id=$1`, `DELETE FROM payroll_components WHERE tenant_id=$1`, `DELETE FROM payroll_pay_groups WHERE tenant_id=$1`,
				`DELETE FROM payroll_structures WHERE tenant_id=$1`, `DELETE FROM payroll_settings WHERE tenant_id=$1`,
			} {
				if _, err := db.ExecContext(c, q, tid); err != nil {
					return err
				}
			}
			return nil
		}))
		return tid
	}
	seed := func(slug string, tid uuid.UUID) {
		require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			users := map[string]uuid.UUID{}
			rows, err := db.QueryContext(c, `SELECT lower(email), id FROM users WHERE tenant_id=$1`, tid)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var e string
				var id uuid.UUID
				if err := rows.Scan(&e, &id); err != nil {
					return err
				}
				users[e] = id
			}
			rows.Close()
			return payroll.New().Seed(c, db, core.SeedCtx{TenantID: tid, TenantSlug: slug, Users: users})
		}))
	}
	acme := wipe("acme")
	seed("acme", acme)
	ok(t, get(t, "/admin/payroll/runs?limit=100", a.acme.Access), 200)
	runs := countIn(t, acme, `SELECT count(*) FROM payroll_runs WHERE tenant_id=$1`)
	require.Positive(t, runs)
	require.Positive(t, countIn(t, acme, `SELECT count(*) FROM payroll_pay_profiles WHERE tenant_id=$1`))
	require.EqualValues(t, 0, countIn(t, acme, `SELECT count(*) FROM ledger_outbox WHERE tenant_id=$1 AND status<>'posted'`), "seeded journals are all posted")
	require.EqualValues(t, 0, countIn(t, acme, `SELECT count(*) FROM payroll_runs WHERE tenant_id=$1 AND status IN ('paid','approved') AND NOT EXISTS (SELECT 1 FROM payroll_run_journals j WHERE j.run_id=payroll_runs.id)`))
	seed("acme", acme) // a second pass is a no-op
	require.Equal(t, runs, countIn(t, acme, `SELECT count(*) FROM payroll_runs WHERE tenant_id=$1`))
	// the cray tenant keeps its data and Nov payslips stay readable
	ok(t, get(t, "/me/payslips?limit=5", a.emp.Access), 200)
}

// TestSeedRunStates walks every state the seed can leave a run in, on a throwaway period.
func TestSeedRunStates(t *testing.T) {
	tid := testTenant(t, "acme")
	clean := func() {
		require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			rows, err := db.QueryContext(c, `DELETE FROM payroll_runs WHERE tenant_id=$1 AND period = '2026-08' RETURNING id`, tid)
			if err != nil {
				return err
			}
			var ids []uuid.UUID
			for rows.Next() {
				var id uuid.UUID
				if err := rows.Scan(&id); err != nil {
					return err
				}
				ids = append(ids, id)
			}
			rows.Close()
			for _, id := range ids {
				if _, err := db.ExecContext(c, `DELETE FROM ledger_outbox WHERE tenant_id=$1 AND source_id=$2`, tid, id); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	clean()
	t.Cleanup(clean)
	for _, target := range []string{"draft", "calculated", "submitted", "approved", "paid", "reversed", "rejected"} {
		period := "2026-08"
		var status string
		require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			id, err := payroll.SeedRunForTest(c, db, tid, "ACME-NG", period, target)
			if err != nil {
				return err
			}
			if id == uuid.Nil {
				return nil
			}
			return db.QueryRowContext(c, `SELECT status FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tid, id).Scan(&status)
		}))
		want := map[string]string{"rejected": "draft"}[target]
		if want == "" {
			want = target
		}
		require.Equal(t, want, status, target)
		clean()
	}
}

func countIn(t *testing.T, tid uuid.UUID, q string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, q, tid).Scan(&n)
	}))
	return n
}
