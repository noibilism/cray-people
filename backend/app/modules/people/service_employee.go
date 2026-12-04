package people

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

var numberRe = regexp.MustCompile(`^[A-Za-z0-9]{1,8}-[0-9]{1,8}$`)

type actorInfo struct {
	ID   uuid.UUID
	Name string
}

func actorOf(p *core.Principal) actorInfo {
	if p == nil {
		return actorInfo{}
	}
	return actorInfo{ID: p.UserID, Name: p.Name}
}

func (a actorInfo) idArg() any {
	if a.ID == uuid.Nil {
		return nil
	}
	return a.ID
}

func (a actorInfo) idPtr() *uuid.UUID {
	if a.ID == uuid.Nil {
		return nil
	}
	id := a.ID
	return &id
}

// ---------- employee numbers and plan limits ----------

type numberAlloc struct {
	skipLimit bool // bulk callers check the plan limit once at the end
	loaded    bool
	prefix    string
	n         int
}

// next hands out the next employee number for the tenant (serialised by an advisory lock held to commit).
func (a *numberAlloc) next(ctx context.Context, db core.DBTX, tenant uuid.UUID, slug string) (string, error) {
	if !a.loaded {
		if _, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('people:empno:' || $1::text, 0))`, tenant); err != nil {
			return "", err
		}
		var prefix string
		var max int
		err := db.QueryRowContext(ctx, `SELECT split_part(employee_number, '-', 1) AS p,
			coalesce(max(CASE WHEN split_part(employee_number, '-', 2) ~ '^[0-9]{1,8}$' THEN split_part(employee_number, '-', 2)::int END), 0)
			FROM employees WHERE tenant_id = $1 GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1`, tenant).Scan(&prefix, &max)
		if isNoRows(err) {
			prefix = strings.ToUpper(slug)
			if len(prefix) > 3 {
				prefix = prefix[:3]
			}
			if prefix == "" {
				prefix = "EMP"
			}
			max = 0
		} else if err != nil {
			return "", err
		}
		a.prefix, a.n, a.loaded = prefix, max, true
	}
	a.n++
	return fmt.Sprintf("%s-%04d", a.prefix, a.n), nil
}

// checkEmployeeLimit enforces the plan limit max_employees (only people who have not left count).
func checkEmployeeLimit(ctx context.Context, db core.DBTX, p *core.Principal, adding int) error {
	if p == nil || p.Tenant == nil {
		return nil
	}
	raw, ok := p.Tenant.Limits["max_employees"]
	if !ok {
		return nil
	}
	var max int
	switch v := raw.(type) {
	case float64:
		max = int(v)
	case int:
		max = v
	case json.Number:
		n, _ := v.Int64()
		max = int(n)
	default:
		return nil
	}
	if max <= 0 {
		return nil
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employees WHERE tenant_id = $1 AND status <> 'terminated'`, p.TenantID).Scan(&n); err != nil {
		return err
	}
	if n+adding > max {
		return core.ErrConflict("The employee limit of your plan has been reached").WithDetail("max_employees", max)
	}
	return nil
}

// ---------- history and events ----------

type fieldChange struct {
	Field     string
	Label     string
	From, To  any
	FromLabel string
	ToLabel   string
}

func (c fieldChange) describe() string {
	f, t := c.FromLabel, c.ToLabel
	if f == "" {
		f = "none"
	}
	if t == "" {
		t = "none"
	}
	return fmt.Sprintf("%s changed from %s to %s", c.Label, f, t)
}

func changesJSON(cs []fieldChange) map[string]any {
	out := map[string]any{}
	for _, c := range cs {
		out[c.Field] = map[string]any{"from": c.From, "to": c.To, "from_label": c.FromLabel, "to_label": c.ToLabel}
	}
	return out
}

func describeAll(cs []fieldChange) string {
	parts := make([]string, len(cs))
	for i, c := range cs {
		parts[i] = c.describe()
	}
	return strings.Join(parts, "; ")
}

func addHistory(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, kind, state string, effective time.Time, desc string, changes map[string]any, reason string, a actorInfo) (uuid.UUID, error) {
	body, err := json.Marshal(changes)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	var applied any
	if state == "applied" {
		applied = time.Now().UTC()
	}
	err = db.QueryRowContext(ctx, `INSERT INTO employment_history (tenant_id, employee_id, kind, state, effective_date, description, changes, reason, actor_user_id, actor_name, applied_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		tenant, emp, kind, state, effective, cleanText(desc, 1000), body, nilIfEmpty(cleanText(reason, 500)), a.idArg(), nilIfEmpty(a.Name), applied).Scan(&id)
	return id, err
}

func emit(ctx context.Context, db core.DBTX, tenant uuid.UUID, name string, e *empRec, a actorInfo, payload map[string]any, key string) error {
	payload["employee_id"] = e.ID.String()
	entity := e.EntityID
	return core.Emit(ctx, db, tenant, core.DomainEvent{Name: name, EntityID: &entity, ObjectType: "employee", ObjectID: e.ID, ActorID: a.idPtr(), Payload: payload, IdempotencyKey: key})
}

func roleKey(title string) string { return slugify(title) }

func empAuditView(e *empRec) map[string]any {
	return map[string]any{
		"employee_number": e.Number, "name": e.name(), "email": e.Email, "job_title": e.Title, "department": e.Dept, "grade": e.Grade,
		"location": e.Loc, "entity": e.EntityName, "manager": e.ManagerName, "status": e.Status, "employment_type": e.EmpType,
		"start_date": dateStr(e.Start),
	}
}

func recordAudit(ctx context.Context, action string, e *empRec, before, after any, sensitive bool, meta map[string]any) error {
	ent := e.EntityID
	return core.Audit.Record(ctx, core.AuditEvent{Action: action, ObjectType: "employee", ObjectID: e.ID.String(), EntityID: &ent, Before: before, After: after, Sensitive: sensitive, Meta: meta})
}

// ---------- create ----------

func resolveOptRef(ctx context.Context, db core.DBTX, tenant uuid.UUID, kind, field, idVal, nameVal string) (uuid.NullUUID, bool, error) {
	v := strings.TrimSpace(idVal)
	if v == "" {
		v = strings.TrimSpace(nameVal)
	}
	if v == "" {
		return uuid.NullUUID{}, false, nil
	}
	id, err := resolveRef(ctx, db, tenant, kind, field, v)
	if err != nil {
		return uuid.NullUUID{}, true, err
	}
	return uuid.NullUUID{UUID: id, Valid: true}, true, nil
}

func defaultEntity(ctx context.Context, db core.DBTX, p *core.Principal) (string, error) {
	if p.EntityID != nil {
		return p.EntityID.String(), nil
	}
	var ids []string
	rows, err := db.QueryContext(ctx, `SELECT id::text FROM entities WHERE tenant_id = $1 AND status = 'active' LIMIT 2`, p.TenantID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(ids) == 1 {
		return ids[0], nil
	}
	return "", core.ErrValidation(map[string]string{"entity_id": "is required"})
}

// createEmployee inserts the employee, writes the hire history row and emits employee.hired.
func createEmployee(ctx context.Context, db core.DBTX, p *core.Principal, scope *core.Scope, req createEmployeeReq, source string, alloc *numberAlloc) (*empRec, error) {
	tenant := p.TenantID
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if req.CreateWorkEmail {
		var err error
		if email, err = resolveCreateEmail(ctx, db, tenant, req); err != nil {
			return nil, err
		}
	}
	if !validEmail(email) {
		return nil, core.ErrValidation(map[string]string{"email": "must be a valid email address"})
	}
	if ph := strings.TrimSpace(req.Phone); ph != "" && !validPhone(ph) {
		return nil, core.ErrValidation(map[string]string{"phone": "must be a valid phone number"})
	}
	entRef := strings.TrimSpace(req.EntityID)
	if entRef == "" {
		var err error
		if entRef, err = defaultEntity(ctx, db, p); err != nil {
			return nil, err
		}
	}
	entID, country, ccy, err := resolveEntity(ctx, db, tenant, "entity_id", entRef)
	if err != nil {
		return nil, err
	}
	if scope != nil && !scope.Allows(p.UserID, &entID, false) {
		return nil, core.ErrForbidden("You cannot add people to this entity")
	}
	if req.Country != "" {
		country = strings.ToUpper(req.Country)
	}
	if req.PayCurrency != "" {
		ccy = strings.ToUpper(req.PayCurrency)
	}
	start := today()
	if strings.TrimSpace(req.StartDate) != "" {
		if start, err = parseDate("start_date", req.StartDate); err != nil {
			return nil, err
		}
	}
	if start.Year() < 1980 || start.After(today().AddDate(2, 0, 0)) {
		return nil, core.ErrValidation(map[string]string{"start_date": "is out of range"})
	}
	probation := start.AddDate(0, 6, 0)
	if strings.TrimSpace(req.ProbationEnd) != "" {
		if probation, err = parseDate("probation_end", req.ProbationEnd); err != nil {
			return nil, err
		}
		if probation.Before(start) {
			return nil, core.ErrValidation(map[string]string{"probation_end": "cannot be before the start date"})
		}
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE tenant_id = $1 AND lower(work_email) = $2)`, tenant, email).Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, core.ErrConflict("A person with this email already exists")
	}
	dept, _, err := resolveOptRef(ctx, db, tenant, "departments", "department", req.DepartmentID, req.Department)
	if err != nil {
		return nil, err
	}
	grade, _, err := resolveOptRef(ctx, db, tenant, "grades", "grade", req.GradeID, req.Grade)
	if err != nil {
		return nil, err
	}
	loc, _, err := resolveOptRef(ctx, db, tenant, "locations", "location", req.LocationID, req.Location)
	if err != nil {
		return nil, err
	}
	cc, _, err := resolveOptRef(ctx, db, tenant, "cost_centres", "cost_centre", req.CostCentreID, req.CostCentre)
	if err != nil {
		return nil, err
	}
	var mgr uuid.NullUUID
	if strings.TrimSpace(req.ManagerID) != "" {
		mid, perr := uuid.Parse(strings.TrimSpace(req.ManagerID))
		if perr != nil {
			return nil, core.ErrValidation(map[string]string{"manager_id": "must be a valid id"})
		}
		if err := checkManager(ctx, db, tenant, uuid.Nil, mid); err != nil {
			return nil, err
		}
		mgr = uuid.NullUUID{UUID: mid, Valid: true}
	}
	if alloc == nil || !alloc.skipLimit {
		if err := checkEmployeeLimit(ctx, db, p, 1); err != nil {
			return nil, err
		}
	}
	title := cleanText(req.JobTitle, 120)
	if title == "" {
		title = "New hire"
	}
	empType := req.EmploymentType
	if empType == "" {
		empType = "full_time"
	}
	status := "active"
	if start.After(today()) {
		status = "onboarding"
	}
	if alloc == nil {
		alloc = &numberAlloc{}
	}
	slug := ""
	if p.Tenant != nil {
		slug = p.Tenant.Slug
	}
	number, err := alloc.next(ctx, db, tenant, slug)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO employees (tenant_id, entity_id, employee_number, first_name, last_name, preferred_name, work_email, personal_email, phone,
		department_id, grade_id, location_id, cost_centre_id, manager_id, job_title, employment_type, status, start_date, probation_end, country, pay_currency)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21) RETURNING id`,
		tenant, entID, number, cleanText(req.FirstName, 80), cleanText(req.LastName, 80), nilIfEmpty(cleanText(req.PreferredName, 80)), email,
		nilIfEmpty(strings.ToLower(req.PersonalEmail)), nilIfEmpty(cleanText(req.Phone, 32)), nullUUIDArg(dept), nullUUIDArg(grade), nullUUIDArg(loc), nullUUIDArg(cc), nullUUIDArg(mgr),
		title, empType, status, start, probation, country, ccy).Scan(&id)
	if err != nil {
		if core.IsUniqueViolation(err) {
			return nil, core.ErrConflict("A person with this email or employee number already exists")
		}
		return nil, err
	}
	e, err := getEmployee(ctx, db, tenant, id, false)
	if err != nil {
		return nil, err
	}
	a := actorOf(p)
	if _, err := addHistory(ctx, db, tenant, id, "hired", "applied", start, "Employee created: joined as "+title, map[string]any{"job_title": title, "entity": e.EntityName, "source": source}, "", a); err != nil {
		return nil, err
	}
	var deptStr any
	if e.DeptID.Valid {
		deptStr = e.DeptID.UUID.String()
	}
	hired := map[string]any{
		"entity_id": e.EntityID.String(), "start_date": dateStr(start), "department_id": deptStr, "role_key": roleKey(title), "source": source,
		"job_title": title, "employee_number": e.Number, "work_email": e.Email, "full_name": e.name(),
	}
	if req.applicationID != "" {
		hired["application_id"] = req.applicationID
	}
	if err := emit(ctx, db, tenant, "employee.hired", e, a, hired, "employee.hired:"+id.String()); err != nil {
		return nil, err
	}
	if err := recordAudit(ctx, "people.employee.create", e, nil, empAuditView(e), false, map[string]any{"source": source}); err != nil {
		return nil, err
	}
	// Failed onboarding handlers do not abort the hire (see core.runIsolated); make that visible to HR.
	failed, err := core.FailedHandlers(ctx, db, tenant, "employee.hired", id)
	if err != nil {
		return nil, err
	}
	for _, h := range failed {
		if _, err := addHistory(ctx, db, tenant, id, "note", "applied", start, "Onboarding step failed: "+h+", needs attention", map[string]any{"handler": h}, "", a); err != nil {
			return nil, err
		}
	}
	e.IncompleteSteps = failed
	return e, nil
}

func nullUUIDArg(n uuid.NullUUID) any {
	if !n.Valid {
		return nil
	}
	return n.UUID
}

// ---------- patch ----------

type patchResult struct {
	Emp     *empRec
	Changed []string
}

func labelOrNone(s string) string { return s }

// patchEmployee applies a partial update, writes history for job changes and emits employee.updated.
func patchEmployee(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, id uuid.UUID, req patchEmployeeReq) (*patchResult, error) {
	tenant := p.TenantID
	cur, err := getEmployeeScoped(ctx, db, tenant, id, scope)
	if err != nil {
		return nil, err
	}
	// lock the row after the scope check so concurrent patches serialise
	if cur, err = getEmployee(ctx, db, tenant, id, true); err != nil {
		return nil, err
	}
	if cur.Status == "terminated" && (req.JobTitle.Set || req.Department.Set || req.DepartmentID.Set || req.Grade.Set || req.GradeID.Set || req.Location.Set || req.LocationID.Set ||
		req.CostCentre.Set || req.CostCentreID.Set || req.ManagerID.Set || req.EmploymentType.Set || req.Status.Set || req.PayCurrency.Set || req.ProbationEnd.Set || req.StartDate.Set) {
		return nil, core.ErrConflict("This person has left; only name and contact details can still be corrected")
	}
	before := empAuditView(cur)
	var sets []string
	var args []any
	set := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+strconv.Itoa(len(args)+2))
	}
	var changed []string
	var job, prof []fieldChange
	status := ""

	reqName := func(o opt, field, label string, max int, curVal string, col string) error {
		if !o.Set {
			return nil
		}
		v := cleanText(o.str(), max)
		if v == "" {
			return core.ErrValidation(map[string]string{field: "cannot be empty"})
		}
		if v != curVal {
			set(col, v)
			changed = append(changed, field)
			prof = append(prof, fieldChange{Field: field, Label: label, From: curVal, To: v, FromLabel: curVal, ToLabel: v})
		}
		return nil
	}
	if err := reqName(req.FirstName, "first_name", "First name", 80, cur.First, "first_name"); err != nil {
		return nil, err
	}
	if err := reqName(req.LastName, "last_name", "Last name", 80, cur.Last, "last_name"); err != nil {
		return nil, err
	}
	if req.PreferredName.Set {
		v := cleanText(req.PreferredName.str(), 80)
		if v != cur.Preferred {
			set("preferred_name", nilIfEmpty(v))
			changed = append(changed, "preferred_name")
		}
	}
	if req.Email.Set {
		v := strings.ToLower(req.Email.str())
		if !validEmail(v) {
			return nil, core.ErrValidation(map[string]string{"email": "must be a valid email address"})
		}
		if v != strings.ToLower(cur.Email) {
			var taken bool
			if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE tenant_id = $1 AND lower(work_email) = $2 AND id <> $3)`, tenant, v, id).Scan(&taken); err != nil {
				return nil, err
			}
			if taken {
				return nil, core.ErrConflict("A person with this email already exists")
			}
			set("work_email", v)
			changed = append(changed, "work_email")
			prof = append(prof, fieldChange{Field: "work_email", Label: "Work email", From: cur.Email, To: v, FromLabel: cur.Email, ToLabel: v})
		}
	}
	if req.PersonalEmail.Set {
		v := strings.ToLower(req.PersonalEmail.str())
		if v != "" && !validEmail(v) {
			return nil, core.ErrValidation(map[string]string{"personal_email": "must be a valid email address"})
		}
		if v != cur.PersonalEmail {
			set("personal_email", nilIfEmpty(v))
			changed = append(changed, "personal_email")
		}
	}
	if req.Phone.Set {
		v := cleanText(req.Phone.str(), 32)
		if v != "" && !validPhone(v) {
			return nil, core.ErrValidation(map[string]string{"phone": "must be a valid phone number"})
		}
		if v != cur.Phone {
			set("phone", nilIfEmpty(v))
			changed = append(changed, "phone")
		}
	}
	if req.JobTitle.Set {
		v := cleanText(req.JobTitle.str(), 120)
		if v == "" {
			return nil, core.ErrValidation(map[string]string{"job_title": "cannot be empty"})
		}
		if v != cur.Title {
			set("job_title", v)
			changed = append(changed, "job_title")
			job = append(job, fieldChange{Field: "job_title", Label: "Job title", From: cur.Title, To: v, FromLabel: cur.Title, ToLabel: v})
		}
	}
	refField := func(kind, field, label, col string, idOpt, nameOpt opt, curID uuid.NullUUID, curName string) error {
		if !idOpt.Set && !nameOpt.Set {
			return nil
		}
		o := idOpt
		if !o.Set || o.str() == "" && nameOpt.Set {
			o = nameOpt
		}
		if o.clear() {
			if curID.Valid {
				set(col, nil)
				changed = append(changed, col)
				job = append(job, fieldChange{Field: col, Label: label, From: curID.UUID.String(), To: nil, FromLabel: curName})
			}
			return nil
		}
		nid, err := resolveRef(ctx, db, tenant, kind, field, o.str())
		if err != nil {
			return err
		}
		if curID.Valid && curID.UUID == nid {
			return nil
		}
		var newName string
		if err := db.QueryRowContext(ctx, `SELECT name FROM `+refTables[kind]+` WHERE tenant_id = $1 AND id = $2`, tenant, nid).Scan(&newName); err != nil {
			return err
		}
		var from any
		if curID.Valid {
			from = curID.UUID.String()
		}
		set(col, nid)
		changed = append(changed, col)
		job = append(job, fieldChange{Field: col, Label: label, From: from, To: nid.String(), FromLabel: curName, ToLabel: newName})
		return nil
	}
	if err := refField("departments", "department", "Department", "department_id", req.DepartmentID, req.Department, cur.DeptID, cur.Dept); err != nil {
		return nil, err
	}
	if err := refField("grades", "grade", "Grade", "grade_id", req.GradeID, req.Grade, cur.GradeID, cur.Grade); err != nil {
		return nil, err
	}
	if err := refField("locations", "location", "Location", "location_id", req.LocationID, req.Location, cur.LocID, cur.Loc); err != nil {
		return nil, err
	}
	if err := refField("cost_centres", "cost_centre", "Cost centre", "cost_centre_id", req.CostCentreID, req.CostCentre, cur.CCID, cur.CC); err != nil {
		return nil, err
	}
	managerOnly := true
	if req.ManagerID.Set {
		if req.ManagerID.clear() {
			if cur.ManagerID.Valid {
				set("manager_id", nil)
				changed = append(changed, "manager_id")
				job = append(job, fieldChange{Field: "manager_id", Label: "Manager", From: cur.ManagerID.UUID.String(), To: nil, FromLabel: cur.ManagerName})
			}
		} else {
			mid, perr := uuid.Parse(req.ManagerID.str())
			if perr != nil {
				return nil, core.ErrValidation(map[string]string{"manager_id": "must be a valid id"})
			}
			if !cur.ManagerID.Valid || cur.ManagerID.UUID != mid {
				if err := checkManager(ctx, db, tenant, id, mid); err != nil {
					return nil, err
				}
				var mname string
				if err := db.QueryRowContext(ctx, `SELECT first_name || ' ' || last_name FROM employees WHERE tenant_id = $1 AND id = $2`, tenant, mid).Scan(&mname); err != nil {
					return nil, err
				}
				var from any
				if cur.ManagerID.Valid {
					from = cur.ManagerID.UUID.String()
				}
				set("manager_id", mid)
				changed = append(changed, "manager_id")
				job = append(job, fieldChange{Field: "manager_id", Label: "Manager", From: from, To: mid.String(), FromLabel: cur.ManagerName, ToLabel: mname})
			}
		}
	}
	if req.EmploymentType.Set {
		v := req.EmploymentType.str()
		switch v {
		case "full_time", "part_time", "contract", "intern":
		default:
			return nil, core.ErrValidation(map[string]string{"employment_type": "must be full_time, part_time, contract or intern"})
		}
		if v != cur.EmpType {
			set("employment_type", v)
			changed = append(changed, "employment_type")
			job = append(job, fieldChange{Field: "employment_type", Label: "Employment type", From: cur.EmpType, To: v, FromLabel: cur.EmpType, ToLabel: v})
		}
	}
	if req.ProbationEnd.Set {
		if req.ProbationEnd.clear() {
			if cur.Probation.Valid {
				set("probation_end", nil)
				changed = append(changed, "probation_end")
				job = append(job, fieldChange{Field: "probation_end", Label: "Probation end", From: dateStr(cur.Probation.Time), FromLabel: dateStr(cur.Probation.Time)})
			}
		} else {
			d, err := parseDate("probation_end", req.ProbationEnd.str())
			if err != nil {
				return nil, err
			}
			if d.Before(cur.Start) {
				return nil, core.ErrValidation(map[string]string{"probation_end": "cannot be before the start date"})
			}
			if !cur.Probation.Valid || !cur.Probation.Time.Equal(d) {
				var from any
				fromL := ""
				if cur.Probation.Valid {
					from, fromL = dateStr(cur.Probation.Time), dateStr(cur.Probation.Time)
				}
				set("probation_end", d)
				changed = append(changed, "probation_end")
				job = append(job, fieldChange{Field: "probation_end", Label: "Probation end", From: from, To: dateStr(d), FromLabel: fromL, ToLabel: dateStr(d)})
			}
		}
	}
	if req.StartDate.Set {
		if req.StartDate.clear() {
			return nil, core.ErrValidation(map[string]string{"start_date": "cannot be empty"})
		}
		d, err := parseDate("start_date", req.StartDate.str())
		if err != nil {
			return nil, err
		}
		if d.Year() < 1990 || d.After(today().AddDate(2, 0, 0)) {
			return nil, core.ErrValidation(map[string]string{"start_date": "is out of range"})
		}
		if cur.Probation.Valid && d.After(cur.Probation.Time) && !req.ProbationEnd.Set {
			return nil, core.ErrValidation(map[string]string{"start_date": "cannot be after the probation end"})
		}
		if !cur.Start.Equal(d) {
			set("start_date", d)
			changed = append(changed, "start_date")
			job = append(job, fieldChange{Field: "start_date", Label: "Start date", From: dateStr(cur.Start), To: dateStr(d), FromLabel: dateStr(cur.Start), ToLabel: dateStr(d)})
		}
	}
	if req.PayCurrency.Set {
		v := strings.ToUpper(req.PayCurrency.str())
		if len(v) != 3 {
			return nil, core.ErrValidation(map[string]string{"pay_currency": "must be a 3 letter currency code"})
		}
		if v != cur.Currency {
			set("pay_currency", v)
			changed = append(changed, "pay_currency")
			prof = append(prof, fieldChange{Field: "pay_currency", Label: "Pay currency", From: cur.Currency, To: v, FromLabel: cur.Currency, ToLabel: v})
		}
	}
	if req.Status.Set {
		v := req.Status.str()
		if v != "active" && v != "on_leave" {
			return nil, core.ErrValidation(map[string]string{"status": "can only be set to active or on_leave; use terminate to end employment"})
		}
		if cur.Status != "active" && cur.Status != "on_leave" {
			return nil, core.ErrConflict("The status of a " + apiStatus(cur.Status) + " employee cannot be changed here")
		}
		if v != cur.Status {
			set("status", v)
			changed = append(changed, "status")
			status = v
		}
	}
	for _, c := range job {
		if c.Field != "manager_id" {
			managerOnly = false
		}
	}
	if len(changed) == 0 {
		return &patchResult{Emp: cur}, nil
	}
	args = append([]any{tenant, id}, args...)
	if _, err := db.ExecContext(ctx, `UPDATE employees SET `+strings.Join(sets, ", ")+`, updated_at = now() WHERE tenant_id = $1 AND id = $2`, args...); err != nil {
		if core.IsUniqueViolation(err) {
			return nil, core.ErrConflict("A person with this email already exists")
		}
		return nil, err
	}
	a := actorOf(p)
	if len(job) > 0 {
		kind := "job_change"
		if managerOnly {
			kind = "manager_change"
		}
		if _, err := addHistory(ctx, db, tenant, id, kind, "applied", today(), describeAll(job), changesJSON(job), "", a); err != nil {
			return nil, err
		}
	}
	if len(prof) > 0 {
		if _, err := addHistory(ctx, db, tenant, id, "profile", "applied", today(), describeAll(prof), changesJSON(prof), "", a); err != nil {
			return nil, err
		}
	}
	if status != "" {
		if _, err := addHistory(ctx, db, tenant, id, "status_change", "applied", today(), "Status changed from "+apiStatus(cur.Status)+" to "+apiStatus(status), map[string]any{"status": map[string]any{"from": cur.Status, "to": status}}, "", a); err != nil {
			return nil, err
		}
	}
	updated, err := getEmployee(ctx, db, tenant, id, false)
	if err != nil {
		return nil, err
	}
	if err := emit(ctx, db, tenant, "employee.updated", updated, a, map[string]any{"changed_fields": changed}, ""); err != nil {
		return nil, err
	}
	if err := recordAudit(ctx, "people.employee.update", updated, before, empAuditView(updated), false, map[string]any{"changed_fields": changed}); err != nil {
		return nil, err
	}
	return &patchResult{Emp: updated, Changed: changed}, nil
}

// ---------- effective dated actions ----------

func checkEffective(field string, d time.Time) error {
	if d.Before(today().AddDate(0, 0, -366)) {
		return core.ErrValidation(map[string]string{field: "cannot be more than a year in the past"})
	}
	if d.After(today().AddDate(1, 0, 0)) {
		return core.ErrValidation(map[string]string{field: "cannot be more than a year ahead"})
	}
	return nil
}

type actionResult struct {
	Emp       *empRec
	HistoryID uuid.UUID
	State     string
}

func ensureMovable(e *empRec) error {
	if e.Status == "terminated" {
		return core.ErrConflict("The employee has left the company")
	}
	return nil
}

func promoteEmployee(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, id uuid.UUID, req promoteReq) (*actionResult, error) {
	tenant := p.TenantID
	if _, err := getEmployeeScoped(ctx, db, tenant, id, scope); err != nil {
		return nil, err
	}
	cur, err := getEmployee(ctx, db, tenant, id, true)
	if err != nil {
		return nil, err
	}
	if err := ensureMovable(cur); err != nil {
		return nil, err
	}
	eff, err := parseDate("effective", req.Effective)
	if err != nil {
		return nil, err
	}
	if err := checkEffective("effective", eff); err != nil {
		return nil, err
	}
	title := cleanText(req.JobTitle, 120)
	if title == "" {
		return nil, core.ErrValidation(map[string]string{"job_title": "is required"})
	}
	cs := []fieldChange{}
	if title != cur.Title {
		cs = append(cs, fieldChange{Field: "job_title", Label: "Job title", From: cur.Title, To: title, FromLabel: cur.Title, ToLabel: title})
	}
	gradeRef := req.GradeID
	if gradeRef == "" {
		gradeRef = req.Grade
	}
	if strings.TrimSpace(gradeRef) != "" {
		gid, err := resolveRef(ctx, db, tenant, "grades", "grade", gradeRef)
		if err != nil {
			return nil, err
		}
		if !cur.GradeID.Valid || cur.GradeID.UUID != gid {
			var gname string
			if err := db.QueryRowContext(ctx, `SELECT name FROM grades WHERE tenant_id = $1 AND id = $2`, tenant, gid).Scan(&gname); err != nil {
				return nil, err
			}
			var from any
			if cur.GradeID.Valid {
				from = cur.GradeID.UUID.String()
			}
			cs = append(cs, fieldChange{Field: "grade_id", Label: "Grade", From: from, To: gid.String(), FromLabel: cur.Grade, ToLabel: gname})
		}
	}
	if len(cs) == 0 {
		return nil, core.ErrValidation(map[string]string{"job_title": "must differ from the current job title, or choose a new grade"})
	}
	desc := "Promoted to " + title
	if title == cur.Title {
		desc = "Promoted: " + describeAll(cs)
	}
	return recordMove(ctx, db, p, cur, "promotion", eff, desc, cs, req.Reason)
}

func transferEmployee(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, id uuid.UUID, req transferReq) (*actionResult, error) {
	tenant := p.TenantID
	if _, err := getEmployeeScoped(ctx, db, tenant, id, scope); err != nil {
		return nil, err
	}
	cur, err := getEmployee(ctx, db, tenant, id, true)
	if err != nil {
		return nil, err
	}
	if err := ensureMovable(cur); err != nil {
		return nil, err
	}
	eff, err := parseDate("effective", req.Effective)
	if err != nil {
		return nil, err
	}
	if err := checkEffective("effective", eff); err != nil {
		return nil, err
	}
	var cs []fieldChange
	if strings.TrimSpace(req.EntityID) != "" {
		eid, _, _, err := resolveEntity(ctx, db, tenant, "entity_id", req.EntityID)
		if err != nil {
			return nil, err
		}
		if eid != cur.EntityID {
			var ename string
			if err := db.QueryRowContext(ctx, `SELECT name FROM entities WHERE tenant_id = $1 AND id = $2`, tenant, eid).Scan(&ename); err != nil {
				return nil, err
			}
			if scope.Kind == core.ScopeEntity && !scope.Allows(p.UserID, &eid, false) {
				return nil, core.ErrForbidden("You cannot move people into this entity")
			}
			cs = append(cs, fieldChange{Field: "entity_id", Label: "Entity", From: cur.EntityID.String(), To: eid.String(), FromLabel: cur.EntityName, ToLabel: ename})
		}
	}
	type refSpec struct {
		kind, field, label, col, idVal, nameVal string
		curID                                   uuid.NullUUID
		curName                                 string
	}
	for _, r := range []refSpec{
		{"departments", "department", "Department", "department_id", req.DepartmentID, req.Department, cur.DeptID, cur.Dept},
		{"locations", "location", "Location", "location_id", req.LocationID, req.Location, cur.LocID, cur.Loc},
		{"cost_centres", "cost_centre", "Cost centre", "cost_centre_id", req.CostCentreID, "", cur.CCID, cur.CC},
	} {
		nid, given, err := resolveOptRef(ctx, db, tenant, r.kind, r.field, r.idVal, r.nameVal)
		if err != nil {
			return nil, err
		}
		if !given || (r.curID.Valid && r.curID.UUID == nid.UUID) {
			continue
		}
		var nname string
		if err := db.QueryRowContext(ctx, `SELECT name FROM `+refTables[r.kind]+` WHERE tenant_id = $1 AND id = $2`, tenant, nid.UUID).Scan(&nname); err != nil {
			return nil, err
		}
		var from any
		if r.curID.Valid {
			from = r.curID.UUID.String()
		}
		cs = append(cs, fieldChange{Field: r.col, Label: r.label, From: from, To: nid.UUID.String(), FromLabel: r.curName, ToLabel: nname})
	}
	if strings.TrimSpace(req.ManagerID) != "" {
		mid, perr := uuid.Parse(strings.TrimSpace(req.ManagerID))
		if perr != nil {
			return nil, core.ErrValidation(map[string]string{"manager_id": "must be a valid id"})
		}
		if !cur.ManagerID.Valid || cur.ManagerID.UUID != mid {
			if err := checkManager(ctx, db, tenant, id, mid); err != nil {
				return nil, err
			}
			var mname string
			if err := db.QueryRowContext(ctx, `SELECT first_name || ' ' || last_name FROM employees WHERE tenant_id = $1 AND id = $2`, tenant, mid).Scan(&mname); err != nil {
				return nil, err
			}
			var from any
			if cur.ManagerID.Valid {
				from = cur.ManagerID.UUID.String()
			}
			cs = append(cs, fieldChange{Field: "manager_id", Label: "Manager", From: from, To: mid.String(), FromLabel: cur.ManagerName, ToLabel: mname})
		}
	}
	if len(cs) == 0 {
		return nil, core.ErrValidation(map[string]string{"entity_id": "choose at least one change: entity, department, location, cost centre or manager"})
	}
	return recordMove(ctx, db, p, cur, "transfer", eff, "Transfer: "+describeAll(cs), cs, req.Reason)
}

// recordMove writes the history row and applies it now when effective today or earlier, otherwise schedules it.
func recordMove(ctx context.Context, db core.DBTX, p *core.Principal, cur *empRec, kind string, eff time.Time, desc string, cs []fieldChange, reason string) (*actionResult, error) {
	state := "applied"
	if eff.After(today()) {
		state = "scheduled"
	}
	a := actorOf(p)
	hid, err := addHistory(ctx, db, p.TenantID, cur.ID, kind, state, eff, desc, changesJSON(cs), reason, a)
	if err != nil {
		return nil, err
	}
	if err := recordAudit(ctx, "people.employee."+kind, cur, empAuditView(cur), map[string]any{"effective": dateStr(eff), "state": state, "changes": describeAll(cs)}, false, nil); err != nil {
		return nil, err
	}
	if state == "applied" {
		if err := applyMove(ctx, db, p.TenantID, hid, a); err != nil {
			return nil, err
		}
	}
	e, err := getEmployee(ctx, db, p.TenantID, cur.ID, false)
	if err != nil {
		return nil, err
	}
	return &actionResult{Emp: e, HistoryID: hid, State: state}, nil
}

// applyMove applies a promotion or transfer history row to the employee and emits employee.moved.
func applyMove(ctx context.Context, db core.DBTX, tenant, historyID uuid.UUID, a actorInfo) error {
	var emp uuid.UUID
	var kind string
	var raw []byte
	var eff time.Time
	if err := db.QueryRowContext(ctx, `SELECT employee_id, kind, changes, effective_date FROM employment_history WHERE tenant_id = $1 AND id = $2`, tenant, historyID).Scan(&emp, &kind, &raw, &eff); err != nil {
		return err
	}
	cur, err := getEmployee(ctx, db, tenant, emp, true)
	if err != nil {
		return err
	}
	if cur.Status == "terminated" {
		_, err := db.ExecContext(ctx, `UPDATE employment_history SET state = 'cancelled' WHERE tenant_id = $1 AND id = $2`, tenant, historyID)
		return err
	}
	var changes map[string]struct {
		To any `json:"to"`
	}
	if err := json.Unmarshal(raw, &changes); err != nil {
		return err
	}
	allowed := map[string]bool{"job_title": true, "grade_id": true, "entity_id": true, "department_id": true, "location_id": true, "cost_centre_id": true, "manager_id": true}
	var sets []string
	args := []any{tenant, emp}
	// deterministic order for stable SQL
	for _, col := range []string{"job_title", "grade_id", "entity_id", "department_id", "location_id", "cost_centre_id", "manager_id"} {
		c, ok := changes[col]
		if !ok || !allowed[col] {
			continue
		}
		args = append(args, c.To)
		sets = append(sets, col+" = $"+strconv.Itoa(len(args)))
	}
	if len(sets) > 0 {
		if _, err := db.ExecContext(ctx, `UPDATE employees SET `+strings.Join(sets, ", ")+`, updated_at = now() WHERE tenant_id = $1 AND id = $2`, args...); err != nil {
			return err
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE employment_history SET state = 'applied', applied_at = now() WHERE tenant_id = $1 AND id = $2`, tenant, historyID); err != nil {
		return err
	}
	after, err := getEmployee(ctx, db, tenant, emp, false)
	if err != nil {
		return err
	}
	var deptTo any
	if after.DeptID.Valid {
		deptTo = after.DeptID.UUID.String()
	}
	var deptFrom any
	if cur.DeptID.Valid {
		deptFrom = cur.DeptID.UUID.String()
	}
	return emit(ctx, db, tenant, "employee.moved", after, a, map[string]any{
		"from":           map[string]any{"entity": cur.EntityID.String(), "department": deptFrom, "role": roleKey(cur.Title)},
		"to":             map[string]any{"entity": after.EntityID.String(), "department": deptTo, "role": roleKey(after.Title)},
		"effective_date": dateStr(eff), "kind": kind,
	}, "employee.moved:"+historyID.String())
}

func terminateEmployee(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, id uuid.UUID, req terminateReq) (*actionResult, int, error) {
	tenant := p.TenantID
	if _, err := getEmployeeScoped(ctx, db, tenant, id, scope); err != nil {
		return nil, 0, err
	}
	cur, err := getEmployee(ctx, db, tenant, id, true)
	if err != nil {
		return nil, 0, err
	}
	if cur.Status == "terminated" {
		return nil, 0, core.ErrConflict("The employee has already left the company")
	}
	if p.UserID != uuid.Nil && cur.UserID.Valid && cur.UserID.UUID == p.UserID {
		return nil, 0, core.ErrForbidden("You cannot terminate your own employment record")
	}
	last, err := parseDate("last_day", req.LastDay)
	if err != nil {
		return nil, 0, err
	}
	if last.Before(cur.Start) {
		return nil, 0, core.ErrValidation(map[string]string{"last_day": "cannot be before the start date"})
	}
	if last.Before(today().AddDate(0, 0, -90)) || last.After(today().AddDate(1, 0, 0)) {
		return nil, 0, core.ErrValidation(map[string]string{"last_day": "must be within 90 days in the past and one year ahead"})
	}
	newStatus := "notice"
	if !last.After(today()) {
		newStatus = "terminated"
	}
	if _, err := db.ExecContext(ctx, `UPDATE employees SET status = $3, end_date = $4, updated_at = now() WHERE tenant_id = $1 AND id = $2`, tenant, id, newStatus, last); err != nil {
		return nil, 0, err
	}
	a := actorOf(p)
	cs := map[string]any{"status": map[string]any{"from": cur.Status, "to": newStatus}, "end_date": map[string]any{"to": dateStr(last)}, "exit_reason": req.Reason}
	desc := "Termination recorded: last day " + dateStr(last) + " (" + strings.ReplaceAll(req.Reason, "_", " ") + ")"
	hid, err := addHistory(ctx, db, tenant, id, "termination", "applied", last, desc, cs, cleanText(req.Notes, 500), a)
	if err != nil {
		return nil, 0, err
	}
	// anything still scheduled for this person is moot
	if _, err := db.ExecContext(ctx, `UPDATE employment_history SET state = 'cancelled' WHERE tenant_id = $1 AND employee_id = $2 AND state = 'scheduled'`, tenant, id); err != nil {
		return nil, 0, err
	}
	e, err := getEmployee(ctx, db, tenant, id, false)
	if err != nil {
		return nil, 0, err
	}
	if err := emit(ctx, db, tenant, "employee.terminated", e, a, map[string]any{"last_day": dateStr(last), "reason": req.Reason}, "employee.terminated:"+id.String()+":"+dateStr(last)); err != nil {
		return nil, 0, err
	}
	var reports int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employees WHERE tenant_id = $1 AND manager_id = $2 AND status <> 'terminated'`, tenant, id).Scan(&reports); err != nil {
		return nil, 0, err
	}
	if err := recordAudit(ctx, "people.employee.terminate", cur, empAuditView(cur), map[string]any{"status": newStatus, "last_day": dateStr(last), "reason": req.Reason}, true, nil); err != nil {
		return nil, 0, err
	}
	return &actionResult{Emp: e, HistoryID: hid, State: "applied"}, reports, nil
}

// cancelScheduled cancels a scheduled history row before it takes effect.
func cancelScheduled(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, emp, hid uuid.UUID) error {
	cur, err := getEmployeeScoped(ctx, db, p.TenantID, emp, scope)
	if err != nil {
		return err
	}
	var state string
	err = db.QueryRowContext(ctx, `SELECT state FROM employment_history WHERE tenant_id = $1 AND id = $2 AND employee_id = $3 FOR UPDATE`, p.TenantID, hid, emp).Scan(&state)
	if isNoRows(err) {
		return core.ErrNotFound("History entry")
	}
	if err != nil {
		return err
	}
	if state != "scheduled" {
		return core.ErrConflict("Only scheduled changes can be cancelled")
	}
	if _, err := db.ExecContext(ctx, `UPDATE employment_history SET state = 'cancelled' WHERE tenant_id = $1 AND id = $2`, p.TenantID, hid); err != nil {
		return err
	}
	return recordAudit(ctx, "people.employee.change_cancelled", cur, nil, map[string]any{"history_id": hid.String()}, false, nil)
}

// ---------- maintenance (due changes) ----------

// ApplyDueChanges applies scheduled promotions and transfers that have reached their effective date, starts
// employees whose start date has arrived and completes notice periods. It is idempotent and safe to run from
// a job or lazily from reads.
func ApplyDueChanges(ctx context.Context, db core.DBTX, tenant uuid.UUID) (int, error) {
	n := 0
	for {
		var hid uuid.UUID
		var actor sql.NullString
		err := db.QueryRowContext(ctx, `SELECT id, actor_user_id::text FROM employment_history
			WHERE tenant_id = $1 AND state = 'scheduled' AND effective_date <= $2 ORDER BY effective_date, created_at LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant, today()).Scan(&hid, &actor)
		if isNoRows(err) {
			break
		}
		if err != nil {
			return n, err
		}
		a := actorInfo{}
		if actor.Valid {
			if id, perr := uuid.Parse(actor.String); perr == nil {
				a.ID = id
			}
		}
		if err := applyMove(ctx, db, tenant, hid, a); err != nil {
			return n, err
		}
		n++
		if n >= 500 {
			break
		}
	}
	res, err := db.ExecContext(ctx, `UPDATE employees SET status = 'active', updated_at = now() WHERE tenant_id = $1 AND status = 'onboarding' AND start_date <= $2`, tenant, today())
	if err != nil {
		return n, err
	}
	if c, _ := res.RowsAffected(); c > 0 {
		n += int(c)
	}
	rows, err := db.QueryContext(ctx, `UPDATE employees SET status = 'terminated', updated_at = now() WHERE tenant_id = $1 AND status = 'notice' AND end_date <= $2 RETURNING id`, tenant, today())
	if err != nil {
		return n, err
	}
	var left []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return n, err
		}
		left = append(left, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return n, err
	}
	n += len(left)
	// SEC2-001: the notice period ended, so the person's login ends with it (the principal check already refuses it; this
	// also marks the user disabled and kills pending links). Policy refusals (last owner) never block the status change.
	for _, id := range left {
		if err := core.RevokeUserSessions(ctx, db, tenant, id, "employment_ended"); err != nil {
			var ae *core.AppError
			if !errors.As(err, &ae) || ae.Status >= 500 {
				return n, err
			}
		}
	}
	return n, nil
}

// maintain runs ApplyDueChanges lazily for admin reads when there may be something to do.
func maintain(ctx context.Context, db core.DBTX, p *core.Principal) error {
	if p == nil || p.Impersonating {
		return nil // support sessions are read only
	}
	var due bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employment_history WHERE tenant_id = $1 AND state = 'scheduled' AND effective_date <= $2)
		OR EXISTS (SELECT 1 FROM employees WHERE tenant_id = $1 AND status = 'notice' AND end_date <= $2)
		OR EXISTS (SELECT 1 FROM employees WHERE tenant_id = $1 AND status = 'onboarding' AND start_date <= $2)`, p.TenantID, today()).Scan(&due)
	if err != nil || !due {
		return err
	}
	_, err = ApplyDueChanges(ctx, db, p.TenantID)
	return err
}
