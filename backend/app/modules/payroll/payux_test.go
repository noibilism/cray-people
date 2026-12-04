package payroll_test

import (
	"testing"

	"github.com/stretchr/testify/require"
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

	// opt out replaces the rates; clearing restores the default
	p = ok(t, call(t, "PUT", pen, a.owner.Access, map[string]any{"opt_out": true}), 200).Data()
	require.Equal(t, map[string]any{"employee_bp": nil, "employer_bp": nil, "opt_out": true}, p["pension"])
	p = ok(t, call(t, "PUT", pen, a.owner.Access, map[string]any{}), 200).Data()
	require.Equal(t, map[string]any{"employee_bp": nil, "employer_bp": nil, "opt_out": false}, p["pension"])

	// every change is audited
	require.EqualValues(t, 3, scalar[int64](t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='payroll.profile.pension' AND object_id IN (SELECT id::text FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2)`, tenantID(t), x.emp))

	// employees and other tenants cannot reach it; read only roles cannot write
	require.Equal(t, 403, call(t, "PUT", pen, a.emp.Access, map[string]any{"opt_out": true}).Status)
	require.Equal(t, 404, call(t, "PUT", pen, a.acme.Access, map[string]any{"opt_out": true}).Status)
	require.Equal(t, 404, call(t, "PUT", "/admin/payroll/profiles/00000000-0000-4000-8000-000000000000/pension", a.owner.Access, map[string]any{}).Status)
}
