package performance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBucket(t *testing.T) {
	for _, c := range []struct {
		r, scale int
		want     string
	}{
		{5, 5, BucketExceeds}, {4, 5, BucketExceeds}, {3, 5, BucketMeets}, {2, 5, BucketNeedsImprovement}, {1, 5, BucketNeedsImprovement},
		{3, 3, BucketExceeds}, {2, 3, BucketMeets}, {1, 3, BucketNeedsImprovement},
		{8, 10, BucketExceeds}, {7, 10, BucketMeets}, {5, 10, BucketMeets}, {4, 10, BucketNeedsImprovement},
		{4, 4, BucketExceeds}, {1, 4, BucketNeedsImprovement}, {2, 4, BucketMeets},
		{4, 0, BucketExceeds}, // invalid scale falls back to 5
	} {
		require.Equal(t, c.want, Bucket(c.r, c.scale), "rating %d on %d", c.r, c.scale)
	}
}

func TestBucketRating(t *testing.T) {
	// keeps a rating that already sits in the bucket
	r, ok := BucketRating(BucketExceeds, 5, 5)
	require.True(t, ok)
	require.Equal(t, 5, r)
	r, _ = BucketRating(BucketExceeds, 5, 3)
	require.Equal(t, 4, r)
	r, _ = BucketRating(BucketMeets, 5, 0)
	require.Equal(t, 3, r)
	r, _ = BucketRating(BucketNeedsImprovement, 5, 4)
	require.Equal(t, 2, r)
	r, _ = BucketRating(BucketNeedsImprovement, 3, 0)
	require.Equal(t, 1, r)
	_, ok = BucketRating("nonsense", 5, 3)
	require.False(t, ok)
	// every produced rating lands in the bucket asked for, on every scale
	for scale := 3; scale <= 10; scale++ {
		for _, k := range []string{BucketExceeds, BucketMeets, BucketNeedsImprovement} {
			r, ok := BucketRating(k, scale, 0)
			require.True(t, ok)
			require.Equal(t, k, Bucket(r, scale), "scale %d bucket %s rating %d", scale, k, r)
			require.True(t, r >= 1 && r <= scale)
		}
	}
}

func TestCycleStateMachine(t *testing.T) {
	require.True(t, CanOpen("draft"))
	require.False(t, CanOpen("open"))
	require.False(t, CanOpen("closed"))
	require.True(t, CanClose("open"))
	require.False(t, CanClose("draft"))
	require.False(t, CanClose("closed"))
	for _, c := range []struct {
		from, to string
		ok       bool
	}{
		{"self", "manager", true}, {"self", "calibration", true}, {"manager", "calibration", true},
		{"manager", "self", false}, {"calibration", "manager", false}, {"self", "self", false}, {"self", "bogus", false}, {"bogus", "manager", false},
	} {
		require.Equal(t, c.ok, CanAdvancePhase(c.from, c.to), "%s to %s", c.from, c.to)
	}
	require.True(t, SelfReviewOpen("open", "self"))
	require.True(t, SelfReviewOpen("open", "manager"))
	require.False(t, SelfReviewOpen("open", "calibration"))
	require.False(t, SelfReviewOpen("closed", "self"))
	require.False(t, SelfReviewOpen("draft", "self"))
	require.True(t, ManagerReviewOpen("open", "manager"))
	require.False(t, ManagerReviewOpen("open", "self"))
	require.False(t, ManagerReviewOpen("closed", "manager"))
	require.True(t, CalibrationOpen("open", "manager"))
	require.True(t, CalibrationOpen("open", "calibration"))
	require.False(t, CalibrationOpen("open", "self"))
	require.False(t, CalibrationOpen("closed", "calibration"))
}

func TestReviewStatusRules(t *testing.T) {
	require.True(t, CanSelfSubmit("pending"))
	for _, s := range []string{"self_submitted", "manager_submitted", "calibrated", "completed"} {
		require.False(t, CanSelfSubmit(s), s)
	}
	require.Equal(t, "self_submitted", ReviewStatusAfterSelf("pending"))
	require.Equal(t, "manager_submitted", ReviewStatusAfterSelf("manager_submitted"))
	for _, s := range []string{"pending", "self_submitted", "manager_submitted"} {
		require.True(t, CanManagerSubmit(s), s)
	}
	require.False(t, CanManagerSubmit("calibrated"))
	require.False(t, CanManagerSubmit("completed"))
	require.True(t, CanCalibrate("manager_submitted"))
	require.True(t, CanCalibrate("calibrated"))
	require.False(t, CanCalibrate("self_submitted"))
	require.False(t, CanCalibrate("pending"))
}

func TestDefaultDueDates(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	s, m, c := DefaultDueDates(d("2026-01-01"), d("2026-04-11")) // 100 days
	require.Equal(t, "2026-02-10", s.Format("2006-01-02"))
	require.Equal(t, "2026-03-17", m.Format("2006-01-02"))
	require.Equal(t, "2026-04-11", c.Format("2006-01-02"))
	s, m, c = DefaultDueDates(d("2026-01-01"), d("2026-01-02"))
	require.Equal(t, d("2026-01-01"), s)
	require.Equal(t, d("2026-01-01"), m)
	require.Equal(t, d("2026-01-02"), c)
}

func TestGoalHelpers(t *testing.T) {
	for in, want := range map[string]string{"on_track": "on_track", "At Risk": "at_risk", "completed": "done", "COMPLETE": "done", "off_track": "off_track", "cancelled": "cancelled", "not started": "not_started"} {
		got, ok := NormalizeGoalStatus(in)
		require.True(t, ok, in)
		require.Equal(t, want, got)
	}
	_, ok := NormalizeGoalStatus("whatever")
	require.False(t, ok)
	f := func(v float64) *float64 { return &v }
	require.Equal(t, 50, GoalPercent(f(200), 100))
	require.Equal(t, 100, GoalPercent(f(10), 25))
	require.Equal(t, 0, GoalPercent(f(10), -5))
	require.Equal(t, 40, GoalPercent(nil, 40))
	require.Equal(t, 100, GoalPercent(nil, 140))
	require.Equal(t, 100, GoalPercent(f(0), 100)) // a zero target is ignored
	require.Equal(t, 0, Percent(1, 0))
	require.Equal(t, 33, Percent(1, 3))
	require.Equal(t, 67, Percent(2, 3))
}

func TestSteps(t *testing.T) {
	d := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	st := Steps("open", "manager", d, d, d)
	require.Len(t, st, 4)
	require.Equal(t, "done", st[0]["state"])
	require.Equal(t, "current", st[1]["state"])
	require.Equal(t, "upcoming", st[2]["state"])
	require.Equal(t, "upcoming", st[3]["state"])
	st = Steps("closed", "calibration", d, d, d)
	for _, s := range st {
		require.Equal(t, "done", s["state"])
	}
	st = Steps("draft", "self", d, d, d)
	require.Equal(t, "upcoming", st[0]["state"])
}

func TestParseRatingAndScale(t *testing.T) {
	r, err := parseRating("exceeds", 5, 0)
	require.NoError(t, err)
	require.Equal(t, 4, r)
	r, err = parseRating("3", 5, 0)
	require.NoError(t, err)
	require.Equal(t, 3, r)
	r, err = parseRating(float64(2), 5, 0)
	require.NoError(t, err)
	require.Equal(t, 2, r)
	for _, bad := range []any{"banana", "9", float64(0), float64(2.5), true, nil, float64(6)} {
		_, err := parseRating(bad, 5, 0)
		require.Error(t, err, "%v", bad)
	}
	require.Equal(t, "x", trimPtrStr("  x "))
	require.Equal(t, 100, clampInt(150))
	require.Equal(t, 0, clampInt(-4))
}

func trimPtrStr(s string) string { p := trimPtr(&s); return *p }
