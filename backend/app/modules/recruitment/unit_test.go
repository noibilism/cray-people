package recruitment

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
)

func TestValidateApplicant(t *testing.T) {
	ok := map[string]string{"first_name": "Ada", "last_name": "Lovelace", "email": "Ada@Example.test", "phone": "+234 (801) 234-5678", "location": "Lagos", "cover_note": "Hi"}
	a, errs := validateApplicant(ok)
	require.Empty(t, errs)
	require.Equal(t, "ada@example.test", a.Email)
	cases := []struct {
		name  string
		field string
		value string
	}{
		{"empty first", "first_name", ""},
		{"long first", "first_name", strings.Repeat("a", 81)},
		{"control char", "last_name", "Love\x07lace"},
		{"no email", "email", ""},
		{"no at", "email", "ada.example.test"},
		{"no dot in domain", "email", "ada@localhost"},
		{"display name", "email", "Ada <ada@example.test>"},
		{"newline injection", "email", "ada@example.test\nBcc: x@y.z"},
		{"long email", "email", strings.Repeat("a", 250) + "@example.test"},
		{"letters in phone", "phone", "abc"},
		{"long location", "location", strings.Repeat("x", 121)},
		{"long note", "cover_note", strings.Repeat("x", 5001)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := map[string]string{}
			for k, v := range ok {
				in[k] = v
			}
			in[c.field] = c.value
			_, errs := validateApplicant(in)
			require.Contains(t, errs, c.field)
		})
	}
}

func TestValidateStageSet(t *testing.T) {
	tr, fa := true, false
	mk := func(k, kind string, active *bool) stageIn {
		return stageIn{Key: k, Name: k, Kind: kind, Active: active}
	}
	good := []stageIn{mk("applied", "initial", nil), mk("offer", "offer", nil), mk("hired", "hired", &tr), mk("rejected", "rejected", nil)}
	require.Empty(t, validateStageSet(good))
	// an inactive duplicate kind does not count
	require.Empty(t, validateStageSet(append(good, mk("old_initial", "initial", &fa))))
	require.Contains(t, validateStageSet(append(good, mk("second", "hired", nil))), "stages")
	require.Contains(t, validateStageSet(good[:3]), "stages")
	require.Contains(t, validateStageSet([]stageIn{mk("applied", "initial", nil), mk("hired", "hired", nil), mk("rejected", "rejected", nil)}), "stages")
	require.Contains(t, validateStageSet([]stageIn{mk("A", "initial", nil), mk("offer", "offer", nil), mk("hired", "hired", nil), mk("rejected", "rejected", nil)}), "stages[0].key")
	dup := validateStageSet([]stageIn{mk("applied", "initial", nil), mk("applied", "active", nil), mk("offer", "offer", nil), mk("hired", "hired", nil), mk("rejected", "rejected", nil)})
	require.Contains(t, dup, "stages[1].key")
}

func TestStageHelpers(t *testing.T) {
	ss := []stage{{Key: "a", Kind: KindInitial, Active: true}, {Key: "b", Kind: KindActive, Active: false}, {Key: "c", Kind: KindOffer, Active: true}}
	s, ok := stageByKey(ss, "c")
	require.True(t, ok)
	require.Equal(t, KindOffer, s.Kind)
	_, ok = stageByKey(ss, "zzz")
	require.False(t, ok)
	_, ok = firstOfKind(ss, KindActive)
	require.False(t, ok, "inactive stages are skipped")
	s, ok = firstOfKind(ss, KindInitial)
	require.True(t, ok)
	require.Equal(t, "a", s.Key)
}

func TestCheckRatings(t *testing.T) {
	overall, rs, err := checkRatings([]ratingIn{{"Technical skill", 4}, {"Communication", 5}, {"Culture add", 3}})
	require.NoError(t, err)
	require.InDelta(t, 4.0, overall, 0.001)
	require.Len(t, rs, 3)
	overall, _, _ = checkRatings([]ratingIn{{"A", 5}, {"B", 4}, {"C", 4}})
	require.InDelta(t, 4.33, overall, 0.001)
	_, _, err = checkRatings([]ratingIn{{"A", 1}, {" a ", 2}})
	require.Error(t, err)
	_, _, err = checkRatings([]ratingIn{{"   ", 1}})
	require.Error(t, err)
}

func TestValidateBand(t *testing.T) {
	one, two := int64(1), int64(2)
	require.Empty(t, validateBand(nil, nil, ""))
	require.Empty(t, validateBand(&one, &two, "NGN"))
	require.Empty(t, validateBand(&one, nil, "USD"))
	require.Contains(t, validateBand(&two, &one, "NGN"), "salary_max_minor")
	require.Contains(t, validateBand(&one, nil, ""), "salary_currency")
	require.Contains(t, validateBand(nil, nil, "QQQ"), "salary_currency")
}

func TestParseWhenAndClose(t *testing.T) {
	_, err := parseWhen("2026-12-10T10:00:00Z")
	require.NoError(t, err)
	_, err = parseWhen("10 December")
	require.Error(t, err)
	_, err = parseWhen("2999-01-01T00:00:00Z")
	require.Error(t, err)
	v, err := parseClose("")
	require.NoError(t, err)
	require.Nil(t, v)
	_, err = parseClose("31/12/2026")
	require.Error(t, err)
}

func TestLikeEscapeAndEmailKey(t *testing.T) {
	require.Equal(t, `100\%\_off\\`, likeEscape(`100%_off\`))
	tid := uuid.New()
	require.Equal(t, emailKey(tid, "a@b.c"), emailKey(tid, "a@b.c"))
	require.NotEqual(t, emailKey(tid, "a@b.c"), emailKey(uuid.New(), "a@b.c"), "scoped per tenant")
	require.NotContains(t, emailKey(tid, "a@b.c"), "a@b.c", "no raw email in limiter keys")
}

func TestScopeFragments(t *testing.T) {
	q := &qb{}
	require.Equal(t, "TRUE", q.vacancyScope(core.Scope{Kind: core.ScopeGroup}, "v.entity_id"))
	e := uuid.New()
	frag := q.vacancyScope(core.Scope{Kind: core.ScopeEntity, Entities: []uuid.UUID{e}}, "v.entity_id")
	require.Contains(t, frag, "v.entity_id IS NULL")
	require.Len(t, q.args, 1)
	require.True(t, entityInScope(core.Scope{Kind: core.ScopeGroup}, &e))
	require.True(t, entityInScope(core.Scope{Kind: core.ScopeEntity}, nil))
	require.True(t, entityInScope(core.Scope{Kind: core.ScopeEntity, Entities: []uuid.UUID{e}}, &e))
	other := uuid.New()
	require.False(t, entityInScope(core.Scope{Kind: core.ScopeEntity, Entities: []uuid.UUID{e}}, &other))
}

func TestOptJSON(t *testing.T) {
	var p vacancyPatch
	require.NoError(t, jsonUnmarshalStrict(`{"closes_at": null, "salary_min_minor": 5}`, &p))
	require.True(t, p.ClosesAt.Set && p.ClosesAt.Null)
	require.True(t, p.SalaryMin.Set && !p.SalaryMin.Null)
	require.EqualValues(t, 5, p.SalaryMin.V)
	require.False(t, p.EntityID.Set)
}

func TestSeedFunnelPlans(t *testing.T) {
	require.Equal(t, 214, crayPlan.total())
	reached := func(p funnelPlan) [5]int {
		offer := p.Hired + p.OfferOpen + p.OfferDeclined
		interview := offer + p.InterviewOpen + p.RejInterview
		screening := interview + p.ScreenOpen + p.RejScreen
		return [5]int{p.total(), screening, interview, offer, p.Hired}
	}
	require.Equal(t, [5]int{214, 96, 41, 12, 9}, reached(crayPlan))
	require.Equal(t, 12, smallPlan.total())
	require.Equal(t, 14, len(crayVacancies))
}

func TestDwellDays(t *testing.T) {
	for _, s := range []string{"applied", "screening", "interview", "offer", "other"} {
		require.Positive(t, dwellDays(newRand(1), s))
	}
}
