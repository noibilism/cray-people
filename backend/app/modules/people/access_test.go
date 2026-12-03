package people_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

const zeroID = "00000000-0000-0000-0000-000000000001"

func TestUnauthenticatedAndForbidden(t *testing.T) {
	emp, hr := empTok(t), hrTok(t)
	_ = hr
	eps := []struct{ m, p string }{
		{"GET", "/me/profile"}, {"PATCH", "/me/profile"}, {"GET", "/me/documents"}, {"POST", "/me/documents"},
		{"GET", "/me/bank"}, {"GET", "/me/change-requests"}, {"POST", "/me/change-requests"},
		{"GET", "/directory"}, {"GET", "/directory/" + zeroID}, {"GET", "/org-chart"}, {"GET", "/team"},
		{"GET", "/team/" + zeroID + "/summary"},
		{"GET", "/admin/people"}, {"GET", "/admin/people/" + zeroID}, {"POST", "/admin/people"}, {"PATCH", "/admin/people/" + zeroID},
		{"POST", "/admin/people/import"}, {"GET", "/admin/people/export"}, {"POST", "/admin/people/" + zeroID + "/reveal"},
		{"POST", "/admin/people/" + zeroID + "/terminate"}, {"GET", "/admin/change-requests"},
		{"POST", "/admin/change-requests/" + zeroID + "/approve"}, {"GET", "/admin/people/views"},
	}
	for _, e := range eps {
		r := testkit.Do(t, testkit.Req{Method: e.m, Path: e.p, Body: map[string]any{}})
		require.Equal(t, 401, r.Status, e.m+" "+e.p)
	}
	// an ordinary employee holds none of the admin permissions
	for _, e := range eps {
		if !strings.HasPrefix(e.p, "/admin") {
			continue
		}
		r := testkit.Do(t, testkit.Req{Method: e.m, Path: e.p, Token: emp, Body: map[string]any{}})
		require.Equal(t, 403, r.Status, e.m+" "+e.p+" "+string(r.Body))
	}
	// the team area needs the manager grant
	require.Equal(t, 403, get(t, emp, "/team").Status)
}

func TestOtherAdminRolesAreNotPeopleAdmins(t *testing.T) {
	for _, email := range []string{"ngozi.amadi@cray.test", "chidi.eze@cray.test"} {
		tok := testkit.Demo(t, "cray", email).Access
		require.Equal(t, 403, get(t, tok, "/admin/people?limit=1").Status, email)
		require.Equal(t, 403, send(t, "POST", tok, "/admin/people", map[string]any{"first_name": "A", "last_name": "B", "email": "x@cray.test"}).Status, email)
		require.Equal(t, 403, send(t, "POST", tok, "/admin/people/"+zeroID+"/reveal", map[string]any{"field": "bank_account", "mfa_code": "123456"}).Status, email)
		require.Equal(t, 403, get(t, tok, "/admin/people/export").Status, email)
	}
}

func TestCrossTenantIsolation(t *testing.T) {
	hr, acme := hrTok(t), acmeTok(t)
	p := findPerson(t, "tunde.bello")
	id := str(p, "id")
	for _, path := range []string{"/admin/people/" + id, "/admin/people/" + id + "/history", "/directory/" + id} {
		require.Equal(t, 404, get(t, acme, path).Status, path)
	}
	require.Equal(t, 404, send(t, "PATCH", acme, "/admin/people/"+id, map[string]any{"job_title": "Hacker"}).Status)
	require.Equal(t, 404, send(t, "POST", acme, "/admin/people/"+id+"/terminate", map[string]any{"last_day": "2027-01-01", "reason": "other"}).Status)
	// the acme list never contains cray people
	l := get(t, acme, "/admin/people?limit=100")
	require.Equal(t, 200, l.Status)
	require.NotContains(t, string(l.Body), "@cray.test")
	// every row is an acme row (headcount varies with other seeds and tests, so no absolute count)
	require.GreaterOrEqual(t, len(l.List()), 12)
	for _, x := range l.List() {
		require.True(t, strings.HasSuffix(str(x.(map[string]any), "email"), "@acme.test"), "non-acme row in acme list: %v", x)
	}
	crayIDs := map[string]bool{}
	for _, x := range get(t, hr, "/directory?limit=100").List() {
		crayIDs[str(x.(map[string]any), "id")] = true
	}
	for _, x := range l.List() {
		require.False(t, crayIDs[str(x.(map[string]any), "id")], "cray employee leaked into acme list")
	}
	// a cray change request id is invisible to acme
	crs := get(t, hr, "/admin/change-requests?status=pending")
	cid := str(crs.List()[0].(map[string]any), "id")
	require.Equal(t, 404, send(t, "POST", acme, "/admin/change-requests/"+cid+"/approve", nil).Status)
}

func TestIDORWithinTenant(t *testing.T) {
	emp := empTok(t)
	other := findPerson(t, "amina.okafor")
	// admin surface is closed to employees, the directory exposes public fields only
	require.Equal(t, 403, get(t, emp, "/admin/people/"+str(other, "id")).Status)
	d := get(t, emp, "/directory/"+str(other, "id"))
	require.Equal(t, 200, d.Status)
	for _, k := range []string{"date_of_birth", "national_id", "salary", "address", "bank", "personal_email", "emergency_contact_name"} {
		require.NotContains(t, string(d.Body), k)
	}
	// documents of another person are never reachable through /me
	adminDocs := get(t, hrTok(t), "/admin/people/"+str(other, "id"))
	require.Equal(t, 200, adminDocs.Status)
	docs := adminDocs.Data()["documents"].([]any)
	require.NotEmpty(t, docs)
	did := str(docs[0].(map[string]any), "id")
	require.Equal(t, 404, get(t, emp, "/me/documents/"+did+"/download").Status)
	require.Equal(t, 404, send(t, "DELETE", emp, "/me/documents/"+did, nil).Status)
	// a manager cannot read the summary of someone who is not a direct report
	require.Equal(t, 404, get(t, mgrTok(t), "/team/"+str(other, "id")+"/summary").Status)
	// nor cancel somebody else's change request
	crs := get(t, hrTok(t), "/admin/change-requests?status=pending")
	cid := str(crs.List()[0].(map[string]any), "id")
	require.Equal(t, 404, send(t, "POST", emp, "/me/change-requests/"+cid+"/cancel", nil).Status)
	// malformed ids are not found rather than server errors
	require.Equal(t, 404, get(t, hrTok(t), "/admin/people/not-a-uuid").Status)
}
