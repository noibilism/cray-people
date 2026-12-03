package people

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// Directory handles GET /directory?q=&entity=&dept=&location=. Public fields only; leavers and pre-hires are hidden.
func Directory(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	f, err := filterFromQuery(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	f.Directory, f.Sort, f.Status, f.Country, f.IDs, f.ManagerID = true, "name", "", "", nil, nil
	db := core.DBFor(ctx)
	recs, next, _, err := listEmployees(ctx, db, p.TenantID, nil, f, pq)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	out := make([]DirectoryPerson, len(recs))
	for i, e := range recs {
		out[i] = e.directoryPerson()
	}
	body := map[string]any{"data": out, "page": core.PageInfo{NextCursor: next, Limit: pq.Limit}}
	if len(pq.Cursor) == 0 {
		facets, err := directoryFacets(ctx, db, p.TenantID)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		body["facets"] = facets
	}
	return core.JSON(ctx, http.StatusOK, body)
}

// DirectoryGet handles GET /directory/{id}.
func DirectoryGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Person")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	e, err := getEmployee(ctx, db, p.TenantID, id, false)
	if err != nil || (e.Status != "active" && e.Status != "on_leave" && e.Status != "notice") {
		return core.Fail(ctx, core.ErrNotFound("Person"))
	}
	var reports int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employees WHERE tenant_id = $1 AND manager_id = $2 AND status IN ('active','on_leave','notice')`, p.TenantID, id).Scan(&reports); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, struct {
		DirectoryPerson
		ReportsCount int `json:"reports_count"`
	}{e.directoryPerson(), reports})
}

// OrgChart handles GET /org-chart?root=.
func OrgChart(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	var root *uuid.UUID
	if s := strings.TrimSpace(ctx.Request().Query("root")); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"root": "must be a valid id"}))
		}
		root = &id
	}
	nodes, err := orgChart(ctx, core.DBFor(ctx), p.TenantID, root)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, nodes)
}

// TeamList handles GET /team: the signed in manager's direct reports.
func TeamList(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	me, err := employeeIDForUser(ctx, db, p.TenantID, p.UserID)
	if err != nil {
		if ae := core.AsAppError(err); ae.Status == 404 {
			return core.PageReply(ctx, []teamMember{}, core.PageInfo{Limit: pq.Limit, Total: core.Total(0)})
		}
		return core.Fail(ctx, internal(err))
	}
	f := listFilter{Q: strings.TrimSpace(ctx.Request().Query("q")), ManagerID: &me, Current: true, Sort: "name"}
	if len([]rune(f.Q)) > 100 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "is too long"}))
	}
	recs, next, total, err := listEmployees(ctx, db, p.TenantID, nil, f, pq)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	out := make([]teamMember, len(recs))
	for i, e := range recs {
		out[i] = e.teamMember()
	}
	return core.PageReply(ctx, out, core.PageInfo{NextCursor: next, Total: total, Limit: pq.Limit})
}

// TeamSummary handles GET /team/{id}/summary. Anyone who is not a direct report of the caller is a 404.
func TeamSummary(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	me, err := employeeIDForUser(ctx, db, p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Employee"))
	}
	e, err := getEmployee(ctx, db, p.TenantID, id, false)
	if err != nil || !e.ManagerID.Valid || e.ManagerID.UUID != me || e.Status == "terminated" {
		return core.Fail(ctx, core.ErrNotFound("Employee"))
	}
	s, err := teamSummaryFor(ctx, db, p.TenantID, e)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, s)
}
