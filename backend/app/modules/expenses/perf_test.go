package expenses_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/modules/expenses"
	"crayhr/app/testkit"
)

// Each list endpoint issues a constant number of statements however large the page.
func TestListQueryCounts(t *testing.T) {
	cases := []struct {
		name, email, path string
		budget            int
	}{
		{"me list", tunde, "/me/expenses?limit=%d", 3},
		{"team list", kwame, "/team/expenses?limit=%d", 4},
		{"admin queue", ngozi, "/admin/expenses?limit=%d", 4},
		{"history", ngozi, "/admin/expenses/history?limit=%d", 4},
		{"stats", ngozi, "/admin/expenses/stats?limit=%d", 10},
		{"categories", ngozi, "/admin/expenses/categories?limit=%d", 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			token := tok(t, "cray", c.email)
			run := func(limit int) int {
				var st int
				n := expenses.CountQueries(func() {
					st = testkit.Do(t, testkit.Req{Path: fmt.Sprintf(c.path, limit), Token: token}).Status
				})
				require.Equal(t, 200, st)
				return n
			}
			small, large := run(5), run(100)
			require.Equal(t, small, large, "query count must not grow with page size")
			require.LessOrEqual(t, large, c.budget)
		})
	}
}

func BenchmarkAdminQueue(b *testing.B) {
	token := tok(b, "cray", ngozi)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testkit.Do(b, testkit.Req{Path: "/admin/expenses?limit=50", Token: token})
	}
}

func BenchmarkHistory(b *testing.B) {
	token := tok(b, "cray", ngozi)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testkit.Do(b, testkit.Req{Path: "/admin/expenses/history?limit=50", Token: token})
	}
}
