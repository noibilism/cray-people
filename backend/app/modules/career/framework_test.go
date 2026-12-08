package career_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func TestFrameworkCRUDAndValidation(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	emp := tok(t, tenant, empEmail)

	// permissions: employees and anonymous callers never reach the admin routes
	require.Equal(t, 401, do(t, "GET", "/admin/career/families", "", nil).Status)
	require.Equal(t, 403, do(t, "GET", "/admin/career/families", emp, nil).Status)
	require.Equal(t, 403, do(t, "POST", "/admin/career/families", emp, map[string]any{"name": "Nope", "code": "NOPE"}).Status)

	u := testkit.Unique()
	// families: validation
	for name, body := range map[string]map[string]any{
		"blank name":    {"name": "   ", "code": "OK" + u},
		"short name":    {"name": "x", "code": "OK" + u},
		"long name":     {"name": strings.Repeat("n", 81), "code": "OK" + u},
		"blank code":    {"name": "Fam " + u, "code": " "},
		"bad code":      {"name": "Fam " + u, "code": "has space"},
		"long code":     {"name": "Fam " + u, "code": strings.Repeat("C", 31)},
		"long desc":     {"name": "Fam " + u, "code": "OK" + u, "description": strings.Repeat("d", 501)},
		"unknown field": {"name": "Fam " + u, "code": "OK" + u, "tenant_id": "x"},
		"sort range":    {"name": "Fam " + u, "code": "OK" + u, "sort": 99999},
	} {
		require.Equal(t, 422, do(t, "POST", "/admin/career/families", hr, body).Status, name)
	}
	c := must(t, do(t, "POST", "/admin/career/families", hr, map[string]any{"name": "  Growth " + u + " ", "code": "G-" + u, "description": " Grows things "}), 201)
	id := c.Data()["id"].(string)
	require.Equal(t, "Growth "+u, c.Data()["name"], "names are trimmed")
	require.Equal(t, "Grows things", c.Data()["description"])
	require.Equal(t, true, c.Data()["active"])
	require.Equal(t, 409, do(t, "POST", "/admin/career/families", hr, map[string]any{"name": "growth " + u, "code": "OTHER" + u}).Status, "name unique, case insensitive")
	require.Equal(t, 409, do(t, "POST", "/admin/career/families", hr, map[string]any{"name": "Another " + u, "code": "g-" + u}).Status, "code unique, case insensitive")

	p := must(t, do(t, "PATCH", "/admin/career/families/"+id, hr, map[string]any{"name": "Growth two " + u, "description": ""}), 200)
	require.Equal(t, "Growth two "+u, p.Data()["name"])
	require.Nil(t, p.Data()["description"], "a blank description clears it")
	require.Equal(t, 422, do(t, "PATCH", "/admin/career/families/"+id, hr, map[string]any{"name": " "}).Status)
	require.Equal(t, 404, do(t, "PATCH", "/admin/career/families/not-an-id", hr, map[string]any{"name": "Fine name"}).Status)

	// DELETE archives, never removes, and is idempotent
	require.Equal(t, 204, do(t, "DELETE", "/admin/career/families/"+id, hr, nil).Status)
	require.Equal(t, 204, do(t, "DELETE", "/admin/career/families/"+id, hr, nil).Status)
	l := must(t, do(t, "GET", "/admin/career/families?active=false", hr, nil), 200)
	found := false
	for _, x := range l.List() {
		if x.(map[string]any)["id"] == id {
			found = true
			require.Equal(t, false, x.(map[string]any)["active"])
		}
	}
	require.True(t, found, "archived family is still listed")
	require.Equal(t, 422, do(t, "GET", "/admin/career/families?active=maybe", hr, nil).Status)

	// levels: grouped by grade, rank unique across the ladder, titles unique per grade
	f := newFixture(t)
	lv := must(t, do(t, "GET", "/admin/career/levels", hr, nil), 200)
	var seen int
	for _, g := range lv.List() {
		gm := g.(map[string]any)
		require.NotNil(t, gm["levels"], "every grade has a levels array")
		for _, x := range gm["levels"].([]any) {
			lm := x.(map[string]any)
			if lm["id"] == f.l1 || lm["id"] == f.l2 || lm["id"] == f.l3 {
				seen++
				require.Equal(t, gm["grade_id"], lm["grade_id"])
			}
		}
	}
	require.Equal(t, 3, seen)
	require.Equal(t, 422, do(t, "POST", "/admin/career/levels", hr, map[string]any{"grade_id": f.grade1, "title": "x"}).Status)
	require.Equal(t, 422, do(t, "POST", "/admin/career/levels", hr, map[string]any{"grade_id": "nope", "title": "Okay title"}).Status)
	require.Equal(t, 422, do(t, "POST", "/admin/career/levels", hr, map[string]any{"grade_id": "00000000-0000-4000-8000-000000000001", "title": "Okay title"}).Status, "unknown grade")
	require.Equal(t, 422, do(t, "POST", "/admin/career/levels", hr, map[string]any{"grade_id": f.grade1, "title": "Okay title", "rank": 0}).Status)
	var rank1 int
	sqlRow(t, tenant, `SELECT rank FROM career_levels WHERE id=$1`, []any{f.l1}, &rank1)
	require.Equal(t, 409, do(t, "POST", "/admin/career/levels", hr, map[string]any{"grade_id": f.grade1, "title": "Dup rank " + u, "rank": rank1}).Status, "rank is unique")
	// no rank: the level goes to the end of the ladder
	e := must(t, do(t, "POST", "/admin/career/levels", hr, map[string]any{"grade_id": f.grade2, "title": "End " + u}), 201)
	t.Cleanup(func() { sqlExec(t, tenant, `UPDATE career_levels SET active=false WHERE id=$1`, e.Data()["id"]) })
	require.Greater(t, int(e.Data()["rank"].(float64)), rank1)
	pl := must(t, do(t, "PATCH", "/admin/career/levels/"+f.l2, hr, map[string]any{"title": "Renamed " + u, "active": false}), 200)
	require.Equal(t, false, pl.Data()["active"])
	require.Equal(t, 409, do(t, "PATCH", "/admin/career/levels/"+f.l2, hr, map[string]any{"rank": rank1}).Status)
	require.Equal(t, 404, do(t, "PATCH", "/admin/career/levels/00000000-0000-4000-8000-000000000001", hr, map[string]any{"title": "Fine"}).Status)

	// competencies
	cp := must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Owns outcomes", "description": "d", "example_behaviour": "e", "sort": 5}), 201)
	cid := cp.Data()["id"].(string)
	for name, body := range map[string]map[string]any{
		"no title":      {"family_id": f.family, "grade_id": f.grade1, "title": " "},
		"long title":    {"family_id": f.family, "grade_id": f.grade1, "title": strings.Repeat("t", 121)},
		"long desc":     {"family_id": f.family, "grade_id": f.grade1, "title": "Fine title", "description": strings.Repeat("d", 1001)},
		"long example":  {"family_id": f.family, "grade_id": f.grade1, "title": "Fine title", "example_behaviour": strings.Repeat("d", 1001)},
		"unknown fam":   {"family_id": "00000000-0000-4000-8000-000000000001", "grade_id": f.grade1, "title": "Fine title"},
		"unknown grade": {"family_id": f.family, "grade_id": "00000000-0000-4000-8000-000000000001", "title": "Fine title"},
		"unknown ent":   {"family_id": f.family, "grade_id": f.grade1, "title": "Fine title", "entity_id": "00000000-0000-4000-8000-000000000001"},
		"bad entity id": {"family_id": f.family, "grade_id": f.grade1, "title": "Fine title", "entity_id": "nope"},
	} {
		require.Equal(t, 422, do(t, "POST", "/admin/career/competencies", hr, body).Status, name)
	}
	lst := must(t, do(t, "GET", "/admin/career/competencies?family_id="+f.family+"&grade_id="+f.grade1, hr, nil), 200)
	require.Len(t, lst.List(), 1)
	require.Empty(t, must(t, do(t, "GET", "/admin/career/competencies?family_id="+f.family+"&grade_id="+f.grade2, hr, nil), 200).List())
	require.Equal(t, 422, do(t, "GET", "/admin/career/competencies?family_id=nope", hr, nil).Status)
	up := must(t, do(t, "PATCH", "/admin/career/competencies/"+cid, hr, map[string]any{"title": "Owns results", "example_behaviour": ""}), 200)
	require.Equal(t, "Owns results", up.Data()["title"])
	require.Equal(t, "", up.Data()["example_behaviour"])
	require.Equal(t, 204, do(t, "DELETE", "/admin/career/competencies/"+cid, hr, nil).Status)
	require.Equal(t, 404, do(t, "DELETE", "/admin/career/competencies/"+cid, hr, nil).Status)

	// level notes: upsert, one line per family and level, blank removes it
	put := func(note string) *testkit.Resp {
		return do(t, "PUT", "/admin/career/level-notes", hr, map[string]any{"family_id": f.family, "level_id": f.l1, "note": note})
	}
	must(t, put("First line"), 200)
	must(t, put("Second line"), 200)
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_level_notes WHERE family_id=$1 AND level_id=$2 AND note='Second line'`, f.family, f.l1))
	require.Equal(t, 422, put(strings.Repeat("n", 301)).Status)
	require.Equal(t, 422, do(t, "PUT", "/admin/career/level-notes", hr, map[string]any{"family_id": f.family, "level_id": "00000000-0000-4000-8000-000000000001", "note": "x"}).Status)
	ln := must(t, do(t, "GET", "/admin/career/level-notes?family_id="+f.family, hr, nil), 200)
	require.Len(t, ln.List(), 1)
	must(t, put("  "), 200)
	require.Equal(t, 0, count(t, tenant, `SELECT count(*) FROM career_level_notes WHERE family_id=$1`, f.family))

	// every change is audited
	require.GreaterOrEqual(t, count(t, tenant, `SELECT count(*) FROM audit_log WHERE action LIKE 'career.%' AND object_id=$1`, id), 3)
}

func TestCompetencyCap(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	f := newFixture(t)
	for i := 0; i < 40; i++ {
		must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "Competency " + testkit.Unique()}), 201)
	}
	require.Equal(t, 409, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade1, "title": "One too many"}).Status)
	// another grade of the same family is a separate cell
	must(t, do(t, "POST", "/admin/career/competencies", hr, map[string]any{"family_id": f.family, "grade_id": f.grade2, "title": "Fine"}), 201)
}

func TestIdempotentCreate(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	u := testkit.Unique()
	key := "career-idem-" + u
	body := map[string]any{"name": "Idem " + u, "code": "ID" + u}
	first := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/career/families", Token: hr, Body: body, Headers: map[string]string{"Idempotency-Key": key}})
	require.Equal(t, 201, first.Status, string(first.Body))
	second := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/career/families", Token: hr, Body: body, Headers: map[string]string{"Idempotency-Key": key}})
	require.Equal(t, 201, second.Status, string(second.Body))
	require.Equal(t, "true", second.Header.Get("Idempotent-Replayed"))
	require.Equal(t, first.Data()["id"], second.Data()["id"])
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_families WHERE lower(code)=lower($1)`, "ID"+u))
	// the same key with another body is refused
	other := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/career/families", Token: hr, Body: map[string]any{"name": "Idem other " + u, "code": "IO" + u}, Headers: map[string]string{"Idempotency-Key": key}})
	require.Equal(t, 422, other.Status, string(other.Body))
	sqlExec(t, tenant, `UPDATE career_families SET active=false WHERE lower(code)=lower($1)`, "ID"+u)
}

func TestCrossTenantIsolation(t *testing.T) {
	hr := tok(t, tenant, hrEmail)
	acme := tok(t, "acme", "admin@acme.test")
	f := newFixture(t)

	// acme sees none of cray's rows and cannot touch them by id
	for _, x := range must(t, do(t, "GET", "/admin/career/families", acme, nil), 200).List() {
		require.NotEqual(t, f.family, x.(map[string]any)["id"])
	}
	require.Equal(t, 404, do(t, "PATCH", "/admin/career/families/"+f.family, acme, map[string]any{"name": "Hijack"}).Status)
	require.Equal(t, 404, do(t, "DELETE", "/admin/career/families/"+f.family, acme, nil).Status)
	require.Equal(t, 404, do(t, "PATCH", "/admin/career/levels/"+f.l1, acme, map[string]any{"title": "Hijack"}).Status)
	// acme cannot use cray's family or level when mapping, nor a cray employee
	hrEmp := empID(t, hrEmail)
	r := must(t, do(t, "POST", "/admin/career/map", acme, map[string]any{"employee_ids": []string{hrEmp}, "family_id": f.family, "level_id": f.l1}), 422)
	require.NotEmpty(t, r.Body)
	require.Equal(t, 404, do(t, "GET", "/admin/career/employees/"+hrEmp, acme, nil).Status)
	// the database itself hides the rows: a query inside the acme tenant sees nothing of cray
	require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM career_families WHERE id=$1`, f.family))
	require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM career_levels WHERE id=$1`, f.l1))
	// and a write for the wrong tenant is refused by the policy
	err := core.WithTenantTx(context.Background(), testkit.TenantID(t, "acme"), func(ctx context.Context, db core.DBTX) error {
		_, e := db.ExecContext(ctx, `INSERT INTO career_families (tenant_id, name, code) VALUES ($1,'x1','X1')`, testkit.TenantID(t, tenant))
		return e
	})
	require.Error(t, err, "RLS refuses a row for another tenant")
	// cray still sees its own
	require.Equal(t, 1, count(t, tenant, `SELECT count(*) FROM career_families WHERE id=$1`, f.family))
	_ = hr
}
