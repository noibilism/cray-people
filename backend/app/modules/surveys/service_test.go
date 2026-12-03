package surveys

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func qs() []Question {
	return []Question{
		{ID: uuid.New(), Position: 1, Kind: "scale", Required: true, Min: 1, Max: 5},
		{ID: uuid.New(), Position: 2, Kind: "enps", Required: true, Min: 0, Max: 10},
		{ID: uuid.New(), Position: 3, Kind: "text", Required: false},
		{ID: uuid.New(), Position: 4, Kind: "choice", Required: true, Options: []string{"Office", "Home"}},
	}
}

func TestStateMachine(t *testing.T) {
	require.True(t, CanLaunch("draft"))
	require.False(t, CanLaunch("live"))
	require.False(t, CanLaunch("closed"))
	require.True(t, CanClose("live"))
	require.False(t, CanClose("draft"))
	require.False(t, CanClose("closed"))
	require.True(t, CanEdit("draft"))
	require.False(t, CanEdit("live"))
}

func TestTargeted(t *testing.T) {
	e, d := uuid.New(), uuid.New()
	require.True(t, Targeted("all", nil, e, nil))
	require.True(t, Targeted("entity", []uuid.UUID{e}, e, nil))
	require.False(t, Targeted("entity", []uuid.UUID{d}, e, nil))
	require.True(t, Targeted("department", []uuid.UUID{d}, e, &d))
	require.False(t, Targeted("department", []uuid.UUID{d}, e, nil))
	require.False(t, Targeted("department", []uuid.UUID{e}, e, &d))
	require.False(t, Targeted("bogus", nil, e, &d))
}

func TestParseAnswers(t *testing.T) {
	q := qs()
	ok, errs := ParseAnswers(q, []RawAnswer{
		{QuestionID: q[0].ID.String(), Value: float64(4)},
		{Question: float64(2), Value: float64(9)},
		{Question: float64(4), Value: "Home"},
	})
	require.Empty(t, errs)
	require.Len(t, ok, 3)
	require.Equal(t, 4, *ok[0].Num)
	require.Equal(t, 9, *ok[1].Num)
	require.Equal(t, "Home", *ok[2].Text)

	_, errs = ParseAnswers(q, []RawAnswer{{QuestionID: q[0].ID.String(), Value: float64(6)}, {Question: float64(2), Value: float64(11)}, {Question: float64(4), Value: "Moon"}})
	require.Len(t, errs, 3)

	_, errs = ParseAnswers(q, []RawAnswer{{QuestionID: q[0].ID.String(), Value: float64(3)}})
	require.NotEmpty(t, errs, "required questions missing")

	_, errs = ParseAnswers(q, []RawAnswer{{QuestionID: q[0].ID.String(), Value: float64(3)}, {QuestionID: q[0].ID.String(), Value: float64(4)}, {Question: float64(2), Value: float64(5)}, {Question: float64(4), Value: "Home"}})
	require.NotEmpty(t, errs, "duplicate answer")

	_, errs = ParseAnswers(q, []RawAnswer{{QuestionID: uuid.NewString(), Value: float64(3)}})
	require.NotEmpty(t, errs, "unknown question")

	_, errs = ParseAnswers(q, []RawAnswer{{Question: float64(1), Value: 3.5}})
	require.NotEmpty(t, errs, "fractional score")

	_, errs = ParseAnswers(q, []RawAnswer{{Question: float64(1), Value: "4"}})
	_ = errs
}

func TestSuppressGroups(t *testing.T) {
	// every group big enough: nothing hidden
	require.Equal(t, []bool{false, false}, SuppressGroups([]int{5, 9}, 5))
	// small groups that together reach the minimum are hidden alone
	require.Equal(t, []bool{false, true, true}, SuppressGroups([]int{12, 3, 2}, 5))
	// a single small group would be recoverable by differencing: the next smallest is hidden too
	require.Equal(t, []bool{true, true, false}, SuppressGroups([]int{3, 6, 20}, 5))
	// hiding everything still cannot reach the minimum: all hidden
	require.Equal(t, []bool{true, true}, SuppressGroups([]int{4, 4}, 5)[:2])
	// boundary: exactly the minimum is shown
	require.Equal(t, []bool{false}, SuppressGroups([]int{5}, 5))
	require.Equal(t, []bool{true}, SuppressGroups([]int{4}, 5))
	require.Empty(t, SuppressGroups(nil, 5))
}

func TestENPS(t *testing.T) {
	e := ENPSFromScores([]int{10, 9, 9, 8, 7, 6, 0, 3, 10, 5})
	require.Equal(t, 4, e.Promoters)
	require.Equal(t, 2, e.Passives)
	require.Equal(t, 4, e.Detractors)
	require.Equal(t, 10, e.Responses)
	require.Equal(t, 0, *e.Score)
	require.Nil(t, ENPSFromScores(nil).Score)
	require.Equal(t, 100, *ENPSFromScores([]int{9, 10}).Score)
	require.Equal(t, -100, *ENPSFromScores([]int{0, 6}).Score)
	require.Equal(t, 67, *NewENPS(2, 1, 0).Score)
}

func TestHelpers(t *testing.T) {
	require.Equal(t, 0, ResponseRate(5, 0))
	require.Equal(t, 50, ResponseRate(1, 2))
	require.Equal(t, 100, ResponseRate(9, 3))
	require.Equal(t, 3.33, Round2(3.3333))
	require.Equal(t, []string{"a", "b"}, SortedStrings([]string{"b", "a"}))
	require.Equal(t, 4, pickScore(0, 4, 4, 4, 1))
	require.Equal(t, `{"a","b\"c"}`, pgArray([]string{"a", `b"c`}))
}
