package payroll_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/payroll"
)

// TestCalculatesFiveThousandEmployeesQuickly builds a synthetic 5,000 person entity and calculates a full run
// through the HTTP API: the batch engine and bulk line insert must finish in a few seconds.
func TestCalculatesFiveThousandEmployeesQuickly(t *testing.T) {
	if testing.Short() {
		t.Skip("scale test")
	}
	a := who(t)
	tid := tenantID(t)
	const n = 5000
	ent, grp := uuid.New(), uuid.New()
	code := "BIG" + uniq()
	cleanup := func() {
		err := core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			for _, q := range []string{
				`DELETE FROM payroll_runs WHERE tenant_id=$1 AND entity_id=$2`, `DELETE FROM ledger_outbox WHERE tenant_id=$1 AND entity_id=$2`,
				`DELETE FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id IN (SELECT id FROM employees WHERE tenant_id=$1 AND entity_id=$2)`,
				`DELETE FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id IN (SELECT id FROM employees WHERE tenant_id=$1 AND entity_id=$2)`,
				`DELETE FROM payroll_pay_groups WHERE tenant_id=$1 AND entity_id=$2`, `DELETE FROM employees WHERE tenant_id=$1 AND entity_id=$2`, `DELETE FROM entities WHERE tenant_id=$1 AND id=$2`,
			} {
				if _, err := db.ExecContext(c, q, tid, ent); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("cleanup: %v", err)
		}
	}
	t.Cleanup(cleanup)
	ids, pay, bank, l4 := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	for i := 0; i < n; i++ {
		ids[i] = uuid.NewString()
		p, b, err := payroll.EncryptProfileForTest(tid, int64(40000000+i*1000), pf("%010d", 1000000000+i))
		require.NoError(t, err)
		pay[i], bank[i], l4[i] = p, b, pf("%04d", i%10000)
	}
	tdb(t, func(ctx ctxT, db dbT) {
		_, err := db.ExecContext(ctx, `INSERT INTO entities (id, tenant_id, code, name, legal_name, country, currency, timezone) VALUES ($1,$2,$3,'Scale test','Scale test Ltd','NG','NGN','Africa/Lagos')`, ent, tid, code)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO payroll_pay_groups (id, tenant_id, entity_id, code, name, currency) VALUES ($1,$2,$3,'MONTHLY','Scale monthly','NGN')`, grp, tid, ent)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO employees (id, tenant_id, entity_id, employee_number, first_name, last_name, work_email, job_title, start_date, country, pay_currency)
			SELECT t.id::uuid, $1, $2, $3 || '-' || t.i, 'Scale', 'Employee ' || t.i, lower($3) || t.i || '@scale.test', 'Tester', date '2024-01-01', 'NG', 'NGN'
			FROM unnest($4::text[]) WITH ORDINALITY AS t(id, i)`, tid, ent, code, ids)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO payroll_pay_profiles (tenant_id, employee_id, pay_group_id, currency, pay_enc)
			SELECT $1, t.e::uuid, $2, 'NGN', t.p FROM unnest($3::text[], $4::text[]) AS t(e,p)`, tid, grp, ids, pay)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO employee_bank_accounts (tenant_id, employee_id, bank_code, bank_name, account_name, account_number_enc, account_last4, currency, source)
			SELECT $1, t.e::uuid, '044', 'Access Bank', 'Scale Employee', t.b, t.l, 'NGN', 'seed' FROM unnest($2::text[], $3::text[], $4::text[]) AS t(e,b,l)`, tid, ids, bank, l4)
		require.NoError(t, err)
	})
	f := fixture{entity: ent, group: grp, code: code}
	id := newRun(t, a.owner.Access, f, "2031-06")
	start := time.Now()
	c := ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	took := time.Since(start)
	require.EqualValues(t, n, num(c.Data(), "employee_count"))
	require.EqualValues(t, 0, num(c.Data(), "issue_count"))
	t.Logf("calculated %d employees in %s", n, took)
	require.Less(t, took, 20*time.Second, "5,000 employees must calculate in a few seconds (race detector allows more)")
	require.EqualValues(t, n, scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2`, tid, id))
	// paging through 5,000 lines stays cheap
	l := ok(t, get(t, runPath(id, "/lines?limit=100"), a.fin.Access), 200)
	require.Len(t, l.List(), 100)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	start = time.Now()
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	t.Logf("paid %d employees in %s", n, time.Since(start))
	start = time.Now()
	ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 200)
	t.Logf("bank file for %d employees in %s", n, time.Since(start))
}
