package learning

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

const validCompletion = `(x.status='completed' AND (x.expires_at IS NULL OR x.expires_at > now()))`

// AdminCompliance handles GET /admin/learning/compliance. A mandatory enrolment is compliant when it
// holds a completion that has not expired. The payload feeds the heatmap (departments by mandatory
// course) and the per course table, plus overall figures and the next certifications to expire.
func AdminCompliance(ctx contractshttp.Context) contractshttp.Response {
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	frag, sargs := scopeSQL(sc, 2)
	args := append([]any{core.TenantID(ctx)}, sargs...)
	db := core.DBFor(ctx)

	// per course
	rows, err := db.QueryContext(ctx, `SELECT c.id, c.title, count(*)::int, count(*) FILTER (WHERE `+validCompletion+`)::int,
		count(*) FILTER (WHERE NOT `+validCompletion+` AND x.due_date < current_date)::int
		FROM learn_enrolments x JOIN learn_courses c ON c.tenant_id=x.tenant_id AND c.id=x.course_id JOIN employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id
		WHERE x.tenant_id=$1 AND x.mandatory AND c.status='published' AND e.status IN ('active','on_leave','notice') AND `+frag+` GROUP BY c.id, c.title ORDER BY c.title, c.id`, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type crs struct {
		id             uuid.UUID
		title          string
		total, ok, odu int
	}
	var courses []crs
	tot, okAll, od := 0, 0, 0
	for rows.Next() {
		var c crs
		if err := rows.Scan(&c.id, &c.title, &c.total, &c.ok, &c.odu); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		courses = append(courses, c)
		tot, okAll, od = tot+c.total, okAll+c.ok, od+c.odu
	}
	rows.Close()
	list := make([]map[string]any, 0, len(courses))
	for _, c := range courses {
		list = append(list, map[string]any{"id": c.id, "title": c.title, "assigned": c.total, "completion_pct": CompliancePct(c.ok, c.total), "overdue": c.odu})
	}

	// heatmap: the 12 mandatory courses with most people assigned (ties by title) by department
	hcols := courses
	if len(hcols) > 12 {
		hcols = append([]crs(nil), courses...)
		sort.SliceStable(hcols, func(i, j int) bool { return hcols[i].total > hcols[j].total })
		hcols = hcols[:12]
		sort.SliceStable(hcols, func(i, j int) bool { return hcols[i].title < hcols[j].title })
	}
	colIdx := map[uuid.UUID]int{}
	cols := make([]string, len(hcols))
	for i, c := range hcols {
		colIdx[c.id], cols[i] = i, c.title
	}
	hrows, err := db.QueryContext(ctx, `SELECT coalesce(d.path,'No department'), x.course_id, count(*)::int, count(*) FILTER (WHERE `+validCompletion+`)::int
		FROM learn_enrolments x JOIN learn_courses c ON c.tenant_id=x.tenant_id AND c.id=x.course_id JOIN employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id
		LEFT JOIN department_paths d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		WHERE x.tenant_id=$1 AND x.mandatory AND c.status='published' AND e.status IN ('active','on_leave','notice') AND `+frag+` GROUP BY 1, 2 ORDER BY 1`, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type cell struct{ total, ok int }
	byDept := map[string][]cell{}
	var order []string
	for hrows.Next() {
		var dept string
		var cid uuid.UUID
		var t, o int
		if err := hrows.Scan(&dept, &cid, &t, &o); err != nil {
			hrows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		i, ok := colIdx[cid]
		if !ok {
			continue
		}
		if _, seen := byDept[dept]; !seen {
			byDept[dept] = make([]cell, len(hcols))
			order = append(order, dept)
		}
		byDept[dept][i] = cell{t, o}
	}
	hrows.Close()
	values := make([][]int, 0, len(order))
	for _, d := range order {
		row := make([]int, len(hcols))
		for i, c := range byDept[d] {
			if c.total > 0 {
				row[i] = Percent(c.ok, c.total)
			} else {
				row[i] = -1 // not assigned: the UI shows a dash
			}
		}
		values = append(values, row)
	}
	exp, err := expiringList(ctx, sc, 60, 10, 0)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, map[string]any{
		"overall_pct": CompliancePct(okAll, tot), "assigned": tot, "compliant": okAll, "overdue": od,
		"courses": list, "heatmap": map[string]any{"rows": nonNilStr(order), "cols": cols, "values": values}, "expiring": exp,
	})
}

func nonNilStr(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// expiringList returns certificates of mandatory enrolments that lapse within the next days (or have
// lapsed in the last 30 days and not been renewed), soonest first.
func expiringList(ctx contractshttp.Context, sc core.Scope, days, limit, offset int) ([]map[string]any, error) {
	frag, sargs := scopeSQL(sc, 4)
	args := append([]any{core.TenantID(ctx), days, limit}, sargs...)
	args = append(args, offset)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT k.id, e.id, e.first_name || ' ' || e.last_name, coalesce(d.name,''), c.id, c.title, k.expires_at,
		(k.expires_at::date - current_date)::int
		FROM learn_certificates k JOIN learn_enrolments x ON x.tenant_id=k.tenant_id AND x.id=k.enrolment_id AND x.completion_no=k.completion_no
		JOIN learn_courses c ON c.tenant_id=k.tenant_id AND c.id=k.course_id JOIN employees e ON e.tenant_id=k.tenant_id AND e.id=k.employee_id
		LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		WHERE k.tenant_id=$1 AND k.revoked_at IS NULL AND k.expires_at IS NOT NULL AND x.status='completed' AND c.status='published' AND e.status IN ('active','on_leave','notice')
		  AND k.expires_at < now() + make_interval(days => $2::int) AND k.expires_at > now() - interval '30 days' AND `+frag+`
		ORDER BY k.expires_at, k.id LIMIT $3 OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var kid, eid, cid uuid.UUID
		var name, dept, title string
		var at time.Time
		var left int
		if err := rows.Scan(&kid, &eid, &name, &dept, &cid, &title, &at, &left); err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, map[string]any{"certificate_id": kid, "employee_id": eid, "employee": name, "department": dept, "course_id": cid, "course": title,
			"expires_at": at, "days_left": left, "expired": left < 0})
	}
	return out, rows.Err()
}

// AdminExpiring handles GET /admin/learning/compliance/expiring?days=60&limit=&page=.
func AdminExpiring(ctx contractshttp.Context) contractshttp.Response {
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	days := 60
	if v := ctx.Request().Query("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"days": "must be between 1 and 365"}))
		}
		days = n
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	list, err := expiringList(ctx, sc, days, pq.Limit+1, pq.Offset)
	if err != nil {
		return core.Fail(ctx, err)
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(list) > pq.Limit {
		list = list[:pq.Limit]
		info.NextCursor = fmt.Sprint(pq.Offset/pq.Limit + 2)
	}
	return core.PageReply(ctx, list, info)
}
