package recruitment

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type vacancyReq struct {
	Title          string     `json:"title" validate:"required,min=2,max=160"`
	Department     string     `json:"department" validate:"max=80"`
	DepartmentID   *uuid.UUID `json:"department_id"`
	Location       string     `json:"location" validate:"max=120"`
	EntityID       *uuid.UUID `json:"entity_id"`
	EmploymentType string     `json:"employment_type" validate:"omitempty,oneof=full_time part_time contract internship"`
	WorkMode       string     `json:"work_mode" validate:"omitempty,oneof=on_site hybrid remote"`
	Description    string     `json:"description" validate:"max=20000"`
	Requirements   string     `json:"requirements" validate:"max=20000"`
	Openings       *int       `json:"openings" validate:"omitempty,min=1,max=500"`
	ClosesAt       string     `json:"closes_at" validate:"max=10"`
	SalaryMin      *int64     `json:"salary_min_minor" validate:"omitempty,min=0"`
	SalaryMax      *int64     `json:"salary_max_minor" validate:"omitempty,min=0"`
	SalaryCurrency string     `json:"salary_currency" validate:"max=3"`
	SalaryVisible  *bool      `json:"salary_visible"`
}

type vacancyPatch struct {
	Title          *string        `json:"title" validate:"omitempty,min=2,max=160"`
	Department     *string        `json:"department" validate:"omitempty,max=80"`
	DepartmentID   opt[uuid.UUID] `json:"department_id"`
	Location       *string        `json:"location" validate:"omitempty,max=120"`
	EntityID       opt[uuid.UUID] `json:"entity_id"`
	EmploymentType *string        `json:"employment_type" validate:"omitempty,oneof=full_time part_time contract internship"`
	WorkMode       *string        `json:"work_mode" validate:"omitempty,oneof=on_site hybrid remote"`
	Description    *string        `json:"description" validate:"omitempty,max=20000"`
	Requirements   *string        `json:"requirements" validate:"omitempty,max=20000"`
	Openings       *int           `json:"openings" validate:"omitempty,min=1,max=500"`
	ClosesAt       opt[string]    `json:"closes_at"`
	SalaryMin      opt[int64]     `json:"salary_min_minor"`
	SalaryMax      opt[int64]     `json:"salary_max_minor"`
	SalaryCurrency opt[string]    `json:"salary_currency"`
	SalaryVisible  *bool          `json:"salary_visible"`
}

const vacancyCols = `v.id, v.title, v.department, v.department_id, coalesce(dp.path,''), v.location, v.entity_id, coalesce(en.name,''), v.employment_type, v.work_mode, v.description, v.requirements,
	v.status, v.openings, (SELECT count(*) FROM applications a WHERE a.tenant_id=v.tenant_id AND a.vacancy_id=v.id), v.posted_at, v.closes_at,
	v.salary_min_minor, v.salary_max_minor, v.salary_currency, v.salary_visible, v.created_at, v.version`

const vacancyFrom = ` FROM vacancies v LEFT JOIN entities en ON en.tenant_id=v.tenant_id AND en.id=v.entity_id
	LEFT JOIN department_paths dp ON dp.tenant_id=v.tenant_id AND dp.id=v.department_id`

func scanVacancy(row interface{ Scan(...any) error }) (vacancyOut, error) {
	var v vacancyOut
	var ent, dept uuid.NullUUID
	var posted sql.NullTime
	var closes sql.NullTime
	var mn, mx sql.NullInt64
	var cur sql.NullString
	var vis bool
	if err := row.Scan(&v.ID, &v.Title, &v.Department, &dept, &v.DepartmentPath, &v.Location, &ent, &v.EntityName, &v.EmploymentType, &v.WorkMode, &v.Description, &v.Requirements,
		&v.Status, &v.Openings, &v.ApplicantsCount, &posted, &closes, &mn, &mx, &cur, &vis, &v.CreatedAt, &v.Version); err != nil {
		return v, err
	}
	if ent.Valid {
		id := ent.UUID
		v.EntityID = &id
	}
	if dept.Valid {
		id := dept.UUID
		v.DepartmentID = &id
	}
	if posted.Valid {
		t := posted.Time
		v.PostedAt = &t
	}
	if closes.Valid {
		d := closes.Time.Format("2006-01-02")
		v.ClosesAt = &d
	}
	band := &salaryBand{Currency: cur.String, Visible: vis}
	if mn.Valid {
		band.MinMinor = &mn.Int64
	}
	if mx.Valid {
		band.MaxMinor = &mx.Int64
	}
	if mn.Valid || mx.Valid {
		v.Salary = band
	} else {
		v.Salary = &salaryBand{Visible: vis}
	}
	return v, nil
}

func loadVacancy(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, scope core.Scope, lock bool) (vacancyOut, bool, error) {
	if lock {
		var one uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id FROM vacancies WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&one)
		if err == sql.ErrNoRows {
			return vacancyOut{}, false, nil
		}
		if err != nil {
			return vacancyOut{}, false, err
		}
	}
	q := &qb{}
	sqlText := `SELECT ` + vacancyCols + vacancyFrom + ` WHERE v.tenant_id=` + q.add(tenant) + ` AND v.id=` + q.add(id) + ` AND ` + q.vacancyScope(scope, "v.entity_id")
	v, err := scanVacancy(db.QueryRowContext(ctx, sqlText, q.args...))
	if err == sql.ErrNoRows {
		return v, false, nil
	}
	return v, err == nil, err
}

// checkEntity makes sure an entity exists in the tenant and is inside the caller's scope.
func checkEntity(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope core.Scope, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, *id).Scan(&one)
	if err == sql.ErrNoRows || !entityInScope(scope, id) {
		return core.ErrValidation(map[string]string{"entity_id": "is not a valid entity"})
	}
	return err
}

func validateBand(mn, mx *int64, cur string) map[string]string {
	errs := map[string]string{}
	if cur != "" && !currencies[cur] {
		errs["salary_currency"] = "is not a supported currency"
	}
	if (mn != nil || mx != nil) && cur == "" {
		errs["salary_currency"] = "is required with a salary band"
	}
	if mn != nil && mx != nil && *mn > *mx {
		errs["salary_max_minor"] = "must be at least the minimum"
	}
	return errs
}

func parseClose(s string) (any, error) {
	if s == "" {
		return nil, nil
	}
	d, err := parseDate(s)
	if err != nil {
		return nil, core.ErrValidation(map[string]string{"closes_at": "must be a date like 2026-12-31"})
	}
	return d, nil
}

// AdminVacancyList handles GET /admin/recruitment/vacancies?status=&q=.
func AdminVacancyList(ctx contractshttp.Context) contractshttp.Response {
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	q := &qb{}
	var sb strings.Builder
	sb.WriteString(`SELECT ` + vacancyCols + vacancyFrom + ` WHERE v.tenant_id=` + q.add(tenant) + ` AND ` + q.vacancyScope(scope, "v.entity_id"))
	if s := ctx.Request().Query("status"); s != "" {
		if s != VacDraft && s != VacOpen && s != VacClosed {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be draft, open or closed"}))
		}
		sb.WriteString(" AND v.status=" + q.add(s))
	}
	if s := strings.TrimSpace(ctx.Request().Query("department")); s != "" {
		did, e := uuid.Parse(s)
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"department": "must be a department id"}))
		}
		incl, e := core.IncludeDescendants(ctx)
		if e != nil {
			return core.Fail(ctx, e)
		}
		sb.WriteString(" AND " + core.DeptFilterSQL("v.department_id", q.add(did), incl))
	}
	if s := strings.TrimSpace(ctx.Request().Query("q")); s != "" {
		if len(s) > 80 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "is too long"}))
		}
		sb.WriteString(" AND (v.title ILIKE " + q.add("%"+likeEscape(s)+"%") + " OR v.department ILIKE " + q.add("%"+likeEscape(s)+"%") + ")")
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		sb.WriteString(" AND (v.created_at, v.id) < (" + q.add(ts) + ", " + q.add(id) + ")")
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	sb.WriteString(" ORDER BY v.created_at DESC, v.id DESC LIMIT " + q.add(pq.Limit+1))
	rows, err := dbFor(ctx).QueryContext(ctx, sb.String(), q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []vacancyOut{}
	for rows.Next() {
		v, err := scanVacancy(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

// AdminVacancyGet handles GET /admin/recruitment/vacancies/{id}.
func AdminVacancyGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Vacancy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	v, ok, err := loadVacancy(ctx, dbFor(ctx), core.TenantID(ctx), id, scope, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Vacancy"))
	}
	return core.OK(ctx, v)
}

// AdminVacancyCreate handles POST /admin/recruitment/vacancies (always created as a draft).
func AdminVacancyCreate(ctx contractshttp.Context) contractshttp.Response {
	var req vacancyReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if errs := validateBand(req.SalaryMin, req.SalaryMax, req.SalaryCurrency); len(errs) > 0 {
		return core.Fail(ctx, core.ErrValidation(errs))
	}
	closes, err := parseClose(req.ClosesAt)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	if err := checkEntity(ctx, db, p.TenantID, scope, req.EntityID); err != nil {
		return core.Fail(ctx, err)
	}
	et, wm, openings := req.EmploymentType, req.WorkMode, 1
	if et == "" {
		et = "full_time"
	}
	if wm == "" {
		wm = "on_site"
	}
	if req.Openings != nil {
		openings = *req.Openings
	}
	vis := req.SalaryVisible != nil && *req.SalaryVisible
	var cur any
	if req.SalaryCurrency != "" {
		cur = req.SalaryCurrency
	}
	deptText, deptID, err := resolveVacancyDept(ctx, db, p.TenantID, strings.TrimSpace(req.Department), req.DepartmentID, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO vacancies (tenant_id, title, department, department_id, location, entity_id, employment_type, work_mode, description, requirements, openings,
			salary_min_minor, salary_max_minor, salary_currency, salary_visible, closes_at, created_by)
		VALUES ($1,$2,$3,$17,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
		p.TenantID, strings.TrimSpace(req.Title), deptText, strings.TrimSpace(req.Location), req.EntityID, et, wm,
		req.Description, req.Requirements, openings, req.SalaryMin, req.SalaryMax, cur, vis, closes, p.UserID, deptID).Scan(&id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	v, _, err := loadVacancy(ctx, db, p.TenantID, id, scope, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "recruitment.vacancy.create", "vacancy", id, req.EntityID, nil, map[string]any{"title": v.Title, "status": v.Status}, nil)
	return core.Created(ctx, v)
}

// AdminVacancyPatch handles PATCH /admin/recruitment/vacancies/{id}.
func AdminVacancyPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Vacancy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req vacancyPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	cur, ok, err := loadVacancy(ctx, db, p.TenantID, id, scope, true)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Vacancy"))
	}
	if cur.Status == VacClosed {
		return core.Fail(ctx, core.ErrConflict("A closed vacancy cannot be edited. Reopen it first."))
	}
	q := &qb{}
	sets := []string{}
	set := func(col string, v any) { sets = append(sets, col+"="+q.add(v)) }
	if req.Title != nil {
		set("title", strings.TrimSpace(*req.Title))
	}
	if req.Department != nil || req.DepartmentID.Set {
		text, ptr := cur.Department, cur.DepartmentID
		if req.Department != nil {
			text = strings.TrimSpace(*req.Department)
			if !req.DepartmentID.Set {
				ptr = nil // new free text: match it to a department again below, or leave it as text only
			}
		}
		var want *uuid.UUID
		if req.DepartmentID.Set && !req.DepartmentID.Null {
			v := req.DepartmentID.V
			want = &v
		} else if !req.DepartmentID.Set && ptr != nil {
			want = ptr
		}
		if req.DepartmentID.Set && req.Department == nil {
			text = "" // a new (or cleared) department id replaces the old text: the name is filled in from the department
		}
		text, ptr, err = resolveVacancyDept(ctx, db, p.TenantID, text, want, req.Department == nil || req.DepartmentID.Set)
		if err != nil {
			return core.Fail(ctx, err)
		}
		set("department", text)
		set("department_id", ptr)
	}
	if req.Location != nil {
		set("location", strings.TrimSpace(*req.Location))
	}
	if req.EmploymentType != nil {
		set("employment_type", *req.EmploymentType)
	}
	if req.WorkMode != nil {
		set("work_mode", *req.WorkMode)
	}
	if req.Description != nil {
		set("description", *req.Description)
	}
	if req.Requirements != nil {
		set("requirements", *req.Requirements)
	}
	if req.Openings != nil {
		set("openings", *req.Openings)
	}
	if req.SalaryVisible != nil {
		set("salary_visible", *req.SalaryVisible)
	}
	if req.EntityID.Set {
		var ent *uuid.UUID
		if !req.EntityID.Null {
			v := req.EntityID.V
			ent = &v
		}
		if err := checkEntity(ctx, db, p.TenantID, scope, ent); err != nil {
			return core.Fail(ctx, err)
		}
		set("entity_id", ent)
	}
	if req.ClosesAt.Set {
		var d any
		if !req.ClosesAt.Null {
			d, err = parseClose(req.ClosesAt.V)
			if err != nil {
				return core.Fail(ctx, err)
			}
		}
		set("closes_at", d)
	}
	// salary band is validated as a whole against the stored values
	mn, mx, curc := cur.Salary.MinMinor, cur.Salary.MaxMinor, cur.Salary.Currency
	if req.SalaryMin.Set {
		mn = nil
		if !req.SalaryMin.Null {
			v := req.SalaryMin.V
			mn = &v
		}
	}
	if req.SalaryMax.Set {
		mx = nil
		if !req.SalaryMax.Null {
			v := req.SalaryMax.V
			mx = &v
		}
	}
	if req.SalaryCurrency.Set {
		curc = ""
		if !req.SalaryCurrency.Null {
			curc = req.SalaryCurrency.V
		}
	}
	if req.SalaryMin.Set || req.SalaryMax.Set || req.SalaryCurrency.Set {
		if mn == nil && mx == nil {
			curc = ""
		}
		if errs := validateBand(mn, mx, curc); len(errs) > 0 {
			return core.Fail(ctx, core.ErrValidation(errs))
		}
		set("salary_min_minor", mn)
		set("salary_max_minor", mx)
		var cv any
		if curc != "" {
			cv = curc
		}
		set("salary_currency", cv)
	}
	if len(sets) == 0 {
		return core.OK(ctx, cur)
	}
	sets = append(sets, "version=version+1", "updated_at=now()")
	_, err = db.ExecContext(ctx, fmt.Sprintf(`UPDATE vacancies SET %s WHERE tenant_id=%s AND id=%s`, strings.Join(sets, ", "), q.add(p.TenantID), q.add(id)), q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	v, _, err := loadVacancy(ctx, db, p.TenantID, id, scope, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "recruitment.vacancy.update", "vacancy", id, cur.EntityID, map[string]any{"title": cur.Title, "version": cur.Version}, map[string]any{"title": v.Title, "version": v.Version}, nil)
	return core.OK(ctx, v)
}

func vacancyTransition(ctx contractshttp.Context, target string) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Vacancy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	cur, ok, err := loadVacancy(ctx, db, p.TenantID, id, scope, true)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Vacancy"))
	}
	if cur.Status == target {
		return core.OK(ctx, cur)
	}
	if target == VacOpen {
		errs := map[string]string{}
		if strings.TrimSpace(cur.Description) == "" {
			errs["description"] = "is required to publish a vacancy"
		}
		if cur.ClosesAt != nil && *cur.ClosesAt < timeNow().Format("2006-01-02") {
			errs["closes_at"] = "is in the past"
		}
		if len(errs) > 0 {
			return core.Fail(ctx, core.ErrValidation(errs))
		}
		_, err = db.ExecContext(ctx, `UPDATE vacancies SET status='open', posted_at=coalesce(posted_at, now()), closed_at=NULL, version=version+1, updated_at=now()
			WHERE tenant_id=$1 AND id=$2 AND status IN ('draft','closed')`, p.TenantID, id)
	} else {
		_, err = db.ExecContext(ctx, `UPDATE vacancies SET status='closed', closed_at=now(), version=version+1, updated_at=now()
			WHERE tenant_id=$1 AND id=$2 AND status IN ('draft','open')`, p.TenantID, id)
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	v, _, err := loadVacancy(ctx, db, p.TenantID, id, scope, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	action := "recruitment.vacancy.publish"
	if target == VacClosed {
		action = "recruitment.vacancy.close"
	}
	audit(ctx, action, "vacancy", id, cur.EntityID, map[string]any{"status": cur.Status}, map[string]any{"status": v.Status}, map[string]any{"title": v.Title})
	return core.OK(ctx, v)
}

// AdminVacancyPublish handles POST /admin/recruitment/vacancies/{id}/publish.
func AdminVacancyPublish(ctx contractshttp.Context) contractshttp.Response {
	return vacancyTransition(ctx, VacOpen)
}

// AdminVacancyClose handles POST /admin/recruitment/vacancies/{id}/close.
func AdminVacancyClose(ctx contractshttp.Context) contractshttp.Response {
	return vacancyTransition(ctx, VacClosed)
}

// resolveVacancyDept settles the vacancy's department text and id. An explicit id must exist in the tenant (422
// otherwise) and, when no text was given, fills the text with the department name (the careers page shows text).
// Text with no id is matched to a department by code, full path or name when exactly one fits; otherwise it stays as
// free text with no id. fillText=false keeps the text as given.
func resolveVacancyDept(ctx context.Context, db core.DBTX, tenant uuid.UUID, text string, id *uuid.UUID, fillText bool) (string, *uuid.UUID, error) {
	if id != nil {
		var name string
		err := db.QueryRowContext(ctx, `SELECT name FROM departments WHERE tenant_id=$1 AND id=$2`, tenant, *id).Scan(&name)
		if err == sql.ErrNoRows {
			return text, nil, core.ErrValidation(map[string]string{"department_id": "refers to a department that does not exist"})
		}
		if err != nil {
			return text, nil, core.ErrInternal(err)
		}
		if text == "" && fillText {
			text = name
		}
		return text, id, nil
	}
	if text == "" {
		return text, nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT d.id FROM departments d JOIN department_paths dp ON dp.tenant_id=d.tenant_id AND dp.id=d.id
		WHERE d.tenant_id=$1 AND (upper(d.code)=upper($2) OR lower(dp.path)=lower($2) OR lower(d.name)=lower($2)) LIMIT 2`, tenant, text)
	if err != nil {
		return text, nil, core.ErrInternal(err)
	}
	defer rows.Close()
	var found []uuid.UUID
	for rows.Next() {
		var d uuid.UUID
		if err := rows.Scan(&d); err != nil {
			return text, nil, core.ErrInternal(err)
		}
		found = append(found, d)
	}
	if len(found) == 1 {
		return text, &found[0], nil
	}
	return text, nil, nil
}
