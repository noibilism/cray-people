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

type fakeBenefits struct{ emp uuid.UUID }

func (f fakeBenefits) DeductionsFor(_ context.Context, _ core.DBTX, _, _ uuid.UUID, _, cur string) ([]payroll.BenefitDeduction, error) {
	return []payroll.BenefitDeduction{{EmployeeID: f.emp, Code: "HMO", Label: "Health plan premium", Amount: 150000, Currency: cur}}, nil
}

func TestBenefitDeductionSeam(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	emp := uuid.MustParse(scalar[string](t, `SELECT e.id::text FROM payroll_pay_profiles p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
		WHERE p.tenant_id=$1 AND e.entity_id=$2 AND e.status='active' ORDER BY e.employee_number LIMIT 1`, tenantID(t), f.entity))
	id := newRun(t, a.owner.Access, f, "2031-07")
	payroll.SetBenefitDeductions(payroll.NoBenefitDeductions)
	t.Cleanup(func() { payroll.SetBenefitDeductions(nil) })
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	before := scalar[int64](t, `SELECT net_minor FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, emp)
	payroll.SetBenefitDeductions(fakeBenefits{emp})
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	after := scalar[int64](t, `SELECT net_minor FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, emp)
	require.EqualValues(t, 150000, before-after, "the benefit premium is deducted from net pay")
	require.Contains(t, scalar[string](t, `SELECT slip::text FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, emp), "BEN-HMO")
	payroll.SetBenefitDeductions(payroll.NoBenefitDeductions)
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	require.Equal(t, before, scalar[int64](t, `SELECT net_minor FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, emp))
}

// TestBenefitsModuleDefaultProvider: with no override, enrolments of the benefits module are deducted.
func TestBenefitsModuleDefaultProvider(t *testing.T) {
	a := who(t)
	payroll.SetBenefitDeductions(nil)
	f := entityFx(t, "ERL")
	n := scalar[int64](t, `SELECT count(*) FROM benefit_enrolments en JOIN employees e ON e.tenant_id=en.tenant_id AND e.id=en.employee_id
		WHERE en.tenant_id=$1 AND e.entity_id=$2 AND en.end_date IS NULL AND en.effective_date <= date '2031-12-31'`, tenantID(t), f.entity)
	if n == 0 {
		t.Skip("the benefits seed has no live enrolments in this database")
	}
	id := newRun(t, a.owner.Access, f, "2031-09")
	t.Cleanup(func() { freshPeriod(t, f, "2031-09") })
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	require.Positive(t, scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND slip::text LIKE '%DED:BEN-%'`, tenantID(t), id), "benefit premiums appear as deduction lines")
	require.EqualValues(t, 0, scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND net_minor+total_deductions_minor<>gross_minor`, tenantID(t), id))
}

func TestProfileSummaryAndWorkerLoop(t *testing.T) {
	a := who(t)
	_ = a
	emp := uuid.MustParse(scalar[string](t, `SELECT employee_id::text FROM payroll_pay_profiles WHERE tenant_id=$1 LIMIT 1`, tenantID(t)))
	require.NoError(t, core.WithTenantTx(context.Background(), tenantID(t), func(c context.Context, db core.DBTX) error {
		s, err := payroll.ProfileSummary(c, db, emp)
		require.NoError(t, err)
		require.NotNil(t, s)
		require.Equal(t, emp, s.EmployeeID)
		require.NotEmpty(t, s.PayGroupName)
		require.Len(t, s.BankLast4, 4)
		none, err := payroll.ProfileSummary(c, db, uuid.New())
		require.NoError(t, err)
		require.Nil(t, none)
		return nil
	}))
	// the all-tenants sweep and the background loop run and stop cleanly
	exec(t, `UPDATE ledger_outbox SET status='posted' WHERE tenant_id=$1 AND status IN ('pending','failed','processing')`, tenantID(t))
	f := entityFx(t, "UVA")
	_, err := postViaTx(t, f.entity, journal("sweep-"+uniq(), 300))
	require.NoError(t, err)
	n, err := payroll.ProcessAllTenants(context.Background())
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 1)
	t.Setenv("PAYROLL_OUTBOX_INTERVAL", "1s")
	ctx, cancel := context.WithCancel(context.Background())
	payroll.StartJobs(ctx)
	payroll.StartJobs(ctx) // idempotent
	key := "loop-" + uniq()
	_, err = postViaTx(t, f.entity, journal(key, 300))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return scalar[string](t, `SELECT status FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), key) == "posted"
	}, 8*time.Second, 200*time.Millisecond, "the background worker posts queued journals")
	cancel()
}

// TestEveryMutationRejectsUnknownFieldsAndWrongCallers sweeps the write endpoints.
func TestEveryMutationRejectsUnknownFieldsAndWrongCallers(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	id := newRun(t, a.owner.Access, f, "2031-08")
	emp := scalar[string](t, `SELECT e.id::text FROM employees e WHERE e.tenant_id=$1 AND e.entity_id=$2 LIMIT 1`, tenantID(t), f.entity)
	other := newUUID()
	type ep struct{ method, path string }
	writes := []ep{
		{"POST", "/admin/payroll/runs"}, {"POST", runPath(id, "/inputs")}, {"POST", runPath(id, "/reject")}, {"POST", runPath(id, "/reverse")},
		{"POST", "/admin/payroll/pay-groups"}, {"PATCH", "/admin/payroll/pay-groups/" + other}, {"POST", "/admin/payroll/structures"}, {"PATCH", "/admin/payroll/structures/" + other},
		{"POST", "/admin/payroll/bonuses"}, {"PATCH", "/admin/payroll/bonuses/" + other}, {"POST", "/admin/payroll/deductions"}, {"PATCH", "/admin/payroll/deductions/" + other},
		{"POST", "/admin/payroll/loans"}, {"PATCH", "/admin/payroll/loans/" + other}, {"POST", "/admin/payroll/recurring-items"}, {"PUT", "/admin/payroll/profiles/" + emp},
		{"POST", "/admin/payroll/profiles/" + emp + "/reveal"}, {"PATCH", "/admin/payroll/settings"},
	}
	for _, w := range writes {
		label := w.method + " " + w.path
		require.Equal(t, 401, call(t, w.method, w.path, "", map[string]any{}).Status, label)
		require.Equal(t, 403, call(t, w.method, w.path, a.emp.Access, map[string]any{}).Status, "employee "+label)
		require.Equal(t, 403, call(t, w.method, w.path, a.hr.Access, map[string]any{}).Status, "hr "+label)
		r := call(t, w.method, w.path, a.owner.Access, map[string]any{"definitely_not_a_field": 1})
		require.Equal(t, 422, r.Status, label+" "+string(r.Body))
		r = call(t, w.method, w.path, a.owner.Access, []int{1})
		require.Equal(t, 422, r.Status, label+" (array body) "+string(r.Body))
	}
	// malformed ids never reach SQL
	for _, p := range []string{"/admin/payroll/pay-groups/x", "/admin/payroll/structures/x", "/admin/payroll/bonuses/x", "/admin/payroll/deductions/x", "/admin/payroll/loans/x"} {
		require.Equal(t, 404, call(t, "PATCH", p, a.owner.Access, map[string]any{"name": "n", "status": "cancelled"}).Status, p)
	}
	for _, p := range []string{runPath("x", "/inputs"), runPath("x", "/calculate"), runPath("x", "/submit"), runPath("x", "/approve"), runPath("x", "/pay"), runPath("x", "/files/bank/link")} {
		require.Equal(t, 404, call(t, "POST", p, a.owner.Access, nil).Status, p)
	}
	ok(t, call(t, "DELETE", runPath(id, "/inputs/x"), a.owner.Access, nil), 404)
	ok(t, get(t, runPath(id, "/inputs"), a.emp.Access), 403)
	ok(t, get(t, runPath("x", "/inputs"), a.owner.Access), 404)
	ok(t, get(t, "/admin/payroll/files/x/download?token=1.2", a.owner.Access), 404)
	// listing filters reject nonsense instead of ignoring it
	for _, p := range []string{"/admin/payroll/runs?pay_group=x", "/admin/payroll/runs?period=2031", "/admin/payroll/runs?cursor=abc",
		"/admin/payroll/pay-groups?entity=x", "/admin/payroll/pay-groups?status=weird", "/admin/payroll/loans?status=weird", "/admin/payroll/recurring-items?employee_id=x", "/admin/payroll/recurring-items?kind=weird",
		"/admin/payroll/profiles?entity=x", "/admin/payroll/profiles?pay_group=x"} {
		r := get(t, p, a.owner.Access)
		require.Equal(t, 422, r.Status, p+" "+string(r.Body))
	}
	// filters that are valid narrow the result
	ok(t, get(t, "/admin/payroll/pay-groups?entity="+f.entity.String()+"&status=active", a.fin.Access), 200)
	ok(t, get(t, "/admin/payroll/pay-groups?q=monthly", a.fin.Access), 200)
	ok(t, get(t, "/admin/payroll/runs?pay_group="+f.group.String()+"&status=rejected", a.fin.Access), 200)
	ok(t, get(t, "/admin/payroll/runs?status=pending_approval", a.fin.Access), 200)
	ok(t, get(t, "/admin/payroll/runs?status=review", a.fin.Access), 200)
	ok(t, get(t, "/admin/payroll/loans?status=active", a.fin.Access), 200)
	ok(t, get(t, "/admin/payroll/recurring-items?kind=bonus&status=active", a.fin.Access), 200)
	ok(t, get(t, "/admin/payroll/profiles?pay_group="+f.group.String()+"&status=active", a.fin.Access), 200)
}
