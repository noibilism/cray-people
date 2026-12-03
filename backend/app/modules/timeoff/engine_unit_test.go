package timeoff

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func d(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }

func TestParseDate(t *testing.T) {
	for _, s := range []string{"2026-03-31", "2028-02-29"} {
		got, err := parseDate(s)
		require.NoError(t, err, s)
		require.Equal(t, s, fmtDate(got))
	}
	for _, s := range []string{"", "2026-02-30", "2027-02-29", "31/03/2026", "2026-3-1", "x", "2026-13-01"} {
		_, err := parseDate(s)
		require.Error(t, err, s)
	}
}

func TestDaysArithmetic(t *testing.T) {
	require.Equal(t, Days(150), DaysFromFloat(1.5))
	require.Equal(t, 0.5, Days(50).Float())
	require.Equal(t, Days(167), DaysFromFloat(1.6666))
	s := split{2027: 300, 2026: 100}
	require.Equal(t, Days(400), s.total())
	require.Equal(t, []int{2026, 2027}, s.years())
}

func TestEaster(t *testing.T) {
	for y, want := range map[int]time.Time{2024: d(2024, 3, 31), 2025: d(2025, 4, 20), 2026: d(2026, 4, 5), 2027: d(2027, 3, 28), 2028: d(2028, 4, 16)} {
		require.Equal(t, want, easter(y), "easter %d", y)
	}
}

func TestWorkingDays(t *testing.T) {
	hol := map[time.Time]string{d(2026, 12, 9): "Midweek holiday"}
	// Monday to Friday
	require.Equal(t, split{2026: 500}, workingDays(d(2026, 12, 7), d(2026, 12, 11), nil, false))
	// a holiday in the middle is not counted
	require.Equal(t, split{2026: 400}, workingDays(d(2026, 12, 7), d(2026, 12, 11), hol, false))
	// weekends cost nothing
	require.Equal(t, split{}, workingDays(d(2026, 12, 12), d(2026, 12, 13), nil, false))
	// a half day on a working day is half a day, on a holiday nothing
	require.Equal(t, split{2026: 50}, workingDays(d(2026, 12, 7), d(2026, 12, 7), nil, true))
	require.Equal(t, split{}, workingDays(d(2026, 12, 9), d(2026, 12, 9), hol, true))
	// the days of a request that crosses new year are split by year
	require.Equal(t, split{2026: 300, 2027: 300}, workingDays(d(2026, 12, 29), d(2027, 1, 5), nil, false))
	// a single day, start equals end
	require.Equal(t, split{2026: 100}, workingDays(d(2026, 12, 8), d(2026, 12, 8), nil, false))
	// start after end counts nothing
	require.Equal(t, split{}, workingDays(d(2026, 12, 8), d(2026, 12, 7), nil, false))
}

func TestGenerateHolidays(t *testing.T) {
	for _, c := range []string{"NG", "KE", "GH", "CA", "GB"} {
		for _, y := range []int{2024, 2025, 2026, 2027} {
			hs := GenerateHolidays(c, y)
			require.NotEmpty(t, hs, c)
			seen := map[time.Time]bool{}
			var prev time.Time
			for _, h := range hs {
				if !(c == "KE" && h.Date.Weekday() == time.Saturday) { // Kenya only moves Sunday holidays
					require.False(t, isWeekend(h.Date), "%s %d %s falls on a weekend: %s", c, y, h.Name, h.Date)
				}
				require.False(t, seen[h.Date], "%s %d duplicate %s", c, y, h.Date)
				require.False(t, h.Date.Before(prev), "sorted")
				require.Equal(t, c, h.Country)
				seen[h.Date], prev = true, h.Date
			}
		}
	}
	require.Nil(t, GenerateHolidays("ZZ", 2026))
	names := map[string]time.Time{}
	for _, h := range GenerateHolidays("GH", 2026) {
		names[h.Name] = h.Date
	}
	require.Equal(t, d(2026, 4, 3), names["Good Friday"])
	require.Equal(t, d(2026, 4, 6), names["Easter Monday"])
	require.Equal(t, d(2026, 12, 4), names["Farmers' Day"])
	ca := map[string]time.Time{}
	for _, h := range GenerateHolidays("CA", 2026) {
		ca[h.Name] = h.Date
	}
	require.Equal(t, d(2026, 2, 16), ca["Family Day"])
	require.Equal(t, d(2026, 5, 18), ca["Victoria Day"])
	require.Equal(t, d(2026, 7, 1), ca["Canada Day"])
	// a fixed holiday on a weekend is observed on a weekday: Boxing Day 2026 is a Saturday
	var boxing bool
	for _, h := range GenerateHolidays("NG", 2026) {
		if h.Name == "Boxing Day" {
			boxing = true
			require.True(t, h.Date.After(d(2026, 12, 25)) && h.Date.Before(d(2026, 12, 31)), h.Date.String())
		}
	}
	require.True(t, boxing)
}

func TestEntitlement(t *testing.T) {
	pol := policy{Annual: 2000}
	require.Equal(t, Days(2000), entitlement(pol, d(2020, 5, 1), 2026), "full year")
	require.Equal(t, Days(2000), entitlement(pol, d(2026, 1, 20), 2026), "joined in January gets 12 months")
	require.Equal(t, Days(1000), entitlement(pol, d(2026, 7, 10), 2026), "six months")
	require.Equal(t, Days(500), entitlement(pol, d(2026, 10, 15), 2026), "three months, 5 days")
	require.Equal(t, Days(0), entitlement(pol, d(2027, 1, 1), 2026), "not yet joined")
	cap := Days(1500)
	require.Equal(t, Days(1500), entitlement(policy{Annual: 2000, Cap: &cap}, d(2020, 1, 1), 2026))
	// rounds to the nearest half day: 21 days for 5 months = 8.75 -> 9
	require.Equal(t, Days(900), entitlement(policy{Annual: 2100}, d(2026, 8, 1), 2026))
}

func TestPlanYearUpfrontAndMonthly(t *testing.T) {
	asOf := d(2026, 3, 15)
	up := planYear(policy{Annual: 2000, Accrual: "upfront"}, d(2020, 1, 1), 2026, asOf, 0, false)
	require.Len(t, up, 1)
	require.Equal(t, Days(2000), up[0].Days)
	require.Equal(t, d(2026, 1, 1), up[0].Effective)
	require.Equal(t, "grant:2026", up[0].RefKey)
	// next year is granted ahead, two years ahead is not
	require.Len(t, planYear(policy{Annual: 2000, Accrual: "upfront"}, d(2020, 1, 1), 2027, asOf, 0, false), 1)
	require.Empty(t, planYear(policy{Annual: 2000, Accrual: "upfront"}, d(2020, 1, 1), 2028, asOf, 0, false))
	// a mid-year joiner is granted from the start date
	j := planYear(policy{Annual: 2000, Accrual: "upfront"}, d(2026, 7, 10), 2026, asOf, 0, false)
	require.Len(t, j, 1)
	require.Equal(t, Days(1000), j[0].Days)
	require.Equal(t, d(2026, 7, 10), j[0].Effective)
	// none means no entries
	require.Empty(t, planYear(policy{Annual: 2000, Accrual: "none"}, d(2020, 1, 1), 2026, asOf, 0, false))

	m := planYear(policy{Annual: 2000, Accrual: "monthly"}, d(2020, 1, 1), 2026, asOf, 0, false)
	require.Len(t, m, 3, "January to March")
	require.Equal(t, "acc:2026-01", m[0].RefKey)
	require.Equal(t, Days(167), m[0].Days)
	// at year end the twelve accruals add up to exactly the entitlement
	all := planYear(policy{Annual: 2000, Accrual: "monthly"}, d(2020, 1, 1), 2026, d(2026, 12, 31), 0, false)
	require.Len(t, all, 12)
	var sum Days
	for _, e := range all {
		sum += e.Days
	}
	require.Equal(t, Days(2000), sum)
	// past years are fully accrued, future years not at all
	require.Len(t, planYear(policy{Annual: 2000, Accrual: "monthly"}, d(2020, 1, 1), 2025, asOf, 0, false), 12)
	require.Empty(t, planYear(policy{Annual: 2000, Accrual: "monthly"}, d(2020, 1, 1), 2027, asOf, 0, false))
}

func TestPlanYearCarryOver(t *testing.T) {
	pol := policy{Annual: 2000, Accrual: "upfront", CarryMax: 500, CarryExpiryMonths: 3}
	asOf := d(2026, 2, 1)
	e := planYear(pol, d(2020, 1, 1), 2026, asOf, 800, true)
	require.Len(t, e, 3)
	var out, in *entry
	for i := range e {
		switch e[i].Type {
		case "carry_out":
			out = &e[i]
		case "carry_over":
			in = &e[i]
		}
	}
	require.NotNil(t, out)
	require.NotNil(t, in)
	require.Equal(t, Days(-500), out.Days, "capped at the policy maximum")
	require.Equal(t, 2025, out.Year)
	require.Equal(t, Days(500), in.Days)
	require.Equal(t, d(2026, 3, 31), *in.Expires)
	// less than the maximum carries what is left
	e = planYear(pol, d(2020, 1, 1), 2026, asOf, 200, true)
	require.Equal(t, Days(200), e[len(e)-1].Days)
	// nothing left, no previous year, or no policy for it: no carry rows
	require.Len(t, planYear(pol, d(2020, 1, 1), 2026, asOf, 0, true), 1)
	require.Len(t, planYear(pol, d(2020, 1, 1), 2026, asOf, 800, false), 1)
	require.Len(t, planYear(policy{Annual: 2000, Accrual: "upfront"}, d(2020, 1, 1), 2026, asOf, 800, true), 1)
	// negative closing balances are never carried
	require.Len(t, planYear(pol, d(2020, 1, 1), 2026, asOf, -100, true), 1)
}

func TestPlanExpiry(t *testing.T) {
	exp := d(2026, 3, 31)
	require.Nil(t, planExpiry(500, exp, 2026, 0, d(2026, 3, 30)), "not yet expired")
	e := planExpiry(500, exp, 2026, 200, d(2026, 4, 1))
	require.NotNil(t, e)
	require.Equal(t, Days(-300), e.Days)
	require.Equal(t, "expiry", e.Type)
	require.Equal(t, exp, e.Effective)
	require.Nil(t, planExpiry(500, exp, 2026, 500, d(2026, 4, 1)), "fully used")
	require.Nil(t, planExpiry(500, exp, 2026, 900, d(2026, 4, 1)), "usage above the carry-over")
	require.Equal(t, Days(-500), planExpiry(500, exp, 2026, -50, d(2026, 4, 1)).Days)
	require.Equal(t, "exp:2026", planExpiry(500, exp, 2026, 0, exp).RefKey, "expires on the date itself")
}

func TestPickPolicy(t *testing.T) {
	typ, other := uuid.New(), uuid.New()
	ent, otherEnt, grade := uuid.New(), uuid.New(), uuid.New()
	base := policy{ID: uuid.New(), TypeID: typ, Name: "default", EffectiveFrom: d(2020, 1, 1)}
	byGrade := policy{ID: uuid.New(), TypeID: typ, GradeID: &grade, Name: "grade", EffectiveFrom: d(2020, 1, 1)}
	byEnt := policy{ID: uuid.New(), TypeID: typ, EntityID: &ent, Name: "entity", EffectiveFrom: d(2020, 1, 1)}
	later := policy{ID: uuid.New(), TypeID: typ, Name: "later default", EffectiveFrom: d(2026, 6, 1)}
	all := []policy{base, byGrade, byEnt, later}
	asOf := d(2026, 3, 1)
	require.Equal(t, "default", pickPolicy(all, typ, otherEnt, nil, asOf).Name)
	require.Equal(t, "grade", pickPolicy(all, typ, otherEnt, &grade, asOf).Name)
	require.Equal(t, "entity", pickPolicy(all, typ, ent, &grade, asOf).Name, "entity beats grade")
	require.Equal(t, "later default", pickPolicy(all, typ, otherEnt, nil, d(2026, 7, 1)).Name, "latest effective date wins")
	require.Equal(t, "default", pickPolicy(all, typ, otherEnt, nil, asOf).Name, "future policy is not applied yet")
	require.Nil(t, pickPolicy(all, other, ent, &grade, asOf), "no policy for another type")
	require.Nil(t, pickPolicy(nil, typ, ent, nil, asOf))
}

func TestStateMachine(t *testing.T) {
	states := []string{"pending", "approved", "rejected", "cancelled"}
	allowed := map[[2]string]bool{
		{"pending", "approved"}: true, {"pending", "rejected"}: true, {"pending", "cancelled"}: true, {"approved", "cancelled"}: true,
	}
	for _, from := range states {
		for _, to := range states {
			require.Equal(t, allowed[[2]string{from, to}], canTransition(from, to), "%s -> %s", from, to)
		}
	}
	require.False(t, canTransition("unknown", "approved"))
	require.False(t, canTransition("pending", "unknown"))
}

func TestQuarterDayValidation(t *testing.T) {
	require.NoError(t, checkQuarterDays("days", 1.5))
	require.NoError(t, checkQuarterDays("days", -0.5))
	require.NoError(t, checkQuarterDays("days", 0.25))
	require.Error(t, checkQuarterDays("days", 0.3))
	require.Error(t, checkQuarterDays("days", 1.3))
}
