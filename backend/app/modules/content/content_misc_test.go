package content_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/content/searchreg"
	"crayhr/app/testkit"
)

func TestSearchGroupsLimitsAndIsolation(t *testing.T) {
	a := login(t)
	r := api(t, "GET", "/search?q=a", a.emp.Access, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	for _, g := range []string{"people", "policies", "courses", "news"} {
		require.Contains(t, d, g)
	}
	require.NotEmpty(t, d["people"], "a one letter query finds colleagues")
	require.LessOrEqual(t, len(d["people"].([]any)), 5)
	first := d["people"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "title", "type", "href"} {
		require.Contains(t, first, k)
	}
	// only directory fields: no email, phone, salary, national id in the hits
	for _, k := range []string{"work_email", "personal_email", "phone", "salary", "date_of_birth", "national_id"} {
		require.NotContains(t, string(r.Body), k)
	}

	pol := api(t, "GET", "/search?q=code%20of%20conduct", a.emp.Access, nil).Data()
	require.NotEmpty(t, pol["policies"])
	require.Equal(t, "policy", pol["policies"].([]any)[0].(map[string]any)["type"])
	nw := api(t, "GET", "/search?q=Welcome&limit=2", a.emp.Access, nil).Data()
	require.NotEmpty(t, nw["news"])
	require.LessOrEqual(t, len(nw["news"].([]any)), 2)

	// parameters are validated
	require.Equal(t, 422, api(t, "GET", "/search?q=a&limit=11", a.emp.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/search?q=a&limit=0", a.emp.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/search?q="+strings.Repeat("a", 101), a.emp.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/search?q=a%00b", a.emp.Access, nil).Status)
	empty := api(t, "GET", "/search", a.emp.Access, nil)
	require.Equal(t, 200, empty.Status)
	require.Empty(t, empty.Data()["people"])
	inj := api(t, "GET", "/search?q="+url.QueryEscape("' OR 1=1 --"), a.emp.Access, nil)
	require.Equal(t, 200, inj.Status)
	require.Empty(t, inj.Data()["people"])
	wild := api(t, "GET", "/search?q=%25", a.emp.Access, nil)
	require.Empty(t, wild.Data()["people"], "% is a literal, not a wildcard")
	require.Equal(t, 401, api(t, "GET", "/search?q=a", "", nil).Status)

	// tenants never see each other's people, policies or news
	unique := "Zxq" + testkit.Unique()
	id := newPolicy(t, a.hr.Access, map[string]any{"title": unique + " policy"})
	nid := idOf(api(t, "POST", "/admin/news", a.hr.Access, map[string]any{"title": unique + " news", "status": "published"}))
	mine := api(t, "GET", "/search?q="+unique, a.emp.Access, nil).Data()
	require.Len(t, mine["policies"], 1)
	require.Len(t, mine["news"], 1)
	require.Equal(t, id, mine["policies"].([]any)[0].(map[string]any)["id"])
	require.Equal(t, nid, mine["news"].([]any)[0].(map[string]any)["id"])
	theirs := api(t, "GET", "/search?q="+unique, a.acmeEmp.Access, nil)
	require.Equal(t, 200, theirs.Status)
	require.NotContains(t, string(theirs.Body), id)
	require.NotContains(t, string(theirs.Body), nid)
	cray := api(t, "GET", "/search?q=Tunde", a.acmeEmp.Access, nil)
	require.NotContains(t, string(cray.Body), "Tunde")
	// drafts and archived policies are not searchable by employees
	draft := idOf(api(t, "POST", "/admin/policies", a.hr.Access, map[string]any{"title": unique + " draft"}))
	require.NotContains(t, string(api(t, "GET", "/search?q="+unique+"%20draft", a.emp.Access, nil).Body), draft)
}

func TestSearchRegistryProvidersOverrideAndFailSafely(t *testing.T) {
	a := login(t)
	defer searchreg.Reset()
	searchreg.Register(searchreg.GroupCourses, func(ctx context.Context, db searchreg.DB, tenantID, q string, limit int) ([]searchreg.Hit, error) {
		require.NotEmpty(t, tenantID)
		return []searchreg.Hit{{ID: uuid.NewString(), Type: "course", Title: "Course about " + q, Href: "/learning/c1"}}, nil
	})
	got := api(t, "GET", "/search?q=safety", a.emp.Access, nil).Data()["courses"].([]any)
	require.Len(t, got, 1)
	require.Equal(t, "Course about safety", got[0].(map[string]any)["title"])
	// a provider replaces the built in people search
	searchreg.Register(searchreg.GroupPeople, func(ctx context.Context, db searchreg.DB, tenantID, q string, limit int) ([]searchreg.Hit, error) {
		return []searchreg.Hit{{ID: uuid.NewString(), Type: "person", Title: "Registered Person"}}, nil
	})
	require.Equal(t, "Registered Person", api(t, "GET", "/search?q=a", a.emp.Access, nil).Data()["people"].([]any)[0].(map[string]any)["title"])
	// a provider that fails (or over-delivers) never breaks the search
	searchreg.Register(searchreg.GroupCourses, func(ctx context.Context, db searchreg.DB, tenantID, q string, limit int) ([]searchreg.Hit, error) {
		hits := make([]searchreg.Hit, 20)
		for i := range hits {
			hits[i] = searchreg.Hit{ID: uuid.NewString(), Title: "many"}
		}
		return hits, nil
	})
	require.Len(t, api(t, "GET", "/search?q=a&limit=3", a.emp.Access, nil).Data()["courses"], 3, "results are capped per group")
	searchreg.Reset()
	require.Nil(t, searchreg.Get(searchreg.GroupCourses))
	require.Empty(t, api(t, "GET", "/search?q=a", a.emp.Access, nil).Data()["courses"])
}

func TestWidgets(t *testing.T) {
	a := login(t)
	r := api(t, "GET", "/feed/widgets", a.emp.Access, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	for _, k := range []string{"celebrations", "new_joiners", "upcoming_holidays", "tasks"} {
		require.Contains(t, d, k)
		_, isList := d[k].([]any)
		require.True(t, isList, k)
	}
	require.NotEmpty(t, d["tasks"], "Tunde has a policy to sign")
	task := d["tasks"].([]any)[0].(map[string]any)
	require.Contains(t, task["id"], "policy:")
	require.Contains(t, task["href"], "/policies?doc=")
	hols := d["upcoming_holidays"].([]any)
	require.NotEmpty(t, hols)
	for _, h := range hols {
		require.Contains(t, h, "date")
	}
	// only public fields appear: no dates of birth, emails, phones or pay
	for _, k := range []string{"date_of_birth", "personal_email", "phone", "salary", "work_email"} {
		require.NotContains(t, string(r.Body), k)
	}
	// anniversaries are computed from start dates; make one land today
	emp := employeeOf(t, tenant, "chidi.eze@cray.test")
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `UPDATE employees SET start_date = (current_date - interval '3 years')::date WHERE id=$1`, emp)
		return err
	})
	cel := api(t, "GET", "/feed/widgets", a.emp.Access, nil).Data()["celebrations"].([]any)
	found := false
	for _, c := range cel {
		m := c.(map[string]any)
		if m["id"] == emp.String() {
			found = true
			require.Equal(t, "anniversary", m["kind"])
			require.Contains(t, m["label"], "3-year")
		}
	}
	require.True(t, found, "%v", cel)
	// a joiner starting soon is announced with title and location only
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `UPDATE employees SET start_date = current_date WHERE id=$1`, emp)
		return err
	})
	nj := api(t, "GET", "/feed/widgets", a.emp.Access, nil).Data()["new_joiners"].([]any)
	require.NotEmpty(t, nj)
	for _, j := range nj {
		require.Contains(t, j, "title")
		require.Contains(t, j, "location")
		require.NotContains(t, j, "email")
	}
	// the other tenant gets its own widgets
	ac := api(t, "GET", "/feed/widgets", a.acmeEmp.Access, nil)
	require.Equal(t, 200, ac.Status, string(ac.Body))
	require.NotContains(t, string(ac.Body), "Tunde")
	// restore the demo data
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `UPDATE employees SET start_date = (current_date - interval '2 years')::date WHERE id=$1`, emp)
		return err
	})
}

func TestNotificationFanOutFromDomainEvents(t *testing.T) {
	a := login(t)
	_ = a
	tunde := employeeOf(t, tenant, "tunde.bello@cray.test")
	tid := testkit.TenantID(t, tenant)
	count := func(kind string) int { return notificationCount(t, kind, "%") }
	emit := func(name string, payload map[string]any) {
		inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
			return core.Emit(ctx, db, tid, core.DomainEvent{Name: name, ObjectType: "test", ObjectID: uuid.New(), Payload: payload})
		})
	}
	for _, c := range []struct{ event, kind string }{
		{"asset.assigned", "asset.assigned"}, {"asset.returned", "asset.returned"}, {"course.assigned", "course.assigned"}, {"expense.paid", "expense.paid"},
	} {
		before := count(c.kind)
		emit(c.event, map[string]any{"employee_id": tunde.String(), "asset_tag": "TAG-1"})
		require.Equal(t, before+1, count(c.kind), c.event)
	}
	// events without a usable employee are ignored, never an error
	emit("asset.assigned", map[string]any{})
	emit("asset.assigned", map[string]any{"employee_id": "nope"})
	emit("course.assigned", map[string]any{"employee_id": uuid.NewString()})
	// an employee without a login simply gets nothing
	var noLogin uuid.UUID
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT id FROM employees WHERE user_id IS NULL AND status='active' LIMIT 1`).Scan(&noLogin)
	})
	before := count("asset.assigned")
	emit("asset.assigned", map[string]any{"employee_id": noLogin.String()})
	require.Equal(t, before, count("asset.assigned"))
	// payroll paid: everybody in the entity with a login
	var ent uuid.UUID
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT entity_id FROM employees WHERE id=$1`, tunde).Scan(&ent)
	})
	before = count("payroll.run.paid")
	emit("payroll.run.paid", map[string]any{"entity_id": ent.String(), "run_id": uuid.NewString()})
	require.Greater(t, count("payroll.run.paid"), before)
	emit("payroll.run.paid", map[string]any{})
	// leave and expense approvals are NOT fanned out here (their modules notify)
	b1, b2 := count("leave.approved"), count("expense.approved")
	emit("leave.approved", map[string]any{"employee_id": tunde.String()})
	emit("expense.approved", map[string]any{"employee_id": tunde.String()})
	require.Equal(t, b1, count("leave.approved"))
	require.Equal(t, b2, count("expense.approved"))
	// the employee reads the notification through core's API
	emp := testkit.Demo(t, tenant, "tunde.bello@cray.test")
	n := api(t, "GET", "/me/notifications?limit=5", emp.Access, nil)
	require.Equal(t, 200, n.Status, string(n.Body))
	require.NotEmpty(t, n.List())
}

func TestSeededIntranetShape(t *testing.T) {
	a := login(t)
	var news, cats, withAudience, comments, reactions, polls, policies int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		for q, dst := range map[string]*int{
			`SELECT count(*) FROM news_posts`:                   &news,
			`SELECT count(*) FROM news_categories`:              &cats,
			`SELECT count(DISTINCT post_id) FROM news_audience`: &withAudience,
			`SELECT count(*) FROM feed_comments`:                &comments,
			`SELECT count(*) FROM feed_reactions`:               &reactions,
			`SELECT count(*) FROM feed_posts WHERE kind='poll'`: &polls,
			`SELECT count(*) FROM policies`:                     &policies,
		} {
			if err := db.QueryRowContext(ctx, q).Scan(dst); err != nil {
				return err
			}
		}
		return nil
	})
	require.GreaterOrEqual(t, news, 30)
	require.GreaterOrEqual(t, cats, 7)
	require.Positive(t, withAudience)
	require.Greater(t, comments, 50)
	require.Greater(t, reactions, 1000)
	require.GreaterOrEqual(t, polls, 3)
	require.GreaterOrEqual(t, policies, 25)
	// the admin list sees drafts and archived posts the employees do not
	st := map[string]bool{}
	for _, x := range api(t, "GET", "/admin/news?limit=100", a.hr.Access, nil).List() {
		st[x.(map[string]any)["status"].(string)] = true
	}
	require.True(t, st["published"] && st["draft"] && st["archived"], "%v", st)
	// seeded news carries category, author and read time
	n := api(t, "GET", "/news?limit=5", a.emp.Access, nil).List()[0].(map[string]any)
	require.NotNil(t, n["category"])
	require.NotNil(t, n["author"])
	require.GreaterOrEqual(t, n["read_minutes"], float64(1))
	// the moderation queue has demo items
	require.NotEmpty(t, api(t, "GET", "/admin/feed/reports?status=open", a.hr.Access, nil).List())
}

func TestListEndpointsAreBounded(t *testing.T) {
	a := login(t)
	for _, p := range []string{"/news", "/feed", "/policies"} {
		r := api(t, "GET", p+"?limit=500", a.emp.Access, nil)
		require.Equal(t, 200, r.Status, p)
		require.LessOrEqual(t, len(r.List()), 100, p)
		require.Equal(t, 422, api(t, "GET", p+"?limit=0", a.emp.Access, nil).Status, p)
		require.Equal(t, 422, api(t, "GET", p+"?limit=abc", a.emp.Access, nil).Status, p)
	}
	for _, p := range []string{"/admin/news", "/admin/policies", "/admin/feed/posts", "/admin/feed/reports"} {
		r := api(t, "GET", p+"?limit=500", a.hr.Access, nil)
		require.Equal(t, 200, r.Status, p)
		require.LessOrEqual(t, len(r.List()), 100, p)
	}
	// news list does not ship article bodies, the detail does
	l := api(t, "GET", "/news?limit=1", a.emp.Access, nil).List()[0].(map[string]any)
	require.Empty(t, l["body"])
	d := api(t, "GET", "/news/"+l["id"].(string), a.emp.Access, nil)
	require.NotEmpty(t, d.Data()["body"])
}

func BenchmarkFeed(b *testing.B) {
	emp := testkit.Demo(b, tenant, "tunde.bello@cray.test")
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/feed?limit=20", emp.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkNewsList(b *testing.B) {
	emp := testkit.Demo(b, tenant, "tunde.bello@cray.test")
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/news?limit=50", emp.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkPolicies(b *testing.B) {
	emp := testkit.Demo(b, tenant, "tunde.bello@cray.test")
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/policies?limit=50", emp.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkAdminPolicies(b *testing.B) {
	hr := testkit.Demo(b, tenant, "amina.okafor@cray.test")
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/admin/policies?limit=100", hr.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	emp := testkit.Demo(b, tenant, "tunde.bello@cray.test")
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/search?q=an", emp.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkWidgets(b *testing.B) {
	emp := testkit.Demo(b, tenant, "tunde.bello@cray.test")
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/feed/widgets", emp.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}
