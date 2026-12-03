package surveys

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// MinCohort is the smallest group a result may describe. It is also enforced by a CHECK on surveys.min_cohort.
const MinCohort = 5

// Question is the part of a survey question needed to validate and score answers.
type Question struct {
	ID       uuid.UUID
	Position int
	Kind     string // scale, enps, text, choice
	Prompt   string
	Required bool
	Min, Max int
	Options  []string
	Category string
}

// Answer is a validated answer: Num for scale/enps, Text for text/choice.
type Answer struct {
	QuestionID uuid.UUID
	Num        *int
	Text       *string
}

// RawAnswer is an answer as submitted. The question is addressed by id (question_id) or, for simple
// clients, by its 1-based position (question).
type RawAnswer struct {
	QuestionID string `json:"question_id" validate:"omitempty,max=64"`
	Question   any    `json:"question"`
	Value      any    `json:"value"`
}

// Survey state machine -----------------------------------------------------------------------

// CanLaunch allows draft to live only.
func CanLaunch(status string) bool { return status == "draft" }

// CanClose allows live to closed only.
func CanClose(status string) bool { return status == "live" }

// CanEdit: only drafts are editable.
func CanEdit(status string) bool { return status == "draft" }

// Targeting ------------------------------------------------------------------------------------

// Targeted reports whether a person (entity, department) belongs to the survey audience.
func Targeted(targetType string, ids []uuid.UUID, entity uuid.UUID, dept *uuid.UUID) bool {
	switch targetType {
	case "all":
		return true
	case "entity":
		for _, id := range ids {
			if id == entity {
				return true
			}
		}
	case "department":
		if dept == nil {
			return false
		}
		for _, id := range ids {
			if id == *dept {
				return true
			}
		}
	}
	return false
}

// Answer validation ----------------------------------------------------------------------------

// toInt converts a JSON number or numeric string to an integer.
func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		if t != math.Trunc(t) || math.IsInf(t, 0) || math.IsNaN(t) {
			return 0, false
		}
		return int(t), true
	case json.Number:
		n, err := t.Int64()
		return int(n), err == nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil
	}
	return 0, false
}

// ParseAnswers validates the submitted answers against the survey's questions: every answer addresses a
// known question once, values fit the question type and every required question is answered.
// It returns the validated answers or a map of field errors.
func ParseAnswers(qs []Question, raw []RawAnswer) ([]Answer, map[string]string) {
	byID := map[uuid.UUID]Question{}
	for _, q := range qs {
		byID[q.ID] = q
	}
	out := make([]Answer, 0, len(raw))
	seen := map[uuid.UUID]bool{}
	errs := map[string]string{}
	for i, r := range raw {
		field := fmt.Sprintf("answers[%d]", i)
		q, ok := resolveQuestion(qs, byID, r)
		if !ok {
			errs[field] = "unknown question"
			continue
		}
		if seen[q.ID] {
			errs[field] = "question answered twice"
			continue
		}
		seen[q.ID] = true
		a := Answer{QuestionID: q.ID}
		switch q.Kind {
		case "scale", "enps":
			n, ok := toInt(r.Value)
			if !ok || n < q.Min || n > q.Max {
				errs[field] = fmt.Sprintf("must be a whole number from %d to %d", q.Min, q.Max)
				continue
			}
			a.Num = &n
		case "text":
			s, ok := r.Value.(string)
			if !ok {
				errs[field] = "must be text"
				continue
			}
			s = strings.TrimSpace(s)
			if len([]rune(s)) > 2000 {
				errs[field] = "must be at most 2000 characters"
				continue
			}
			if s == "" {
				if q.Required {
					errs[field] = "is required"
				}
				continue
			}
			a.Text = &s
		case "choice":
			s, ok := r.Value.(string)
			if !ok || !contains(q.Options, s) {
				errs[field] = "must be one of the offered options"
				continue
			}
			a.Text = &s
		}
		out = append(out, a)
	}
	for _, q := range qs {
		if q.Required && !seen[q.ID] {
			errs["question_"+strconv.Itoa(q.Position)] = "is required"
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	if len(out) == 0 {
		return nil, map[string]string{"answers": "at least one answer is required"}
	}
	return out, nil
}

func resolveQuestion(qs []Question, byID map[uuid.UUID]Question, r RawAnswer) (Question, bool) {
	if r.QuestionID != "" {
		id, err := uuid.Parse(r.QuestionID)
		if err != nil {
			return Question{}, false
		}
		q, ok := byID[id]
		return q, ok
	}
	switch t := r.Question.(type) {
	case float64:
		if t == math.Trunc(t) && int(t) >= 1 && int(t) <= len(qs) {
			return qs[int(t)-1], true
		}
	case string:
		if id, err := uuid.Parse(t); err == nil {
			q, ok := byID[id]
			return q, ok
		}
		if n, err := strconv.Atoi(t); err == nil && n >= 1 && n <= len(qs) {
			return qs[n-1], true
		}
	}
	return Question{}, false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Cohort suppression ---------------------------------------------------------------------------

// SuppressGroups decides which breakdown groups must be hidden. A group smaller than min is hidden.
// To stop differencing (total minus the visible groups reveals a hidden group), the hidden groups
// together must also reach min: while they do not, the smallest visible group is hidden too. When even
// hiding every group cannot reach min the whole breakdown is hidden.
func SuppressGroups(counts []int, min int) []bool {
	hide := make([]bool, len(counts))
	hidden := 0
	for i, c := range counts {
		if c < min {
			hide[i] = true
			hidden += c
		}
	}
	if hidden == 0 {
		return hide
	}
	for hidden < min {
		best := -1
		for i, c := range counts {
			if !hide[i] && (best == -1 || c < counts[best]) {
				best = i
			}
		}
		if best == -1 {
			break
		}
		hide[best] = true
		hidden += counts[best]
	}
	return hide
}

// Scores ---------------------------------------------------------------------------------------

// ENPS holds the eNPS buckets and score.
type ENPS struct {
	Promoters  int  `json:"promoters"`
	Passives   int  `json:"passives"`
	Detractors int  `json:"detractors"`
	Responses  int  `json:"responses"`
	Score      *int `json:"score"`
}

// NewENPS computes the eNPS: promoters (9 to 10) minus detractors (0 to 6) as a rounded percentage of all
// responses, in -100..100. Score is nil when there are no responses.
func NewENPS(promoters, passives, detractors int) ENPS {
	n := promoters + passives + detractors
	e := ENPS{Promoters: promoters, Passives: passives, Detractors: detractors, Responses: n}
	if n > 0 {
		s := int(math.Round(float64(promoters-detractors) * 100 / float64(n)))
		e.Score = &s
	}
	return e
}

// ENPSFromScores buckets raw 0..10 scores.
func ENPSFromScores(scores []int) ENPS {
	var p, pa, d int
	for _, s := range scores {
		switch {
		case s >= 9:
			p++
		case s >= 7:
			pa++
		default:
			d++
		}
	}
	return NewENPS(p, pa, d)
}

// Round2 rounds to two decimals.
func Round2(v float64) float64 { return math.Round(v*100) / 100 }

// ResponseRate is responses over invited as a whole percent.
func ResponseRate(responses, invited int) int {
	if invited <= 0 {
		return 0
	}
	r := int(math.Round(float64(responses) * 100 / float64(invited)))
	if r > 100 {
		r = 100
	}
	return r
}

// SortedStrings returns a sorted copy (free text is listed alphabetically so the order of submission cannot leak).
func SortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// nowFn is overridable in tests.
var nowFn = time.Now

func itoa(n int) string { return strconv.Itoa(n) }
