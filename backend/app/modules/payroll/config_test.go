package payroll_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestConfigCatalogues(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	code := "T" + strings.ToUpper(testkit.Unique())

	// pay groups
	pg := ok(t, post(t, "/admin/payroll/pay-groups", a.owner.Access, map[string]any{"entity": f.entity.String(), "name": "Test group " + code, "code": code, "currency": "CAD", "pay_day": 20}), 201)
	pgid := str(pg.Data(), "id")
	require.Equal(t, code, str(pg.Data(), "code"))
	ok(t, post(t, "/admin/payroll/pay-groups", a.owner.Access, map[string]any{"entity": f.entity.String(), "name": "dup", "code": code, "currency": "CAD"}), 409)
	ok(t, post(t, "/admin/payroll/pay-groups", a.owner.Access, map[string]any{"entity": f.entity.String(), "name": " ", "code": "X"}), 422)
	ok(t, post(t, "/admin/payroll/pay-groups", a.owner.Access, map[string]any{"entity": f.entity.String(), "name": "bad day", "code": "BD" + code, "pay_day": 40}), 422)
	ok(t, post(t, "/admin/payroll/pay-groups", a.owner.Access, map[string]any{"entity": newUUID(), "name": "ghost", "code": "G" + code}), 404)
	ok(t, post(t, "/admin/payroll/pay-groups", a.fin.Access, map[string]any{"entity": f.entity.String(), "name": "n", "code": "F" + code}), 403)
	pt := ok(t, call(t, "PATCH", "/admin/payroll/pay-groups/"+pgid, a.owner.Access, map[string]any{"name": "Renamed", "pay_day": 15, "status": "archived"}), 200)
	require.Equal(t, "Renamed", str(pt.Data(), "name"))
	ok(t, call(t, "PATCH", "/admin/payroll/pay-groups/"+newUUID(), a.owner.Access, map[string]any{"name": "x"}), 404)
	ok(t, call(t, "PATCH", "/admin/payroll/pay-groups/"+pgid, a.acme.Access, map[string]any{"name": "x"}), 404)
	pl := ok(t, get(t, "/admin/payroll/pay-groups?limit=100", a.fin.Access), 200)
	require.Contains(t, string(pl.Body), pgid)
	require.NotContains(t, string(ok(t, get(t, "/admin/payroll/pay-groups?limit=100", a.acme.Access), 200).Body), pgid)

	// structures
	sname := "Struct " + code
	st := ok(t, post(t, "/admin/payroll/structures", a.owner.Access, map[string]any{"name": sname, "basic_percent": 70, "allowances_percent": 30}), 201)
	sid := str(st.Data(), "id")
	ok(t, post(t, "/admin/payroll/structures", a.owner.Access, map[string]any{"name": sname, "basic_percent": 70, "allowances_percent": 30}), 409)
	ok(t, post(t, "/admin/payroll/structures", a.owner.Access, map[string]any{"name": "bad " + code, "basic_percent": 70, "allowances_percent": 20}), 422)
	ok(t, post(t, "/admin/payroll/structures", a.owner.Access, map[string]any{"name": "weights " + code, "basic_percent": 60, "allowances_percent": 40,
		"components": []map[string]any{{"code": "A", "label": "A", "weight": 60, "taxable": true}, {"code": "A", "label": "B", "weight": 30, "taxable": true}}}), 422)
	ok(t, post(t, "/admin/payroll/structures", a.owner.Access, map[string]any{"name": "zero " + code, "basic_percent": 60, "allowances_percent": 40,
		"components": []map[string]any{{"code": "A", "label": "A", "weight": 0, "taxable": true}}}), 422)
	ok(t, post(t, "/admin/payroll/structures", a.owner.Access, map[string]any{"name": "ok " + code, "basic_percent": 60, "allowances_percent": 40,
		"components": []map[string]any{{"code": "A", "label": "A", "weight": 60, "taxable": true}, {"code": "B", "label": "B", "weight": 40, "taxable": true}}}), 201)
	ok(t, call(t, "PATCH", "/admin/payroll/structures/"+sid, a.owner.Access, map[string]any{"description": "changed"}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/structures/"+sid, a.owner.Access, map[string]any{"basic_percent": 80, "allowances_percent": 20}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/structures/"+newUUID(), a.owner.Access, map[string]any{"description": "x"}), 404)
	ok(t, call(t, "PATCH", "/admin/payroll/structures/"+sid, a.hr.Access, map[string]any{"description": "x"}), 403)
	require.Contains(t, string(ok(t, get(t, "/admin/payroll/structures?limit=100", a.fin.Access), 200).Body), sname)

	// bonuses
	bc := "B" + code
	b := ok(t, post(t, "/admin/payroll/bonuses", a.owner.Access, map[string]any{"name": "Bonus " + code, "code": bc, "type": "one_off", "amount_minor": 100000, "currency": "NGN"}), 201)
	bid := str(b.Data(), "id")
	ok(t, post(t, "/admin/payroll/bonuses", a.owner.Access, map[string]any{"name": "Bonus", "code": bc, "type": "weird"}), 422)
	ok(t, post(t, "/admin/payroll/bonuses", a.owner.Access, map[string]any{"name": "Bonus", "code": "NEG" + code, "amount_minor": -5}), 422)
	ok(t, call(t, "PATCH", "/admin/payroll/bonuses/"+bid, a.owner.Access, map[string]any{"name": "Bonus 2", "amount_minor": 200000}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/bonuses/"+newUUID(), a.owner.Access, map[string]any{"name": "x"}), 404)
	require.Contains(t, string(ok(t, get(t, "/admin/payroll/bonuses?limit=100", a.fin.Access), 200).Body), bid)

	// deductions
	dc := "D" + code
	d := ok(t, post(t, "/admin/payroll/deductions", a.owner.Access, map[string]any{"name": "Ded " + code, "code": dc, "method": "fixed", "amount_minor": 5000, "currency": "NGN"}), 201)
	did := str(d.Data(), "id")
	ok(t, post(t, "/admin/payroll/deductions", a.owner.Access, map[string]any{"name": "Ded", "code": dc, "method": "fixed", "amount_minor": 5000}), 409)
	ok(t, post(t, "/admin/payroll/deductions", a.owner.Access, map[string]any{"name": "Ded", "code": "P" + code, "method": "percent", "percent": 150}), 422)
	ok(t, post(t, "/admin/payroll/deductions", a.owner.Access, map[string]any{"name": "Ded", "code": "Q" + code, "method": "percent", "percent": 2.5}), 201)
	ok(t, call(t, "PATCH", "/admin/payroll/deductions/"+did, a.owner.Access, map[string]any{"amount_minor": 7000, "pre_tax": true}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/deductions/"+newUUID(), a.owner.Access, map[string]any{"name": "x"}), 404)
	require.Contains(t, string(ok(t, get(t, "/admin/payroll/deductions?limit=100", a.fin.Access), 200).Body), did)
	ok(t, get(t, "/admin/payroll/deductions", a.emp.Access), 403)
	ok(t, get(t, "/admin/payroll/deductions", "bad"), 401)
}

func TestLoansAndRecurringItems(t *testing.T) {
	a := who(t)
	exec(t, `UPDATE payroll_loans SET status='cancelled' WHERE tenant_id=$1 AND label='Test loan'`, tenantID(t))
	emp := scalar[string](t, `SELECT e.id::text FROM employees e JOIN payroll_pay_profiles p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id
		JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id WHERE e.tenant_id=$1 AND en.code='ERL' AND e.status='active'
		AND NOT EXISTS (SELECT 1 FROM payroll_loans l WHERE l.tenant_id=e.tenant_id AND l.employee_id=e.id) ORDER BY e.employee_number DESC LIMIT 1`, tenantID(t))

	l := ok(t, post(t, "/admin/payroll/loans", a.owner.Access, map[string]any{"employee_id": emp, "label": "Test loan", "principal_minor": 1000000, "instalment_minor": 300000, "start_period": "2031-07"}), 201)
	lid := str(l.Data(), "id")
	sched, _ := l.Data()["schedule"].([]any)
	require.Len(t, sched, 4)
	require.EqualValues(t, 100000, num(sched[3].(map[string]any), "amount_minor"), "the last instalment takes the remainder")
	g := ok(t, get(t, "/admin/payroll/loans/"+lid, a.fin.Access), 200)
	require.Equal(t, emp, str(g.Data(), "employee_id"))
	ok(t, get(t, "/admin/payroll/loans/"+lid, a.acme.Access), 404)
	ok(t, get(t, "/admin/payroll/loans/"+newUUID(), a.fin.Access), 404)
	ok(t, get(t, "/admin/payroll/loans/"+lid, a.emp.Access), 403)
	require.Contains(t, string(ok(t, get(t, "/admin/payroll/loans?employee_id="+emp, a.fin.Access), 200).Body), lid)
	require.NotContains(t, string(ok(t, get(t, "/admin/payroll/loans?limit=100", a.acme.Access), 200).Body), lid)
	ok(t, get(t, "/admin/payroll/loans?employee_id=nope", a.fin.Access), 422)
	ok(t, post(t, "/admin/payroll/loans", a.owner.Access, map[string]any{"employee_id": emp, "principal_minor": 0, "instalment_minor": 1}), 422)
	ok(t, post(t, "/admin/payroll/loans", a.owner.Access, map[string]any{"employee_id": emp, "principal_minor": 100, "instalment_minor": 10, "start_period": "2031-99"}), 422)
	ok(t, post(t, "/admin/payroll/loans", a.owner.Access, map[string]any{"employee_id": newUUID(), "principal_minor": 100, "instalment_minor": 10}), 422)
	ok(t, post(t, "/admin/payroll/loans", a.fin.Access, map[string]any{"employee_id": emp, "principal_minor": 100, "instalment_minor": 10}), 403)
	ok(t, call(t, "PATCH", "/admin/payroll/loans/"+lid, a.owner.Access, map[string]any{"status": "active"}), 422)
	ok(t, call(t, "PATCH", "/admin/payroll/loans/"+lid, a.owner.Access, map[string]any{"status": "cancelled"}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/loans/"+lid, a.owner.Access, map[string]any{"status": "cancelled"}), 409)

	// a loan is deducted in the run and its instalment marked on approval; reversal restores it
	f := entityFx(t, "ERL")
	exec(t, `UPDATE payroll_loans SET status='cancelled' WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), emp)
	l2 := ok(t, post(t, "/admin/payroll/loans", a.owner.Access, map[string]any{"employee_id": emp, "label": "Test loan", "principal_minor": 600000, "instalment_minor": 300000, "start_period": "2031-08"}), 201)
	id := newRun(t, a.owner.Access, f, "2031-08")
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	row := scalar[string](t, `SELECT loans_minor::text FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, emp)
	require.Equal(t, "300000", row)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	lid2 := str(l2.Data(), "id")
	require.Equal(t, "deducted", scalar[string](t, `SELECT status FROM payroll_loan_installments WHERE tenant_id=$1 AND loan_id=$2 AND period='2031-08'`, tenantID(t), lid2))
	ok(t, call(t, "PATCH", "/admin/payroll/loans/"+lid2, a.owner.Access, map[string]any{"status": "cancelled"}), 200)
	ok(t, post(t, runPath(id, "/reverse"), a.owner.Access, map[string]any{"reason": "Test reversal"}), 200)
	require.Equal(t, "pending", scalar[string](t, `SELECT status FROM payroll_loan_installments WHERE tenant_id=$1 AND loan_id=$2 AND period='2031-08'`, tenantID(t), lid2))

	// recurring items
	bonus := scalar[string](t, `SELECT id::text FROM payroll_bonuses WHERE tenant_id=$1 AND code='REMOTE'`, tenantID(t))
	ri := ok(t, post(t, "/admin/payroll/recurring-items", a.owner.Access, map[string]any{"employee_id": emp, "kind": "bonus", "item_id": bonus, "start_period": "2031-09", "end_period": "2031-12"}), 201)
	rid := str(ri.Data(), "id")
	ok(t, post(t, "/admin/payroll/recurring-items", a.owner.Access, map[string]any{"employee_id": emp, "kind": "bonus", "item_id": bonus, "start_period": "2031-09", "end_period": "2031-01"}), 422)
	ok(t, post(t, "/admin/payroll/recurring-items", a.owner.Access, map[string]any{"employee_id": emp, "kind": "deduction", "item_id": bonus}), 422)
	ok(t, post(t, "/admin/payroll/recurring-items", a.fin.Access, map[string]any{"employee_id": emp, "kind": "bonus", "item_id": bonus}), 403)
	require.Contains(t, string(ok(t, get(t, "/admin/payroll/recurring-items?employee_id="+emp, a.fin.Access), 200).Body), rid)
	ok(t, call(t, "DELETE", "/admin/payroll/recurring-items/"+rid, a.owner.Access, nil), 204)
	ok(t, call(t, "DELETE", "/admin/payroll/recurring-items/"+rid, a.owner.Access, nil), 204) // stopping twice is harmless
	ok(t, call(t, "DELETE", "/admin/payroll/recurring-items/"+rid, a.acme.Access, nil), 404)
	ok(t, call(t, "DELETE", "/admin/payroll/recurring-items/"+newUUID(), a.acme.Access, nil), 404)
}

func TestProfilesAreMaskedAndAudited(t *testing.T) {
	a := who(t)
	emp := scalar[string](t, `SELECT e.id::text FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id WHERE e.tenant_id=$1 AND en.code='UVA' ORDER BY e.employee_number LIMIT 1`, tenantID(t))
	f := entityFx(t, "UVA")

	p := ok(t, get(t, "/admin/payroll/profiles/"+emp, a.fin.Access), 200)
	require.Positive(t, num(p.Data(), "gross_minor"))
	require.NotContains(t, string(p.Body), "pay_enc")
	require.NotContains(t, string(p.Body), "bank_enc")
	require.Regexp(t, `\*+\d{4}`, str(p.Data(), "bank_account"))

	// people admins without payroll:read see nothing, other tenants get 404, other employees too
	ok(t, get(t, "/admin/payroll/profiles/"+emp, a.hr.Access), 403)
	ok(t, get(t, "/admin/payroll/profiles/"+emp, a.acme.Access), 404)
	ok(t, get(t, "/admin/payroll/profiles/"+newUUID(), a.fin.Access), 404)
	ok(t, get(t, "/admin/payroll/profiles/nope", a.fin.Access), 404)
	lst := ok(t, get(t, "/admin/payroll/profiles?limit=20", a.fin.Access), 200)
	require.Len(t, lst.List(), 20)
	ok(t, get(t, "/admin/payroll/profiles?entity="+f.entity.String()+"&q=a", a.fin.Access), 200)

	// reveal returns the real value and is audited as sensitive
	rv := ok(t, post(t, "/admin/payroll/profiles/"+emp+"/reveal", a.fin.Access, map[string]any{"field": "bank_account"}), 200)
	require.Regexp(t, `^\d{6,}$`, str(rv.Data(), "value"))
	ok(t, post(t, "/admin/payroll/profiles/"+emp+"/reveal", a.fin.Access, map[string]any{"field": "salary"}), 422)
	ok(t, post(t, "/admin/payroll/profiles/"+emp+"/reveal", a.hr.Access, map[string]any{"field": "bank_account"}), 403)
	ok(t, post(t, "/admin/payroll/profiles/"+emp+"/reveal", a.acme.Access, map[string]any{"field": "bank_account"}), 404)
	au := ok(t, get(t, "/admin/audit?action=payroll.profile.reveal&limit=3", a.owner.Access), 200)
	require.Contains(t, string(au.Body), "bank_account")
	require.NotContains(t, string(au.Body), str(rv.Data(), "value"), "the revealed value is never written to the audit log")

	// update: validation, scope, round trip
	var gross int64 = num(p.Data(), "gross_minor")
	put := func(body map[string]any) *testkit.Resp {
		return call(t, "PUT", "/admin/payroll/profiles/"+emp, a.owner.Access, body)
	}
	ok(t, put(map[string]any{"pay_group": f.group.String(), "gross_minor": 0}), 422)
	ok(t, put(map[string]any{"pay_group": "x", "gross_minor": 100}), 422)
	ok(t, put(map[string]any{"pay_group": entityFx(t, "GACCEL").group.String(), "gross_minor": 100}), 422)
	ok(t, put(map[string]any{"pay_group": f.group.String(), "gross_minor": gross, "currency": "USD"}), 422)
	ok(t, put(map[string]any{"pay_group": f.group.String(), "gross_minor": gross, "unknown": 1}), 422)
	ok(t, call(t, "PUT", "/admin/payroll/profiles/"+emp, a.fin.Access, map[string]any{"pay_group": f.group.String(), "gross_minor": gross}), 403)
	ok(t, call(t, "PUT", "/admin/payroll/profiles/"+emp, a.acme.Access, map[string]any{"pay_group": f.group.String(), "gross_minor": gross}), 404)
	// the bank block goes through the shared account store: the name must be the employee's, and a changed account is held
	prev := str(p.Data(), "bank_account")
	holder := scalar[string](t, `SELECT first_name || ' ' || last_name FROM employees WHERE tenant_id=$1 AND id=$2`, tenantID(t), emp)
	ok(t, put(map[string]any{"pay_group": f.group.String(), "gross_minor": gross, "bank": map[string]any{"bank_code": "004", "bank_name": "Royal Trust Bank", "account_name": "Somebody Else", "account_number": "123456789"}}), 422)
	up := ok(t, put(map[string]any{"pay_group": f.group.String(), "gross_minor": gross + 100, "bank": map[string]any{"bank_code": "004", "bank_name": "Royal Trust Bank", "account_name": holder, "account_number": "123456789"}}), 200)
	require.EqualValues(t, gross+100, num(up.Data(), "gross_minor"))
	require.Equal(t, prev, str(up.Data(), "bank_account"), "the previous account stays the paying account until the new one takes effect")
	require.Equal(t, true, up.Data()["bank_on_hold"])
	require.Equal(t, "****6789", str(up.Data()["pending_bank"].(map[string]any), "account_masked"))
	require.NotNil(t, up.Data()["bank_effective_from"])
	ok(t, put(map[string]any{"pay_group": f.group.String(), "gross_minor": gross}), 200)
	again := ok(t, get(t, "/admin/payroll/profiles/"+emp, a.fin.Access), 200)
	require.Equal(t, prev, str(again.Data(), "bank_account"), "omitting the bank keeps the stored account")
	require.Equal(t, "****6789", str(again.Data()["pending_bank"].(map[string]any), "account_masked"))
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='bank.account.hold' AND object_id IN (SELECT id::text FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id=$2 AND account_last4='6789')`, tenantID(t), emp), "a change in the hold window is audited")
}

func TestSettingsAndStatutoryConfig(t *testing.T) {
	a := who(t)
	s := ok(t, get(t, "/admin/payroll/settings", a.fin.Access), 200)
	require.Equal(t, "mock", str(s.Data(), "payout_provider"))
	ok(t, get(t, "/admin/payroll/settings", a.emp.Access), 403)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"variance_flag_pct": 15, "ledger_provider": "noop", "cash_account": "main"}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"variance_flag_pct": 0}), 422)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"cash_account": "Bad Account!"}), 422)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"ledger_provider": "ledgertrack"}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.fin.Access, map[string]any{"ledger_provider": "noop", "variance_flag_pct": 10}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.acme.Access, map[string]any{"payout_provider": "cray"}), 200)
	ok(t, call(t, "PATCH", "/admin/payroll/settings", a.acme.Access, map[string]any{"payout_provider": "mock"}), 200)
	require.Equal(t, "mock", str(ok(t, get(t, "/admin/payroll/settings", a.fin.Access), 200).Data(), "payout_provider"), "tenants have separate settings")

	sc := ok(t, get(t, "/admin/payroll/statutory-config", a.fin.Access), 200)
	require.Contains(t, string(sc.Body), "NG")
	ng := ok(t, get(t, "/admin/payroll/statutory-config?country=NG", a.fin.Access), 200)
	require.Contains(t, string(ng.Body), "PAYE")
	ok(t, get(t, "/admin/payroll/statutory-config?country=ZZ", a.fin.Access), 422)
	ok(t, get(t, "/admin/payroll/statutory-config", a.hr.Access), 403)
}

func TestSeededHistory(t *testing.T) {
	a := who(t)
	// three years of monthly runs for the Nigerian entities, profiles for everyone
	for _, c := range []struct {
		code string
		min  int
	}{{"GPAY", 36}, {"BLOC", 36}, {"ERL", 36}} {
		f := entityFx(t, c.code)
		h := ok(t, get(t, "/admin/payroll/runs?entity="+f.entity.String()+"&status=paid&limit=100", a.fin.Access), 200)
		require.GreaterOrEqual(t, len(h.List()), c.min, c.code)
	}
	require.EqualValues(t, 268, scalar[int64](t, `SELECT count(*) FROM payroll_pay_profiles WHERE tenant_id=$1`, tenantID(t)))
	y := ok(t, get(t, "/admin/payroll/runs?year=2025&status=paid&limit=100", a.fin.Access), 200)
	require.GreaterOrEqual(t, len(y.List()), 60)
	// the in-flight month has runs in several states, and the reversal example sits beside its replacement
	cur := ok(t, get(t, "/admin/payroll/runs?year=2026&limit=100", a.fin.Access), 200)
	states := map[string]bool{}
	for _, r := range cur.List() {
		states[str(r.(map[string]any), "status")] = true
	}
	for _, s := range []string{"draft", "calculated", "submitted", "approved", "paid", "reversed"} {
		require.True(t, states[s], "seed should include a %s run", s)
	}
	// every seeded paid run balances
	require.EqualValues(t, 0, scalar[int64](t, `SELECT count(*) FROM payroll_runs WHERE tenant_id=$1 AND status='paid' AND total_net_minor + total_deductions_minor <> total_gross_minor`, tenantID(t)))
	// the seed is idempotent: running it again changes nothing
	before := scalar[int64](t, `SELECT count(*) FROM payroll_runs WHERE tenant_id=$1`, tenantID(t))
	require.NoError(t, reseed(t))
	require.Equal(t, before, scalar[int64](t, `SELECT count(*) FROM payroll_runs WHERE tenant_id=$1`, tenantID(t)))
}
