package payroll_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/modules/payroll"
	"crayhr/app/testkit"
)

type listCase struct {
	name, path string
	tok        func(a actors) string
	max        int64
}

func listCases(runID string) []listCase {
	fin := func(a actors) string { return a.fin.Access }
	return []listCase{
		{"runs", "/admin/payroll/runs?limit=%d", fin, 2},
		{"lines", "/admin/payroll/runs/" + runID + "/lines?limit=%d", fin, 3},
		{"pay-groups", "/admin/payroll/pay-groups?limit=%d", fin, 3},
		{"structures", "/admin/payroll/structures?limit=%d", fin, 3},
		{"bonuses", "/admin/payroll/bonuses?limit=%d", fin, 3},
		{"deductions", "/admin/payroll/deductions?limit=%d", fin, 3},
		{"loans", "/admin/payroll/loans?limit=%d", fin, 3},
		{"recurring", "/admin/payroll/recurring-items?limit=%d", fin, 3},
		{"profiles", "/admin/payroll/profiles?limit=%d", fin, 3},
		{"outbox", "/admin/payroll/ledger-outbox?limit=%d", fin, 3},
		{"inputs", "/admin/payroll/runs/" + runID + "/inputs?limit=%d", fin, 3},
		{"variance", "/admin/payroll/runs/" + runID + "/variance?limit=%d", fin, 4},
		{"my-payslips", "/me/payslips?limit=%d", func(a actors) string { return a.emp.Access }, 3},
	}
}

// TestListEndpointsDoNotQueryPerRow guards against N+1 queries: the number of statements is constant,
// whatever the page size.
func TestListEndpointsDoNotQueryPerRow(t *testing.T) {
	a := who(t)
	_, runID := approvedRun(t, a, "ERL", "2031-05")
	for _, c := range listCases(runID) {
		count := func(limit int) int64 {
			var st int
			n := payroll.CountQueries(func() { st = get(t, pf(c.path, limit), c.tok(a)).Status })
			require.Equal(t, 200, st, c.name)
			return n
		}
		small, large := count(2), count(50)
		require.Equal(t, small, large, "%s: statement count must not depend on page size", c.name)
		require.LessOrEqual(t, large, c.max, "%s uses %d statements", c.name, large)
		t.Logf("%-12s %d statements", c.name, large)
	}
}

func BenchmarkListEndpoints(b *testing.B) {
	tok := testkit.Demo(b, tn, "ngozi.amadi@cray.test").Access
	for _, c := range []struct{ name, path string }{
		{"runs", "/admin/payroll/runs?limit=50"},
		{"profiles", "/admin/payroll/profiles?limit=50"},
		{"pay-groups", "/admin/payroll/pay-groups?limit=50"},
		{"loans", "/admin/payroll/loans?limit=50"},
		{"ledger-outbox", "/admin/payroll/ledger-outbox?limit=50"},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				r := testkit.Do(b, testkit.Req{Path: c.path, Token: tok})
				if r.Status != 200 {
					b.Fatalf("%d %s", r.Status, r.Body)
				}
			}
		})
	}
}
