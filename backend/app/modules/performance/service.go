package performance

import (
	"math"
	"strings"
	"time"
)

// Rating buckets used by the calibration grid. The grid shows three columns; the
// numeric scale of a cycle (3 to 10 points) is folded into them.
const (
	BucketExceeds          = "exceeds"
	BucketMeets            = "meets"
	BucketNeedsImprovement = "needs_improvement"
)

// TargetDistribution is the guidance distribution drawn on the calibration grid.
var TargetDistribution = map[string]int{BucketExceeds: 17, BucketMeets: 66, BucketNeedsImprovement: 17}

// Bucket folds a rating on a scale of `scale` points into a calibration bucket.
// The top 40% of the scale is "exceeds" (4 and 5 on a 5 point scale), the bottom
// 40% is "needs improvement" (1 and 2) and the rest is "meets".
func Bucket(rating, scale int) string {
	if scale < 3 {
		scale = 5
	}
	exceedsFrom := (8*scale + 9) / 10
	needsTo := 4 * scale / 10
	switch {
	case rating >= exceedsFrom:
		return BucketExceeds
	case rating <= needsTo:
		return BucketNeedsImprovement
	default:
		return BucketMeets
	}
}

// BucketRating returns the representative rating for a bucket key. When current
// already falls inside the bucket it is kept, so a drag within the same column
// never rewrites a precise rating.
func BucketRating(key string, scale, current int) (int, bool) {
	if current > 0 && Bucket(current, scale) == key {
		return current, true
	}
	switch key {
	case BucketExceeds:
		return (8*scale + 9) / 10, true
	case BucketMeets:
		return (6*scale + 9) / 10, true
	case BucketNeedsImprovement:
		r := 4 * scale / 10
		if r < 1 {
			r = 1
		}
		return r, true
	}
	return 0, false
}

// Cycle lifecycle ------------------------------------------------------------

// Phases of an open cycle, in order.
var phaseOrder = []string{"self", "manager", "calibration"}

// CanOpen reports whether a cycle in `status` may be opened.
func CanOpen(status string) bool { return status == "draft" }

// CanClose reports whether a cycle in `status` may be closed.
func CanClose(status string) bool { return status == "open" }

// CanAdvancePhase allows moving forward only (self to manager to calibration).
func CanAdvancePhase(from, to string) bool {
	fi, ti := phaseIndex(from), phaseIndex(to)
	return fi >= 0 && ti > fi
}

func phaseIndex(p string) int {
	for i, v := range phaseOrder {
		if v == p {
			return i
		}
	}
	return -1
}

// SelfReviewOpen: employees may submit their self review while the cycle is open
// and has not moved on to calibration.
func SelfReviewOpen(status, phase string) bool {
	return status == "open" && (phase == "self" || phase == "manager")
}

// ManagerReviewOpen: managers review in the manager phase.
func ManagerReviewOpen(status, phase string) bool { return status == "open" && phase == "manager" }

// CalibrationOpen: HR may calibrate once managers have started (manager phase) or in the calibration phase.
func CalibrationOpen(status, phase string) bool {
	return status == "open" && (phase == "manager" || phase == "calibration")
}

// DefaultDueDates derives review deadlines when the admin only supplied a period:
// self reviews due 40% into the period, manager reviews at 75%, calibration at the end.
func DefaultDueDates(start, end time.Time) (self, manager, calibration time.Time) {
	days := int(end.Sub(start).Hours() / 24)
	if days < 3 {
		return start, start, end
	}
	self = start.AddDate(0, 0, days*40/100)
	manager = start.AddDate(0, 0, days*75/100)
	return self, manager, end
}

// ReviewStatusAfterSelf is the review status once a self review is submitted.
func ReviewStatusAfterSelf(current string) string {
	if current == "pending" {
		return "self_submitted"
	}
	return current
}

// CanSelfSubmit allows one self review submission per review.
func CanSelfSubmit(status string) bool { return status == "pending" }

// CanManagerSubmit allows the manager review until the review is calibrated or completed.
func CanManagerSubmit(status string) bool {
	return status == "pending" || status == "self_submitted" || status == "manager_submitted"
}

// CanCalibrate allows calibration once a manager rating exists.
func CanCalibrate(status string) bool { return status == "manager_submitted" || status == "calibrated" }

// Goals ----------------------------------------------------------------------

var goalStatuses = map[string]bool{"not_started": true, "on_track": true, "at_risk": true, "off_track": true, "done": true, "cancelled": true}

// NormalizeGoalStatus maps accepted spellings to stored statuses ("completed" and "complete" mean done).
func NormalizeGoalStatus(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, " ", "_")))
	if s == "completed" || s == "complete" {
		s = "done"
	}
	return s, goalStatuses[s]
}

// GoalPercent is progress towards target as a whole percent clamped to 0..100.
// Without a target the progress value is treated as a percentage already.
func GoalPercent(target *float64, progress float64) int {
	if target == nil || *target <= 0 {
		return clampPct(progress)
	}
	return clampPct(progress / *target * 100)
}

func clampPct(v float64) int {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	if v > 100 {
		return 100
	}
	return int(math.Round(v))
}

// Percent returns round(100*num/den), 0 when den is 0.
func Percent(num, den int) int {
	if den <= 0 {
		return 0
	}
	return int(math.Round(float64(num) * 100 / float64(den)))
}

// Steps builds the cycle timeline shown to employees.
func Steps(status, phase string, selfDue, mgrDue, calDue time.Time) []map[string]any {
	idx := phaseIndex(phase)
	state := func(i int) string {
		switch {
		case status == "closed":
			return "done"
		case status == "draft":
			return "upcoming"
		case i < idx:
			return "done"
		case i == idx:
			return "current"
		default:
			return "upcoming"
		}
	}
	resultState := "upcoming"
	if status == "closed" {
		resultState = "done"
	}
	return []map[string]any{
		{"key": "self", "label": "Self review", "date": selfDue.Format("2006-01-02"), "state": state(0)},
		{"key": "manager", "label": "Manager review", "date": mgrDue.Format("2006-01-02"), "state": state(1)},
		{"key": "calibration", "label": "Calibration", "date": calDue.Format("2006-01-02"), "state": state(2)},
		{"key": "results", "label": "Results", "date": nil, "state": resultState},
	}
}
