package payroll_test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestRunLifecycleEndToEnd(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	const period = "2031-01"
	id := newRun(t, a.owner.Access, f, period)

	// duplicate run for the same entity, pay group and period
	dup := post(t, "/admin/payroll/runs", a.owner.Access, map[string]any{"entity": f.entity.String(), "pay_group": f.group.String(), "period": period})
	ok(t, dup, 409)

	// maker-checker and state machine: nothing can be skipped
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 409)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 409)
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 409)

	// one-off input
	var empID string
	tdb(t, func(ctx ctxT, db dbT) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT employee_id::text FROM payroll_pay_profiles p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
			WHERE p.tenant_id=$1 AND e.entity_id=$2 AND e.status='active' ORDER BY e.employee_number LIMIT 1`, tenantID(t), f.entity).Scan(&empID))
	})
	in := ok(t, post(t, runPath(id, "/inputs"), a.owner.Access, map[string]any{"employee_id": empID, "kind": "addition", "label": "Spot award", "amount_minor": 2500000}), 201)
	require.Len(t, in.Data()["inputs"], 1)
	inputID := in.Data()["inputs"].([]any)[0].(map[string]any)["id"].(string)
	require.Len(t, ok(t, get(t, runPath(id, "/inputs"), a.owner.Access), 200).List(), 1)

	c := ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	require.Equal(t, "calculated", str(c.Data(), "status"))
	n := payableCount(t, f, period)
	require.Greater(t, n, int64(6)) // enough for the pagination checks below
	require.EqualValues(t, n, num(c.Data(), "employee_count"))
	require.Positive(t, num(c.Data(), "total_net_minor"))
	require.Equal(t, num(c.Data(), "total_gross_minor"), num(c.Data(), "total_net_minor")+num(c.Data(), "total_deductions_minor"))

	// changing inputs after the calculation sends the run back to draft
	ok(t, call(t, "DELETE", runPath(id, "/inputs/"+inputID), a.owner.Access, nil), 204)
	require.Equal(t, "draft", status(t, a.owner.Access, id))
	ok(t, call(t, "DELETE", runPath(id, "/inputs/"+inputID), a.owner.Access, nil), 404)
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)

	// lines
	l := ok(t, get(t, runPath(id, "/lines?limit=5"), a.fin.Access), 200)
	require.Len(t, l.List(), 5)
	next, _ := l.JSON()["page"].(map[string]any)["next_cursor"].(string)
	require.NotEmpty(t, next)
	l2 := ok(t, get(t, runPath(id, "/lines?limit=50&cursor="+next), a.fin.Access), 200)
	require.Len(t, l2.List(), int(n)-5)
	require.NotContains(t, string(l.Body), "account_number")
	one := l.List()[0].(map[string]any)
	q := ok(t, get(t, runPath(id, "/lines?q="+str(one, "employee_name")[:4]), a.fin.Access), 200)
	require.NotEmpty(t, q.List())
	ok(t, get(t, runPath(id, "/lines?cursor=zzz"), a.fin.Access), 422)
	v := ok(t, get(t, runPath(id, "/variance"), a.fin.Access), 200)
	require.NotNil(t, v.JSON()["summary"])

	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 409) // submitted runs are frozen
	ok(t, post(t, runPath(id, "/inputs"), a.owner.Access, map[string]any{"employee_id": empID, "kind": "addition", "label": "Late", "amount_minor": 100}), 409)

	// the maker cannot approve (even though the owner role holds every permission)
	m := post(t, runPath(id, "/approve"), a.owner.Access, nil)
	ok(t, m, 403)

	// finance rejects, the run returns to draft with the reason, is resubmitted and approved
	ok(t, post(t, runPath(id, "/reject"), a.fin.Access, map[string]any{"reason": ""}), 422)
	rj := ok(t, post(t, runPath(id, "/reject"), a.fin.Access, map[string]any{"reason": "Check the spot award"}), 200)
	require.Equal(t, "draft", str(rj.Data(), "status"))
	require.Equal(t, "Check the spot award", str(rj.Data(), "reject_reason"))
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ap := ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	require.Equal(t, "approved", str(ap.Data(), "status"))
	require.NotEmpty(t, ap.Data()["journals"])
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 409)
	ok(t, post(t, runPath(id, "/reject"), a.fin.Access, map[string]any{"reason": "late"}), 409)

	// files: bank file only after approval; locked payslips are not allowed before pay
	for _, k := range []string{"bank", "paye", "pension", "nhf", "journal", "payslips"} {
		r := get(t, runPath(id, "/files/"+k), a.fin.Access)
		ok(t, r, 200)
		require.NotEmpty(t, r.Body, k)
	}
	ok(t, get(t, runPath(id, "/files/unknown"), a.fin.Access), 404)
	ok(t, get(t, runPath(id, "/files/journal?format=xml"), a.fin.Access), 422)

	// pay
	pay := ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	require.Equal(t, "paid", str(pay.Data(), "status"))
	require.Equal(t, "completed", str(pay.Data(), "payout_status"))
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 409)
	require.EqualValues(t, 0, scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND pay_status<>'success'`, tenantID(t), id))
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM payroll_payouts WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id))

	// reverse (needs payroll:run and a reason), frees the period
	ok(t, post(t, runPath(id, "/reverse"), a.fin.Access, map[string]any{"reason": "no run permission"}), 403)
	ok(t, post(t, runPath(id, "/reverse"), a.owner.Access, map[string]any{"reason": "x"}), 422)
	rv := ok(t, post(t, runPath(id, "/reverse"), a.owner.Access, map[string]any{"reason": "Wrong pay date used"}), 200)
	require.Equal(t, "reversed", str(rv.Data(), "status"))
	ok(t, post(t, runPath(id, "/reverse"), a.owner.Access, map[string]any{"reason": "Wrong pay date used"}), 409)
	again := post(t, "/admin/payroll/runs", a.owner.Access, map[string]any{"entity": f.entity.String(), "pay_group": f.group.String(), "period": period})
	ok(t, again, 201)

	// history filters
	h := ok(t, get(t, "/admin/payroll/runs?entity="+f.entity.String()+"&period=2031-01&status=reversed", a.fin.Access), 200)
	require.Len(t, h.List(), 1)
	ok(t, get(t, "/admin/payroll/runs?status=weird", a.fin.Access), 422)
	ok(t, get(t, "/admin/payroll/runs?year=20x1", a.fin.Access), 422)
	ok(t, get(t, "/admin/payroll/runs?entity=nope", a.fin.Access), 422)

	// audit trail holds the sensitive actions
	au := ok(t, get(t, "/admin/audit?action=payroll.run.approve&limit=3", a.owner.Access), 200)
	require.Contains(t, string(au.Body), id)
}

func TestRunAccessControl(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	id := newRun(t, a.owner.Access, f, "2031-02")
	paths := []struct{ method, path string }{
		{"GET", "/admin/payroll/runs"}, {"GET", runPath(id, "")}, {"GET", runPath(id, "/lines")}, {"GET", runPath(id, "/variance")},
		{"POST", "/admin/payroll/runs"}, {"POST", runPath(id, "/calculate")}, {"POST", runPath(id, "/approve")}, {"POST", runPath(id, "/pay")},
		{"GET", "/admin/payroll/pay-groups"}, {"GET", "/admin/payroll/settings"}, {"GET", "/me/payslips"},
	}
	for _, p := range paths {
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: p.method, Path: p.path}).Status, p.method+" "+p.path)
	}
	for _, p := range paths[:10] {
		require.Equal(t, 403, call(t, p.method, p.path, a.emp.Access, map[string]any{}).Status, "employee "+p.method+" "+p.path)
		require.Equal(t, 403, call(t, p.method, p.path, a.hr.Access, map[string]any{}).Status, "hr "+p.method+" "+p.path)
	}
	// finance reads but does not prepare
	ok(t, post(t, runPath(id, "/calculate"), a.fin.Access, nil), 403)
	ok(t, post(t, "/admin/payroll/runs", a.fin.Access, map[string]any{}), 403)
	// another tenant sees nothing
	ok(t, get(t, runPath(id, ""), a.acme.Access), 404)
	ok(t, get(t, runPath(id, "/lines"), a.acme.Access), 404)
	ok(t, post(t, runPath(id, "/calculate"), a.acme.Access, nil), 404)
	ok(t, get(t, runPath(id, "/files/bank"), a.acme.Access), 404)
	ok(t, get(t, runPath("not-a-uuid", ""), a.owner.Access), 404)
	ok(t, get(t, runPath(newUUID(), ""), a.owner.Access), 404)
	lst := ok(t, get(t, "/admin/payroll/runs?limit=100", a.acme.Access), 200)
	require.NotContains(t, string(lst.Body), id)
	// validation
	ok(t, post(t, "/admin/payroll/runs", a.owner.Access, map[string]any{"entity": f.entity.String(), "pay_group": f.group.String(), "period": "2031-13"}), 422)
	ok(t, post(t, "/admin/payroll/runs", a.owner.Access, map[string]any{"entity": f.entity.String(), "pay_group": f.group.String(), "period": "2031-03", "x": 1}), 422)
	ok(t, post(t, "/admin/payroll/runs", a.owner.Access, map[string]any{"entity": "x", "pay_group": f.group.String(), "period": "2031-03"}), 422)
	ok(t, post(t, "/admin/payroll/runs", a.owner.Access, map[string]any{"entity": f.entity.String(), "pay_group": newUUID(), "period": "2031-03"}), 422)
	other := entityFx(t, "GACCEL")
	ok(t, post(t, "/admin/payroll/runs", a.owner.Access, map[string]any{"entity": f.entity.String(), "pay_group": other.group.String(), "period": "2031-03"}), 422)
	// an empty draft cannot be submitted, and a draft cannot be approved
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 409)
}

func TestMakerCheckerCoversEveryPreparer(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	id := newRun(t, a.owner.Access, f, "2031-03")
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	// finance edited an input of this run (as a user holding both run and approve would): they may not approve it
	exec(t, `INSERT INTO payroll_run_events (tenant_id, run_id, action, actor_id, note)
		SELECT $1, $2, 'input_added', id, 'Advance' FROM users WHERE tenant_id=$1 AND lower(email)='ngozi.amadi@cray.test'`, tenantID(t), id)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 403)
	au := ok(t, get(t, "/admin/audit?action=payroll.run.approve&limit=10", a.owner.Access), 200)
	require.Contains(t, string(au.Body), "denied")
	// removing the editor's trace (as if they never touched it) lets them approve
	exec(t, `DELETE FROM payroll_run_events WHERE tenant_id=$1 AND run_id=$2 AND action='input_added'`, tenantID(t), id)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
}

func TestConcurrentApproveAndPayHappenOnce(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	id := newRun(t, a.owner.Access, f, "2031-04")
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)

	race := func(path string) (okN, conflictN int) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				r := testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: a.fin.Access, Headers: map[string]string{"Idempotency-Key": pf("k-%s-%d", testkit.Unique(), i)}})
				mu.Lock()
				defer mu.Unlock()
				switch r.Status {
				case 200:
					okN++
				case 409:
					conflictN++
				default:
					t.Errorf("unexpected %d %s", r.Status, r.Body)
				}
			}(i)
		}
		wg.Wait()
		return
	}
	o, c := race(runPath(id, "/approve"))
	require.Equal(t, 1, o)
	require.Equal(t, 5, c)
	o, c = race(runPath(id, "/pay"))
	require.Equal(t, 1, o)
	require.Equal(t, 5, c)
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM payroll_payouts WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id))
	require.EqualValues(t, 2, scalar[int64](t, `SELECT count(*) FROM payroll_run_journals WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id), "one accrual and one payout journal")
}

func TestIdempotentPayReplays(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	id := newRun(t, a.owner.Access, f, "2031-05")
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	key := "pay-" + testkit.Unique()
	first := call(t, "POST", runPath(id, "/pay"), a.fin.Access, nil, "Idempotency-Key", key)
	ok(t, first, 200)
	second := call(t, "POST", runPath(id, "/pay"), a.fin.Access, nil, "Idempotency-Key", key)
	ok(t, second, 200)
	require.Equal(t, "true", second.Header.Get("Idempotent-Replayed"))
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM payroll_payouts WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id))
}

func TestPayoutProviderNotConfigured(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	id := newRun(t, a.owner.Access, f, "2031-06")
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	// only payroll:pay may change the provider
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.owner.Access, map[string]any{"payout_provider": "cray"}), 200) // owner holds every permission
	t.Cleanup(func() {
		call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"payout_provider": "mock"})
	})
	nc := post(t, runPath(id, "/pay"), a.fin.Access, nil)
	ok(t, nc, 409)
	require.Equal(t, "approved", status(t, a.fin.Access, id), "an unconfigured provider leaves the run approved")
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"payout_provider": "mock"}), 200)
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.hr.Access, map[string]any{"payout_provider": "mock"}), 403)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"payout_provider": "bogus"}), 422)
}
