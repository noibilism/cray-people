package recruitment_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuthMatrix(t *testing.T) {
	id := "00000000-0000-0000-0000-000000000001"
	routes := []struct{ m, p string }{
		{"GET", "/admin/recruitment/vacancies"}, {"POST", "/admin/recruitment/vacancies"}, {"GET", "/admin/recruitment/vacancies/" + id},
		{"PATCH", "/admin/recruitment/vacancies/" + id}, {"POST", "/admin/recruitment/vacancies/" + id + "/publish"}, {"POST", "/admin/recruitment/vacancies/" + id + "/close"},
		{"GET", "/admin/recruitment/stages"}, {"PATCH", "/admin/recruitment/stages"},
		{"GET", "/admin/recruitment/applications"}, {"GET", "/admin/recruitment/applications/" + id}, {"GET", "/admin/recruitment/applications/" + id + "/cv"},
		{"POST", "/admin/recruitment/applications/" + id + "/move"}, {"POST", "/admin/recruitment/applications/" + id + "/notes"},
		{"POST", "/admin/recruitment/applications/" + id + "/scorecards"}, {"POST", "/admin/recruitment/applications/" + id + "/interviews"},
		{"POST", "/admin/recruitment/applications/" + id + "/offer"}, {"POST", "/admin/recruitment/applications/" + id + "/offer/accept"},
		{"POST", "/admin/recruitment/applications/" + id + "/hire"}, {"GET", "/admin/recruitment/funnel"}, {"GET", "/admin/recruitment/compare"},
		{"POST", "/admin/recruitment/candidates/" + id + "/anonymise"}, {"POST", "/admin/recruitment/retention/run"},
	}
	emp := tok(t, "cray", employee)
	mgr := tok(t, "cray", "kwame.mensah@cray.test")
	for _, r := range routes {
		t.Run(r.m+" "+r.p, func(t *testing.T) {
			require.Equal(t, http.StatusUnauthorized, call(t, r.m, r.p, "", nil).Status, "no token")
			require.Equal(t, http.StatusForbidden, call(t, r.m, r.p, emp, nil).Status, "employee")
			require.Equal(t, http.StatusForbidden, call(t, r.m, r.p, mgr, nil).Status, "manager without recruit:read")
		})
	}
}

func TestVacancyLifecycle(t *testing.T) {
	h := tok(t, "cray", hr)
	title := uniq("T-Lifecycle")
	r := call(t, "POST", "/admin/recruitment/vacancies", h, map[string]any{"title": title, "department": "Ops", "location": "Lagos", "description": "Do the work", "openings": 2,
		"salary_min_minor": 500000000, "salary_max_minor": 800000000, "salary_currency": "NGN", "salary_visible": false})
	require.Equal(t, 201, r.Status, string(r.Body))
	d := r.Data()
	id := d["id"].(string)
	require.Equal(t, "draft", d["status"])
	require.EqualValues(t, 2, d["openings"])
	require.EqualValues(t, 0, d["applicants_count"])

	// draft is invisible to the public
	require.Equal(t, 404, testkit_get(t, "/public/cray/vacancies/"+id).Status)

	// edit while draft
	p := call(t, "PATCH", "/admin/recruitment/vacancies/"+id, h, map[string]any{"location": "Abuja", "salary_visible": true, "closes_at": nil})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, "Abuja", p.Data()["location"])

	// publish, public sees it with the band because it was switched on
	pub := call(t, "POST", "/admin/recruitment/vacancies/"+id+"/publish", h, nil)
	require.Equal(t, 200, pub.Status, string(pub.Body))
	require.Equal(t, "open", pub.Data()["status"])
	require.NotNil(t, pub.Data()["posted_at"])
	g := testkit_get(t, "/public/cray/vacancies/"+id)
	require.Equal(t, 200, g.Status, string(g.Body))
	require.NotNil(t, g.Data()["salary"])
	require.Equal(t, "Abuja", g.Data()["location"])
	require.NotContains(t, string(g.Body), "applicants_count")

	// publish again is a no-op
	again := call(t, "POST", "/admin/recruitment/vacancies/"+id+"/publish", h, nil)
	require.Equal(t, 200, again.Status)

	// hide the band: the public payload loses it
	call(t, "PATCH", "/admin/recruitment/vacancies/"+id, h, map[string]any{"salary_visible": false})
	g = testkit_get(t, "/public/cray/vacancies/"+id)
	require.Nil(t, g.Data()["salary"])

	// list contains it for the tenant public site with the tenant block
	l := testkit_get(t, "/public/cray/vacancies?limit=100")
	require.Equal(t, 200, l.Status)
	require.NotNil(t, l.JSON()["tenant"])
	found := false
	for _, it := range l.List() {
		if it.(map[string]any)["id"] == id {
			found = true
		}
	}
	require.True(t, found, "published vacancy listed")

	// close: gone from public, cannot edit
	cl := call(t, "POST", "/admin/recruitment/vacancies/"+id+"/close", h, nil)
	require.Equal(t, 200, cl.Status, string(cl.Body))
	require.Equal(t, 404, testkit_get(t, "/public/cray/vacancies/"+id).Status)
	require.Equal(t, 409, call(t, "PATCH", "/admin/recruitment/vacancies/"+id, h, map[string]any{"title": "Nope nope"}).Status)
	// reopen works
	require.Equal(t, 200, call(t, "POST", "/admin/recruitment/vacancies/"+id+"/publish", h, nil).Status)
}

func testkit_get(t *testing.T, path string) *respT { return callRaw(t, "GET", path) }

func TestVacancyValidation(t *testing.T) {
	h := tok(t, "cray", hr)
	cases := []struct {
		name string
		body map[string]any
	}{
		{"missing title", map[string]any{"department": "x"}},
		{"title too short", map[string]any{"title": "x"}},
		{"unknown field", map[string]any{"title": "Valid title", "tenant_id": "x"}},
		{"bad employment type", map[string]any{"title": "Valid title", "employment_type": "slave"}},
		{"band without currency", map[string]any{"title": "Valid title", "salary_min_minor": 1}},
		{"band inverted", map[string]any{"title": "Valid title", "salary_min_minor": 9, "salary_max_minor": 1, "salary_currency": "NGN"}},
		{"bad currency", map[string]any{"title": "Valid title", "salary_min_minor": 1, "salary_currency": "ZZZ"}},
		{"bad date", map[string]any{"title": "Valid title", "closes_at": "tomorrow"}},
		{"unknown entity", map[string]any{"title": "Valid title", "entity_id": "00000000-0000-0000-0000-000000000009"}},
		{"openings zero", map[string]any{"title": "Valid title", "openings": 0}},
		{"negative salary", map[string]any{"title": "Valid title", "salary_min_minor": -5, "salary_currency": "NGN"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := call(t, "POST", "/admin/recruitment/vacancies", h, c.body)
			require.Equal(t, 422, r.Status, string(r.Body))
		})
	}
	// publish needs a description
	r := call(t, "POST", "/admin/recruitment/vacancies", h, map[string]any{"title": uniq("T-NoDesc")})
	require.Equal(t, 201, r.Status)
	p := call(t, "POST", "/admin/recruitment/vacancies/"+r.Data()["id"].(string)+"/publish", h, nil)
	require.Equal(t, 422, p.Status, string(p.Body))
	// unknown id, bad id
	require.Equal(t, 404, call(t, "GET", "/admin/recruitment/vacancies/00000000-0000-0000-0000-000000000009", h, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/recruitment/vacancies/not-a-uuid", h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/vacancies?status=weird", h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/vacancies?cursor=zzz", h, nil).Status)
}

func TestVacancyTenantIsolation(t *testing.T) {
	h := tok(t, "cray", hr)
	a := tok(t, "acme", acmeHR)
	id := newVacancy(t, h, true, nil)
	require.Equal(t, 404, call(t, "GET", "/admin/recruitment/vacancies/"+id, a, nil).Status)
	require.Equal(t, 404, call(t, "PATCH", "/admin/recruitment/vacancies/"+id, a, map[string]any{"title": "Hijacked"}).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/recruitment/vacancies/"+id+"/close", a, nil).Status)
	// the public site of another tenant does not serve it
	require.Equal(t, 404, testkit_get(t, "/public/acme/vacancies/"+id).Status)
	require.Equal(t, 404, testkit_get(t, "/public/no-such-tenant-xyz/vacancies").Status)
	l := call(t, "GET", "/admin/recruitment/vacancies?limit=100", a, nil)
	for _, it := range l.List() {
		require.NotEqual(t, id, it.(map[string]any)["id"])
	}
}

func TestVacancyPagination(t *testing.T) {
	h := tok(t, "cray", hr)
	for i := 0; i < 3; i++ {
		newVacancy(t, h, false, nil)
	}
	first := call(t, "GET", "/admin/recruitment/vacancies?limit=2", h, nil)
	require.Equal(t, 200, first.Status)
	require.Len(t, first.List(), 2)
	next := first.JSON()["page"].(map[string]any)["next_cursor"].(string)
	require.NotEmpty(t, next)
	second := call(t, "GET", "/admin/recruitment/vacancies?limit=2&cursor="+next, h, nil)
	require.Equal(t, 200, second.Status)
	require.Len(t, second.List(), 2)
	require.NotEqual(t, first.List()[0].(map[string]any)["id"], second.List()[0].(map[string]any)["id"])
	// limit is capped at 100
	big := call(t, "GET", "/admin/recruitment/vacancies?limit=100000", h, nil)
	require.Equal(t, 200, big.Status)
	require.LessOrEqual(t, len(big.List()), 100)
	q := call(t, "GET", "/admin/recruitment/vacancies?q=T-Role%25", h, nil)
	require.Equal(t, 200, q.Status)
}

func TestStagesConfig(t *testing.T) {
	a := tok(t, "acme", acmeHR)
	g := call(t, "GET", "/admin/recruitment/stages", a, nil)
	require.Equal(t, 200, g.Status, string(g.Body))
	stages := g.Data()["stages"].([]any)
	require.Len(t, stages, 6)
	require.Equal(t, "applied", stages[0].(map[string]any)["key"])

	mk := func(key, name, kind string) map[string]any {
		return map[string]any{"key": key, "name": name, "kind": kind}
	}
	good := map[string]any{"stages": []any{mk("applied", "New", "initial"), mk("screening", "Phone screen", "active"), mk("interview", "Interview", "active"),
		mk("offer", "Offer", "offer"), mk("hired", "Hired", "hired"), mk("rejected", "Rejected", "rejected")}}
	r := call(t, "PATCH", "/admin/recruitment/stages", a, good)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "New", r.Data()["stages"].([]any)[0].(map[string]any)["name"])
	// put the names back
	good["stages"].([]any)[0] = mk("applied", "Applied", "initial")
	good["stages"].([]any)[1] = mk("screening", "Screening", "active")
	require.Equal(t, 200, call(t, "PATCH", "/admin/recruitment/stages", a, good).Status)

	bad := map[string][]any{
		"no hired":       {mk("applied", "A", "initial"), mk("screening", "S", "active"), mk("offer", "O", "offer"), mk("rejected", "R", "rejected")},
		"two initial":    {mk("applied", "A", "initial"), mk("new", "N", "initial"), mk("offer", "O", "offer"), mk("hired", "H", "hired"), mk("rejected", "R", "rejected")},
		"repeated key":   {mk("applied", "A", "initial"), mk("applied", "B", "active"), mk("offer", "O", "offer"), mk("hired", "H", "hired"), mk("rejected", "R", "rejected")},
		"bad key":        {mk("Applied!", "A", "initial"), mk("x1", "S", "active"), mk("offer", "O", "offer"), mk("hired", "H", "hired"), mk("rejected", "R", "rejected")},
		"no offer stage": {mk("applied", "A", "initial"), mk("screening", "S", "active"), mk("hired", "H", "hired"), mk("rejected", "R", "rejected")},
	}
	for name, st := range bad {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 422, call(t, "PATCH", "/admin/recruitment/stages", a, map[string]any{"stages": st}).Status)
		})
	}
	require.Equal(t, 422, call(t, "PATCH", "/admin/recruitment/stages", a, map[string]any{"stages": []any{}}).Status)
}
