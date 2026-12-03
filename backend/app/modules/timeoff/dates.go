package timeoff

import (
	"fmt"
	"math"
	"sort"
	"time"
)

const dateFmt = "2006-01-02"

// day truncates t to a UTC calendar date.
func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func today() time.Time { return day(time.Now().UTC()) }

func parseDate(s string) (time.Time, error) {
	t, err := time.Parse(dateFmt, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("must be a date like 2026-03-31")
	}
	return t, nil
}

func fmtDate(t time.Time) string { return t.Format(dateFmt) }

// isWeekend: the working week is Monday to Friday for every country the tenant operates in.
func isWeekend(t time.Time) bool {
	w := t.Weekday()
	return w == time.Saturday || w == time.Sunday
}

// Days are carried as hundredths of a day (int64) so ledger arithmetic is exact.
type Days int64

func (d Days) Float() float64 { return float64(d) / 100 }

// DaysFromFloat rounds to the nearest hundredth.
func DaysFromFloat(f float64) Days { return Days(math.Round(f * 100)) }

// split is the number of working days per leave year within a request.
type split map[int]Days

func (s split) total() Days {
	var t Days
	for _, v := range s {
		t += v
	}
	return t
}

func (s split) years() []int {
	ys := make([]int, 0, len(s))
	for y := range s {
		ys = append(ys, y)
	}
	sort.Ints(ys)
	return ys
}

// workingDays counts working days in [start,end] (inclusive) excluding weekends and the given holidays,
// split by calendar year. A half day (single day request) counts 0.5 when that day is a working day.
func workingDays(start, end time.Time, holidays map[time.Time]string, half bool) split {
	out := split{}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if isWeekend(d) {
			continue
		}
		if _, ok := holidays[d]; ok {
			continue
		}
		if half {
			out[d.Year()] += 50
		} else {
			out[d.Year()] += 100
		}
	}
	return out
}

// ---------------------------------------------------------------- public holiday generation

// Holiday is one generated public holiday.
type Holiday struct {
	Country string
	Date    time.Time
	Name    string
}

// easter returns Easter Sunday (Gregorian, anonymous algorithm).
func easter(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	dd := (h+l-7*m+114)%31 + 1
	return time.Date(year, time.Month(month), dd, 0, 0, 0, 0, time.UTC)
}

func nthWeekday(year int, m time.Month, wd time.Weekday, n int) time.Time {
	t := time.Date(year, m, 1, 0, 0, 0, 0, time.UTC)
	for t.Weekday() != wd {
		t = t.AddDate(0, 0, 1)
	}
	return t.AddDate(0, 0, 7*(n-1))
}

func mondayBefore(year int, m time.Month, d int) time.Time {
	t := time.Date(year, m, d, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	for t.Weekday() != time.Monday {
		t = t.AddDate(0, 0, -1)
	}
	return t
}

// Islamic festival dates are announced by moon sighting; these are the gazetted or expected dates.
var islamic = map[int]map[string][]string{
	2024: {"fitr": {"04-10", "04-11"}, "adha": {"06-17", "06-18"}, "mawlid": {"09-16"}},
	2025: {"fitr": {"03-31", "04-01"}, "adha": {"06-06", "06-09"}, "mawlid": {"09-05"}},
	2026: {"fitr": {"03-20", "03-23"}, "adha": {"05-27", "05-28"}, "mawlid": {"08-26"}},
	2027: {"fitr": {"03-09", "03-10"}, "adha": {"05-17", "05-18"}, "mawlid": {"08-16"}},
}

func islamicDays(year int, key, name string) []Holiday {
	var out []Holiday
	for i, md := range islamic[year][key] {
		t, err := time.Parse(dateFmt, fmt.Sprintf("%d-%s", year, md))
		if err != nil {
			continue
		}
		n := name
		if len(islamic[year][key]) > 1 {
			n = fmt.Sprintf("%s (day %d)", name, i+1)
		}
		out = append(out, Holiday{Date: t, Name: n})
	}
	return out
}

// shiftObserved moves a fixed-date holiday that falls on a weekend to the next free weekday
// (the rule Nigeria, Ghana, Kenya (Sundays) and Canada apply). taken tracks occupied dates.
func shiftObserved(country string, t time.Time, taken map[time.Time]bool) time.Time {
	for {
		switch {
		case country == "KE" && t.Weekday() == time.Saturday:
			return t // Kenya only moves Sunday holidays
		case isWeekend(t) || taken[t]:
			t = t.AddDate(0, 0, 1)
		default:
			return t
		}
	}
}

// GenerateHolidays returns the public holidays of a country for a year (NG, KE, GH, CA, GB).
// Unknown countries return nil.
func GenerateHolidays(country string, year int) []Holiday {
	e := easter(year)
	gf := e.AddDate(0, 0, -2)
	em := e.AddDate(0, 0, 1)
	d := func(m time.Month, dd int) time.Time { return time.Date(year, m, dd, 0, 0, 0, 0, time.UTC) }
	var fixed []Holiday // may need weekend shifting
	var floating []Holiday
	switch country {
	case "NG":
		fixed = []Holiday{{Date: d(1, 1), Name: "New Year's Day"}, {Date: d(5, 1), Name: "Workers' Day"}, {Date: d(6, 12), Name: "Democracy Day"}, {Date: d(10, 1), Name: "Independence Day"}, {Date: d(12, 25), Name: "Christmas Day"}, {Date: d(12, 26), Name: "Boxing Day"}}
		floating = append(floating, Holiday{Date: gf, Name: "Good Friday"}, Holiday{Date: em, Name: "Easter Monday"})
		floating = append(floating, islamicDays(year, "fitr", "Eid-el-Fitr")...)
		floating = append(floating, islamicDays(year, "adha", "Eid-el-Kabir")...)
		floating = append(floating, islamicDays(year, "mawlid", "Eid-el-Maulud")...)
	case "KE":
		fixed = []Holiday{{Date: d(1, 1), Name: "New Year's Day"}, {Date: d(5, 1), Name: "Labour Day"}, {Date: d(6, 1), Name: "Madaraka Day"}, {Date: d(10, 20), Name: "Mashujaa Day"}, {Date: d(12, 12), Name: "Jamhuri Day"}, {Date: d(12, 25), Name: "Christmas Day"}, {Date: d(12, 26), Name: "Boxing Day"}}
		floating = append(floating, Holiday{Date: gf, Name: "Good Friday"}, Holiday{Date: em, Name: "Easter Monday"})
		floating = append(floating, islamicDays(year, "fitr", "Eid-ul-Fitr")[:1]...)
	case "GH":
		fixed = []Holiday{{Date: d(1, 1), Name: "New Year's Day"}, {Date: d(1, 7), Name: "Constitution Day"}, {Date: d(3, 6), Name: "Independence Day"}, {Date: d(5, 1), Name: "May Day"}, {Date: d(8, 4), Name: "Founders' Day"}, {Date: d(9, 21), Name: "Kwame Nkrumah Memorial Day"}, {Date: d(12, 25), Name: "Christmas Day"}, {Date: d(12, 26), Name: "Boxing Day"}}
		floating = append(floating, Holiday{Date: gf, Name: "Good Friday"}, Holiday{Date: em, Name: "Easter Monday"}, Holiday{Date: nthWeekday(year, 12, time.Friday, 1), Name: "Farmers' Day"})
		floating = append(floating, islamicDays(year, "fitr", "Eid-ul-Fitr")[:1]...)
		floating = append(floating, islamicDays(year, "adha", "Eid-ul-Adha")[:1]...)
	case "CA":
		fixed = []Holiday{{Date: d(1, 1), Name: "New Year's Day"}, {Date: d(7, 1), Name: "Canada Day"}, {Date: d(12, 25), Name: "Christmas Day"}, {Date: d(12, 26), Name: "Boxing Day"}}
		floating = []Holiday{{Date: nthWeekday(year, 2, time.Monday, 3), Name: "Family Day"}, {Date: gf, Name: "Good Friday"}, {Date: mondayBefore(year, 5, 25), Name: "Victoria Day"}, {Date: nthWeekday(year, 8, time.Monday, 1), Name: "Civic Holiday"}, {Date: nthWeekday(year, 9, time.Monday, 1), Name: "Labour Day"}, {Date: nthWeekday(year, 10, time.Monday, 2), Name: "Thanksgiving"}}
	case "GB":
		fixed = []Holiday{{Date: d(1, 1), Name: "New Year's Day"}, {Date: d(12, 25), Name: "Christmas Day"}, {Date: d(12, 26), Name: "Boxing Day"}}
		floating = []Holiday{{Date: gf, Name: "Good Friday"}, {Date: em, Name: "Easter Monday"}, {Date: nthWeekday(year, 5, time.Monday, 1), Name: "Early May bank holiday"}, {Date: mondayBefore(year, 6, 1), Name: "Spring bank holiday"}, {Date: mondayBefore(year, 9, 1), Name: "Summer bank holiday"}}
	default:
		return nil
	}
	taken := map[time.Time]bool{}
	var out []Holiday
	for _, h := range floating {
		taken[h.Date] = true
	}
	for _, h := range floating {
		h.Country = country
		out = append(out, h)
	}
	for _, h := range fixed {
		t := h.Date
		if isWeekend(t) {
			t = shiftObserved(country, t, taken)
		}
		taken[t] = true
		h.Country = country
		h.Date = t
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out
}
