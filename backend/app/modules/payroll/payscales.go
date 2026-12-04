package payroll

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// Pay structures: what a level (grade) earns, globally or in one department (and its sub departments).
// Resolution order for an employee: the nearest department in their department chain that has an amount for their
// level, then the global amount for that level. The amount is in the employee's entity currency.

type scaleOut struct {
	ID             uuid.UUID  `json:"id"`
	GradeID        uuid.UUID  `json:"grade_id"`
	GradeCode      string     `json:"grade_code"`
	GradeName      string     `json:"grade_name"`
	GradeLevel     int        `json:"grade_level"`
	DepartmentID   *uuid.UUID `json:"department_id"`
	DepartmentName *string    `json:"department_name"`
	Scope          string     `json:"scope"` // "global" or "department"
	Currency       string     `json:"currency"`
	GrossMinor     int64      `json:"gross_minor"`
	StructureID    *uuid.UUID `json:"structure"`
	StructureName  *string    `json:"structure_name"`
	Status         string     `json:"status"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

const scaleSelect = `SELECT s.id, s.grade_id, g.code, g.name, g.level, s.department_id, d.name, s.currency, s.gross_minor,
	s.structure_id, st.name, s.status, s.updated_at
	FROM payroll_pay_scales s
	JOIN grades g ON g.tenant_id=s.tenant_id AND g.id=s.grade_id
	LEFT JOIN departments d ON d.tenant_id=s.tenant_id AND d.id=s.department_id
	LEFT JOIN payroll_structures st ON st.tenant_id=s.tenant_id AND st.id=s.structure_id`

func scanScale(r interface{ Scan(...any) error }) (scaleOut, error) {
	var o scaleOut
	if err := r.Scan(&o.ID, &o.GradeID, &o.GradeCode, &o.GradeName, &o.GradeLevel, &o.DepartmentID, &o.DepartmentName, &o.Currency, &o.GrossMinor,
		&o.StructureID, &o.StructureName, &o.Status, &o.UpdatedAt); err != nil {
		return o, err
	}
	o.Scope = "global"
	if o.DepartmentID != nil {
		o.Scope = "department"
	}
	return o, nil
}

// ListPayScales handles GET /admin/payroll/pay-scales (payroll:read). Optional filters: grade, department, status.
func ListPayScales(ctx contractshttp.Context) contractshttp.Response {
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	q := scaleSelect + ` WHERE s.tenant_id=$1`
	args := []any{tenant}
	if v := strings.TrimSpace(ctx.Request().Query("grade", "")); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("grade", "must be a level id"))
		}
		args = append(args, id)
		q += ` AND s.grade_id=$` + itoa(len(args))
	}
	if v := strings.TrimSpace(ctx.Request().Query("department", "")); v != "" {
		if v == "global" {
			q += ` AND s.department_id IS NULL`
		} else {
			id, err := uuid.Parse(v)
			if err != nil {
				return core.Fail(ctx, validation("department", "must be a department id or global"))
			}
			args = append(args, id)
			q += ` AND s.department_id=$` + itoa(len(args))
		}
	}
	status := ctx.Request().Query("status", "active")
	if status != "active" && status != "archived" {
		return core.Fail(ctx, validation("status", "must be active or archived"))
	}
	args = append(args, status)
	q += ` AND s.status=$` + itoa(len(args)) + ` ORDER BY g.level, g.code, (s.department_id IS NOT NULL), d.name, s.currency LIMIT 1000`
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []scaleOut{}
	for rows.Next() {
		o, err := scanScale(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, out)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

type scaleReq struct {
	Grade      string  `json:"grade" validate:"required,max=40"`
	Department *string `json:"department" validate:"omitempty,max=40"` // empty or missing = global
	Currency   string  `json:"currency" validate:"required,len=3"`
	GrossMinor int64   `json:"gross_minor" validate:"required,min=1"`
	Structure  *string `json:"structure" validate:"omitempty,max=40"`
}

func parseOptUUID(field string, v *string) (*uuid.UUID, error) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil, nil
	}
	id, err := uuid.Parse(strings.TrimSpace(*v))
	if err != nil {
		return nil, validation(field, "must be an id")
	}
	return &id, nil
}

// CreatePayScale handles POST /admin/payroll/pay-scales (payroll:run).
func CreatePayScale(ctx contractshttp.Context) contractshttp.Response {
	var req scaleReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.GrossMinor > maxGrossMinor {
		return core.Fail(ctx, validation("gross_minor", "is too large"))
	}
	gradeID, err := uuid.Parse(req.Grade)
	if err != nil {
		return core.Fail(ctx, validation("grade", "must be a level id"))
	}
	deptID, err := parseOptUUID("department", req.Department)
	if err != nil {
		return core.Fail(ctx, err)
	}
	structID, err := parseOptUUID("structure", req.Structure)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cur := strings.ToUpper(strings.TrimSpace(req.Currency))
	if len(cur) != 3 || strings.Trim(cur, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return core.Fail(ctx, validation("currency", "must be a 3 letter currency code"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	if err := checkScaleRefs(ctx, db, tenant, gradeID, deptID, structID); err != nil {
		return core.Fail(ctx, err)
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO payroll_pay_scales (tenant_id, grade_id, department_id, currency, gross_minor, structure_id, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, tenant, gradeID, deptID, cur, req.GrossMinor, structID, actor(ctx).UserID).Scan(&id); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("this level already has a pay structure for that department and currency; edit it instead"))
		}
		return core.Fail(ctx, internal(err))
	}
	o, err := scanScale(db.QueryRowContext(ctx, scaleSelect+` WHERE s.tenant_id=$1 AND s.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.pay_scale.create", ObjectType: "payroll_pay_scale", ObjectID: id.String(), Sensitive: true,
		After: map[string]any{"grade": o.GradeCode, "scope": o.Scope, "currency": cur, "salary": req.GrossMinor}})
	return core.Created(ctx, o)
}

func checkScaleRefs(ctx context.Context, db core.DBTX, tenant, grade uuid.UUID, dept, structure *uuid.UUID) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM grades WHERE tenant_id=$1 AND id=$2 AND active`, tenant, grade).Scan(&n); err != nil {
		return internal(err)
	}
	if n == 0 {
		return validation("grade", "level not found")
	}
	if dept != nil {
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM departments WHERE tenant_id=$1 AND id=$2 AND active`, tenant, *dept).Scan(&n); err != nil {
			return internal(err)
		}
		if n == 0 {
			return validation("department", "department not found")
		}
	}
	if structure != nil {
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_structures WHERE tenant_id=$1 AND id=$2 AND status='active'`, tenant, *structure).Scan(&n); err != nil {
			return internal(err)
		}
		if n == 0 {
			return validation("structure", "salary structure not found")
		}
	}
	return nil
}

type scalePatch struct {
	GrossMinor *int64  `json:"gross_minor" validate:"omitempty,min=1"`
	Structure  *string `json:"structure" validate:"omitempty,max=40"` // "" clears
	Status     *string `json:"status" validate:"omitempty,oneof=active archived"`
}

// PatchPayScale handles PATCH /admin/payroll/pay-scales/{id} (payroll:run). Employees already paid keep their pay;
// the new amount applies when a structure is applied to an employee again.
func PatchPayScale(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Pay structure")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req scalePatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.GrossMinor != nil && *req.GrossMinor > maxGrossMinor {
		return core.Fail(ctx, validation("gross_minor", "is too large"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	cur, err := scanScale(db.QueryRowContext(ctx, scaleSelect+` WHERE s.tenant_id=$1 AND s.id=$2 FOR UPDATE OF s`, tenant, id))
	if err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Pay structure"))
		}
		return core.Fail(ctx, internal(err))
	}
	gross, structID, status := cur.GrossMinor, cur.StructureID, cur.Status
	if req.GrossMinor != nil {
		gross = *req.GrossMinor
	}
	if req.Structure != nil {
		structID, err = parseOptUUID("structure", req.Structure)
		if err != nil {
			return core.Fail(ctx, err)
		}
		if err := checkScaleRefs(ctx, db, tenant, cur.GradeID, nil, structID); err != nil {
			return core.Fail(ctx, err)
		}
	}
	if req.Status != nil {
		status = *req.Status
	}
	if _, err := db.ExecContext(ctx, `UPDATE payroll_pay_scales SET gross_minor=$3, structure_id=$4, status=$5, updated_by=$6, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, id, gross, structID, status, actor(ctx).UserID); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("another active pay structure already covers this level, department and currency"))
		}
		return core.Fail(ctx, internal(err))
	}
	o, err := scanScale(db.QueryRowContext(ctx, scaleSelect+` WHERE s.tenant_id=$1 AND s.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.pay_scale.update", ObjectType: "payroll_pay_scale", ObjectID: id.String(), Sensitive: true,
		Before: map[string]any{"salary": cur.GrossMinor, "status": cur.Status}, After: map[string]any{"salary": gross, "status": status}})
	return core.OK(ctx, o)
}

// resolveScale finds the pay structure for a level and department in a currency: the nearest department in the
// chain (the department itself first, then its parents) wins over the global amount.
func resolveScale(ctx context.Context, db core.DBTX, tenant, grade uuid.UUID, dept *uuid.UUID, currency string) (*scaleOut, error) {
	row := db.QueryRowContext(ctx, `WITH RECURSIVE anc AS (
			SELECT id, parent_id, 0 AS depth FROM departments WHERE tenant_id=$1 AND id=$2::uuid
			UNION ALL
			SELECT d.id, d.parent_id, a.depth+1 FROM departments d JOIN anc a ON d.tenant_id=$1 AND d.id=a.parent_id WHERE a.depth < 10
		)
		SELECT s.id, s.grade_id, g.code, g.name, g.level, s.department_id, d.name, s.currency, s.gross_minor, s.structure_id, st.name, s.status, s.updated_at
		FROM payroll_pay_scales s
		JOIN grades g ON g.tenant_id=s.tenant_id AND g.id=s.grade_id
		LEFT JOIN departments d ON d.tenant_id=s.tenant_id AND d.id=s.department_id
		LEFT JOIN payroll_structures st ON st.tenant_id=s.tenant_id AND st.id=s.structure_id
		LEFT JOIN anc ON anc.id = s.department_id
		WHERE s.tenant_id=$1 AND s.status='active' AND s.grade_id=$3 AND s.currency=$4 AND (s.department_id IS NULL OR anc.id IS NOT NULL)
		ORDER BY (s.department_id IS NULL), anc.depth LIMIT 1`, tenant, dept, grade, currency)
	o, err := scanScale(row)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

type employeeRef struct {
	EntityID   uuid.UUID
	Currency   string
	GradeID    *uuid.UUID
	Department *uuid.UUID
}

func loadEmployeeRef(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (employeeRef, error) {
	var r employeeRef
	err := db.QueryRowContext(ctx, `SELECT e.entity_id, en.currency, e.grade_id, e.department_id FROM employees e
		JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id WHERE e.tenant_id=$1 AND e.id=$2`, tenant, emp).
		Scan(&r.EntityID, &r.Currency, &r.GradeID, &r.Department)
	return r, err
}

type resolveOut struct {
	Found      bool      `json:"found"`
	Reason     string    `json:"reason,omitempty"` // why nothing was found: no_level, no_match
	Currency   string    `json:"currency"`
	GrossMinor int64     `json:"gross_minor"`
	Scale      *scaleOut `json:"scale"`
}

// ResolvePayScale handles GET /admin/payroll/pay-scales/resolve (payroll:read). Either employee_id, or
// entity_id with grade_id and optional department_id (the onboarding form, before the employee exists).
func ResolvePayScale(ctx contractshttp.Context) contractshttp.Response {
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var ref employeeRef
	if v := strings.TrimSpace(ctx.Request().Query("employee_id", "")); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("employee_id", "must be an employee id"))
		}
		if ref, err = loadEmployeeRef(ctx, db, tenant, id); err != nil {
			if isNoRows(err) {
				return core.Fail(ctx, notFound("Employee"))
			}
			return core.Fail(ctx, internal(err))
		}
	} else {
		eid, err := uuid.Parse(strings.TrimSpace(ctx.Request().Query("entity_id", "")))
		if err != nil {
			return core.Fail(ctx, validation("entity_id", "must be an entity id"))
		}
		if err := db.QueryRowContext(ctx, `SELECT id, currency FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, eid).Scan(&ref.EntityID, &ref.Currency); err != nil {
			if isNoRows(err) {
				return core.Fail(ctx, notFound("Employee"))
			}
			return core.Fail(ctx, internal(err))
		}
		if v := strings.TrimSpace(ctx.Request().Query("grade_id", "")); v != "" {
			g, err := uuid.Parse(v)
			if err != nil {
				return core.Fail(ctx, validation("grade_id", "must be a level id"))
			}
			ref.GradeID = &g
		}
		if v := strings.TrimSpace(ctx.Request().Query("department_id", "")); v != "" {
			d, err := uuid.Parse(v)
			if err != nil {
				return core.Fail(ctx, validation("department_id", "must be a department id"))
			}
			ref.Department = &d
		}
	}
	if !scopeAllowsEntity(ctx, "payroll:read", ref.EntityID) {
		return core.Fail(ctx, notFound("Employee"))
	}
	out := resolveOut{Currency: strings.TrimSpace(ref.Currency)}
	if ref.GradeID == nil {
		out.Reason = "no_level"
		return core.OK(ctx, out)
	}
	s, err := resolveScale(ctx, db, tenant, *ref.GradeID, ref.Department, out.Currency)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if s == nil {
		out.Reason = "no_match"
		return core.OK(ctx, out)
	}
	out.Found, out.GrossMinor, out.Scale = true, s.GrossMinor, s
	return core.OK(ctx, out)
}

// ensurePayGroup returns the active pay group of an entity in the entity's currency, creating a monthly one
// (paid on the 25th) when none exists, so pay groups never have to be set up by hand.
func ensurePayGroup(ctx context.Context, db core.DBTX, tenant, entity uuid.UUID, currency string) (uuid.UUID, error) {
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM payroll_pay_groups WHERE tenant_id=$1 AND entity_id=$2 AND currency=$3 AND status='active' ORDER BY created_at, id LIMIT 1`,
		tenant, entity, currency).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !isNoRows(err) {
		return uuid.Nil, err
	}
	var name string
	if err := db.QueryRowContext(ctx, `SELECT name FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, entity).Scan(&name); err != nil {
		return uuid.Nil, err
	}
	code := "MAIN-" + currency
	err = db.QueryRowContext(ctx, `INSERT INTO payroll_pay_groups (tenant_id, entity_id, code, name, currency) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, entity_id, code) DO UPDATE SET status='active' RETURNING id`,
		tenant, entity, code, core.Truncate(name+" monthly payroll", 120), currency).Scan(&id)
	return id, err
}

var paySubOnce sync.Once

func subscribePayOnHire() {
	paySubOnce.Do(func() { core.Subscribe("employee.hired", onHiredPay) })
}

// onHiredPay fills a new employee's pay from the pay structure for their level and department. It does nothing
// when the employee already has a profile, has no level, or no structure matches; the admin then enters pay by hand.
func onHiredPay(ctx context.Context, db core.DBTX, tenant uuid.UUID, e core.DomainEvent) error {
	emp, err := uuid.Parse(strFromAny(e.Payload["employee_id"]))
	if err != nil {
		return nil
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tenant, emp).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	ref, err := loadEmployeeRef(ctx, db, tenant, emp)
	if err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	if ref.GradeID == nil {
		return nil
	}
	cur := strings.TrimSpace(ref.Currency)
	s, err := resolveScale(ctx, db, tenant, *ref.GradeID, ref.Department, cur)
	if err != nil || s == nil {
		return err
	}
	gid, err := ensurePayGroup(ctx, db, tenant, ref.EntityID, cur)
	if err != nil {
		return err
	}
	enc, err := encryptSecrets(tenant, paySecrets{GrossMinor: s.GrossMinor})
	if err != nil {
		return err
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO payroll_pay_profiles (tenant_id, employee_id, pay_group_id, structure_id, currency, pay_enc, pay_source, scale_id, effective_from)
		VALUES ($1,$2,$3,$4,$5,$6,'scale',$7,current_date) ON CONFLICT (tenant_id, employee_id) DO NOTHING RETURNING id`,
		tenant, emp, gid, s.StructureID, cur, enc, s.ID).Scan(&id); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.profile.from_scale", ObjectType: "payroll_pay_profile", ObjectID: id.String(), EntityID: &ref.EntityID, Sensitive: true,
		After: map[string]any{"salary": s.GrossMinor, "scale": s.ID.String()}})
	return nil
}

func strFromAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
