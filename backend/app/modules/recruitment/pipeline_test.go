package recruitment_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestMoveHistoryAndRules(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)

	r := move(t, h, id, "screening")
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "screening", r.Data()["stage"])
	hist := r.Data()["history"].([]any)
	require.Len(t, hist, 2)
	require.Equal(t, "applied", hist[1].(map[string]any)["from"])
	require.Equal(t, "Amina Okafor", hist[1].(map[string]any)["actor_name"])

	// same stage again is a no-op, no extra history
	require.Equal(t, 200, move(t, h, id, "screening").Status)
	require.Len(t, call(t, "GET", appURL(id), h, nil).Data()["history"], 2)

	// validation: unknown stage, missing stage, unknown field, hired through move
	require.Equal(t, 422, move(t, h, id, "nonsense").Status)
	require.Equal(t, 422, call(t, "POST", appURL(id, "move"), h, map[string]any{}).Status)
	require.Equal(t, 422, call(t, "POST", appURL(id, "move"), h, map[string]any{"stage": "interview", "employee_id": "x"}).Status)
	hired := move(t, h, id, "hired")
	require.Equal(t, 409, hired.Status, string(hired.Body))

	// reject with a reason, reopen clears it
	rej := call(t, "POST", appURL(id, "move"), h, map[string]any{"stage": "rejected", "reason": "Not a fit"})
	require.Equal(t, 200, rej.Status, string(rej.Body))
	require.Equal(t, "Not a fit", rej.Data()["reject_reason"])
	back := move(t, h, id, "interview")
	require.Equal(t, 200, back.Status)
	require.Empty(t, back.Data()["reject_reason"])

	// filters
	l := call(t, "GET", "/admin/recruitment/applications?vacancy="+v+"&stage=interview", h, nil)
	require.Len(t, l.List(), 1)
	require.Empty(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+v+"&stage=screening", h, nil).List())
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/applications?vacancy=bad", h, nil).Status)
	require.Equal(t, 422, call(t, "GET", "/admin/recruitment/applications?stage=BAD!", h, nil).Status)
}

func TestMoveIDORAndTenantIsolation(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	a := tok(t, "acme", acmeHR)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	rating := []any{map[string]any{"criterion": "A", "score": 3}}
	for _, c := range []struct {
		m, p string
		b    any
	}{
		{"GET", appURL(id), nil}, {"POST", appURL(id, "move"), map[string]any{"stage": "screening"}}, {"POST", appURL(id, "notes"), map[string]any{"body": "x"}},
		{"POST", appURL(id, "scorecards"), map[string]any{"recommendation": "yes", "ratings": rating}},
		{"POST", appURL(id, "interviews"), map[string]any{"starts_at": futureISO(48 * 3600e9)}},
		{"POST", appURL(id, "offer"), map[string]any{"salary_minor": 100, "currency": "NGN", "start_date": "2099-01-01", "expires_at": futureISO(48 * 3600e9)}},
		{"POST", appURL(id, "offer/accept"), nil},
		{"POST", appURL(id, "hire"), map[string]any{"start_date": startDate(), "entity": "GPAY"}}, {"GET", appURL(id, "cv"), nil},
	} {
		r := call(t, c.m, c.p, a, c.b)
		require.Equal(t, 404, r.Status, c.m+" "+c.p+" "+string(r.Body))
	}
	require.Equal(t, "applied", call(t, "GET", appURL(id), h, nil).Data()["stage"])
	l := call(t, "GET", "/admin/recruitment/applications?limit=100", a, nil)
	for _, it := range l.List() {
		require.NotEqual(t, id, it.(map[string]any)["id"])
	}
	// compare with a foreign id is a 404 and reveals nothing
	id2, _ := applyOK(t, h, v)
	require.Equal(t, 404, call(t, "GET", "/admin/recruitment/compare?ids="+id+","+id2, a, nil).Status)
}

func TestMoveIdempotencyKey(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	key := "move-" + testkit.Unique()
	do := func() *testkit.Resp {
		return testkit.Do(t, testkit.Req{Method: "POST", Path: appURL(id, "move"), Token: h, Body: map[string]any{"stage": "screening"}, Headers: map[string]string{"Idempotency-Key": key}})
	}
	first, second := do(), do()
	require.Equal(t, 200, first.Status, string(first.Body))
	require.Equal(t, first.Status, second.Status)
	require.Equal(t, string(first.Body), string(second.Body))
	require.Len(t, call(t, "GET", appURL(id), h, nil).Data()["history"], 2)
}

func TestMoveConcurrent(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	stages := []string{"screening", "interview", "screening", "interview", "offer", "screening"}
	var wg sync.WaitGroup
	statuses := make([]int, len(stages))
	for i, s := range stages {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = move(t, h, id, s).Status
		}()
	}
	wg.Wait()
	for _, s := range statuses {
		require.Contains(t, []int{200, 409}, s)
	}
	d := call(t, "GET", appURL(id), h, nil).Data()
	hist := d["history"].([]any)
	// history is a chain: every row starts where the previous one ended
	for i := 1; i < len(hist); i++ {
		require.Equal(t, hist[i-1].(map[string]any)["to"], hist[i].(map[string]any)["from"], fmt.Sprint(hist))
	}
	require.Equal(t, hist[len(hist)-1].(map[string]any)["to"], d["stage"])
}

func TestNotes(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	r := call(t, "POST", appURL(id, "notes"), h, map[string]any{"body": "Strong candidate"})
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, "Amina Okafor", r.Data()["author_name"])
	d := call(t, "GET", appURL(id), h, nil).Data()
	require.Len(t, d["notes"], 1)
	require.Equal(t, 422, call(t, "POST", appURL(id, "notes"), h, map[string]any{"body": "   "}).Status)
	require.Equal(t, 422, call(t, "POST", appURL(id, "notes"), h, map[string]any{}).Status)
	require.Equal(t, 422, call(t, "POST", appURL(id, "notes"), h, map[string]any{"body": "x", "author_name": "Mallory"}).Status)
}

func TestScorecards(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	k := tok(t, "cray", "owner@cray.test")
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	body := map[string]any{"recommendation": "yes", "comment": "Good", "ratings": []any{
		map[string]any{"criterion": "Technical skill", "score": 4}, map[string]any{"criterion": "Communication", "score": 5}}}
	r := call(t, "POST", appURL(id, "scorecards"), h, body)
	require.Equal(t, 201, r.Status, string(r.Body))
	require.EqualValues(t, 4.5, r.Data()["overall"])
	sid := r.Data()["id"].(string)

	// one per interviewer
	dup := call(t, "POST", appURL(id, "scorecards"), h, body)
	require.Equal(t, 409, dup.Status, string(dup.Body))
	// another interviewer can add theirs
	require.Equal(t, 201, call(t, "POST", appURL(id, "scorecards"), k, body).Status)
	// only the author edits
	patch := call(t, "PATCH", appURL(id, "scorecards", sid), h, map[string]any{"recommendation": "strong_yes", "ratings": []any{map[string]any{"criterion": "Technical skill", "score": 5}}})
	require.Equal(t, 200, patch.Status, string(patch.Body))
	require.EqualValues(t, 5, patch.Data()["overall"])
	require.Equal(t, 403, call(t, "PATCH", appURL(id, "scorecards", sid), k, map[string]any{"comment": "mine now"}).Status)
	require.Equal(t, 404, call(t, "PATCH", appURL(id, "scorecards", "00000000-0000-0000-0000-000000000001"), h, map[string]any{"comment": "x"}).Status)

	// score shows on the application and detail
	d := call(t, "GET", appURL(id), h, nil).Data()
	require.Len(t, d["scorecards"], 2)
	require.EqualValues(t, 4.75, d["score"])
}

func TestScorecardValidation(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	rate := func(c string, s int) map[string]any { return map[string]any{"criterion": c, "score": s} }
	cases := map[string]map[string]any{
		"no ratings":        {"recommendation": "yes", "ratings": []any{}},
		"score too high":    {"recommendation": "yes", "ratings": []any{rate("A", 6)}},
		"score zero":        {"recommendation": "yes", "ratings": []any{rate("A", 0)}},
		"bad recommend":     {"recommendation": "maybe", "ratings": []any{rate("A", 3)}},
		"repeat criteria":   {"recommendation": "yes", "ratings": []any{rate("A", 3), rate("a", 4)}},
		"unknown field":     {"recommendation": "yes", "ratings": []any{rate("A", 3)}, "interviewer_id": "x"},
		"foreign interview": {"recommendation": "yes", "ratings": []any{rate("A", 3)}, "interview_id": "00000000-0000-0000-0000-000000000009"},
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 422, call(t, "POST", appURL(id, "scorecards"), h, b).Status)
		})
	}
}

func TestInterviews(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	when := futureISO(48 * 3600e9)
	r := call(t, "POST", appURL(id, "interviews"), h, map[string]any{"starts_at": when, "type": "video", "panel": "Kwame, Amina", "location": "Meet"})
	require.Equal(t, 201, r.Status, string(r.Body))
	iid := r.Data()["id"].(string)
	require.Equal(t, "scheduled", r.Data()["status"])
	d := call(t, "GET", appURL(id), h, nil).Data()
	require.Len(t, d["interviews"], 1)
	require.NotNil(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil).List()[0].(map[string]any)["next_step"])

	for name, b := range map[string]map[string]any{
		"past":        {"starts_at": futureISO(-48 * 3600e9)},
		"bad time":    {"starts_at": "next tuesday"},
		"bad type":    {"starts_at": when, "type": "telepathy"},
		"too far":     {"starts_at": futureISO(24 * 3600e9 * 800)},
		"missing":     {"type": "video"},
		"bad length":  {"starts_at": when, "duration_min": 1},
		"unknown key": {"starts_at": when, "application_id": "x"},
	} {
		t.Run(name, func(t *testing.T) { require.Equal(t, 422, call(t, "POST", appURL(id, "interviews"), h, b).Status) })
	}

	p := call(t, "PATCH", appURL(id, "interviews", iid), h, map[string]any{"location": "Room 3", "duration_min": 60})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, "Room 3", p.Data()["location"])
	done := call(t, "PATCH", appURL(id, "interviews", iid), h, map[string]any{"status": "completed"})
	require.Equal(t, 200, done.Status)
	// a completed interview is final
	require.Equal(t, 409, call(t, "PATCH", appURL(id, "interviews", iid), h, map[string]any{"status": "cancelled"}).Status)
	require.Equal(t, 404, call(t, "PATCH", appURL(id, "interviews", "00000000-0000-0000-0000-000000000009"), h, map[string]any{"status": "cancelled"}).Status)
	// no interviews for rejected candidates
	call(t, "POST", appURL(id, "move"), h, map[string]any{"stage": "rejected"})
	require.Equal(t, 409, call(t, "POST", appURL(id, "interviews"), h, map[string]any{"starts_at": when}).Status)
	// an interview of one application cannot be patched through another
	id2, _ := applyOK(t, h, v)
	require.Equal(t, 404, call(t, "PATCH", appURL(id2, "interviews", iid), h, map[string]any{"location": "x"}).Status)
}
