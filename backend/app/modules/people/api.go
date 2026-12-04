package people

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// This file is the people module's exported read API for other modules (docs/CROSS-MODULE.md rule 2).

// EmployeeBrief is the small employee view other modules need for names, routing and filtering.
type EmployeeBrief struct {
	ID             uuid.UUID
	EmployeeNumber string
	FirstName      string
	LastName       string
	Name           string
	Email          string
	JobTitle       string
	EntityID       uuid.UUID
	EntityName     string
	DepartmentID   *uuid.UUID
	Department     string
	ManagerID      *uuid.UUID
	UserID         *uuid.UUID
	Status         string // database vocabulary: onboarding, active, on_leave, notice, terminated
	StartDate      time.Time
	EndDate        *time.Time
	Country        string
	PayCurrency    string
}

func (e *empRec) brief() EmployeeBrief {
	b := EmployeeBrief{ID: e.ID, EmployeeNumber: e.Number, FirstName: e.First, LastName: e.Last, Name: e.name(), Email: e.Email, JobTitle: e.Title,
		EntityID: e.EntityID, EntityName: e.EntityName, Department: e.Dept, DepartmentID: nullUUIDPtr(e.DeptID), ManagerID: nullUUIDPtr(e.ManagerID), UserID: nullUUIDPtr(e.UserID),
		Status: e.Status, StartDate: e.Start, Country: e.Country, PayCurrency: e.Currency}
	if e.End.Valid {
		t := e.End.Time
		b.EndDate = &t
	}
	return b
}

// EmployeeBriefByID returns one employee of the tenant (core.ErrNotFound when absent).
func EmployeeBriefByID(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (EmployeeBrief, error) {
	e, err := getEmployee(ctx, db, tenant, id, false)
	if err != nil {
		return EmployeeBrief{}, err
	}
	return e.brief(), nil
}

// EmployeeBriefByUser returns the employee linked to a login user.
func EmployeeBriefByUser(ctx context.Context, db core.DBTX, tenant, user uuid.UUID) (EmployeeBrief, error) {
	id, err := employeeIDForUser(ctx, db, tenant, user)
	if err != nil {
		return EmployeeBrief{}, err
	}
	return EmployeeBriefByID(ctx, db, tenant, id)
}

// EmployeeBriefs resolves many ids in one query (no N+1). Unknown ids are simply absent from the map.
func EmployeeBriefs(ctx context.Context, db core.DBTX, tenant uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]EmployeeBrief, error) {
	out := map[uuid.UUID]EmployeeBrief{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT `+empCols+empFrom+` WHERE e.tenant_id = $1 AND e.id = ANY($2::uuid[])`, tenant, uuidArray(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanEmp(rows)
		if err != nil {
			return nil, err
		}
		out[e.ID] = e.brief()
	}
	return out, rows.Err()
}

// DirectReports lists the people reporting to a manager (anyone who has not left), by name.
func DirectReports(ctx context.Context, db core.DBTX, tenant, manager uuid.UUID) ([]EmployeeBrief, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+empCols+empFrom+` WHERE e.tenant_id = $1 AND e.manager_id = $2 AND e.status <> 'terminated'
		ORDER BY lower(e.last_name), lower(e.first_name), e.id LIMIT 1000`, tenant, manager)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmployeeBrief
	for rows.Next() {
		e, err := scanEmp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e.brief())
	}
	return out, rows.Err()
}

// ManagerChain returns the management line above an employee, closest manager first (at most maxDepth, loops cut).
func ManagerChain(ctx context.Context, db core.DBTX, tenant, employee uuid.UUID, maxDepth int) ([]EmployeeBrief, error) {
	if maxDepth <= 0 || maxDepth > 20 {
		maxDepth = 20
	}
	rows, err := db.QueryContext(ctx, `WITH RECURSIVE chain AS (
		SELECT m.id, 1 AS depth FROM employees e JOIN employees m ON m.tenant_id = e.tenant_id AND m.id = e.manager_id WHERE e.tenant_id = $1 AND e.id = $2
		UNION ALL
		SELECT m.id, c.depth + 1 FROM chain c JOIN employees p ON p.tenant_id = $1 AND p.id = c.id JOIN employees m ON m.tenant_id = $1 AND m.id = p.manager_id WHERE c.depth < $3 AND m.id <> $2
	) SELECT `+empCols+`, c.depth `+empFrom+` JOIN chain c ON c.id = e.id WHERE e.tenant_id = $1 ORDER BY c.depth`, tenant, employee, maxDepth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmployeeBrief
	seen := map[uuid.UUID]bool{}
	for rows.Next() {
		var depth int
		e, err := scanEmp(rows, &depth)
		if err != nil {
			return nil, err
		}
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		out = append(out, e.brief())
	}
	return out, rows.Err()
}

// SearchHit is one global search result of the people module.
type SearchHit struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Href     string `json:"href"`
}

// Search finds current staff by name, email, title or employee number for the global search (the content module
// owns /search and calls this). It uses the tenant of ctx, returns public directory fields only and never fails
// the caller's transaction: a database error yields no hits.
func Search(ctx context.Context, db core.DBTX, q string, limit int) []SearchHit {
	q = strings.TrimSpace(q)
	if q == "" || limit <= 0 {
		return []SearchHit{}
	}
	if limit > 50 {
		limit = 50
	}
	tenant := core.TenantID(ctx)
	if tenant == uuid.Nil {
		return []SearchHit{}
	}
	if _, err := db.ExecContext(ctx, `SAVEPOINT people_search`); err != nil {
		return []SearchHit{}
	}
	f := listFilter{Q: q, Directory: true, Sort: "name"}
	recs, _, _, err := listEmployees(ctx, db, tenant, nil, f, core.PageQuery{Limit: limit, Cursor: nil, Page: 1})
	if err != nil {
		_, _ = db.ExecContext(ctx, `ROLLBACK TO SAVEPOINT people_search`)
		core.LogFor(ctx).Error("people search failed", "err", err.Error())
		return []SearchHit{}
	}
	_, _ = db.ExecContext(ctx, `RELEASE SAVEPOINT people_search`)
	out := make([]SearchHit, 0, len(recs))
	for _, e := range recs {
		sub := e.Title
		if e.Dept != "" {
			sub += " · " + e.Dept
		}
		out = append(out, SearchHit{Type: "person", ID: e.ID.String(), Title: e.directoryPerson().Name, Subtitle: sub, Href: "/directory?person=" + e.ID.String()})
	}
	return out
}

// ExpiringDoc is a document that expires soon (or has expired), for dashboards and reminders.
type ExpiringDoc struct {
	DocumentID   uuid.UUID
	EmployeeID   uuid.UUID
	EmployeeName string
	EntityID     uuid.UUID
	Type         string
	Name         string
	ExpiresAt    time.Time
	Expired      bool
}

// ExpiringDocuments lists documents that expire within withinDays (already expired ones included), soonest first.
func ExpiringDocuments(ctx context.Context, db core.DBTX, tenant uuid.UUID, withinDays, limit int) ([]ExpiringDoc, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := db.QueryContext(ctx, `SELECT d.id, d.employee_id, e.first_name || ' ' || e.last_name, e.entity_id, d.doc_type, d.name, d.expires_at
		FROM employee_documents d JOIN employees e ON e.tenant_id = d.tenant_id AND e.id = d.employee_id
		WHERE d.tenant_id = $1 AND d.deleted_at IS NULL AND d.expires_at IS NOT NULL AND d.expires_at <= $2 AND e.status <> 'terminated'
		ORDER BY d.expires_at, d.id LIMIT $3`, tenant, today().AddDate(0, 0, withinDays), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExpiringDoc
	for rows.Next() {
		var x ExpiringDoc
		if err := rows.Scan(&x.DocumentID, &x.EmployeeID, &x.EmployeeName, &x.EntityID, &x.Type, &x.Name, &x.ExpiresAt); err != nil {
			return nil, err
		}
		x.Expired = x.ExpiresAt.Before(today())
		out = append(out, x)
	}
	return out, rows.Err()
}

// Anniversary is a work anniversary for the intranet widgets.
type Anniversary struct {
	EmployeeID uuid.UUID
	Name       string
	Title      string
	StartDate  time.Time
	Years      int
}

// Anniversaries lists work anniversaries (1 year or more) falling between from and to (inclusive, same year window).
func Anniversaries(ctx context.Context, db core.DBTX, tenant uuid.UUID, from, to time.Time, limit int) ([]Anniversary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := db.QueryContext(ctx, `SELECT id, first_name || ' ' || last_name, job_title, start_date FROM employees
		WHERE tenant_id = $1 AND status IN ('active','on_leave','notice') AND start_date < $2::date - interval '300 days'
		AND to_char(start_date, 'MMDD') BETWEEN to_char($2::date, 'MMDD') AND to_char($3::date, 'MMDD')
		ORDER BY to_char(start_date, 'MMDD'), id LIMIT $4`, tenant, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Anniversary
	for rows.Next() {
		var a Anniversary
		if err := rows.Scan(&a.EmployeeID, &a.Name, &a.Title, &a.StartDate); err != nil {
			return nil, err
		}
		a.Years = from.Year() - a.StartDate.Year()
		if a.Years >= 1 {
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

// NewEmployee is the input of CreateEmployee (used by recruitment when an offer is accepted).
type NewEmployee struct {
	FirstName, LastName, Email            string
	EntityID                              string // id or code; defaults to the caller's entity
	JobTitle, Department, Grade, Location string
	ManagerID                             string
	EmploymentType                        string
	StartDate                             string // YYYY-MM-DD, default today
	Phone, PersonalEmail                  string
	Source                                string // recruitment, import, admin ...
	ApplicationID                         string // recruitment application that produced this hire; carried on employee.hired
	// LenientRefs makes department, location and grade optional lookups: free text that matches no reference row
	// is dropped instead of failing the hire (the ATS keeps free-text department and location names).
	LenientRefs bool
	// WorkEmailFromDirectory treats Email as the person's own address (for example a candidate's) and, when Google
	// Workspace is connected, builds a company address and creates the mailbox for it instead. Without a connected
	// directory, or when no free address can be built, Email stays the work email as before.
	WorkEmailFromDirectory bool
}

// CreateEmployee creates an employee exactly like POST /admin/people (history, employee.hired event, audit) inside
// the caller's transaction. The caller is responsible for its own permission check; no entity scope is applied.
func CreateEmployee(ctx context.Context, db core.DBTX, p *core.Principal, in NewEmployee) (EmployeeBrief, error) {
	src := in.Source
	if src == "" {
		src = "api"
	}
	if in.LenientRefs {
		for _, f := range []struct {
			kind, field string
			v           *string
		}{{"departments", "department", &in.Department}, {"locations", "location", &in.Location}, {"grades", "grade", &in.Grade}} {
			if strings.TrimSpace(*f.v) == "" {
				continue
			}
			if _, err := resolveRef(ctx, db, p.TenantID, f.kind, f.field, *f.v); err != nil {
				var ae *core.AppError
				if errors.As(err, &ae) && ae.Status == 422 {
					*f.v = ""
					continue
				}
				return EmployeeBrief{}, err
			}
		}
	}
	if in.WorkEmailFromDirectory && core.WorkEmails != nil {
		if domain, connected, err := core.WorkEmails.Domain(ctx, db, p.TenantID); err == nil && connected && domain != "" {
			probe := createEmployeeReq{FirstName: in.FirstName, LastName: in.LastName}
			if addr, err := resolveCreateEmail(ctx, db, p.TenantID, probe); err == nil && addr != "" {
				if strings.TrimSpace(in.PersonalEmail) == "" {
					in.PersonalEmail = in.Email
				}
				in.Email = addr
			}
		}
	}
	req := createEmployeeReq{applicationID: in.ApplicationID, FirstName: in.FirstName, LastName: in.LastName, Email: in.Email, EntityID: in.EntityID, JobTitle: in.JobTitle, Department: in.Department,
		Grade: in.Grade, Location: in.Location, ManagerID: in.ManagerID, EmploymentType: in.EmploymentType, StartDate: in.StartDate, Phone: in.Phone, PersonalEmail: in.PersonalEmail}
	if err := core.Validate(&req); err != nil {
		return EmployeeBrief{}, err
	}
	e, err := createEmployee(ctx, db, p, nil, req, src, nil)
	if err != nil {
		return EmployeeBrief{}, err
	}
	return e.brief(), nil
}
