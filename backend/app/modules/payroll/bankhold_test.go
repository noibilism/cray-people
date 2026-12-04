package payroll_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
	"crayhr/app/modules/payroll"
)

// Bank hold enforcement: a changed account is held for 3 working days; payroll pays the previous effective account
// until then, and a line with no usable account is flagged "bank on hold", left out of the payment file and
// payout, and must be acknowledged by the checker before the run is approved.

const (
	acctA = "1111111111" // the long standing account
	acctB = "2222222222" // a change
	acctC = "3333333333" // a second change inside B's window
)

type holdFx struct {
	f           fixture
	emp         string
	last        string
	currency    string
	periodsUsed []string
}

func day(offset int) time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, offset)
}

func ds(t time.Time) string { return t.Format("2006-01-02") }

// nextMonday is the first Monday on or after t.
func nextMonday(t time.Time) time.Time {
	for t.Weekday() != time.Monday {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// newHoldEmp creates a throwaway employee with a pay profile in the entity (removed again when the test ends).
func newHoldEmp(t *testing.T, code string) *holdFx {
	t.Helper()
	f := entityFx(t, code)
	tid := tenantID(t)
	n := uniq()
	h := &holdFx{f: f, emp: uuid.NewString(), last: "Tester" + n}
	var country string
	tdb(t, func(ctx ctxT, db dbT) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT en.country, g.currency FROM entities en JOIN payroll_pay_groups g ON g.tenant_id=en.tenant_id AND g.entity_id=en.id
			WHERE en.tenant_id=$1 AND g.id=$2`, tid, f.group).Scan(&country, &h.currency))
		pay, _, err := payroll.EncryptProfileForTest(tid, 30000000, acctA)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO employees (id, tenant_id, entity_id, employee_number, first_name, last_name, work_email, job_title, start_date, country, pay_currency)
			VALUES ($1,$2,$3,$4,'Hold',$5,$6,'Tester',date '2024-01-01',$7,$8)`, h.emp, tid, f.entity, "HT"+n, h.last, "hold."+strings.ToLower(n)+"@hold.test", country, h.currency)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO payroll_pay_profiles (tenant_id, employee_id, pay_group_id, currency, pay_enc) VALUES ($1,$2,$3,$4,$5)`, tid, h.emp, f.group, h.currency, pay)
		require.NoError(t, err)
	})
	t.Cleanup(func() {
		for _, p := range h.periodsUsed {
			freshPeriod(t, f, p)
		}
		exec(t, `DELETE FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id=$2`, tid, h.emp)
		exec(t, `DELETE FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tid, h.emp)
		exec(t, `DELETE FROM employees WHERE tenant_id=$1 AND id=$2`, tid, h.emp)
	})
	return h
}

// account inserts a bank account row. eff "" means no hold; createdAgo orders rows (larger is older).
func (h *holdFx) account(t *testing.T, number, eff string, createdAgo time.Duration) {
	t.Helper()
	_, enc, err := payroll.EncryptProfileForTest(tenantID(t), 1, number)
	require.NoError(t, err)
	var e any
	if eff != "" {
		e = eff
	}
	exec(t, `INSERT INTO employee_bank_accounts (tenant_id, employee_id, bank_code, bank_name, account_name, account_number_enc, account_last4, currency, status, source, effective_from, created_at)
		VALUES ($1,$2,'044','Access Bank',$3,$4,$5,$6,'superseded','hr',$7,$8)`, tenantID(t), h.emp, "Hold "+h.last, enc, number[len(number)-4:], h.currency, e, time.Now().Add(-createdAgo))
}

func (h *holdFx) setEffective(t *testing.T, number, eff string) {
	t.Helper()
	exec(t, `UPDATE employee_bank_accounts SET effective_from=$3 WHERE tenant_id=$1 AND employee_id=$2 AND account_last4=$4`, tenantID(t), h.emp, eff, number[len(number)-4:])
}

// newRun creates a run of the entity in a throwaway period and registers it for cleanup.
func (h *holdFx) newRun(t *testing.T, a actors, period string) string {
	t.Helper()
	h.periodsUsed = append(h.periodsUsed, period)
	return newRun(t, a.owner.Access, h.f, period)
}

// calc sets the pay date, calculates the run and returns the held employee's line.
func (h *holdFx) calc(t *testing.T, a actors, id, payDate string) map[string]any {
	t.Helper()
	exec(t, `UPDATE payroll_runs SET pay_date=$3 WHERE tenant_id=$1 AND id=$2`, tenantID(t), id, payDate)
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	return h.line(t, a, id)
}

func (h *holdFx) line(t *testing.T, a actors, id string) map[string]any {
	t.Helper()
	for _, l := range ok(t, get(t, runPath(id, "/lines?limit=100&q="+h.last), a.fin.Access), 200).List() {
		if m := l.(map[string]any); str(m, "employee_id") == h.emp {
			return m
		}
	}
	t.Fatalf("no line for the test employee in run %s", id)
	return nil
}

// exception returns the run exception of the employee, or nil.
func (h *holdFx) exception(t *testing.T, a actors, id string) map[string]any {
	t.Helper()
	for _, e := range exceptionsOf(t, a, id) {
		if str(e, "employee_id") == h.emp {
			return e
		}
	}
	return nil
}

func exceptionsOf(t *testing.T, a actors, id string) []map[string]any {
	t.Helper()
	var out []map[string]any
	raw, _ := ok(t, get(t, runPath(id, ""), a.fin.Access), 200).Data()["exceptions"].([]any)
	for _, e := range raw {
		out = append(out, e.(map[string]any))
	}
	return out
}

func paysTo(t *testing.T, line map[string]any, number string) {
	t.Helper()
	require.True(t, strings.HasSuffix(str(line, "bank_account"), number[len(number)-4:]), "line pays %q, want ****%s", str(line, "bank_account"), number[len(number)-4:])
}

func TestBankHoldBoundaryIsEvaluatedAgainstTheRunPayDate(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	mon := nextMonday(day(8)) // B becomes effective on a Monday
	h.account(t, acctA, "", 30*24*time.Hour)
	h.account(t, acctB, ds(mon), time.Hour)
	id := h.newRun(t, a, "2032-01")

	// the Sunday before: still held (across the weekend), the previous account is paid and the change is shown
	l := h.calc(t, a, id, ds(mon.AddDate(0, 0, -1)))
	paysTo(t, l, acctA)
	require.Equal(t, "prior_in_use", str(l, "bank_status"))
	require.Equal(t, false, l["excluded_from_payment"])
	require.Equal(t, ds(mon), str(l, "bank_pending_from"))
	ex := h.exception(t, a, id)
	require.NotNil(t, ex)
	require.Equal(t, "bank_change_pending", str(ex, "code"))
	require.Equal(t, "warning", str(ex, "severity"))
	require.Equal(t, "****2222", str(ex["pending_account"].(map[string]any), "account_masked"))
	require.Equal(t, "****1111", str(ex["paying_account"].(map[string]any), "account_masked"))
	require.Equal(t, false, ex["excluded_from_payment"])

	// the Friday before: held
	paysTo(t, h.calc(t, a, id, ds(mon.AddDate(0, 0, -3))), acctA)

	// on the effective date: the new account is paid and there is no exception for it
	l = h.calc(t, a, id, ds(mon))
	paysTo(t, l, acctB)
	require.Equal(t, "ok", str(l, "bank_status"))
	require.Nil(t, h.exception(t, a, id))

	// after
	paysTo(t, h.calc(t, a, id, ds(mon.AddDate(0, 0, 1))), acctB)

	// a pay date that has passed is evaluated against today (money cannot move in the past): B effective since yesterday is used
	h.setEffective(t, acctB, ds(day(-1)))
	paysTo(t, h.calc(t, a, id, ds(day(-20))), acctB)
	// ... and B effective only from tomorrow is still held for a pay date in the past
	h.setEffective(t, acctB, ds(day(1)))
	l = h.calc(t, a, id, ds(day(-20)))
	paysTo(t, l, acctA)
	require.Equal(t, "prior_in_use", str(l, "bank_status"))
}

func TestBankHoldMultipleChangesInTheWindowLatestWinsOnceEffective(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	d1 := nextMonday(day(8))
	d2 := d1.AddDate(0, 0, 2) // Wednesday
	h.account(t, acctA, "", 30*24*time.Hour)
	h.account(t, acctB, ds(d1), 2*time.Hour)
	h.account(t, acctC, ds(d2), time.Hour) // changed again while B was still held
	id := h.newRun(t, a, "2032-02")

	paysTo(t, h.calc(t, a, id, ds(d1.AddDate(0, 0, -1))), acctA)
	l := h.calc(t, a, id, ds(d1))
	paysTo(t, l, acctB)
	require.Equal(t, "prior_in_use", str(l, "bank_status"), "C is still pending on the day B takes effect")
	require.Equal(t, "****3333", str(h.exception(t, a, id)["pending_account"].(map[string]any), "account_masked"))
	paysTo(t, h.calc(t, a, id, ds(d1.AddDate(0, 0, 1))), acctB)
	l = h.calc(t, a, id, ds(d2))
	paysTo(t, l, acctC)
	require.Equal(t, "ok", str(l, "bank_status"))
	paysTo(t, h.calc(t, a, id, ds(d2.AddDate(0, 0, 10))), acctC)
}

func TestBankHoldNoPriorAccountIsExcludedFlaggedAndNeedsAcknowledgement(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	eff := day(10)
	h.account(t, acctB, ds(eff), time.Hour) // the only account, on hold
	id := h.newRun(t, a, "2032-03")

	l := h.calc(t, a, id, ds(day(5)))
	require.Equal(t, "on_hold", str(l, "bank_status"))
	require.Equal(t, true, l["excluded_from_payment"])
	require.Equal(t, "", str(l, "bank_name"))
	require.Equal(t, "", str(l, "bank_account"))
	require.Positive(t, num(l, "net_minor"), "the employee is still owed the money: the line stays in the run")
	ex := h.exception(t, a, id)
	require.NotNil(t, ex)
	require.Equal(t, "bank_on_hold", str(ex, "code"))
	require.Equal(t, "blocks_payment", str(ex, "severity"))
	require.Equal(t, true, ex["excluded_from_payment"])
	require.Equal(t, false, ex["acknowledged"])
	require.Contains(t, str(ex, "message"), "Bank on hold")
	require.Equal(t, ds(eff), str(ex["pending_account"].(map[string]any), "effective_from"))
	require.Nil(t, ex["paying_account"])
	require.NotContains(t, jsonOf(exceptionsOf(t, a, id)), acctB, "account numbers are never shown")

	run := ok(t, get(t, runPath(id, ""), a.fin.Access), 200).Data()
	sum := run["exception_summary"].(map[string]any)
	require.Equal(t, true, sum["requires_acknowledgement"])
	require.EqualValues(t, 1, num(sum, "excluded_count"))
	require.Equal(t, num(l, "net_minor"), num(sum, "excluded_net_minor"))
	require.EqualValues(t, 0, num(run, "issue_count"), "a held bank is an exception, not a calculation issue: the run can still be submitted")

	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)

	// approval needs the checker's explicit acknowledgement
	no := ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 409)
	require.Contains(t, string(no.Body), "exceptions_unacknowledged")
	no = ok(t, post(t, runPath(id, "/approve"), a.fin.Access, map[string]any{"acknowledge_exceptions": false}), 409)
	require.Contains(t, string(no.Body), "bank exceptions must be acknowledged")
	require.Equal(t, "submitted", status(t, a.fin.Access, id))
	// the maker still cannot approve, with or without the acknowledgement
	ok(t, post(t, runPath(id, "/approve"), a.owner.Access, map[string]any{"acknowledge_exceptions": true}), 403)
	ok(t, post(t, runPath(id, "/approve"), a.acme.Access, map[string]any{"acknowledge_exceptions": true}), 404)
	require.Zero(t, scalar[int64](t, `SELECT count(*) FROM payroll_run_exception_acks WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id))

	ap := ok(t, post(t, runPath(id, "/approve"), a.fin.Access, map[string]any{"acknowledge_exceptions": true, "note": "Employee confirmed the new account by phone"}), 200)
	require.Equal(t, "approved", str(ap.Data(), "status"))
	ex = h.exception(t, a, id)
	require.Equal(t, true, ex["acknowledged"])
	require.NotEmpty(t, str(ex, "acknowledged_by"))
	require.NotNil(t, ex["acknowledged_at"])
	require.Zero(t, ap.Data()["exception_summary"].(map[string]any)["unacknowledged"])
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='payroll.run.exceptions.acknowledge' AND object_id=$2`, tenantID(t), id), "the acknowledgement is audited")
	var evs []string
	for _, e := range ap.Data()["events"].([]any) {
		evs = append(evs, str(e.(map[string]any), "action"))
	}
	require.Contains(t, evs, "exceptions_acknowledged")

	// the payment file leaves the line out; the payout does not pay it
	file := ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 200)
	require.NotContains(t, string(file.Body), acctB)
	require.NotContains(t, string(file.Body), h.last)
	payable := scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND net_minor>0 AND employee_id<>$3`, tenantID(t), id, h.emp)
	require.Equal(t, int(payable)+1, strings.Count(strings.TrimSpace(string(file.Body)), "\n")+1, "every payable employee except the held one, plus the header")

	pay := ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	require.Equal(t, "approved", str(pay.Data(), "status"), "the run stays open while a line is held")
	require.Equal(t, "partial", str(pay.Data(), "payout_status"))
	require.Equal(t, "pending", scalar[string](t, `SELECT pay_status FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, h.emp))
	require.Equal(t, num(run, "total_net_minor")-num(l, "net_minor"), scalar[int64](t, `SELECT coalesce(sum(succeeded_minor),0) FROM payroll_payouts WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id), "the held line's net is not paid")
	var evs2 []string
	for _, e := range pay.Data()["events"].([]any) {
		evs2 = append(evs2, str(e.(map[string]any), "action"))
	}
	require.Contains(t, evs2, "payment_held")
	require.NotContains(t, evs2, "payment_failed")

	// still on hold: paying again has nothing to pay and says why
	again := ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 409)
	require.Contains(t, string(again.Body), "bank_on_hold")

	// the hold lapses: the line is released to the now effective account and the run completes
	h.setEffective(t, acctB, ds(day(-1)))
	file = ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 200)
	require.Contains(t, string(file.Body), acctB, "the payment file is regenerated and now includes the account")
	pay = ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	require.Equal(t, "paid", str(pay.Data(), "status"))
	paysTo(t, h.line(t, a, id), acctB)
	require.Equal(t, "success", scalar[string](t, `SELECT pay_status FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, h.emp))
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='payroll.line.bank_released' AND payload::jsonb->'meta'->>'employee_id'=$2`, tenantID(t), h.emp))
}

func TestBankHoldChangeAfterCalculationIsShownAndAcknowledged(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	h.account(t, acctA, "", 30*24*time.Hour)
	id := h.newRun(t, a, "2032-04")
	paysTo(t, h.calc(t, a, id, ds(day(5))), acctA)
	require.Nil(t, h.exception(t, a, id))
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)

	// the employee's account is changed after the run was calculated (inside the hold window)
	h.account(t, acctB, ds(day(3)), 0)
	ex := h.exception(t, a, id)
	require.NotNil(t, ex)
	require.Equal(t, "bank_changed_after_calculation", str(ex, "code"))
	require.Equal(t, "****1111", str(ex["paying_account"].(map[string]any), "account_masked"))
	require.Equal(t, "****2222", str(ex["pending_account"].(map[string]any), "account_masked"))
	require.Equal(t, false, ex["excluded_from_payment"])

	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 409)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, map[string]any{"acknowledge_exceptions": true}), 200)
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	paysTo(t, h.line(t, a, id), acctA) // the calculated, effective account was paid; the held one was not
}

func TestBankHoldReleaseDayGuardNeverPaysAnAccountBeforeItIsEffective(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	h.account(t, acctA, "", 30*24*time.Hour)
	h.account(t, acctB, ds(day(2)), time.Hour)
	id := h.newRun(t, a, "2032-05")

	// the pay date is a month away, so B (effective in 2 days) is the account of the run ...
	l := h.calc(t, a, id, ds(day(30)))
	paysTo(t, l, acctB)
	require.Equal(t, "ok", str(l, "bank_status"))
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)

	// ... but money released today must not go to an account that is not effective yet: file and payout use A
	file := ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 200)
	require.NotContains(t, string(file.Body), acctB)
	require.Contains(t, string(file.Body), acctA)
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	paysTo(t, h.line(t, a, id), acctA)
	require.Equal(t, "success", scalar[string](t, `SELECT pay_status FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND employee_id=$3`, tenantID(t), id, h.emp))
}

func TestBankHoldCrossTenantIsolation(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	h.account(t, acctB, ds(day(10)), time.Hour)
	id := h.newRun(t, a, "2032-06")
	h.calc(t, a, id, ds(day(5)))
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)

	// another tenant cannot read the run's exceptions, approve (acknowledge) or pay it
	ok(t, get(t, runPath(id, ""), a.acme.Access), 404)
	ok(t, get(t, runPath(id, "/lines"), a.acme.Access), 404)
	ok(t, post(t, runPath(id, "/approve"), a.acme.Access, map[string]any{"acknowledge_exceptions": true}), 404)
	ok(t, post(t, runPath(id, "/pay"), a.acme.Access, nil), 404)
	require.Zero(t, scalar[int64](t, `SELECT count(*) FROM payroll_run_exception_acks WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id))

	// and the shared account function never resolves another tenant's employee, even when asked for it by id
	acme := testTenant(t, "acme")
	emp := uuid.MustParse(h.emp)
	require.NoError(t, core.WithTenantTx(context.Background(), acme, func(c context.Context, db core.DBTX) error {
		for _, tenant := range []uuid.UUID{acme, tenantID(t)} {
			r, err := bankacct.ResolveEmployee(c, db, tenant, emp, day(30))
			require.NoError(t, err)
			require.False(t, r.HasAny, "tenant %s", tenant)
			require.Nil(t, r.Effective)
		}
		return nil
	}))
}

func TestBankHoldLegacyPayrollAccountIsAdoptedOnceWithoutHold(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	legacy, err := payroll.EncryptLegacyBankForTest(tenantID(t), acctA)
	require.NoError(t, err)
	exec(t, `UPDATE payroll_pay_profiles SET bank_enc=$3, bank_code='058', bank_name='Guaranty Trust Bank', account_name='Legacy Holder', account_last4='1111' WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), h.emp, legacy)
	id := h.newRun(t, a, "2032-07")

	l := h.calc(t, a, id, ds(day(5)))
	paysTo(t, l, acctA)
	require.Equal(t, "ok", str(l, "bank_status"))
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id=$2 AND source='import' AND effective_from IS NULL AND bank_code='058'`, tenantID(t), h.emp))
	require.Equal(t, "", scalar[string](t, `SELECT account_last4 FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), h.emp), "the old copy is cleared: one source of truth")
	require.Nil(t, scalar[*string](t, `SELECT bank_enc FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), h.emp))
	// recalculating does not import again
	h.calc(t, a, id, ds(day(5)))
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), h.emp))
}

func TestBankMissingIsExcludedAndFlagged(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL") // no account at all
	id := h.newRun(t, a, "2032-08")
	l := h.calc(t, a, id, ds(day(5)))
	require.Equal(t, "missing", str(l, "bank_status"))
	require.Equal(t, true, l["excluded_from_payment"])
	ex := h.exception(t, a, id)
	require.Equal(t, "bank_missing", str(ex, "code"))
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 409)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, map[string]any{"acknowledge_exceptions": true}), 200)
	file := ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 200)
	require.NotContains(t, string(file.Body), h.last)
}

// People (HR screen) and payroll read the same account: a change made in people is held for payroll too, and the
// name check applies on that path as well.
func TestPeopleAndPayrollShareOneAccountSource(t *testing.T) {
	a := who(t)
	h := newHoldEmp(t, "ERL")
	h.account(t, acctA, "", 30*24*time.Hour)
	path := "/admin/people/" + h.emp + "/bank"

	bad := call(t, "PUT", path, a.hr.Access, map[string]any{"bank_name": "Zenith Bank", "account_name": "Somebody Else", "account_number": acctB, "currency": h.currency})
	ok(t, bad, 422)
	require.Contains(t, string(bad.Body), "account_name")
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), h.emp), "a rejected name writes nothing")

	put := ok(t, call(t, "PUT", path, a.hr.Access, map[string]any{"bank_name": "Zenith Bank", "account_name": "Hold " + h.last, "account_number": acctB, "currency": h.currency}), 200)
	require.Equal(t, true, put.Data()["on_hold"])
	eff := str(put.Data(), "effective_from")
	require.Greater(t, eff, ds(day(0)), "effective from is in the future")
	var want time.Time
	tdb(t, func(ctx ctxT, db dbT) {
		var err error
		want, err = bankacct.EffectiveDateFor(ctx, db, tenantID(t), "NG", day(0))
		require.NoError(t, err)
	})
	require.Equal(t, ds(want), eff, "3 working days (Monday to Friday, less the tenant's public holidays)")
	require.False(t, want.Before(addWorkingDaysTest(day(0), 3)), "never earlier than 3 plain working days")

	// payroll sees the same record: the previous account pays, the change is pending with the same date
	prof := ok(t, get(t, "/admin/payroll/profiles/"+h.emp, a.fin.Access), 200).Data()
	require.Equal(t, "****1111", str(prof, "bank_account"))
	require.Equal(t, true, prof["bank_on_hold"])
	require.Equal(t, eff, str(prof, "bank_effective_from"))
	require.Equal(t, "****2222", str(prof["pending_bank"].(map[string]any), "account_masked"))
	reveal := ok(t, post(t, "/admin/payroll/profiles/"+h.emp+"/reveal", a.fin.Access, map[string]any{"field": "bank_account"}), 200)
	require.Equal(t, acctA, str(reveal.Data(), "value"), "reveal returns the account payroll would pay today, not the held one")

	id := h.newRun(t, a, "2032-09")
	l := h.calc(t, a, id, ds(day(1)))
	paysTo(t, l, acctA)
	require.Equal(t, "prior_in_use", str(l, "bank_status"))
	// the hold in the audit log, whichever path made it
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='bank.account.hold' AND payload::jsonb->'meta'->>'employee_id'=$2`, tenantID(t), h.emp))
}

func addWorkingDaysTest(from time.Time, n int) time.Time {
	for n > 0 {
		from = from.AddDate(0, 0, 1)
		if from.Weekday() != time.Saturday && from.Weekday() != time.Sunday {
			n--
		}
	}
	return from
}

// The hold counts working days: Monday to Friday, less the tenant's public holidays for the employee's country.
func TestBankHoldEffectiveDateSkipsTenantPublicHolidays(t *testing.T) {
	// a clean Monday far in the future with a holiday on the Tuesday and another country's holiday on the Wednesday
	mon := nextMonday(day(400))
	exec(t, `DELETE FROM public_holidays WHERE tenant_id=$1 AND holiday_date BETWEEN $2 AND $3`, tenantID(t), mon, mon.AddDate(0, 0, 14))
	t.Cleanup(func() {
		exec(t, `DELETE FROM public_holidays WHERE tenant_id=$1 AND holiday_date BETWEEN $2 AND $3`, tenantID(t), mon, mon.AddDate(0, 0, 14))
	})
	calc := func(country string) string {
		var out time.Time
		tdb(t, func(ctx ctxT, db dbT) {
			var err error
			out, err = bankacct.EffectiveDateFor(ctx, db, tenantID(t), country, mon)
			require.NoError(t, err)
		})
		return ds(out)
	}
	require.Equal(t, ds(mon.AddDate(0, 0, 3)), calc("NG"), "no holidays: Mon + 3 working days = Thu")
	exec(t, `INSERT INTO public_holidays (tenant_id, country, holiday_date, name) VALUES ($1,'NG',$2,'Test holiday'), ($1,'KE',$3,'Other country')`, tenantID(t), mon.AddDate(0, 0, 1), mon.AddDate(0, 0, 2))
	require.Equal(t, ds(mon.AddDate(0, 0, 4)), calc("NG"), "Tuesday off: Mon + 3 working days = Fri")
	require.Equal(t, ds(mon.AddDate(0, 0, 4)), calc("ng"), "country codes are case insensitive")
	require.Equal(t, ds(mon.AddDate(0, 0, 3)), calc("GH"), "other countries are unaffected")
	// Friday + 3 with a Monday holiday: skips the weekend and the holiday
	fri := mon.AddDate(0, 0, 4)
	exec(t, `INSERT INTO public_holidays (tenant_id, country, holiday_date, name) VALUES ($1,'NG',$2,'Monday off')`, tenantID(t), fri.AddDate(0, 0, 3))
	var out time.Time
	tdb(t, func(ctx ctxT, db dbT) {
		var err error
		out, err = bankacct.EffectiveDateFor(ctx, db, tenantID(t), "NG", fri)
		require.NoError(t, err)
	})
	require.Equal(t, ds(fri.AddDate(0, 0, 6)), ds(out), "Fri + 3 with Monday off = Thu")
}
