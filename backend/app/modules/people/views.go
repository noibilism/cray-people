package people

import (
	"context"

	"github.com/google/uuid"

	"crayhr/app/core"
)

func (e *empRec) directoryPerson() DirectoryPerson {
	name := e.name()
	if e.Preferred != "" {
		name = fullName(e.Preferred, e.Last)
	}
	return DirectoryPerson{
		ID: e.ID.String(), Name: name, FirstName: e.First, LastName: e.Last, Title: e.Title, Department: e.Dept, DepartmentPath: e.DeptPath, Location: e.Loc, Entity: e.EntityName,
		Email: e.Email, Phone: e.Phone, ManagerID: uuidStrPtr(e.ManagerID), ManagerName: e.ManagerName, StartDate: dateStr(e.Start),
	}
}

func (e *empRec) personRow() PersonRow {
	return PersonRow{
		ID: e.ID.String(), EmployeeNo: e.Number, FirstName: e.First, LastName: e.Last, Name: e.name(), Email: e.Email, JobTitle: e.Title, Department: e.Dept, DepartmentPath: e.DeptPath,
		DepartmentID: uuidStrPtr(e.DeptID), EntityID: e.EntityID.String(), EntityName: e.EntityName, EntityCode: e.EntityCode, Location: e.Loc,
		Country: e.Country, Status: apiStatus(e.Status), StatusRaw: e.Status, EmploymentType: e.EmpType, StartDate: dateStr(e.Start), LastDay: dateStrPtr(e.End),
		ManagerID: uuidStrPtr(e.ManagerID), ManagerName: e.ManagerName,
	}
}

type facet struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code,omitempty"`
	// departments only: the hierarchy, so a picker can indent and a filter can say which parent it rolls up to
	Path     string  `json:"path,omitempty"`
	Depth    int     `json:"depth,omitempty"`
	ParentID *string `json:"parent_id,omitempty"`
}

// directoryFacets returns the filter choices (three small indexed queries, first page only).
func directoryFacets(ctx context.Context, db core.DBTX, tenant uuid.UUID) (map[string][]facet, error) {
	out := map[string][]facet{}
	for _, f := range []struct{ key, q string }{
		{"entities", `SELECT id::text, name, code FROM entities WHERE tenant_id = $1 AND status = 'active' ORDER BY name`},
		{"departments", `SELECT d.id::text, d.name, d.code, dp.path, dp.depth, d.parent_id::text FROM departments d JOIN department_paths dp ON dp.tenant_id = d.tenant_id AND dp.id = d.id
			WHERE d.tenant_id = $1 AND d.active ORDER BY lower(dp.path), d.id`},
		{"locations", `SELECT id::text, name, code FROM locations WHERE tenant_id = $1 AND active ORDER BY name`},
	} {
		rows, err := db.QueryContext(ctx, f.q, tenant)
		if err != nil {
			return nil, err
		}
		list := []facet{}
		for rows.Next() {
			var x facet
			var err error
			if f.key == "departments" {
				err = rows.Scan(&x.ID, &x.Name, &x.Code, &x.Path, &x.Depth, &x.ParentID)
			} else {
				err = rows.Scan(&x.ID, &x.Name, &x.Code)
			}
			if err != nil {
				rows.Close()
				return nil, err
			}
			list = append(list, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out[f.key] = list
	}
	return out, nil
}

// ---------- org chart ----------

type orgNode struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Title        string  `json:"title"`
	AvatarURL    *string `json:"avatar_url"`
	ManagerID    *string `json:"manager_id"`
	ReportsCount int     `json:"reports_count"`
}

const orgCols = `e.id, e.first_name, e.last_name, e.job_title, e.manager_id,
 (SELECT count(*) FROM employees r WHERE r.tenant_id = e.tenant_id AND r.manager_id = e.id AND r.status IN ('active','on_leave','notice'))`

func scanOrg(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]orgNode, error) {
	var out []orgNode
	for rows.Next() {
		var n orgNode
		var first, last string
		var mgr uuid.NullUUID
		var id uuid.UUID
		if err := rows.Scan(&id, &first, &last, &n.Title, &mgr, &n.ReportsCount); err != nil {
			return nil, err
		}
		n.ID, n.Name, n.ManagerID = id.String(), fullName(first, last), uuidStrPtr(mgr)
		out = append(out, n)
	}
	return out, rows.Err()
}

// orgChart returns a flat list of nodes (the client builds the tree from manager_id). With a root it holds the
// management chain above the root and two levels below; without one, the people at the top and their reports.
func orgChart(ctx context.Context, db core.DBTX, tenant uuid.UUID, root *uuid.UUID) ([]orgNode, error) {
	if root != nil {
		var visible bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE tenant_id = $1 AND id = $2 AND status IN ('active','on_leave','notice'))`, tenant, *root).Scan(&visible); err != nil {
			return nil, err
		}
		if !visible {
			return nil, core.ErrNotFound("Employee")
		}
		rows, err := db.QueryContext(ctx, `WITH RECURSIVE up AS (
			SELECT id, manager_id, 0 AS lvl FROM employees WHERE tenant_id = $1 AND id = $2
			UNION ALL
			SELECT p.id, p.manager_id, u.lvl + 1 FROM employees p JOIN up u ON p.tenant_id = $1 AND p.id = u.manager_id WHERE u.lvl < 8
		), down AS (
			SELECT id, 0 AS lvl FROM employees WHERE tenant_id = $1 AND id = $2
			UNION ALL
			SELECT c.id, d.lvl + 1 FROM employees c JOIN down d ON c.tenant_id = $1 AND c.manager_id = d.id WHERE d.lvl < 2 AND c.status IN ('active','on_leave','notice')
		), ids AS (SELECT id FROM up UNION SELECT id FROM down)
		SELECT `+orgCols+` FROM employees e JOIN ids ON ids.id = e.id WHERE e.tenant_id = $1 AND e.status IN ('active','on_leave','notice')
		ORDER BY lower(e.last_name), lower(e.first_name), e.id LIMIT 500`, tenant, *root)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanOrg(rows)
	}
	rows, err := db.QueryContext(ctx, `SELECT `+orgCols+` FROM employees e WHERE e.tenant_id = $1 AND e.manager_id IS NULL AND e.status IN ('active','on_leave','notice')
		ORDER BY 6 DESC, lower(e.last_name), e.id LIMIT 60`, tenant)
	if err != nil {
		return nil, err
	}
	roots, err := scanOrg(rows)
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return []orgNode{}, nil
	}
	ids := make([]uuid.UUID, len(roots))
	for i, r := range roots {
		ids[i], _ = uuid.Parse(r.ID)
	}
	rows, err = db.QueryContext(ctx, `SELECT `+orgCols+` FROM employees e WHERE e.tenant_id = $1 AND e.manager_id = ANY($2::uuid[]) AND e.status IN ('active','on_leave','notice')
		ORDER BY lower(e.last_name), e.id LIMIT 600`, tenant, uuidArray(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	kids, err := scanOrg(rows)
	if err != nil {
		return nil, err
	}
	return append(roots, kids...), nil
}

// ---------- team ----------

type teamMember struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	FirstName      string  `json:"first_name"`
	LastName       string  `json:"last_name"`
	Title          string  `json:"title"`
	Department     string  `json:"department"`
	DepartmentPath string  `json:"department_path"`
	Email          string  `json:"email"`
	Phone          string  `json:"phone"`
	Status         string  `json:"status"`
	StartDate      string  `json:"start_date"`
	LastDay        *string `json:"last_day"`
	ProbationEnd   *string `json:"probation_end"`
	AvatarURL      *string `json:"avatar_url"`
}

func (e *empRec) teamMember() teamMember {
	return teamMember{ID: e.ID.String(), Name: e.name(), FirstName: e.First, LastName: e.Last, Title: e.Title, Department: e.Dept, DepartmentPath: e.DeptPath, Email: e.Email, Phone: e.Phone,
		Status: apiStatus(e.Status), StartDate: dateStr(e.Start), LastDay: dateStrPtr(e.End), ProbationEnd: dateStrPtr(e.Probation)}
}

type teamSummary struct {
	teamMember
	Entity         string       `json:"entity"`
	Location       string       `json:"location"`
	Country        string       `json:"country"`
	EmploymentType string       `json:"employment_type"`
	ManagerName    string       `json:"manager_name"`
	TenureDays     int          `json:"tenure_days"`
	OnProbation    bool         `json:"on_probation"`
	ReportsCount   int          `json:"reports_count"`
	Moves          []historyOut `json:"moves"`
}

// teamSummaryFor builds the manager's view of a direct report. The caller has already proved the relationship.
func teamSummaryFor(ctx context.Context, db core.DBTX, tenant uuid.UUID, e *empRec) (*teamSummary, error) {
	var reports int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employees WHERE tenant_id = $1 AND manager_id = $2 AND status <> 'terminated'`, tenant, e.ID).Scan(&reports); err != nil {
		return nil, err
	}
	moves, err := listMoves(ctx, db, tenant, e.ID)
	if err != nil {
		return nil, err
	}
	days := int(today().Sub(e.Start).Hours() / 24)
	if days < 0 {
		days = 0
	}
	return &teamSummary{teamMember: e.teamMember(), Entity: e.EntityName, Location: e.Loc, Country: e.Country, EmploymentType: e.EmpType, ManagerName: e.ManagerName,
		TenureDays: days, OnProbation: e.Probation.Valid && !e.Probation.Time.Before(today()) && e.Status == "active", ReportsCount: reports, Moves: moves}, nil
}

func listMoves(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) ([]historyOut, error) {
	hs, err := listHistory(ctx, db, tenant, emp, 50)
	if err != nil {
		return nil, err
	}
	out := []historyOut{}
	for _, h := range hs {
		if h.State != "applied" || !(h.Kind == "hired" || h.Kind == "promotion" || h.Kind == "transfer") {
			continue
		}
		h.Changes, h.Reason, h.By = nil, nil, ""
		out = append(out, h)
		if len(out) == 5 {
			break
		}
	}
	return out, nil
}
