package timeoff_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

// Each list endpoint is a fixed number of queries whatever the page size; these benchmarks make a regression
// (an N+1) visible as a jump in ns/op between limit=10 and limit=100.
func benchList(b *testing.B, who, path string) {
	tk := testkit.Demo(b, "cray", who)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: path, Token: tk.Access})
		require.Equal(b, 200, r.Status)
	}
}

func BenchmarkMyRequests(b *testing.B) {
	benchList(b, "tunde.bello@cray.test", "/me/leave/requests?limit=100")
}
func BenchmarkMyBalances(b *testing.B) {
	benchList(b, "tunde.bello@cray.test", "/me/leave/balances")
}
func BenchmarkTeamRequests(b *testing.B) {
	benchList(b, "kwame.mensah@cray.test", "/team/leave/requests?limit=100")
}
func BenchmarkAdminRequests(b *testing.B) {
	benchList(b, "amina.okafor@cray.test", "/admin/leave/requests?limit=100")
}
func BenchmarkCalendarOrg(b *testing.B) {
	benchList(b, "amina.okafor@cray.test", "/calendar/team?scope=org&limit=100")
}
func BenchmarkHolidays(b *testing.B) { benchList(b, "tunde.bello@cray.test", "/holidays") }
