package recruitment_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/files"
	"crayhr/app/modules/recruitment"
)

func stageCounts(t *testing.T, r interface{ Data() map[string]any }) []int {
	t.Helper()
	var out []int
	for _, s := range r.Data()["stages"].([]any) {
		out = append(out, int(s.(map[string]any)["count"].(float64)))
	}
	return out
}

// seededVacancies pages through the vacancies that the recruitment seed created (tests name theirs "T-...").
func seededVacancies(t *testing.T, h, query string) []map[string]any {
	t.Helper()
	var out []map[string]any
	cursor := ""
	for {
		l := call(t, "GET", "/admin/recruitment/vacancies?limit=100"+query+cursor, h, nil)
		require.Equal(t, 200, l.Status)
		for _, it := range l.List() {
			m := it.(map[string]any)
			// the reports seed adds closed history vacancies posted over 100 days ago; they are not part of the recruitment brief
			if ps, _ := m["posted_at"].(string); ps != "" {
				if pt, err := time.Parse(time.RFC3339, ps); err == nil && pt.Before(time.Now().AddDate(0, 0, -100)) {
					continue
				}
			}
			if !strings.HasPrefix(m["title"].(string), "T-") {
				out = append(out, m)
			}
		}
		next, _ := l.JSON()["page"].(map[string]any)["next_cursor"].(string)
		if next == "" {
			return out
		}
		cursor = "&cursor=" + next
	}
}

func TestSeededFunnelMatchesBrief(t *testing.T) {
	h := tok(t, "cray", hr)
	all := seededVacancies(t, h, "")
	require.Len(t, all, 18, "14 open, 3 closed and 1 draft seeded vacancies")
	require.Len(t, seededVacancies(t, h, "&status=open"), 14)
	sum := []int{0, 0, 0, 0, 0}
	var tth float64
	for _, v := range all {
		f := call(t, "GET", "/admin/recruitment/funnel?days=90&vacancy="+v["id"].(string), h, nil)
		require.Equal(t, 200, f.Status, string(f.Body))
		for i, c := range stageCounts(t, f) {
			sum[i] += c
		}
		if x, ok := f.Data()["time_to_hire_days"].(float64); ok {
			tth = x
		}
	}
	require.Equal(t, []int{214, 96, 41, 12, 9}, sum)
	require.Greater(t, tth, 0.0)
}

func TestFunnelMath(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	var ids []string
	for i := 0; i < 5; i++ {
		id, _ := applyOK(t, h, v)
		ids = append(ids, id)
	}
	move(t, h, ids[0], "screening")
	move(t, h, ids[1], "screening")
	move(t, h, ids[2], "screening")
	move(t, h, ids[1], "interview")
	move(t, h, ids[2], "interview")
	move(t, h, ids[2], "rejected") // reached interview, then rejected: still counts as reached
	move(t, h, ids[3], "rejected") // rejected straight from applied
	move(t, h, ids[1], "offer")
	f := call(t, "GET", "/admin/recruitment/funnel?vacancy="+v, h, nil)
	require.Equal(t, 200, f.Status, string(f.Body))
	require.Equal(t, []int{5, 3, 2, 1, 0}, stageCounts(t, f))
	require.EqualValues(t, 3, f.Data()["active_candidates"]) // ids 0, 1, 4
	require.EqualValues(t, 45, f.Data()["target_days"])
	require.EqualValues(t, 0, f.Data()["offers_out"])
	require.Nil(t, f.Data()["offer_acceptance_pct"])

	require.Equal(t, 201, call(t, "POST", appURL(ids[1], "offer"), h, offerBody(nil)).Status)
	f = call(t, "GET", "/admin/recruitment/funnel?vacancy="+v, h, nil)
	require.EqualValues(t, 1, f.Data()["offers_out"])
	call(t, "POST", appURL(ids[1], "offer/accept"), h, nil)
	hr0 := call(t, "POST", appURL(ids[1], "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"})
	require.Equal(t, 200, hr0.Status, string(hr0.Body))
	f = call(t, "GET", "/admin/recruitment/funnel?vacancy="+v, h, nil)
	require.Equal(t, []int{5, 3, 2, 1, 1}, stageCounts(t, f))
	require.EqualValues(t, 100, f.Data()["offer_acceptance_pct"])
	require.NotNil(t, f.Data()["time_to_hire_days"])
	require.NotNil(t, f.Data()["slowest_stage"])

	// a window that excludes everything is empty, bad input is refused
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/funnel?days=0", h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/funnel?days=9999", h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/funnel?days=abc", h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/funnel?vacancy=zzz", h, nil).Status)
	other := tok(t, "acme", acmeHR)
	af := call(t, "GET", "/admin/recruitment/funnel?vacancy="+v, other, nil)
	require.Equal(t, []int{0, 0, 0, 0, 0}, stageCounts(t, af), "another tenant sees nothing of this vacancy")
}

func TestCumulativeFunnelUnit(t *testing.T) {
	stages := []recruitment.Stage{{Key: "a", Name: "A", Position: 10}, {Key: "b", Name: "B", Position: 20}, {Key: "c", Name: "C", Position: 30}}
	got := recruitment.Cumulative(stages, map[int]int{-1: 2, 10: 3, 20: 4, 30: 1}, 10)
	require.Equal(t, []int{10, 5, 1}, got)
	require.Equal(t, []int{0, 0, 0}, recruitment.Cumulative(stages, map[int]int{}, 0))
}

func TestCompare(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	k := tok(t, "cray", "kwame.mensah@cray.test")
	_ = k
	o := tok(t, "cray", "owner@cray.test")
	v := newVacancy(t, h, true, nil)
	a, _ := applyOK(t, h, v)
	b, _ := applyOK(t, h, v)
	c, _ := applyOK(t, h, v)
	card := func(tokn, id, rec string, s1, s2 int) {
		r := call(t, "POST", appURL(id, "scorecards"), tokn, map[string]any{"recommendation": rec, "ratings": []any{
			map[string]any{"criterion": "Technical skill", "score": s1}, map[string]any{"criterion": "Communication", "score": s2}}})
		require.Equal(t, 201, r.Status, string(r.Body))
	}
	card(h, a, "strong_yes", 5, 4)
	card(o, a, "yes", 3, 4)
	card(h, b, "no", 2, 3)
	r := call(t, "GET", "/admin/recruitment/compare?ids="+a+","+b+","+c, h, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	rows := r.List()
	require.Len(t, rows, 3)
	first := rows[0].(map[string]any)
	require.Equal(t, a, first["id"])
	require.EqualValues(t, 2, first["scorecards"])
	require.Equal(t, "Ada Lovelace", first["name"])
	ratings := first["ratings"].([]any)
	require.Len(t, ratings, 2)
	require.Equal(t, "Communication", ratings[0].(map[string]any)["criterion"])
	require.EqualValues(t, 4, ratings[0].(map[string]any)["score"])
	require.EqualValues(t, 4, ratings[1].(map[string]any)["score"])
	require.Equal(t, "strong_yes", first["recommendation"]) // strong_yes (4) and yes (3) average 3.5, rounded up
	require.Nil(t, rows[2].(map[string]any)["recommendation"])
	require.Empty(t, rows[2].(map[string]any)["ratings"])

	for name, q := range map[string]string{"one id": a, "five ids": a + "," + b + "," + c + "," + a + "x," + b + "z", "bad id": a + ",nope", "empty": "", "duplicates only": a + "," + a} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 422, call(t, "GET", "/admin/recruitment/compare?ids="+q, h, nil).Status)
		})
	}
	require.Equal(t, 404, call(t, "GET", "/admin/recruitment/compare?ids="+a+","+uuid.NewString(), h, nil).Status)
}

func TestAnonymiseCandidate(t *testing.T) {
	store := memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, email := applyOK(t, h, v)
	call(t, "POST", appURL(id, "notes"), h, map[string]any{"body": "Personal detail: lives at 12 Example Street"})
	d := call(t, "GET", appURL(id), h, nil).Data()
	cand := d["candidate_id"].(string)
	require.Len(t, store.Keys(), 1)

	// open applications block anonymisation
	r := call(t, "POST", "/admin/recruitment/candidates/"+cand+"/anonymise", h, nil)
	require.Equal(t, 409, r.Status, string(r.Body))
	require.Equal(t, 200, call(t, "POST", appURL(id, "move"), h, map[string]any{"stage": "rejected", "reason": "No fit"}).Status)

	r = call(t, "POST", "/admin/recruitment/candidates/"+cand+"/anonymise", h, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	d = call(t, "GET", appURL(id), h, nil).Data()
	require.Equal(t, true, d["anonymised"])
	require.Equal(t, "Anonymised", d["first_name"])
	require.NotContains(t, d["email"], email)
	require.Empty(t, d["phone"])
	require.Empty(t, d["notes"])
	require.Nil(t, d["cv_url"])
	require.Empty(t, store.Keys(), "the CV file is deleted")
	require.Equal(t, 404, call(t, "GET", appURL(id, "cv"), h, nil).Status)
	require.Len(t, d["history"], 2, "stage history is kept for reporting")
	// idempotent, and no new scorecards or interviews for anonymised people
	require.Equal(t, 200, call(t, "POST", "/admin/recruitment/candidates/"+cand+"/anonymise", h, nil).Status)
	require.Equal(t, 409, call(t, "POST", appURL(id, "interviews"), h, map[string]any{"starts_at": futureISO(48 * time.Hour)}).Status)
	require.Equal(t, 409, call(t, "POST", "/admin/recruitment/candidates/"+cand+"/retention", h, map[string]any{"retention_until": time.Now().AddDate(0, 1, 0).Format("2006-01-02")}).Status)
	// the same email can apply again as a brand new candidate
	again := apply(t, "cray", v, applyFields(email), "", cvPart())
	require.Equal(t, 201, again.Status)
	require.Len(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil).List(), 2)

	// other tenants and unknown ids
	a := tok(t, "acme", acmeHR)
	require.Equal(t, 404, call(t, "POST", "/admin/recruitment/candidates/"+cand+"/anonymise", a, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/recruitment/candidates/"+uuid.NewString()+"/anonymise", h, nil).Status)
}

func TestRetentionDates(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	cand := call(t, "GET", appURL(id), h, nil).Data()["candidate_id"].(string)
	until := time.Now().AddDate(0, 6, 0).Format("2006-01-02")
	r := call(t, "POST", "/admin/recruitment/candidates/"+cand+"/retention", h, map[string]any{"retention_until": until})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM candidates WHERE id=$1 AND retention_until=$2`, cand, until))
	for name, b := range map[string]map[string]any{
		"past":    {"retention_until": "2020-01-01"},
		"far":     {"retention_until": time.Now().AddDate(30, 0, 0).Format("2006-01-02")},
		"garbage": {"retention_until": "never"},
		"missing": {},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 422, call(t, "POST", "/admin/recruitment/candidates/"+cand+"/retention", h, b).Status)
		})
	}
}

func TestRetentionJobAnonymisesExpired(t *testing.T) {
	store := memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	old, _ := applyOK(t, h, v)
	keep, _ := applyOK(t, h, v)
	busy, _ := applyOK(t, h, v)
	move(t, h, old, "rejected")
	move(t, h, keep, "rejected")
	oldCand := call(t, "GET", appURL(old), h, nil).Data()["candidate_id"].(string)
	busyCand := call(t, "GET", appURL(busy), h, nil).Data()["candidate_id"].(string)
	inTenant(t, "cray", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		_, err := db.ExecContext(c, `UPDATE candidates SET retention_until = current_date - 1 WHERE id = ANY($1::uuid[])`, "{"+oldCand+","+busyCand+"}")
		require.NoError(t, err)
	})
	// the manual trigger needs a tenant wide recruiter
	run := call(t, "POST", "/admin/recruitment/retention/run", h, nil)
	require.Equal(t, 200, run.Status, string(run.Body))
	require.GreaterOrEqual(t, int(run.Data()["candidates_anonymised"].(float64)), 1)
	require.Equal(t, true, call(t, "GET", appURL(old), h, nil).Data()["anonymised"])
	require.Equal(t, false, call(t, "GET", appURL(keep), h, nil).Data()["anonymised"], "retention not yet reached")
	require.Equal(t, false, call(t, "GET", appURL(busy), h, nil).Data()["anonymised"], "open applications are never expired")
	require.Len(t, store.Keys(), 2)
	// running again does nothing more for these
	var tenant uuid.UUID
	inTenant(t, "cray", func(c context.Context, db core.DBTX, tid uuid.UUID) { tenant = tid })
	offers, anon, err := recruitment.RunTenantJobs(context.Background(), tenant)
	require.NoError(t, err)
	require.GreaterOrEqual(t, offers, int64(0))
	require.GreaterOrEqual(t, anon, 0)
	require.Equal(t, false, call(t, "GET", appURL(busy), h, nil).Data()["anonymised"])
}

func TestRetentionDaysEnv(t *testing.T) {
	cases := map[string]int{"": 365, "abc": 365, "10": 365, "30": 30, "730": 730, "99999": 3650}
	for in, want := range cases {
		t.Setenv("RECRUITMENT_RETENTION_DAYS", in)
		require.Equal(t, want, recruitment.RetentionDays(), in)
	}
}

func TestStoredCVsAreTenantScoped(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	var key string
	inTenant(t, "cray", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		require.NoError(t, db.QueryRowContext(c, `SELECT cv_key FROM applications WHERE id=$1`, id).Scan(&key))
		// a key pointing into another tenant's folder is never served
		_, err := db.ExecContext(c, `UPDATE applications SET cv_key=$2 WHERE id=$1`, id, "tenants/"+uuid.NewString()+"/recruitment/x.pdf")
		require.NoError(t, err)
	})
	require.Equal(t, 404, call(t, "GET", appURL(id, "cv"), h, nil).Status)
	_ = files.CV
}
