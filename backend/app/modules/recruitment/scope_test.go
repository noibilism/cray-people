package recruitment_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// scopedRecruiter returns a token for a recruiter limited to one entity of the cray tenant.
func scopedRecruiter(t *testing.T, entityID string) string {
	t.Helper()
	email, pw := testkit.NewUser(t, "cray", "recruiter")
	owner := tok(t, "cray", "owner@cray.test")
	var uid string
	for _, u := range call(t, "GET", "/admin/users?limit=100&q="+email, owner, nil).List() {
		if u.(map[string]any)["email"] == email {
			uid = u.(map[string]any)["id"].(string)
		}
	}
	require.NotEmpty(t, uid)
	r := call(t, "POST", "/admin/users/"+uid+"/roles", owner, map[string]any{"roles": []any{map[string]any{"role": "recruiter", "entity_id": entityID}}})
	require.Equal(t, 200, r.Status, string(r.Body))
	return enrolAndLogin(t, "cray", email, pw)
}

// enrolAndLogin completes the mandatory MFA enrolment of an admin account and returns an access token.
func enrolAndLogin(t *testing.T, tenant, email, pw string) string {
	t.Helper()
	login := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: tenant, Body: map[string]any{"email": email, "password": pw, "token_delivery": "body"}})
	require.Equal(t, 200, login.Status, string(login.Body))
	step := login.Str("mfa_token")
	enrol := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/enroll", Tenant: tenant, Body: map[string]any{"mfa_token": step}})
	require.Equal(t, 200, enrol.Status, string(enrol.Body))
	code, err := core.TOTPCode(enrol.Str("secret"), time.Now())
	require.NoError(t, err)
	ok := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/confirm", Tenant: tenant, Body: map[string]any{"mfa_token": step, "code": code, "token_delivery": "body"}})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	return ok.Str("access_token")
}

func entityIDs(t *testing.T, token string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, e := range call(t, "GET", "/admin/entities?limit=100", token, nil).List() {
		m := e.(map[string]any)
		out[m["code"].(string)] = m["id"].(string)
	}
	return out
}

func TestEntityScopedRecruiter(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	ents := entityIDs(t, h)
	require.Contains(t, ents, "GPAY")
	require.Contains(t, ents, "BLOC")
	s := scopedRecruiter(t, ents["GPAY"])

	mine := newVacancy(t, h, true, map[string]any{"entity_id": ents["GPAY"]})
	theirs := newVacancy(t, h, true, map[string]any{"entity_id": ents["BLOC"]})
	group := newVacancy(t, h, true, nil)
	myApp, _ := applyOK(t, h, mine)
	theirApp, _ := applyOK(t, h, theirs)

	seen := map[string]bool{}
	cursor := ""
	for {
		l := call(t, "GET", "/admin/recruitment/vacancies?limit=100"+cursor, s, nil)
		require.Equal(t, 200, l.Status, string(l.Body))
		for _, it := range l.List() {
			seen[it.(map[string]any)["id"].(string)] = true
		}
		next, _ := l.JSON()["page"].(map[string]any)["next_cursor"].(string)
		if next == "" {
			break
		}
		cursor = "&cursor=" + next
	}
	require.True(t, seen[mine], "own entity vacancy visible")
	require.True(t, seen[group], "group wide vacancy visible")
	require.False(t, seen[theirs], "other entity vacancy hidden")
	require.Equal(t, 404, call(t, "GET", "/admin/recruitment/vacancies/"+theirs, s, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/recruitment/vacancies/"+theirs+"/close", s, nil).Status)
	require.Equal(t, 200, call(t, "GET", "/admin/recruitment/vacancies/"+mine, s, nil).Status)

	require.Equal(t, 200, call(t, "GET", appURL(myApp), s, nil).Status)
	for _, c := range []struct{ m, p string }{{"GET", appURL(theirApp)}, {"GET", appURL(theirApp, "cv")}} {
		require.Equal(t, 404, call(t, c.m, c.p, s, nil).Status, c.p)
	}
	require.Equal(t, 404, move(t, s, theirApp, "screening").Status)
	require.Equal(t, 404, call(t, "GET", "/admin/recruitment/compare?ids="+myApp+","+theirApp, s, nil).Status)
	require.Empty(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+theirs, s, nil).List())
	require.Equal(t, 200, move(t, s, myApp, "screening").Status)

	// creating or moving a vacancy into another entity is refused
	require.Equal(t, 422, call(t, "POST", "/admin/recruitment/vacancies", s, map[string]any{"title": "T-Scoped bad", "entity_id": ents["BLOC"]}).Status)
	require.Equal(t, 201, call(t, "POST", "/admin/recruitment/vacancies", s, map[string]any{"title": "T-Scoped ok", "entity_id": ents["GPAY"]}).Status)
	require.Equal(t, 422, call(t, "PATCH", "/admin/recruitment/vacancies/"+mine, s, map[string]any{"entity_id": ents["BLOC"]}).Status)
	// hiring into an entity outside the scope is refused
	for _, st := range []string{"interview", "offer"} {
		move(t, s, myApp, st)
	}
	require.Equal(t, 422, call(t, "POST", appURL(myApp, "hire"), s, map[string]any{"start_date": startDate(), "entity": ents["BLOC"]}).Status)
	// tenant wide jobs are for tenant wide recruiters only
	require.Equal(t, 403, call(t, "POST", "/admin/recruitment/retention/run", s, nil).Status)
	// the funnel only counts what the recruiter can see
	f := call(t, "GET", "/admin/recruitment/funnel?vacancy="+theirs, s, nil)
	require.Equal(t, []int{0, 0, 0, 0, 0}, stageCounts(t, f))
	cand := call(t, "GET", appURL(theirApp), h, nil).Data()["candidate_id"].(string)
	require.Equal(t, 404, call(t, "POST", "/admin/recruitment/candidates/"+cand+"/anonymise", s, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/recruitment/candidates/"+cand+"/retention", s, map[string]any{"retention_until": startDate()}).Status)
}
