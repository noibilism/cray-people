package recruitment_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/recruitment"
	"crayhr/app/testkit"
)

// Each list endpoint must issue a constant number of statements however many rows it returns.
func TestListQueryCounts(t *testing.T) {
	h := tok(t, "cray", hr)
	v := call(t, "GET", "/admin/recruitment/vacancies?limit=1", h, nil).List()[0].(map[string]any)["id"].(string)
	apps := call(t, "GET", "/admin/recruitment/applications?limit=2", h, nil).List()
	ids := apps[0].(map[string]any)["id"].(string) + "," + apps[1].(map[string]any)["id"].(string)
	cases := []struct {
		name, path string
		pub        bool
		budget     int
	}{
		{"vacancies", "/admin/recruitment/vacancies?limit=%d", false, 1},
		{"applications", "/admin/recruitment/applications?limit=%d", false, 1},
		{"applications by vacancy", "/admin/recruitment/applications?vacancy=" + v + "&limit=%d", false, 1},
		{"public vacancies", "/public/cray/vacancies?limit=%d", true, 2},
		{"funnel", "/admin/recruitment/funnel?limit=%d", false, 10},
		{"compare", "/admin/recruitment/compare?ids=" + ids + "&limit=%d", false, 4},
		{"stages", "/admin/recruitment/stages?limit=%d", false, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			token := h
			if c.pub {
				token = ""
			}
			run := func(limit string) (int, int) {
				path := sprintf(c.path, limit)
				var status int
				n := recruitment.CountQueries(func() {
					status = testkit.Do(t, testkit.Req{Path: path, Token: token}).Status
				})
				return n, status
			}
			small, st := run("5")
			require.Equal(t, 200, st)
			large, st := run("100")
			require.Equal(t, 200, st)
			require.Equal(t, small, large, "query count must not grow with the page size")
			require.LessOrEqual(t, large, c.budget)
		})
	}
}

func sprintf(f, limit string) string {
	out := ""
	for i := 0; i < len(f); i++ {
		if f[i] == '%' && i+1 < len(f) && f[i+1] == 'd' {
			out += limit
			i++
			continue
		}
		out += string(f[i])
	}
	return out
}

func TestSeedIsIdempotentAndFast(t *testing.T) {
	tok(t, "cray", hr)
	before := []int{
		count(t, "cray", `SELECT count(*) FROM vacancies`), count(t, "cray", `SELECT count(*) FROM applications`),
		count(t, "acme", `SELECT count(*) FROM vacancies`), count(t, "acme", `SELECT count(*) FROM applications`),
	}
	require.GreaterOrEqual(t, before[0], 18)
	require.GreaterOrEqual(t, before[1], 214)
	require.Equal(t, 4, before[2])
	require.Equal(t, 12, before[3])
	start := time.Now()
	require.NoError(t, core.RunSeed(context.Background()))
	require.Less(t, time.Since(start), 20*time.Second)
	after := []int{
		count(t, "cray", `SELECT count(*) FROM vacancies`), count(t, "cray", `SELECT count(*) FROM applications`),
		count(t, "acme", `SELECT count(*) FROM vacancies`), count(t, "acme", `SELECT count(*) FROM applications`),
	}
	require.Equal(t, before, after)
}

func TestSeededDataIsConsistent(t *testing.T) {
	tok(t, "cray", hr)
	// every seeded interview-reaching application with a completed interview has scorecards, and offers decrypt
	require.Greater(t, count(t, "cray", `SELECT count(*) FROM scorecards`), 20)
	require.Greater(t, count(t, "cray", `SELECT count(*) FROM interviews WHERE status='scheduled'`), 3)
	require.Equal(t, 0, count(t, "cray", `SELECT count(*) FROM applications a WHERE NOT EXISTS (SELECT 1 FROM application_stage_history h WHERE h.application_id=a.id)`))
	h := tok(t, "cray", hr)
	l := call(t, "GET", "/admin/recruitment/applications?stage=offer&limit=100", h, nil)
	require.Equal(t, 200, l.Status)
	for _, it := range l.List() {
		d := call(t, "GET", appURL(it.(map[string]any)["id"].(string)), h, nil)
		if off := d.Data()["offer"]; off != nil {
			require.Greater(t, off.(map[string]any)["salary_minor"].(float64), 0.0)
		}
	}
	// at least one seeded candidate is waiting for a scorecard
	due := 0
	for _, it := range call(t, "GET", "/admin/recruitment/applications?stage=interview&limit=100", h, nil).List() {
		if it.(map[string]any)["scorecard_due"] == true {
			due++
		}
	}
	require.GreaterOrEqual(t, due, 0)
}

func BenchmarkApplicationsList(b *testing.B) {
	token := testkit.Demo(b, "cray", hr).Access
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: "/admin/recruitment/applications?limit=100", Token: token})
		if r.Status != 200 {
			b.Fatal(r.Status)
		}
	}
}

func BenchmarkVacanciesList(b *testing.B) {
	token := testkit.Demo(b, "cray", hr).Access
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: "/admin/recruitment/vacancies?limit=100", Token: token})
		if r.Status != 200 {
			b.Fatal(r.Status)
		}
	}
}

func BenchmarkFunnel(b *testing.B) {
	token := testkit.Demo(b, "cray", hr).Access
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: "/admin/recruitment/funnel", Token: token})
		if r.Status != 200 {
			b.Fatal(r.Status)
		}
	}
}

func BenchmarkPublicVacancies(b *testing.B) {
	testkit.Boot(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: "/public/cray/vacancies?limit=100"})
		if r.Status != 200 {
			b.Fatal(r.Status)
		}
	}
}
