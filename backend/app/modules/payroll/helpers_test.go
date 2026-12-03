package payroll_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
	"crayhr/app/modules/payroll"
	"crayhr/app/testkit"
)

const tn = "cray"

type actors struct {
	owner, fin, hr, emp, acme testkit.Tokens
}

func who(t *testing.T) actors {
	t.Helper()
	return actors{
		owner: testkit.Demo(t, tn, "owner@cray.test"),
		fin:   testkit.Demo(t, tn, "ngozi.amadi@cray.test"),
		hr:    testkit.Demo(t, tn, "amina.okafor@cray.test"),
		emp:   testkit.Demo(t, tn, "tunde.bello@cray.test"),
		acme:  testkit.Demo(t, "acme", "admin@acme.test"),
	}
}

func call(t *testing.T, method, path, token string, body any, hdr ...string) *testkit.Resp {
	t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(hdr); i += 2 {
		h[hdr[i]] = hdr[i+1]
	}
	if _, has := h["Idempotency-Key"]; !has && method != "GET" {
		// a key is mandatory on approve, reverse and pay (SEC-003); tests that probe that send none explicitly via testkit.Do
		h["Idempotency-Key"] = "t-" + testkit.Unique() + "-key"
	}
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body, Headers: h})
}

func get(t *testing.T, path, token string) *testkit.Resp { return call(t, "GET", path, token, nil) }
func post(t *testing.T, path, token string, body any) *testkit.Resp {
	return call(t, "POST", path, token, body)
}

func ok(t *testing.T, r *testkit.Resp, status int) *testkit.Resp {
	t.Helper()
	require.Equal(t, status, r.Status, string(r.Body))
	return r
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func num(m map[string]any, k string) int64 { f, _ := m[k].(float64); return int64(f) }

func tenantID(t *testing.T) uuid.UUID {
	testkit.Boot(t)
	return testkit.TenantID(t, tn)
}

// tdb runs fn in a tenant transaction of the cray tenant (direct database access for fixtures).
func tdb(t *testing.T, fn func(ctx context.Context, db core.DBTX)) {
	t.Helper()
	require.NoError(t, core.WithTenantTx(context.Background(), tenantID(t), func(c context.Context, db core.DBTX) error {
		fn(c, db)
		return nil
	}))
}

func scalar[T any](t *testing.T, q string, args ...any) T {
	t.Helper()
	var v T
	tdb(t, func(ctx context.Context, db core.DBTX) {
		require.NoError(t, db.QueryRowContext(ctx, q, args...).Scan(&v))
	})
	return v
}

func exec(t *testing.T, q string, args ...any) {
	t.Helper()
	tdb(t, func(ctx context.Context, db core.DBTX) {
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	})
}

type fixture struct {
	entity, group uuid.UUID
	code          string
}

// entityFx finds an entity and its pay group.
func entityFx(t *testing.T, code string) fixture {
	t.Helper()
	f := fixture{code: code}
	tdb(t, func(ctx context.Context, db core.DBTX) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT e.id, g.id FROM entities e JOIN payroll_pay_groups g ON g.tenant_id=e.tenant_id AND g.entity_id=e.id
			WHERE e.tenant_id=$1 AND e.code=$2 AND g.code='MONTHLY'`, tenantID(t), code).Scan(&f.entity, &f.group))
	})
	return f
}

// freshPeriod removes any run of the fixture in period so the test starts clean; fixtures live far in the future.
func freshPeriod(t *testing.T, f fixture, period string) {
	t.Helper()
	tdb(t, func(ctx ctxT, db dbT) {
		rows, err := db.QueryContext(ctx, `DELETE FROM payroll_runs WHERE tenant_id=$1 AND entity_id=$2 AND period=$3 RETURNING id`, tenantID(t), f.entity, period)
		require.NoError(t, err)
		var ids []string
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			_, err := db.ExecContext(ctx, `DELETE FROM ledger_outbox WHERE tenant_id=$1 AND source_type='payroll_run' AND source_id=$2`, tenantID(t), id)
			require.NoError(t, err)
		}
	})
}

func newRun(t *testing.T, tok string, f fixture, period string) string {
	t.Helper()
	freshPeriod(t, f, period)
	r := post(t, "/admin/payroll/runs", tok, map[string]any{"entity": f.entity.String(), "pay_group": f.group.String(), "period": period})
	ok(t, r, 201)
	return str(r.Data(), "id")
}

func runPath(id, suffix string) string { return "/admin/payroll/runs/" + id + suffix }

func status(t *testing.T, tok, id string) string {
	t.Helper()
	return str(ok(t, get(t, runPath(id, ""), tok), 200).Data(), "status")
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func pf(format string, a ...any) string { return fmt.Sprintf(format, a...) }

type (
	ctxT = context.Context
	dbT  = core.DBTX
)

func newUUID() string { return uuid.NewString() }

func reseed(t *testing.T) error {
	t.Helper()
	var err error
	tdb(t, func(ctx ctxT, db dbT) {
		err = payroll.New().Seed(ctx, db, core.SeedCtx{TenantID: tenantID(t), TenantSlug: tn})
	})
	return err
}

func uniq() string { return testkit.Unique() }

// postViaTx queues a journal for the cray tenant inside a transaction that is committed on success.
func postViaTx(t *testing.T, entity uuid.UUID, j *payengine.Journal) (uuid.UUID, error) {
	t.Helper()
	var id uuid.UUID
	err := core.WithTenantTx(context.Background(), tenantID(t), func(c context.Context, db core.DBTX) error {
		var e error
		id, e = payroll.PostJournal(c, db, entity, j)
		return e
	})
	return id, err
}

func testTenant(t *testing.T, slug string) uuid.UUID {
	testkit.Boot(t)
	return testkit.TenantID(t, slug)
}

// payableCount is the number of employees a monthly run for period (YYYY-MM) must pay, derived from the
// data with the payroll rule written out independently: active pay profile in the group, started on or
// before the period end, not left before the period start. Seeded headcount changes as other modules add
// leavers and joiners, so tests must not hard-code it.
func payableCount(t *testing.T, f fixture, period string) int64 {
	t.Helper()
	return scalar[int64](t, `SELECT count(*) FROM payroll_pay_profiles p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
		WHERE p.tenant_id=$1 AND p.pay_group_id=$2 AND p.status='active' AND e.entity_id=$3
		  AND e.start_date <= (to_date($4||'-01','YYYY-MM-DD') + interval '1 month - 1 day')::date
		  AND (e.end_date IS NULL OR e.end_date >= to_date($4||'-01','YYYY-MM-DD'))
		  AND NOT (e.status='terminated' AND e.end_date IS NULL)`, tenantID(t), f.group, f.entity, period)
}
