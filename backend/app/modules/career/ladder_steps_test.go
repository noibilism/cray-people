package career_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// /me/career carries the whole ladder across grades: active levels by rank, the person's own level flagged.
func TestMeCareerLadderAcrossGrades(t *testing.T) {
	f := newFixture(t)
	tunde, emp := tundeSetup(t)

	// not mapped: an empty list, never null
	r := must(t, do(t, "GET", "/me/career", emp, nil), 200)
	require.Equal(t, []any{}, r.Data()["ladder"])

	mapEmp(t, f, f.l2, tunde)
	r = must(t, do(t, "GET", "/me/career", emp, nil), 200)
	steps := r.Data()["ladder"].([]any)
	require.NotEmpty(t, steps)
	prev, current, seen := -1, 0, map[string]bool{}
	for _, x := range steps {
		s := x.(map[string]any)
		require.NotEmpty(t, s["title"])
		require.NotEmpty(t, s["grade"])
		rank := int(s["rank"].(float64))
		require.Greater(t, rank, prev, "ordered by rank, lowest first")
		prev = rank
		seen[s["id"].(string)] = true
		if s["current"] == true {
			current++
			require.Equal(t, f.l2, s["id"])
		}
	}
	require.Equal(t, 1, current)
	require.True(t, seen[f.l1] && seen[f.l2] && seen[f.l3], "levels of both grades are on the ladder")
	require.Equal(t, f.l3, r.Data()["next_level"].(map[string]any)["id"])

	// archived levels leave the ladder, except the one the person holds
	sqlExec(t, tenant, `UPDATE career_levels SET active=false WHERE id=$1`, f.l1)
	r = must(t, do(t, "GET", "/me/career", emp, nil), 200)
	ids := map[string]bool{}
	for _, x := range r.Data()["ladder"].([]any) {
		ids[x.(map[string]any)["id"].(string)] = true
	}
	require.False(t, ids[f.l1])
	require.True(t, ids[f.l2])
	sqlExec(t, tenant, `UPDATE career_levels SET active=false WHERE id=$1`, f.l2)
	r = must(t, do(t, "GET", "/me/career", emp, nil), 200)
	cur := 0
	for _, x := range r.Data()["ladder"].([]any) {
		if x.(map[string]any)["current"] == true {
			cur++
		}
	}
	require.Equal(t, 1, cur, "an archived level that is still held stays on the ladder")
	require.NotContains(t, string(r.Body), "readiness", "the employee never gets readiness")
}

// The manager's list says where each report's current quarter check-in stands, so the page needs no request per report.
func TestTeamListCheckinStatus(t *testing.T) {
	f := newFixture(t)
	tunde, emp := tundeSetup(t)
	mgr := tok(t, tenant, mgrEmail)
	status := func() any {
		row := teamRow(t, must(t, do(t, "GET", "/team/career?limit=100", mgr, nil), 200), tunde)
		require.NotNil(t, row)
		_, has := row["checkin_status"]
		require.True(t, has, "the key is always present")
		return row["checkin_status"]
	}
	mapEmp(t, f, f.l1, tunde)
	require.Nil(t, status(), "no plan")

	must(t, do(t, "POST", "/me/career/plan", emp, map[string]any{"status": "draft"}), 201)
	require.Nil(t, status(), "a draft plan has no check-in")

	must(t, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "active"}), 200)
	require.Equal(t, "open", status())

	cur := listRows(t, must(t, do(t, "GET", "/me/career/checkins", emp, nil), 200))[0]["period"].(string)
	must(t, do(t, "POST", "/me/career/plan/checkins/"+cur+"/confirm", emp, nil), 200)
	require.Equal(t, "waiting_for_manager", status())
	must(t, do(t, "POST", "/team/career/"+tunde+"/plan/checkins/"+cur+"/confirm", mgr, nil), 200)
	require.Equal(t, "confirmed", status())

	// a completed plan has no live check-in
	must(t, do(t, "PATCH", "/me/career/plan", emp, map[string]any{"status": "completed"}), 200)
	require.Nil(t, status())
}
