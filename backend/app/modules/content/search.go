package content

import (
	"context"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/clean"
	"crayhr/app/lib/content/searchreg"
	"crayhr/app/lib/content/sqlb"
)

// SearchRateLimit is the per user and IP budget of /search.
func SearchRateLimit() contractshttp.Middleware { return core.RateLimit("search", 60, time.Minute) }

func hitsFrom(ctx context.Context, db core.DBTX, q string, args []any, typ, href string) ([]searchreg.Hit, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []searchreg.Hit{}
	for rows.Next() {
		var id uuid.UUID
		var title, sub string
		if err := rows.Scan(&id, &title, &sub); err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, searchreg.Hit{ID: id.String(), Type: typ, Title: title, Subtitle: sub, Href: href + id.String()})
	}
	return out, rows.Err()
}

// searchPeople is the built-in directory search, used until the people module registers its own provider.
// It exposes only directory fields (name, job title, department, work email) and never terminated staff.
func searchPeople(ctx context.Context, db core.DBTX, tenant uuid.UUID, q string, limit int) ([]searchreg.Hit, error) {
	like := sqlb.Like(q)
	return hitsFrom(ctx, db, `SELECT e.id, e.first_name || ' ' || e.last_name, e.job_title || coalesce(' · ' || d.name, '')
		FROM employees e LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		WHERE e.tenant_id=$1 AND e.status<>'terminated' AND (e.first_name || ' ' || e.last_name ILIKE $2 ESCAPE '\' OR e.work_email ILIKE $2 ESCAPE '\' OR e.job_title ILIKE $2 ESCAPE '\')
		ORDER BY (lower(e.first_name || ' ' || e.last_name) LIKE lower($4) || '%') DESC, lower(e.last_name), lower(e.first_name), e.id LIMIT $3`,
		[]any{tenant, like, limit, sqlb.Prefix(q)[:len(sqlb.Prefix(q))-1]}, "person", "/directory?person=")
}

func searchPolicies(ctx context.Context, db core.DBTX, v viewer, q string, limit int) ([]searchreg.Hit, error) {
	return hitsFrom(ctx, db, `SELECT p.id, p.title, p.category FROM policies p WHERE p.tenant_id=$1 AND p.status='published' AND p.title ILIKE $2 ESCAPE '\' AND `+
		audienceSQL("policy_audience", "policy_id", "p", "$4", "$5")+` ORDER BY lower(p.title), p.id LIMIT $3`,
		[]any{v.TenantID, sqlb.Like(q), limit, v.EntityID, v.DepartmentID}, "policy", "/policies?doc=")
}

func searchNews(ctx context.Context, db core.DBTX, v viewer, q string, limit int) ([]searchreg.Hit, error) {
	return hitsFrom(ctx, db, `SELECT n.id, n.title, left(n.summary, 120) FROM news_posts n WHERE n.tenant_id=$1 AND n.status='published' AND (n.title ILIKE $2 ESCAPE '\' OR n.summary ILIKE $2 ESCAPE '\') AND `+
		audienceSQL("news_audience", "post_id", "n", "$4", "$5")+` ORDER BY n.published_at DESC NULLS LAST, n.id LIMIT $3`,
		[]any{v.TenantID, sqlb.Like(q), limit, v.EntityID, v.DepartmentID}, "news", "/news/")
}

// Search handles GET /search?q=&limit=. Every group is tenant scoped by RLS plus an explicit tenant filter.
// People and courses come from the registry when a module registered a provider (see searchreg).
func Search(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	req := ctx.Request()
	q, err := clean.Query("q", req.Query("q"), 100)
	if err != nil {
		return core.Fail(ctx, err)
	}
	limit := req.QueryInt("limit", 5)
	if limit < 1 || limit > 10 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"limit": "must be between 1 and 10"}))
	}
	res := map[string][]searchreg.Hit{
		searchreg.GroupPeople: {}, searchreg.GroupPolicies: {}, searchreg.GroupCourses: {}, searchreg.GroupNews: {},
	}
	if q == "" {
		return core.OK(ctx, res)
	}
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := p.TenantID.String()
	run := func(group string, fallback func() ([]searchreg.Hit, error)) error {
		var hits []searchreg.Hit
		var err error
		if prov := searchreg.Get(group); prov != nil {
			hits, err = prov(ctx, db, tenant, q, limit)
		} else if fallback != nil {
			hits, err = fallback()
		}
		if err != nil {
			core.LogFor(ctx).Warn("search group failed", "group", group, "err", err.Error())
			return nil // one failing provider must not break the whole search
		}
		if len(hits) > limit {
			hits = hits[:limit]
		}
		if hits != nil {
			res[group] = hits
		}
		return nil
	}
	_ = run(searchreg.GroupPeople, func() ([]searchreg.Hit, error) { return searchPeople(ctx, db, p.TenantID, q, limit) })
	_ = run(searchreg.GroupPolicies, func() ([]searchreg.Hit, error) { return searchPolicies(ctx, db, v, q, limit) })
	_ = run(searchreg.GroupNews, func() ([]searchreg.Hit, error) { return searchNews(ctx, db, v, q, limit) })
	_ = run(searchreg.GroupCourses, nil)
	return core.OK(ctx, res)
}
