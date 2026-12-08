package career_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func rows(r *testkit.Resp) []map[string]any {
	out := []map[string]any{}
	for _, x := range r.Data()["results"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func TestBulkMapPerRowResultsAndIdempotency(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	f := newFixture(t)
	tunde, kwame := empID(t, empEmail), empID(t, mgrEmail)
	t.Cleanup(func() { resetEmployee(t, tunde); resetEmployee(t, kwame) })
	ghost := uuid.NewString()

	r := mapEmp(t, f, f.l1, tunde, kwame, ghost, tunde)
	res := rows(r)
	require.Len(t, res, 3, "a repeated id is handled once")
	require.Equal(t, "mapped", res[0]["result"])
	require.Equal(t, "mapped", res[1]["result"])
	require.Equal(t, "not_found", res[2]["result"])
	require.EqualValues(t, 2, r.Data()["summary"].(map[string]any)["mapped"])
	require.EqualValues(t, 1, r.Data()["summary"].(map[string]any)["not_found"])
	// the grade of the employee and of the level are shown, and a difference is a warning but still maps
	for _, row := range res[:2] {
		require.NotNil(t, row["level_grade"])
		eg, _ := row["employee_grade"].(map[string]any)
		lg := row["level_grade"].(map[string]any)
		if eg == nil || eg["id"] != lg["id"] {
			require.NotEmpty(t, row["warning"])
		} else {
			require.Empty(t, row["warning"])
		}
	}
	require.Equal(t, 2, count(t, tenant, `SELECT count(*) FROM career_employee_levels WHERE family_id=$1 AND level_id=$2`, f.family, f.l1))
	require.Equal(t, 2, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.employee.map' AND payload LIKE '%'||$1||'%'`, f.family))

	// the same call again changes nothing and writes no new audit rows
	again := rows(mapEmp(t, f, f.l1, tunde, kwame))
	require.Equal(t, "unchanged", again[0]["result"])
	require.Equal(t, "unchanged", again[1]["result"])
	require.Equal(t, 2, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.employee.map' AND payload LIKE '%'||$1||'%'`, f.family))

	// a new level moves them, with before and after in the audit row
	moved := rows(mapEmp(t, f, f.l3, tunde))
	require.Equal(t, "mapped", moved[0]["result"])
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_employee_levels WHERE employee_id=$1 AND level_id=$2`, tunde, f.l3))
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action='career.employee.map' AND object_id=$1 AND payload LIKE '%'||$2||'%' AND payload LIKE '%'||$3||'%'`, tunde, f.l1, f.l3))

	// validation
	bad := func(body map[string]any) {
		require.Equal(t, 422, do(t, "POST", "/admin/career/map", hr, body).Status, body)
	}
	bad(map[string]any{"employee_ids": []string{}, "family_id": f.family, "level_id": f.l1})
	bad(map[string]any{"family_id": f.family, "level_id": f.l1})
	bad(map[string]any{"employee_ids": []string{"nope"}, "family_id": f.family, "level_id": f.l1})
	bad(map[string]any{"employee_ids": []string{tunde}, "family_id": "nope", "level_id": f.l1})
	bad(map[string]any{"employee_ids": []string{tunde}, "family_id": uuid.NewString(), "level_id": f.l1})
	bad(map[string]any{"employee_ids": []string{tunde}, "family_id": f.family, "level_id": uuid.NewString()})
	bad(map[string]any{"employee_ids": []string{tunde}, "family_id": f.family, "level_id": f.l1, "extra": 1})
	many := make([]string, 501)
	for i := range many {
		many[i] = uuid.NewString()
	}
	bad(map[string]any{"employee_ids": many, "family_id": f.family, "level_id": f.l1})
	ok500 := many[:500]
	r500 := must(t, do(t, "POST", "/admin/career/map", hr, map[string]any{"employee_ids": ok500, "family_id": f.family, "level_id": f.l1}), 200)
	require.EqualValues(t, 500, r500.Data()["summary"].(map[string]any)["not_found"])

	// archived family and level cannot be chosen
	must(t, do(t, "PATCH", "/admin/career/levels/"+f.l2, hr, map[string]any{"active": false}), 200)
	bad(map[string]any{"employee_ids": []string{tunde}, "family_id": f.family, "level_id": f.l2})
	must(t, do(t, "DELETE", "/admin/career/families/"+f.family, hr, nil), 204)
	bad(map[string]any{"employee_ids": []string{tunde}, "family_id": f.family, "level_id": f.l1})
}

func TestPeopleListFilters(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	f := newFixture(t)
	tunde := empID(t, empEmail)
	t.Cleanup(func() { resetEmployee(t, tunde) })
	mapEmp(t, f, f.l1, tunde)

	r := must(t, do(t, "GET", "/admin/career/people?q=tunde.bello&limit=5", hr, nil), 200)
	require.Len(t, r.List(), 1)
	row := r.List()[0].(map[string]any)
	require.Equal(t, tunde, row["employee_id"])
	require.Equal(t, f.family, row["family"].(map[string]any)["id"])
	require.Equal(t, f.l1, row["level"].(map[string]any)["id"])
	require.NotNil(t, row["entity_name"])
	require.NotNil(t, r.JSON()["page"].(map[string]any)["total"])

	// unmapped=true leaves out the mapped person; family_id keeps only the mapped
	un := must(t, do(t, "GET", "/admin/career/people?unmapped=true&q=tunde.bello", hr, nil), 200)
	require.Empty(t, un.List())
	fam := must(t, do(t, "GET", "/admin/career/people?family_id="+f.family, hr, nil), 200)
	require.Len(t, fam.List(), 1)
	require.Equal(t, 422, do(t, "GET", "/admin/career/people?unmapped=perhaps", hr, nil).Status)
	require.Equal(t, 422, do(t, "GET", "/admin/career/people?entity=NOPE-ENTITY", hr, nil).Status)
	require.Equal(t, 422, do(t, "GET", "/admin/career/people?cursor=garbage", hr, nil).Status)
	require.Equal(t, 422, do(t, "GET", "/admin/career/people?q="+strings.Repeat("a", 101), hr, nil).Status)

	// paging: two pages of one row each do not repeat a person
	p1 := must(t, do(t, "GET", "/admin/career/people?unmapped=true&limit=1", hr, nil), 200)
	require.Len(t, p1.List(), 1)
	next := p1.JSON()["page"].(map[string]any)["next_cursor"].(string)
	p2 := must(t, do(t, "GET", "/admin/career/people?unmapped=true&limit=1&cursor="+next, hr, nil), 200)
	require.Len(t, p2.List(), 1)
	require.NotEqual(t, p1.List()[0].(map[string]any)["employee_id"], p2.List()[0].(map[string]any)["employee_id"])

	// the entity filter takes a code
	var code string
	sqlRow(t, tenant, `SELECT en.code FROM employees e JOIN entities en ON en.id=e.entity_id WHERE e.id=$1`, []any{tunde}, &code)
	byCode := must(t, do(t, "GET", "/admin/career/people?entity="+code+"&q=tunde.bello", hr, nil), 200)
	require.Len(t, byCode.List(), 1)
}

func TestEntityScopedAdmin(t *testing.T) {
	f := newFixture(t)
	tunde := empID(t, empEmail)
	amina := empID(t, hrEmail)
	t.Cleanup(func() { resetEmployee(t, tunde); resetEmployee(t, amina) })
	mine, other := entityOf(t, tunde), entityOf(t, amina)
	require.NotEqual(t, mine, other)
	scoped := scopedHR(t, mine)
	hr := f.hr
	mapEmp(t, f, f.l1, amina) // group wide HR maps someone of the other entity

	// out of scope people are plain 404s and never in lists
	require.Equal(t, 404, do(t, "GET", "/admin/career/employees/"+amina, scoped, nil).Status)
	require.Equal(t, 200, do(t, "GET", "/admin/career/employees/"+tunde, scoped, nil).Status)
	l := must(t, do(t, "GET", "/admin/career/people?limit=100", scoped, nil), 200)
	require.NotEmpty(t, l.List())
	for _, x := range l.List() {
		require.Equal(t, mine, x.(map[string]any)["entity_id"])
	}
	require.Empty(t, must(t, do(t, "GET", "/admin/career/people?q=amina.okafor", scoped, nil), 200).List())
	require.Empty(t, must(t, do(t, "GET", "/admin/career/people?entity="+other, scoped, nil), 200).List())

	// mapping: in scope works, out of scope is not_found and nothing is written
	r := rows(must(t, do(t, "POST", "/admin/career/map", scoped, map[string]any{"employee_ids": []string{tunde, amina}, "family_id": f.family, "level_id": f.l3}), 200))
	require.Equal(t, "mapped", r[0]["result"])
	require.Equal(t, "not_found", r[1]["result"])
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_employee_levels WHERE employee_id=$1 AND level_id=$2`, amina, f.l1), "the out of scope mapping is untouched")

	// coverage only lists entities in scope
	cov := must(t, do(t, "GET", "/admin/career/coverage", scoped, nil), 200)
	require.Len(t, cov.List(), 1)
	require.Equal(t, mine, cov.List()[0].(map[string]any)["entity_id"])
	require.Empty(t, must(t, do(t, "GET", "/admin/career/coverage?entity="+other, scoped, nil), 200).List())
	fam := must(t, do(t, "GET", "/admin/career/families", scoped, nil), 200)
	for _, x := range fam.List() { // mapped_count only counts people in scope
		if x.(map[string]any)["id"] == f.family {
			require.EqualValues(t, 1, x.(map[string]any)["mapped_count"])
		}
	}

	// group wide structure is for group wide admins
	require.Equal(t, 403, do(t, "POST", "/admin/career/families", scoped, map[string]any{"name": "Scoped fam", "code": "SC" + testkit.Unique()}).Status)
	require.Equal(t, 403, do(t, "PATCH", "/admin/career/families/"+f.family, scoped, map[string]any{"name": "Scoped rename"}).Status)
	require.Equal(t, 403, do(t, "POST", "/admin/career/levels", scoped, map[string]any{"grade_id": f.grade1, "title": "Scoped level"}).Status)
	require.Equal(t, 403, do(t, "PUT", "/admin/career/level-notes", scoped, map[string]any{"family_id": f.family, "level_id": f.l1, "note": "x"}).Status)

	// competencies: group wide ones are readable, entity ones are writable inside scope only
	group := must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Group wide"}), 201)
	foreign := must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Other entity", "entity_id": other}), 201)
	require.Equal(t, 403, do(t, "POST", "/admin/career/competencies", scoped, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Scoped group wide"}).Status)
	require.Equal(t, 403, do(t, "POST", "/admin/career/competencies", scoped, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Into other", "entity_id": other}).Status)
	own := must(t, do(t, "POST", "/admin/career/competencies", scoped, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Added by entity", "entity_id": mine}), 201)
	lst := must(t, do(t, "GET", "/admin/career/competencies?family_id="+f.family, scoped, nil), 200)
	titles := map[string]bool{}
	for _, x := range lst.List() {
		titles[x.(map[string]any)["title"].(string)] = true
	}
	require.True(t, titles["Group wide"])
	require.True(t, titles["Added by entity"])
	require.False(t, titles["Other entity"], "another entity's additions are hidden")
	require.Equal(t, 403, do(t, "PATCH", "/admin/career/competencies/"+group.Data()["id"].(string), scoped, map[string]any{"title": "Changed"}).Status)
	require.Equal(t, 404, do(t, "PATCH", "/admin/career/competencies/"+foreign.Data()["id"].(string), scoped, map[string]any{"title": "Changed"}).Status)
	require.Equal(t, 404, do(t, "DELETE", "/admin/career/competencies/"+foreign.Data()["id"].(string), scoped, nil).Status)
	require.Equal(t, 200, do(t, "PATCH", "/admin/career/competencies/"+own.Data()["id"].(string), scoped, map[string]any{"title": "Changed by entity"}).Status)
	require.Equal(t, 204, do(t, "DELETE", "/admin/career/competencies/"+own.Data()["id"].(string), scoped, nil).Status)
}
