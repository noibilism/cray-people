package bankacct

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func d(s string) time.Time {
	v, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return v
}

func dp(s string) *time.Time { v := d(s); return &v }

func acct(last4 string, eff *time.Time, created string) Account {
	return Account{ID: uuid.New(), Last4: last4, EffectiveFrom: eff, CreatedAt: d(created)}
}

func TestAddWorkingDaysSkipsWeekendsAndHolidays(t *testing.T) {
	require.Equal(t, d("2026-12-09"), AddWorkingDays(d("2026-12-04"), 3, nil), "Fri + 3 = Wed")
	require.Equal(t, d("2026-12-03"), AddWorkingDays(d("2026-11-30"), 3, nil), "Mon + 3 = Thu")
	require.Equal(t, d("2026-12-09"), AddWorkingDays(d("2026-12-05"), 3, nil), "Sat + 3 = Wed")
	require.Equal(t, d("2026-12-09"), AddWorkingDays(d("2026-12-06"), 3, nil), "Sun + 3 = Wed")
	require.Equal(t, d("2026-12-04"), AddWorkingDays(d("2026-12-04"), 0, nil))
	hol := map[time.Time]bool{d("2026-12-07"): true} // Monday is a public holiday
	require.Equal(t, d("2026-12-10"), AddWorkingDays(d("2026-12-04"), 3, hol), "Fri + 3 with Monday off = Thu")
	require.False(t, IsWorkingDay(d("2026-12-07"), hol))
	require.False(t, IsWorkingDay(d("2026-12-06"), nil))
	require.True(t, IsWorkingDay(d("2026-12-08"), hol))
}

func TestOnHoldBoundary(t *testing.T) {
	eff := dp("2026-12-09")
	require.True(t, OnHold(eff, d("2026-12-08")), "the day before: held")
	require.False(t, OnHold(eff, d("2026-12-09")), "on the effective day: usable")
	require.False(t, OnHold(eff, d("2026-12-10")), "after: usable")
	require.False(t, OnHold(nil, d("2020-01-01")), "no hold date: usable")
	// times of day do not matter, only the date
	require.False(t, OnHold(eff, d("2026-12-09").Add(23*time.Hour)))
	require.True(t, OnHold(eff, d("2026-12-08").Add(23*time.Hour+59*time.Minute)))
}

func TestResolveEffectiveAndPending(t *testing.T) {
	old := acct("1111", nil, "2025-01-01")
	next := acct("2222", dp("2026-12-09"), "2026-12-04")

	r := Resolve([]Account{old, next}, d("2026-12-08"))
	require.Equal(t, "1111", r.Effective.Last4, "before the effective date the previous account is paid")
	require.Equal(t, "2222", r.Pending.Last4)

	r = Resolve([]Account{old, next}, d("2026-12-09"))
	require.Equal(t, "2222", r.Effective.Last4, "on the effective date the new account is paid")
	require.Nil(t, r.Pending)

	r = Resolve([]Account{next}, d("2026-12-08"))
	require.Nil(t, r.Effective, "no prior account: nothing may be paid")
	require.Equal(t, "2222", r.Pending.Last4)
	require.True(t, r.HasAny)

	r = Resolve(nil, d("2026-12-08"))
	require.Nil(t, r.Effective)
	require.Nil(t, r.Pending)
	require.False(t, r.HasAny)
}

func TestResolveMultipleChangesLatestWinsOnlyOnceEffective(t *testing.T) {
	a := acct("AAAA", nil, "2025-01-01")
	b := acct("BBBB", dp("2026-12-09"), "2026-12-04")
	c := acct("CCCC", dp("2026-12-10"), "2026-12-05") // changed again inside B's window
	rows := []Account{c, a, b}                        // order of the rows must not matter

	for day, want := range map[string]string{"2026-12-05": "AAAA", "2026-12-08": "AAAA", "2026-12-09": "BBBB", "2026-12-10": "CCCC", "2027-01-01": "CCCC"} {
		require.Equal(t, want, Resolve(rows, d(day)).Effective.Last4, day)
	}
	require.Equal(t, "CCCC", Resolve(rows, d("2026-12-08")).Pending.Last4, "the newest change is the pending one")
	require.Equal(t, "CCCC", Resolve(rows, d("2026-12-09")).Pending.Last4)
	require.Nil(t, Resolve(rows, d("2026-12-10")).Pending)
}

func TestResolveTiesUseNewestCreated(t *testing.T) {
	x := acct("XXXX", dp("2026-12-01"), "2026-11-26")
	y := acct("YYYY", dp("2026-12-01"), "2026-11-27")
	require.Equal(t, "YYYY", Resolve([]Account{x, y}, d("2026-12-05")).Effective.Last4)
	n1 := acct("N111", nil, "2025-01-01")
	n2 := acct("N222", nil, "2025-02-01")
	require.Equal(t, "N222", Resolve([]Account{n1, n2}, d("2026-12-05")).Effective.Last4)
}

func TestNameMatches(t *testing.T) {
	require.True(t, NameMatches("ADEWALE KAZEEM NOIBI", "Kazeem", "Adewale", "", ""))
	require.True(t, NameMatches("Okafor, Amina", "Amina", "Okafor", "", "Amina Okafor-Bello"))
	require.False(t, NameMatches("Somebody Else", "Amina", "Okafor", "", ""))
	require.False(t, NameMatches("Amina Someone", "Amina", "Okafor", "", ""), "one shared part is not enough")
	require.True(t, NameMatches("Cher", "Cher", "", "", ""), "a single name only needs itself")
	require.True(t, NameMatches("Anyone", "", "", "", ""), "no known name: nothing to compare")
}

func TestNormaliseAndCodes(t *testing.T) {
	n, err := Normalise(" 0123-4567 89 ")
	require.NoError(t, err)
	require.Equal(t, "0123456789", n)
	_, err = Normalise("12345")
	require.Error(t, err)
	_, err = Normalise("12345!7890")
	require.Error(t, err)
	require.Equal(t, "058", CodeFor("Guaranty Trust Bank"))
	require.Equal(t, "", CodeFor("Unknown Bank"))
	require.Equal(t, "****1234", Mask("1234"))
	require.Equal(t, "", Mask(""))
}
