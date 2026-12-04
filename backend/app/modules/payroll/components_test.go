package payroll_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Pay components: a tenant defines its earnings and deductions, pay structures and employees carry them as lines.

func componentIDs(t *testing.T, tok string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, it := range ok(t, get(t, "/admin/payroll/components", tok), 200).List() {
		m := it.(map[string]any)
		out[str(m, "code")] = str(m, "id")
	}
	return out
}

func TestComponentCatalogue(t *testing.T) {
	a := who(t)
	ok(t, post(t, "/admin/payroll/components/standard", a.owner.Access, nil), 201)
	ids := componentIDs(t, a.fin.Access)
	for _, c := range []string{"BASIC", "HOUSING", "TRANSPORT", "MEAL", "COOP", "UNION"} {
		require.Contains(t, ids, c)
	}
	// running it again adds nothing and breaks nothing
	r := ok(t, post(t, "/admin/payroll/components/standard", a.owner.Access, nil), 201)
	require.EqualValues(t, 0, num(r.Data(), "added"))

	code := "T" + strings.ToUpper(uniq())
	t.Cleanup(func() { exec(t, `DELETE FROM payroll_components WHERE tenant_id=$1 AND code=$2`, tenantID(t), code) })
	c := ok(t, post(t, "/admin/payroll/components", a.owner.Access, map[string]any{"code": code, "name": "Test bonus", "kind": "earning", "calc": "percent_basic", "default_bp": 500}), 201).Data()
	require.Equal(t, code, str(c, "code"))
	require.Equal(t, true, c["taxable"])
	require.Equal(t, false, c["pensionable"])

	// duplicate code, wrong calculation for the kind, and fixed with a percentage are refused
	require.Equal(t, 409, post(t, "/admin/payroll/components", a.owner.Access, map[string]any{"code": code, "name": "Again", "kind": "earning"}).Status)
	require.Equal(t, 422, post(t, "/admin/payroll/components", a.owner.Access, map[string]any{"code": "X" + uniq(), "name": "Bad", "kind": "earning", "calc": "percent_gross"}).Status)
	require.Equal(t, 422, post(t, "/admin/payroll/components", a.owner.Access, map[string]any{"code": "Y" + uniq(), "name": "Bad", "kind": "earning", "calc": "fixed", "default_bp": 100}).Status)
	require.Equal(t, 422, post(t, "/admin/payroll/components", a.owner.Access, map[string]any{"code": "bad code!", "name": "Bad", "kind": "earning"}).Status)
	// a second basic pay in the same scope is refused
	require.Equal(t, 409, post(t, "/admin/payroll/components", a.owner.Access, map[string]any{"code": "B" + uniq(), "name": "Basic again", "kind": "earning", "is_basic": true}).Status)

	// edit flags, archive; basic cannot be archived
	ok(t, call(t, "PATCH", "/admin/payroll/components/"+str(c, "id"), a.owner.Access, map[string]any{"pensionable": true, "name": "Test bonus 2"}), 200)
	require.Equal(t, 422, call(t, "PATCH", "/admin/payroll/components/"+ids["BASIC"], a.owner.Access, map[string]any{"status": "archived"}).Status)
	ok(t, call(t, "PATCH", "/admin/payroll/components/"+str(c, "id"), a.owner.Access, map[string]any{"status": "archived"}), 200)
	require.NotContains(t, componentIDs(t, a.fin.Access), code)

	// employees cannot read or write the catalogue; another tenant cannot see it
	require.Equal(t, 403, get(t, "/admin/payroll/components", a.emp.Access).Status)
	require.Equal(t, 403, post(t, "/admin/payroll/components", a.emp.Access, map[string]any{"code": "Z" + uniq(), "name": "Z", "kind": "earning"}).Status)
	require.NotEqual(t, ids["BASIC"], componentIDs(t, a.acme.Access)["BASIC"]) // each tenant has its own
}

func TestPayFromComponents(t *testing.T) {
	a := who(t)
	ok(t, post(t, "/admin/payroll/components/standard", a.owner.Access, nil), 201)
	ids := componentIDs(t, a.fin.Access)
	x := newScaleFx(t)
	line := func(code string, minor int64, bp int) map[string]any {
		return map[string]any{"component": ids[code], "amount_minor": minor, "percent_bp": bp}
	}

	// a structure is made of components; its gross is what the earnings add up to (deductions do not count)
	s := ok(t, post(t, "/admin/payroll/pay-scales", a.owner.Access, map[string]any{"grade": x.grade.String(), "currency": x.cur, "lines": []any{
		line("BASIC", 30000000, 0), line("HOUSING", 10000000, 0), line("TRANSPORT", 5000000, 0), line("COOP", 200000, 0), line("UNION", 0, 100),
	}}), 201).Data()
	require.EqualValues(t, 45000000, num(s, "gross_minor"))
	require.Len(t, s["lines"], 5)

	// basic pay is required; a component can appear once; unknown components are refused; a fixed one takes no percentage
	post4 := func(lines []any) int {
		return post(t, "/admin/payroll/pay-scales", a.owner.Access, map[string]any{"grade": x.grade.String(), "department": x.dept.String(), "currency": x.cur, "lines": lines}).Status
	}
	require.Equal(t, 422, post4([]any{line("HOUSING", 100, 0)}))
	require.Equal(t, 422, post4([]any{line("BASIC", 100, 0), line("BASIC", 200, 0)}))
	require.Equal(t, 422, post4([]any{line("BASIC", 100, 0), map[string]any{"component": "00000000-0000-0000-0000-000000000001", "amount_minor": 1}}))
	require.Equal(t, 422, post4([]any{line("BASIC", 100, 500)}))
	require.Equal(t, 422, post4([]any{}))

	// applying it to an employee copies the lines and works out the gross
	path := "/admin/payroll/profiles/" + x.emp
	p := ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"apply_scale": true}), 201).Data()
	require.EqualValues(t, 45000000, num(p, "gross_minor"))
	require.Equal(t, "scale", str(p, "pay_source"))
	got := map[string]int64{}
	for _, it := range p["lines"].([]any) {
		m := it.(map[string]any)
		got[str(m, "code")] = int64(num(m, "computed_minor"))
	}
	require.Equal(t, map[string]int64{"BASIC": 30000000, "HOUSING": 10000000, "TRANSPORT": 5000000, "COOP": 200000, "UNION": 300000}, got) // union dues: 1% of basic

	// a hand change of one amount is a manual override and keeps the other lines
	p = ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"lines": []any{
		line("BASIC", 32000000, 0), line("HOUSING", 10000000, 0), line("TRANSPORT", 5000000, 0),
	}}), 200).Data()
	require.EqualValues(t, 47000000, num(p, "gross_minor"))
	require.Equal(t, "manual", str(p, "pay_source"))
	require.Len(t, p["lines"], 3)

	// one gross amount cannot replace pay that is made of components, and both at once is refused
	require.Equal(t, 422, call(t, "PUT", path, a.owner.Access, map[string]any{"gross_minor": 1000}).Status)
	require.Equal(t, 422, call(t, "PUT", path, a.owner.Access, map[string]any{"gross_minor": 1000, "lines": []any{line("BASIC", 1, 0)}}).Status)
	// employees cannot set pay
	require.Equal(t, 403, call(t, "PUT", path, a.emp.Access, map[string]any{"lines": []any{line("BASIC", 1, 0)}}).Status)

	// editing the structure's components replaces its lines and its gross
	ok(t, call(t, "PATCH", "/admin/payroll/pay-scales/"+str(s, "id"), a.owner.Access, map[string]any{"lines": []any{line("BASIC", 31000000, 0)}}), 200)
	sc := ok(t, get(t, "/admin/payroll/pay-scales?grade="+x.grade.String(), a.fin.Access), 200).List()
	require.EqualValues(t, 31000000, num(sc[0].(map[string]any), "gross_minor"))
	require.Equal(t, 422, call(t, "PATCH", "/admin/payroll/pay-scales/"+str(s, "id"), a.owner.Access, map[string]any{"gross_minor": 5}).Status)
}
