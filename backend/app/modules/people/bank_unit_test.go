package people

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAccountNameMatches(t *testing.T) {
	require.True(t, accountNameMatches("ADEWALE KAZEEM NOIBI", "Kazeem", "Adewale", "", ""))
	require.True(t, accountNameMatches("Okafor, Amina", "Amina", "Okafor", "", "Amina Okafor-Bello"))
	require.False(t, accountNameMatches("Somebody Else", "Amina", "Okafor", "", ""))
	require.False(t, accountNameMatches("Amina Someone", "Amina", "Okafor", "", ""), "one shared part is not enough")
	require.True(t, accountNameMatches("Cher", "Cher", "", "", ""), "a single name only needs itself")
	require.True(t, accountNameMatches("Anyone", "", "", "", ""), "no known name: nothing to compare")
}

func TestAddWorkingDays(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	require.Equal(t, d("2026-12-09"), addWorkingDays(d("2026-12-04"), 3), "Fri + 3 = Wed")
	require.Equal(t, d("2026-12-03"), addWorkingDays(d("2026-11-30"), 3), "Mon + 3 = Thu")
	require.Equal(t, d("2026-12-09"), addWorkingDays(d("2026-12-05"), 3), "Sat + 3 = Wed")
	require.Equal(t, d("2026-12-04"), addWorkingDays(d("2026-12-04"), 0))
}
