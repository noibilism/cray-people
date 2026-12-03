package recruitment_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/recruitment"
)

func TestVacancyPatchFields(t *testing.T) {
	h := tok(t, "cray", hr)
	ents := entityIDs(t, h)
	id := newVacancy(t, h, false, nil)
	p := call(t, "PATCH", "/admin/recruitment/vacancies/"+id, h, map[string]any{
		"title": "T-Renamed role", "department": "Finance", "employment_type": "contract", "work_mode": "remote", "description": "New text", "requirements": "New reqs",
		"openings": 3, "entity_id": ents["GPAY"], "closes_at": "2099-12-31",
		"salary_min_minor": 100, "salary_max_minor": 200, "salary_currency": "USD", "salary_visible": true})
	require.Equal(t, 200, p.Status, string(p.Body))
	d := p.Data()
	require.Equal(t, "T-Renamed role", d["title"])
	require.Equal(t, "contract", d["employment_type"])
	require.EqualValues(t, 3, d["openings"])
	require.Equal(t, ents["GPAY"], d["entity_id"])
	require.Equal(t, "2099-12-31", d["closes_at"])
	require.Equal(t, "USD", d["salary"].(map[string]any)["currency"])
	require.EqualValues(t, 2, d["version"])
	// clear things with null
	c := call(t, "PATCH", "/admin/recruitment/vacancies/"+id, h, map[string]any{"entity_id": nil, "closes_at": nil, "salary_min_minor": nil, "salary_max_minor": nil, "salary_currency": nil})
	require.Equal(t, 200, c.Status, string(c.Body))
	require.Nil(t, c.Data()["entity_id"])
	require.Nil(t, c.Data()["closes_at"])
	require.Nil(t, c.Data()["salary"].(map[string]any)["min_minor"])
	// an empty patch changes nothing
	e := call(t, "PATCH", "/admin/recruitment/vacancies/"+id, h, map[string]any{})
	require.Equal(t, 200, e.Status)
	require.EqualValues(t, c.Data()["version"], e.Data()["version"])
	for name, b := range map[string]map[string]any{
		"band without currency": {"salary_min_minor": 5},
		"inverted":              {"salary_min_minor": 9, "salary_max_minor": 1, "salary_currency": "NGN"},
		"bad date":              {"closes_at": "soon"},
		"bad type":              {"employment_type": "volunteer"},
		"title too short":       {"title": "x"},
		"unknown entity":        {"entity_id": uuid.NewString()},
		"unknown field":         {"status": "open"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 422, call(t, "PATCH", "/admin/recruitment/vacancies/"+id, h, b).Status)
		})
	}
	// publishing a vacancy whose closing date has passed is refused
	inTenant(t, "cray", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		_, err := db.ExecContext(c, `UPDATE vacancies SET closes_at = current_date - 3 WHERE id=$1`, id)
		require.NoError(t, err)
	})
	require.Equal(t, 422, call(t, "POST", "/admin/recruitment/vacancies/"+id+"/publish", h, nil).Status)
}

func TestVacancyListFilters(t *testing.T) {
	h := tok(t, "cray", hr)
	title := uniq("T-Findable")
	id := newVacancy(t, h, true, map[string]any{"title": title})
	r := call(t, "GET", "/admin/recruitment/vacancies?status=open&q="+url.QueryEscape(title), h, nil)
	require.Equal(t, 200, r.Status)
	ok := false
	for _, it := range r.List() {
		ok = ok || it.(map[string]any)["id"] == id
	}
	require.True(t, ok)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/vacancies?q="+strings.Repeat("a", 100), h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/applications?q="+strings.Repeat("a", 100), h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/applications?cursor=bad", h, nil).Status)
	// a name search finds the applicant, escaping wildcards
	memStore(t)
	appID, email := applyOK(t, h, id)
	_ = appID
	found := call(t, "GET", "/admin/recruitment/applications?q=Lovelace&vacancy="+id, h, nil)
	require.Len(t, found.List(), 1)
	require.Empty(t, call(t, "GET", "/admin/recruitment/applications?q=%25&vacancy="+id, h, nil).List())
	require.Len(t, call(t, "GET", "/admin/recruitment/applications?q="+email[:8]+"&vacancy="+id, h, nil).List(), 1)
}

func TestApplicationPaginationAndPublicCursor(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	for i := 0; i < 3; i++ {
		applyOK(t, h, v)
	}
	first := call(t, "GET", "/admin/recruitment/applications?vacancy="+v+"&limit=2", h, nil)
	require.Len(t, first.List(), 2)
	next := first.JSON()["page"].(map[string]any)["next_cursor"].(string)
	second := call(t, "GET", "/admin/recruitment/applications?vacancy="+v+"&limit=2&cursor="+next, h, nil)
	require.Len(t, second.List(), 1)
	require.Nil(t, second.JSON()["page"].(map[string]any)["next_cursor"])
	// the public list pages too and its cursor is validated
	pub := callRaw(t, "GET", "/public/cray/vacancies?limit=1")
	require.Equal(t, 200, pub.Status)
	pc, _ := pub.JSON()["page"].(map[string]any)["next_cursor"].(string)
	require.NotEmpty(t, pc)
	require.Equal(t, 200, callRaw(t, "GET", "/public/cray/vacancies?limit=1&cursor="+pc).Status)
	require.Equal(t, 422, callRaw(t, "GET", "/public/cray/vacancies?cursor=nope").Status)
	require.Equal(t, 404, callRaw(t, "GET", "/public/cray/vacancies/not-a-uuid").Status)
}

func TestStagesInUse(t *testing.T) {
	a := tok(t, "acme", acmeHR)
	mk := func(k, kind string) map[string]any { return map[string]any{"key": k, "name": k, "kind": kind} }
	base := []any{mk("applied", "initial"), mk("screening", "active"), mk("interview", "active"), mk("offer", "offer"), mk("hired", "hired"), mk("rejected", "rejected")}
	// add a custom stage, then remove it again
	withExtra := append([]any{}, base[:2]...)
	withExtra = append(withExtra, mk("assessment", "active"))
	withExtra = append(withExtra, base[2:]...)
	r := call(t, "PATCH", "/admin/recruitment/stages", a, map[string]any{"stages": withExtra})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Len(t, r.Data()["stages"], 7)
	require.Equal(t, 200, call(t, "PATCH", "/admin/recruitment/stages", a, map[string]any{"stages": base}).Status)
	// a stage that holds applications cannot be removed, switched off or change kind
	var key string
	inTenant(t, "acme", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		require.NoError(t, db.QueryRowContext(c, `SELECT stage_key FROM applications WHERE stage_key NOT IN ('applied','rejected') LIMIT 1`).Scan(&key))
	})
	var without []any
	for _, s := range base {
		if s.(map[string]any)["key"] != key {
			without = append(without, s)
		}
	}
	if key == "offer" || key == "hired" {
		t.Skip("seed layout holds the only offer or hired stage")
	}
	require.Equal(t, 409, call(t, "PATCH", "/admin/recruitment/stages", a, map[string]any{"stages": without}).Status)
	off := append([]any{}, base...)
	for i, s := range off {
		if s.(map[string]any)["key"] == key {
			off[i] = map[string]any{"key": key, "name": key, "kind": "active", "active": false}
		}
	}
	require.Equal(t, 409, call(t, "PATCH", "/admin/recruitment/stages", a, map[string]any{"stages": off}).Status)
	kind := append([]any{}, base...)
	for i, s := range kind {
		if s.(map[string]any)["key"] == key {
			kind[i] = map[string]any{"key": key, "name": key, "kind": "offer"}
		}
	}
	require.Equal(t, 409, call(t, "PATCH", "/admin/recruitment/stages", a, map[string]any{"stages": kind}).Status)
}

func TestInterviewPatchValidation(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	r := call(t, "POST", appURL(id, "interviews"), h, map[string]any{"starts_at": futureISO(72 * 3600e9)})
	iid := r.Data()["id"].(string)
	p := call(t, "PATCH", appURL(id, "interviews", iid), h, map[string]any{"starts_at": futureISO(96 * 3600e9), "type": "onsite", "panel": "A, B"})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, "onsite", p.Data()["type"])
	require.Equal(t, 200, call(t, "PATCH", appURL(id, "interviews", iid), h, map[string]any{}).Status)
	for name, b := range map[string]map[string]any{"bad time": {"starts_at": "soon"}, "bad status": {"status": "paused"}, "bad type": {"type": "x"}, "bad duration": {"duration_min": 1}} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 422, call(t, "PATCH", appURL(id, "interviews", iid), h, b).Status)
		})
	}
	c := call(t, "PATCH", appURL(id, "interviews", iid), h, map[string]any{"status": "cancelled"})
	require.Equal(t, 200, c.Status)
	require.Equal(t, "cancelled", c.Data()["status"])
	// a scorecard can reference an interview of its own application only
	sc := call(t, "POST", appURL(id, "scorecards"), h, map[string]any{"recommendation": "yes", "interview_id": iid, "ratings": []any{map[string]any{"criterion": "A", "score": 3}}})
	require.Equal(t, 201, sc.Status, string(sc.Body))
	require.Equal(t, iid, sc.Data()["interview_id"])
}

// Rebuild a tenant's recruitment data from scratch to exercise the seeder end to end.
func TestSeedRebuildsFromScratch(t *testing.T) {
	tok(t, "acme", acmeHR)
	inTenant(t, "acme", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		for _, tbl := range []string{"offers", "scorecards", "interviews", "application_notes", "application_stage_history", "applications", "candidates", "vacancies"} {
			_, err := db.ExecContext(c, "DELETE FROM "+tbl)
			require.NoError(t, err, tbl)
		}
	})
	require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM vacancies`))
	require.NoError(t, core.RunSeed(context.Background()))
	require.Equal(t, 4, count(t, "acme", `SELECT count(*) FROM vacancies`))
	require.Equal(t, 12, count(t, "acme", `SELECT count(*) FROM applications`))
	require.Equal(t, 1, count(t, "acme", `SELECT count(*) FROM applications WHERE stage_key='hired'`))
	require.Equal(t, 1, count(t, "acme", `SELECT count(*) FROM offers WHERE status='sent'`))
	// the rebuilt tenant works through the API
	a := tok(t, "acme", acmeHR)
	require.Len(t, call(t, "GET", "/admin/recruitment/applications?limit=100", a, nil).List(), 12)
}

func TestStartJobsRunsAndStops(t *testing.T) {
	tok(t, "cray", hr)
	ctx, cancel := context.WithCancel(context.Background())
	recruitment.StartJobs(ctx)
	time.Sleep(1500 * time.Millisecond)
	cancel()
}
