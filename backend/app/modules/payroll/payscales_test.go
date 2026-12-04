package payroll_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
)

// Pay structures: a level earns a global amount, or a department amount (the nearest department in the chain wins).
// Pay is filled from the structure when someone joins and can be re-applied or overridden from the employee page.

type scaleFx struct {
	grade, dept, child, grand, other, entity uuid.UUID
	emp                                      string
	cur                                      string
	n                                        string
}

func newScaleFx(t *testing.T) *scaleFx {
	t.Helper()
	f := entityFx(t, "GPAY")
	tid := tenantID(t)
	x := &scaleFx{entity: f.entity, n: uniq(), emp: uuid.NewString()}
	x.grade, x.dept, x.child, x.grand, x.other = uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tdb(t, func(ctx context.Context, db core.DBTX) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT currency FROM entities WHERE tenant_id=$1 AND id=$2`, tid, f.entity).Scan(&x.cur))
		x.cur = strings.TrimSpace(x.cur)
		_, err := db.ExecContext(ctx, `INSERT INTO grades (id, tenant_id, code, name, level) VALUES ($1,$2,$3,$4,77)`, x.grade, tid, "PS"+x.n, "Pay test level "+x.n)
		require.NoError(t, err)
		for _, d := range []struct {
			id     uuid.UUID
			parent any
			code   string
		}{{x.dept, nil, "PSD" + x.n}, {x.child, x.dept, "PSC" + x.n}, {x.grand, x.child, "PSG" + x.n}, {x.other, nil, "PSO" + x.n}} {
			_, err := db.ExecContext(ctx, `INSERT INTO departments (id, tenant_id, parent_id, code, name) VALUES ($1,$2,$3,$4,$4)`, d.id, tid, d.parent, d.code)
			require.NoError(t, err)
		}
		_, err = db.ExecContext(ctx, `INSERT INTO employees (id, tenant_id, entity_id, employee_number, first_name, last_name, work_email, job_title, start_date, country, pay_currency, grade_id, department_id)
			VALUES ($1,$2,$3,$4,'Scale','Tester'||$5,$6,'Tester',date '2024-01-01','NG',$7,$8,$9)`, x.emp, tid, f.entity, "PS"+x.n, x.n, "scale."+strings.ToLower(x.n)+"@scale.test", x.cur, x.grade, x.grand)
		require.NoError(t, err)
	})
	t.Cleanup(func() {
		exec(t, `DELETE FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tid, x.emp)
		exec(t, `DELETE FROM employees WHERE tenant_id=$1 AND id=$2`, tid, x.emp)
		exec(t, `DELETE FROM payroll_pay_scales WHERE tenant_id=$1 AND grade_id=$2`, tid, x.grade)
		exec(t, `DELETE FROM departments WHERE tenant_id=$1 AND id IN ($2,$3,$4,$5)`, tid, x.grand, x.child, x.dept, x.other)
		exec(t, `DELETE FROM grades WHERE tenant_id=$1 AND id=$2`, tid, x.grade)
	})
	return x
}

func (x *scaleFx) scale(t *testing.T, tok string, dept any, gross int64) string {
	t.Helper()
	body := map[string]any{"grade": x.grade.String(), "currency": x.cur, "gross_minor": gross}
	if dept != nil {
		body["department"] = dept
	}
	r := ok(t, post(t, "/admin/payroll/pay-scales", tok, body), 201)
	return str(r.Data(), "id")
}

func (x *scaleFx) resolve(t *testing.T, tok string, q string) map[string]any {
	t.Helper()
	return ok(t, get(t, "/admin/payroll/pay-scales/resolve?"+q, tok), 200).Data()
}

func TestPayScaleResolution(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	q := "employee_id=" + x.emp

	// nothing yet
	r := x.resolve(t, a.fin.Access, q)
	require.Equal(t, false, r["found"])
	require.Equal(t, "no_match", str(r, "reason"))

	// a global amount applies to every department
	global := x.scale(t, a.owner.Access, nil, 40000000)
	r = x.resolve(t, a.fin.Access, q)
	require.Equal(t, true, r["found"])
	require.EqualValues(t, 40000000, num(r, "gross_minor"))
	require.Equal(t, "global", str(r["scale"].(map[string]any), "scope"))

	// a department amount covers the department and everything below it (the employee sits two levels down)
	x.scale(t, a.owner.Access, x.dept.String(), 50000000)
	r = x.resolve(t, a.fin.Access, q)
	require.EqualValues(t, 50000000, num(r, "gross_minor"))
	require.Equal(t, "department", str(r["scale"].(map[string]any), "scope"))

	// the nearest department wins over a parent
	x.scale(t, a.owner.Access, x.child.String(), 60000000)
	require.EqualValues(t, 60000000, num(x.resolve(t, a.fin.Access, q), "gross_minor"))

	// a department outside the chain falls back to the global amount
	r = x.resolve(t, a.fin.Access, "entity_id="+x.entity.String()+"&grade_id="+x.grade.String()+"&department_id="+x.other.String())
	require.EqualValues(t, 40000000, num(r, "gross_minor"))
	// before the employee exists (onboarding form): no department means the global amount
	r = x.resolve(t, a.fin.Access, "entity_id="+x.entity.String()+"&grade_id="+x.grade.String())
	require.EqualValues(t, 40000000, num(r, "gross_minor"))
	// no level chosen yet
	r = x.resolve(t, a.fin.Access, "entity_id="+x.entity.String())
	require.Equal(t, "no_level", str(r, "reason"))

	// a duplicate for the same level, department and currency is refused
	dup := post(t, "/admin/payroll/pay-scales", a.owner.Access, map[string]any{"grade": x.grade.String(), "currency": x.cur, "gross_minor": 1})
	require.Equal(t, 409, dup.Status)

	// archiving the child amount returns the employee to the parent's
	list := ok(t, get(t, "/admin/payroll/pay-scales?grade="+x.grade.String(), a.fin.Access), 200).List()
	require.Len(t, list, 3)
	for _, it := range list {
		m := it.(map[string]any)
		if str(m, "department_id") == x.child.String() {
			ok(t, call(t, "PATCH", "/admin/payroll/pay-scales/"+str(m, "id"), a.owner.Access, map[string]any{"status": "archived"}), 200)
		}
	}
	require.EqualValues(t, 50000000, num(x.resolve(t, a.fin.Access, q), "gross_minor"))

	// an edit changes the amount
	ok(t, call(t, "PATCH", "/admin/payroll/pay-scales/"+global, a.owner.Access, map[string]any{"gross_minor": 41000000}), 200)
	require.EqualValues(t, 41000000, num(x.resolve(t, a.fin.Access, "entity_id="+x.entity.String()+"&grade_id="+x.grade.String()), "gross_minor"))
}

func TestPayScalePermissions(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	body := map[string]any{"grade": x.grade.String(), "currency": x.cur, "gross_minor": 1000}
	// an ordinary employee can neither read nor write pay structures
	require.Equal(t, 403, post(t, "/admin/payroll/pay-scales", a.emp.Access, body).Status)
	require.Equal(t, 403, get(t, "/admin/payroll/pay-scales", a.emp.Access).Status)
	require.Equal(t, 403, get(t, "/admin/payroll/pay-scales/resolve?employee_id="+x.emp, a.emp.Access).Status)
	// another tenant's admin cannot see this tenant's employee
	require.Equal(t, 404, get(t, "/admin/payroll/pay-scales/resolve?employee_id="+x.emp, a.acme.Access).Status)
	// bad input is rejected
	require.Equal(t, 422, post(t, "/admin/payroll/pay-scales", a.owner.Access, map[string]any{"grade": x.grade.String(), "currency": x.cur, "gross_minor": 0}).Status)
	require.Equal(t, 422, post(t, "/admin/payroll/pay-scales", a.owner.Access, map[string]any{"grade": uuid.NewString(), "currency": x.cur, "gross_minor": 5}).Status)
}

func TestApplyScaleFromEmployeePage(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	path := "/admin/payroll/profiles/" + x.emp

	// no structure yet: applying it says why, and entering pay by hand still works with no pay group chosen
	r := call(t, "PUT", path, a.owner.Access, map[string]any{"apply_scale": true})
	require.Equal(t, 422, r.Status)
	require.Equal(t, 422, call(t, "PUT", path, a.owner.Access, map[string]any{}).Status) // neither amount nor apply_scale

	x.scale(t, a.owner.Access, x.dept.String(), 52000000)
	p := ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"apply_scale": true}), 201).Data()
	require.EqualValues(t, 52000000, num(p, "gross_minor"))
	require.Equal(t, "scale", str(p, "pay_source"))
	require.NotEmpty(t, str(p, "pay_group"))
	require.Equal(t, x.cur, str(p, "currency"))

	// a typed amount is an override: it is marked manual and no longer tied to the structure
	p = ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"gross_minor": 55500000}), 200).Data()
	require.EqualValues(t, 55500000, num(p, "gross_minor"))
	require.Equal(t, "manual", str(p, "pay_source"))
	require.Nil(t, p["scale_id"])

	// applying the structure again restores it
	p = ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"apply_scale": true}), 200).Data()
	require.EqualValues(t, 52000000, num(p, "gross_minor"))
	require.Equal(t, "scale", str(p, "pay_source"))

	// employees cannot set pay
	require.Equal(t, 403, call(t, "PUT", path, a.emp.Access, map[string]any{"apply_scale": true}).Status)
}

func TestPayFilledWhenSomeoneJoins(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	tid := tenantID(t)
	x.scale(t, a.owner.Access, nil, 33000000)
	rollback := errors.New("rollback")
	// the hire event also drives other modules (leave balances, onboarding) whose rows cannot be removed again,
	// so the whole thing runs in a transaction that is rolled back after the checks
	err := core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		ev := func() {
			require.NoError(t, core.Emit(ctx, db, tid, core.DomainEvent{Name: "employee.hired", ObjectType: "employee", ObjectID: uuid.MustParse(x.emp),
				Payload: map[string]any{"employee_id": x.emp}, IdempotencyKey: uniq()}))
		}
		ev()
		var src string
		var scale *uuid.UUID
		require.NoError(t, db.QueryRowContext(ctx, `SELECT pay_source, scale_id FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tid, x.emp).Scan(&src, &scale))
		require.Equal(t, "scale", src)
		require.NotNil(t, scale)
		// pay someone has since changed is never overwritten by a repeated hire event
		_, err := db.ExecContext(ctx, `UPDATE payroll_pay_profiles SET pay_source='manual', scale_id=NULL WHERE tenant_id=$1 AND employee_id=$2`, tid, x.emp)
		require.NoError(t, err)
		ev()
		require.NoError(t, db.QueryRowContext(ctx, `SELECT pay_source FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tid, x.emp).Scan(&src))
		require.Equal(t, "manual", src)
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	// everything above was rolled back, nothing persisted
	require.Equal(t, 0, scalar[int](t, `SELECT count(*) FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tid, x.emp))
}
