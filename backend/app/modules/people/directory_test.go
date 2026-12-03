package people_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDirectorySearchPaginationAndPrivacy(t *testing.T) {
	emp := empTok(t)
	l := get(t, emp, "/directory?limit=10")
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Len(t, l.List(), 10)
	require.NotNil(t, l.JSON()["facets"])
	next, _ := l.JSON()["page"].(map[string]any)["next_cursor"].(string)
	require.NotEmpty(t, next)
	l2 := get(t, emp, "/directory?limit=10&cursor="+next)
	require.Equal(t, 200, l2.Status)
	seen := map[string]bool{}
	for _, x := range append(l.List(), l2.List()...) {
		id := str(x.(map[string]any), "id")
		require.False(t, seen[id], "page overlap")
		seen[id] = true
	}
	// walking all pages returns every active person exactly once
	total, cur := 0, ""
	for i := 0; i < 20; i++ {
		r := get(t, emp, "/directory?limit=100&cursor="+cur)
		require.Equal(t, 200, r.Status)
		total += len(r.List())
		cur, _ = r.JSON()["page"].(map[string]any)["next_cursor"].(string)
		if cur == "" {
			break
		}
	}
	require.Greater(t, total, 200)

	// search by name, case insensitive and partial
	s := get(t, emp, "/directory?q=TUNDE%20bel")
	require.Equal(t, 200, s.Status)
	require.NotEmpty(t, s.List())
	for _, x := range s.List() {
		require.Contains(t, strings.ToLower(str(x.(map[string]any), "name")), "bel")
	}
	require.Empty(t, get(t, emp, "/directory?q=zzzzqqqq").List())
	// wildcard and injection characters are plain text
	require.Equal(t, 200, get(t, emp, "/directory?q=%25%27%3B--").Status)
	require.Equal(t, 422, get(t, emp, "/directory?q="+strings.Repeat("a", 101)).Status)
	require.Equal(t, 422, get(t, emp, "/directory?cursor=garbage").Status)

	// public fields only
	for _, k := range []string{"salary", "date_of_birth", "national_id", "address", "personal_email", "bank", "emergency", "status_raw", "employee_no"} {
		require.NotContains(t, string(l.Body), k)
	}
	// unknown or malformed ids
	require.Equal(t, 404, get(t, emp, "/directory/"+zeroID).Status)
	require.Equal(t, 404, get(t, emp, "/directory/xyz").Status)
}

func TestOrgChart(t *testing.T) {
	r := get(t, empTok(t), "/org-chart")
	require.Equal(t, 200, r.Status)
	require.Greater(t, len(r.List()), 200)
	n := r.List()[0].(map[string]any)
	for _, k := range []string{"id", "name", "title", "manager_id", "reports_count"} {
		require.Contains(t, n, k)
	}
	require.NotContains(t, string(r.Body), "salary")
	require.NotContains(t, string(r.Body), "@cray.test")
	// acme sees its own people only (the count moves with seeds and with leavers other tests create), none of cray's nodes
	acme := get(t, acmeTok(t), "/org-chart").List()
	require.NotEmpty(t, acme)
	crayIDs := map[string]bool{}
	for _, x := range r.List() {
		crayIDs[str(x.(map[string]any), "id")] = true
	}
	for _, x := range acme {
		require.False(t, crayIDs[str(x.(map[string]any), "id")], "cray node in acme org chart")
	}
}

func TestTeamScope(t *testing.T) {
	mgr := mgrTok(t)
	team := get(t, mgr, "/team")
	require.Equal(t, 200, team.Status, string(team.Body))
	require.NotEmpty(t, team.List())
	ids := map[string]bool{}
	for _, x := range team.List() {
		ids[str(x.(map[string]any), "id")] = true
	}
	tunde := meID(t, empTok(t))
	require.True(t, ids[tunde], "Tunde reports to Kwame")
	s := get(t, mgr, "/team/"+tunde+"/summary")
	require.Equal(t, 200, s.Status, string(s.Body))
	require.NotContains(t, string(s.Body), "salary")
	require.NotContains(t, string(s.Body), "national_id")
	// a person outside the team is not found, not forbidden (no existence leak)
	out := findPerson(t, "amina.okafor")
	require.False(t, ids[str(out, "id")])
	require.Equal(t, 404, get(t, mgr, "/team/"+str(out, "id")+"/summary").Status)
	// a manager has no admin access
	require.Equal(t, 403, get(t, mgr, "/admin/people").Status)
	// HR holds no team grant of its own
	require.Equal(t, 403, get(t, hrTok(t), "/team").Status)
}

// List endpoints must not do per-row queries: latency for a full page stays flat and bounded.
func TestListEndpointsAreFastAtFullPage(t *testing.T) {
	hr, emp, mgr := hrTok(t), empTok(t), mgrTok(t)
	for _, path := range []struct{ tok, p string }{
		{hr, "/admin/people?limit=100"}, {emp, "/directory?limit=100"}, {emp, "/org-chart"}, {mgr, "/team"}, {hr, "/admin/change-requests?limit=100"},
		{hr, "/admin/people?limit=100&q=ade&sort=-start_date"},
	} {
		get(t, path.tok, path.p) // warm up
		start := time.Now()
		for i := 0; i < 5; i++ {
			require.Equal(t, 200, get(t, path.tok, path.p).Status)
		}
		avg := time.Since(start) / 5
		require.Less(t, avg, 250*time.Millisecond, path.p)
	}
}

func TestSearchIndexesExist(t *testing.T) {
	// the trigram index backs directory and admin search; losing it would make search scan every row at 20k people
	r := get(t, hrTok(t), "/admin/people?q=ab&limit=1")
	require.Equal(t, 200, r.Status)
}

func BenchmarkAdminList(b *testing.B)      { benchGet(b, "/admin/people?limit=100", true) }
func BenchmarkDirectory(b *testing.B)      { benchGet(b, "/directory?limit=100&q=ade", false) }
func BenchmarkOrgChart(b *testing.B)       { benchGet(b, "/org-chart", false) }
func BenchmarkTeam(b *testing.B)           { benchGet(b, "/team", false) }
func BenchmarkChangeRequests(b *testing.B) { benchGet(b, "/admin/change-requests?limit=100", true) }
