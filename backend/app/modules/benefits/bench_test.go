package benefits_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func benchList(b *testing.B, who, path string) {
	tk := testkit.Demo(b, "cray", who)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: path, Token: tk.Access})
		require.Equal(b, 200, r.Status)
	}
}

func BenchmarkMyBenefits(b *testing.B) { benchList(b, "kwame.mensah@cray.test", "/me/benefits") }
func BenchmarkAdminPlans(b *testing.B) {
	benchList(b, "amina.okafor@cray.test", "/admin/benefits/plans?limit=100")
}
func BenchmarkAdminEnrolments(b *testing.B) {
	benchList(b, "amina.okafor@cray.test", "/admin/benefits/enrolments?limit=100")
}
func BenchmarkAdminDependants(b *testing.B) {
	benchList(b, "amina.okafor@cray.test", "/admin/benefits/dependants?limit=100")
}
func BenchmarkPremiums(b *testing.B) {
	benchList(b, "amina.okafor@cray.test", "/admin/benefits/premiums")
}
func BenchmarkOpenEnrolment(b *testing.B) {
	benchList(b, "amina.okafor@cray.test", "/admin/benefits/open-enrolment")
}

// A full page of every admin list must come back quickly; a slow page means a missing index or an N+1.
func TestListLatency(t *testing.T) {
	_, _, hr, _ := users(t)
	for _, p := range []string{"/admin/benefits/plans?limit=100", "/admin/benefits/providers?limit=100", "/admin/benefits/enrolments?limit=100", "/admin/benefits/dependants?limit=100", "/admin/benefits/premiums", "/admin/benefits/open-enrolment"} {
		start := time.Now()
		require.Equal(t, 200, get(t, hr, p).Status, p)
		require.Less(t, time.Since(start), 2*time.Second, p)
	}
}
