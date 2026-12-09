package career

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestComputeReadiness(t *testing.T) {
	full := signals{Mapped: true, HasNext: true, NextCompetency: true, HasReview: true, GoalsTotal: 4, GoalsAgreed: 4, GoalsDone: 3, GoalsAgreedDone: 3}
	cases := []struct {
		name   string
		mod    func(s *signals)
		state  string
		reason string
	}{
		{"ready at 75 percent", func(s *signals) {}, "ready_to_discuss", "3 of 4 agreed goals done"},
		{"building below 75 percent", func(s *signals) { s.GoalsAgreedDone = 2 }, "building", "2 of 4 agreed goals done"},
		{"building with none done", func(s *signals) { s.GoalsAgreedDone = 0 }, "building", "0 of 4 agreed goals done"},
		{"not mapped", func(s *signals) { s.Mapped = false }, "not_enough_data", "Not mapped"},
		{"no next level", func(s *signals) { s.HasNext = false }, "not_enough_data", "No next level"},
		{"no next competencies", func(s *signals) { s.NextCompetency = false }, "not_enough_data", "No competencies defined for the next level"},
		{"no agreed goals", func(s *signals) { s.GoalsAgreed = 0; s.GoalsAgreedDone = 0 }, "not_enough_data", "No agreed development goals"},
		{"no review", func(s *signals) { s.HasReview = false }, "not_enough_data", "No completed review rating"},
		{"unagreed done goals do not count", func(s *signals) { s.GoalsAgreed = 1; s.GoalsAgreedDone = 0; s.GoalsDone = 4 }, "building", "0 of 1 agreed goals done"},
	}
	for _, c := range cases {
		s := full
		c.mod(&s)
		r := computeReadiness(s)
		require.Equal(t, c.state, r.State, c.name)
		require.NotEmpty(t, r.Reasons, c.name)
		found := false
		for _, x := range r.Reasons {
			if len(x) >= len(c.reason) && x[:len(c.reason)] == c.reason {
				found = true
			}
		}
		require.True(t, found, "%s: %v", c.name, r.Reasons)
	}
	// several gaps are all listed
	r := computeReadiness(signals{})
	require.Equal(t, "not_enough_data", r.State)
	require.GreaterOrEqual(t, len(r.Reasons), 3)
}

func TestFieldChecks(t *testing.T) {
	fe := fieldErrs{}
	require.Equal(t, "ab", fe.text("t", "  ab  ", 2, 5))
	require.Empty(t, fe)
	fe.text("t", " a ", 2, 5)
	require.Contains(t, fe, "t")
	fe = fieldErrs{}
	fe.text("t", "é€é€é€", 1, 5) // counted in characters, not bytes
	require.Contains(t, fe, "t")
	fe = fieldErrs{}
	fe.code("c", "bad code")
	require.Contains(t, fe, "c")
	fe = fieldErrs{}
	fe.code("c", "OK-1.a_b")
	require.Empty(t, fe)
	set, out := fe.optText("d", nil, 5)
	require.False(t, set)
	require.Nil(t, out)
	blank := "  "
	set, out = fe.optText("d", &blank, 5)
	require.True(t, set)
	require.Nil(t, out, "blank clears")
	set, d := fe.optDate("x", ptr("2027-02-30"))
	require.True(t, set)
	require.Nil(t, d)
	require.Contains(t, fe, "x")
}

func ptr(s string) *string { return &s }

func TestPeriodsAndCheckinStatus(t *testing.T) {
	l, s, e := periodOf(time.Date(2026, 11, 30, 23, 59, 0, 0, time.UTC))
	require.Equal(t, "2026-Q4", l)
	require.Equal(t, "2026-10-01", s.Format(dateFmt))
	require.Equal(t, "2026-12-31", e.Format(dateFmt))
	l, s, e = periodOf(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	require.Equal(t, "2027-Q1", l)
	require.Equal(t, "2027-03-31", e.Format(dateFmt))
	require.Equal(t, "2027-01-01", s.Format(dateFmt))
	_, s, e, ok := parsePeriod("2026-Q2")
	require.True(t, ok)
	require.Equal(t, "2026-04-01", s.Format(dateFmt))
	require.Equal(t, "2026-06-30", e.Format(dateFmt))
	for _, bad := range []string{"", "2026-Q0", "2026-Q5", "26-Q1", "2026Q1", "1999-Q1", "2026-q1", "2026-Q1 "} {
		_, _, _, ok := parsePeriod(bad)
		require.False(t, ok, bad)
	}
	require.Equal(t, "open", checkinStatus(false, false))
	require.Equal(t, "waiting_for_manager", checkinStatus(true, false))
	require.Equal(t, "waiting_for_employee", checkinStatus(false, true))
	require.Equal(t, "confirmed", checkinStatus(true, true))
}
