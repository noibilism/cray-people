package payroll_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// Pay split (salary structure) on a pay structure, and the per employee pension override.

func TestPayScaleWithPaySplit(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	name := "Split " + x.n
	st := ok(t, post(t, "/admin/payroll/structures", a.owner.Access, map[string]any{"name": name, "basic_percent": 60, "allowances_percent": 40}), 201).Data()
	t.Cleanup(func() {
		exec(t, `DELETE FROM payroll_pay_scales WHERE tenant_id=$1 AND grade_id=$2`, tenantID(t), x.grade)
		exec(t, `DELETE FROM payroll_structures WHERE tenant_id=$1 AND id=$2`, tenantID(t), str(st, "id"))
	})

	// the split is optional: without it the structure is untagged
	plain := ok(t, post(t, "/admin/payroll/pay-scales", a.owner.Access, map[string]any{"grade": x.grade.String(), "currency": x.cur, "gross_minor": 1000000}), 201).Data()
	require.Nil(t, plain["structure"])
	exec(t, `DELETE FROM payroll_pay_scales WHERE tenant_id=$1 AND id=$2`, tenantID(t), str(plain, "id"))

	// a known split is stored and echoed with its name
	s := ok(t, post(t, "/admin/payroll/pay-scales", a.owner.Access, map[string]any{"grade": x.grade.String(), "currency": x.cur, "gross_minor": 1000000, "structure": str(st, "id")}), 201).Data()
	require.Equal(t, str(st, "id"), str(s, "structure"))
	require.Equal(t, name, str(s, "structure_name"))

	// an unknown or malformed split is refused, and an empty one means none
	bad := map[string]any{"grade": x.grade.String(), "department": x.dept.String(), "currency": x.cur, "gross_minor": 1000000}
	bad["structure"] = "00000000-0000-4000-8000-000000000000"
	require.Equal(t, 422, post(t, "/admin/payroll/pay-scales", a.owner.Access, bad).Status)
	bad["structure"] = "not-an-id"
	require.Equal(t, 422, post(t, "/admin/payroll/pay-scales", a.owner.Access, bad).Status)
	bad["structure"] = ""
	none := ok(t, post(t, "/admin/payroll/pay-scales", a.owner.Access, bad), 201).Data()
	require.Nil(t, none["structure"])
}

func TestEmployeePensionOverride(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	path := "/admin/payroll/profiles/" + x.emp
	pen := path + "/pension"

	// no pay profile yet
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"opt_out": true}).Status)
	p := ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"gross_minor": 40000000}), 201).Data()
	require.Equal(t, map[string]any{"employee_bp": nil, "employer_bp": nil, "opt_out": false}, p["pension"])

	// a higher employee rate and a higher employer rate are stored
	p = ok(t, call(t, "PUT", pen, a.owner.Access, map[string]any{"employee_bp": 1000, "employer_bp": 1200}), 200).Data()
	require.EqualValues(t, 1000, num(p["pension"].(map[string]any), "employee_bp"))
	require.EqualValues(t, 1200, num(p["pension"].(map[string]any), "employer_bp"))
	require.EqualValues(t, 40000000, num(p, "gross_minor"), "pay is untouched")
	got := ok(t, get(t, path, a.fin.Access), 200).Data()
	require.EqualValues(t, 1000, num(got["pension"].(map[string]any), "employee_bp"))

	// the pay can be edited again without losing the override
	ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"gross_minor": 41000000}), 200)
	got = ok(t, get(t, path, a.fin.Access), 200).Data()
	require.EqualValues(t, 1000, num(got["pension"].(map[string]any), "employee_bp"))

	// below the statutory minimum, above 100 percent, or mixed with an opt out is refused
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"employee_bp": 500}).Status)
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"employer_bp": 100}).Status)
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"employee_bp": 10001}).Status)
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"employee_bp": 900, "opt_out": true}).Status)

	// the statutory minimum applies to an opt out too: Nigerian pension is mandatory, so it cannot be opted out of
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"opt_out": true, "reason": "Employee asked to be exempt"}).Status)
	before := scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='payroll.profile.pension' AND object_id IN (SELECT id::text FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2)`, tenantID(t), x.emp)

	// where the rules carry no statutory minimum, an opt out needs a written reason, kept only in the audit entry
	exec(t, `UPDATE employees SET country='KE' WHERE tenant_id=$1 AND id=$2`, tenantID(t), x.emp)
	t.Cleanup(func() { exec(t, `UPDATE employees SET country='NG' WHERE tenant_id=$1 AND id=$2`, tenantID(t), x.emp) })
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"opt_out": true}).Status, "reason is required")
	require.Equal(t, 422, call(t, "PUT", pen, a.owner.Access, map[string]any{"opt_out": true, "reason": " no "}).Status, "reason must be at least 5 characters")
	const reason = "Exempt under scheme X " + "ref-4711"
	p = ok(t, call(t, "PUT", pen, a.owner.Access, map[string]any{"opt_out": true, "reason": reason}), 200).Data()
	require.Equal(t, map[string]any{"employee_bp": nil, "employer_bp": nil, "opt_out": true}, p["pension"])
	require.Equal(t, 1, int(scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='payroll.profile.pension' AND payload::jsonb->'after'->>'reason'=$2 AND payload::jsonb->'after'->>'employee_id'=$3`, tenantID(t), reason, x.emp)))
	require.Equal(t, before+1, scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='payroll.profile.pension' AND object_id IN (SELECT id::text FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2)`, tenantID(t), x.emp))
	require.NotContains(t, string(get(t, path, a.fin.Access).Body), reason, "the reason is not echoed outside the audit")
	p = ok(t, call(t, "PUT", pen, a.owner.Access, map[string]any{}), 200).Data()
	require.Equal(t, map[string]any{"employee_bp": nil, "employer_bp": nil, "opt_out": false}, p["pension"])

	// every change is audited
	require.EqualValues(t, 3, scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='payroll.profile.pension' AND object_id IN (SELECT id::text FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2)`, tenantID(t), x.emp))

	// employees and other tenants cannot reach it; read only roles cannot write
	require.Equal(t, 403, call(t, "PUT", pen, a.emp.Access, map[string]any{"opt_out": true}).Status)
	require.Equal(t, 404, call(t, "PUT", pen, a.acme.Access, map[string]any{"opt_out": true, "reason": "Out of scope probe"}).Status)
	require.Equal(t, 404, call(t, "PUT", "/admin/payroll/profiles/00000000-0000-4000-8000-000000000000/pension", a.owner.Access, map[string]any{}).Status)
}

// A caller who may run payroll (payroll:run) but not read it (no payroll:read) must never leave a write behind when the
// response is an error: loadProfile re-reads under payroll:read, and a failing response rolls the request back.
func TestRunOnlyCallerLeavesNoWriteOnError(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	path := "/admin/payroll/profiles/" + x.emp
	ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"gross_minor": 40000000}), 201)

	key := "runonly_" + testkit.Unique()
	role := ok(t, post(t, "/admin/roles", a.owner.Access, map[string]any{"key": key, "name": "Run only", "permissions": []string{"me:access", "payroll:run"}}), 201).Data()
	uid := uuid.MustParse(scalar[string](t, `SELECT id::text FROM users WHERE tenant_id=$1 AND email='tunde.bello@cray.test'`, tenantID(t)))
	exec(t, `INSERT INTO user_roles (tenant_id, user_id, role_id) VALUES ($1,$2,$3)`, tenantID(t), uid, uuid.MustParse(str(role, "id")))
	core.InvalidateUser(uid)
	t.Cleanup(func() {
		exec(t, `DELETE FROM user_roles WHERE tenant_id=$1 AND user_id=$2 AND role_id=$3`, tenantID(t), uid, uuid.MustParse(str(role, "id")))
		exec(t, `DELETE FROM roles WHERE tenant_id=$1 AND id=$2`, tenantID(t), uuid.MustParse(str(role, "id")))
		core.InvalidateUser(uid)
	})
	runOnly := a.emp.Access
	require.Equal(t, 403, get(t, path, runOnly).Status, "the caller really has no payroll:read")

	snapshot := func() (string, string) {
		return scalar[string](t, `SELECT pay_enc FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), x.emp),
			scalar[string](t, `SELECT updated_at::text FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), x.emp)
	}
	encBefore, atBefore := snapshot()
	audits := func() int64 {
		return scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action IN ('payroll.profile.upsert','payroll.profile.pension') AND object_id IN (SELECT id::text FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2)`, tenantID(t), x.emp)
	}
	auditsBefore := audits()

	for _, c := range []struct {
		name, path string
		body       map[string]any
	}{
		{"pay profile", path, map[string]any{"gross_minor": 55555555}},
		{"pension", path + "/pension", map[string]any{"employee_bp": 1000}},
	} {
		r := call(t, "PUT", c.path, runOnly, c.body)
		if r.Status >= 400 {
			enc, at := snapshot()
			require.Equal(t, encBefore, enc, c.name+": an error response must not leave a committed write")
			require.Equal(t, atBefore, at, c.name)
			require.Equal(t, auditsBefore, audits(), c.name+": no audit for a write that did not happen")
			continue
		}
		// if it succeeds, the write is complete and visible to someone who may read it
		require.Less(t, r.Status, 300, c.name)
		enc, _ := snapshot()
		require.NotEqual(t, encBefore, enc, c.name+": a success response means the write happened")
		encBefore, atBefore = snapshot()
		auditsBefore = audits()
	}
}
