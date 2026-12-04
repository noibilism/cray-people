package benefits

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// statusExpr derives the public status: an active enrolment whose effective date is still ahead is pending.
func statusExpr(todayArg string) string {
	return `CASE WHEN en.status='cancelled' THEN 'cancelled' WHEN en.effective_date > ` + todayArg + `::date THEN 'pending' ELSE 'active' END`
}

type enrolmentOut struct {
	ID               string    `json:"id"`
	EmployeeID       string    `json:"employee_id"`
	EmployeeName     string    `json:"employee_name"`
	EmployeeNumber   string    `json:"employee_number,omitempty"`
	Department       *string   `json:"department"`
	DepartmentPath   string    `json:"department_path"`
	EntityID         string    `json:"entity_id"`
	EntityName       string    `json:"entity_name,omitempty"`
	PlanID           string    `json:"plan_id"`
	PlanName         string    `json:"plan_name"`
	ProviderName     *string   `json:"provider_name"`
	Category         string    `json:"category"`
	Status           string    `json:"status"`
	EffectiveDate    string    `json:"effective_date"`
	EndDate          *string   `json:"end_date"`
	DependantIDs     []string  `json:"dependant_ids"`
	DependantsCount  int       `json:"dependants_count"`
	DocumentsMissing int       `json:"documents_missing"`
	EmployeePremium  int64     `json:"employee_premium_minor"`
	EmployerPremium  int64     `json:"employer_premium_minor"`
	Currency         string    `json:"currency"`
	CreatedAt        time.Time `json:"created_at"`
}

const enrolCols = `en.id, en.employee_id, e.first_name || ' ' || e.last_name, e.employee_number, d.name, en.entity_id, ent.name, en.plan_id, p.name, pr.name, en.category, %s, en.effective_date, en.end_date,
	en.dependants_count, (SELECT count(*) FROM benefit_enrolment_dependants x JOIN benefit_dependants bd ON bd.tenant_id=x.tenant_id AND bd.id=x.dependant_id
	  WHERE x.tenant_id=en.tenant_id AND x.enrolment_id=en.id AND bd.document_status IN ('missing','rejected')), en.employee_premium_minor, en.employer_premium_minor, en.currency, en.created_at, coalesce(dp.path,'')`

const enrolFrom = ` FROM benefit_enrolments en JOIN employees e ON e.tenant_id=en.tenant_id AND e.id=en.employee_id
	JOIN benefit_plans p ON p.tenant_id=en.tenant_id AND p.id=en.plan_id LEFT JOIN benefit_providers pr ON pr.tenant_id=p.tenant_id AND pr.id=p.provider_id
	JOIN entities ent ON ent.tenant_id=en.tenant_id AND ent.id=en.entity_id LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
	LEFT JOIN department_paths dp ON dp.tenant_id=e.tenant_id AND dp.id=e.department_id`

func scanEnrolment(r interface{ Scan(...any) error }) (*enrolmentOut, error) {
	var o enrolmentOut
	var eff time.Time
	var end sql.NullTime
	if err := r.Scan(&o.ID, &o.EmployeeID, &o.EmployeeName, &o.EmployeeNumber, &o.Department, &o.EntityID, &o.EntityName, &o.PlanID, &o.PlanName, &o.ProviderName, &o.Category, &o.Status, &eff, &end,
		&o.DependantsCount, &o.DocumentsMissing, &o.EmployeePremium, &o.EmployerPremium, &o.Currency, &o.CreatedAt, &o.DepartmentPath); err != nil {
		return nil, err
	}
	o.EffectiveDate = fmtDate(eff)
	if end.Valid {
		s := fmtDate(end.Time)
		o.EndDate = &s
	}
	o.DependantIDs = []string{}
	return &o, nil
}

// withDependantIDs fills DependantIDs for a page of enrolments using one query.
func withDependantIDs(ctx context.Context, db core.DBTX, tenant uuid.UUID, items []*enrolmentOut) error {
	if len(items) == 0 {
		return nil
	}
	idx := map[string]*enrolmentOut{}
	ids := ""
	for i, it := range items {
		idx[it.ID] = it
		if i > 0 {
			ids += ","
		}
		ids += it.ID
	}
	rows, err := db.QueryContext(ctx, `SELECT enrolment_id::text, dependant_id::text FROM benefit_enrolment_dependants WHERE tenant_id=$1 AND enrolment_id = ANY($2::uuid[]) ORDER BY dependant_id`, tenant, "{"+ids+"}")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var eid, did string
		if err := rows.Scan(&eid, &did); err != nil {
			return err
		}
		idx[eid].DependantIDs = append(idx[eid].DependantIDs, did)
	}
	return rows.Err()
}

func enrolmentByID(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, now time.Time) (*enrolmentOut, error) {
	o, err := scanEnrolment(db.QueryRowContext(ctx, fmt.Sprintf(`SELECT `+enrolCols, statusExpr("$3"))+enrolFrom+` WHERE en.tenant_id=$1 AND en.id=$2`, tenant, id, fmtDate(now)))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := withDependantIDs(ctx, db, tenant, []*enrolmentOut{o}); err != nil {
		return nil, err
	}
	return o, nil
}

// liveEnrolments are the employee's active (or pending) enrolments.
func liveEnrolments(ctx context.Context, db core.DBTX, tenant, employee uuid.UUID, now time.Time) ([]*enrolmentOut, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT `+enrolCols, statusExpr("$3"))+enrolFrom+` WHERE en.tenant_id=$1 AND en.employee_id=$2 AND en.status='active' ORDER BY en.category, en.created_at DESC`, tenant, employee, fmtDate(now))
	if err != nil {
		return nil, err
	}
	var out []*enrolmentOut
	for rows.Next() {
		o, err := scanEnrolment(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return out, withDependantIDs(ctx, db, tenant, out)
}

type depRow struct {
	ID     uuid.UUID
	Status string
}

// loadDependants validates that every id is a live dependant of the employee.
func loadDependants(ctx context.Context, db core.DBTX, tenant, employee uuid.UUID, ids []uuid.UUID) ([]depRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	arr := ""
	for i, id := range ids {
		if i > 0 {
			arr += ","
		}
		arr += id.String()
	}
	rows, err := db.QueryContext(ctx, `SELECT id, document_status FROM benefit_dependants WHERE tenant_id=$1 AND employee_id=$2 AND deleted_at IS NULL AND id = ANY($3::uuid[])`, tenant, employee, "{"+arr+"}")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []depRow
	for rows.Next() {
		var d depRow
		if err := rows.Scan(&d.ID, &d.Status); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

func linkDependants(ctx context.Context, db core.DBTX, tenant, enrolment uuid.UUID, ids []uuid.UUID) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM benefit_enrolment_dependants WHERE tenant_id=$1 AND enrolment_id=$2`, tenant, enrolment); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := db.ExecContext(ctx, `INSERT INTO benefit_enrolment_dependants (tenant_id, enrolment_id, dependant_id) VALUES ($1,$2,$3)`, tenant, enrolment, id); err != nil {
			return err
		}
	}
	return nil
}

var errClosed = core.ErrConflict("Enrolment is closed. You can enrol during an open enrolment window or within 60 days of joining.")

// enrol creates or updates the employee's enrolment in a plan (one live enrolment per category).
// Switching plan ends the previous enrolment the day before the new one starts. It serialises per employee.
func enrol(ctx context.Context, db core.DBTX, tenant uuid.UUID, e *emp, planID uuid.UUID, depIDs []uuid.UUID, by *uuid.UUID, now time.Time) (uuid.UUID, error) {
	if e.Status == "terminated" {
		return uuid.Nil, core.ErrForbidden("Terminated employees cannot enrol")
	}
	if err := lockEmployee(ctx, db, tenant, e.ID); err != nil {
		return uuid.Nil, err
	}
	p, err := eligiblePlan(ctx, db, tenant, e, planID)
	if err != nil {
		return uuid.Nil, err
	}
	if p == nil {
		return uuid.Nil, valErr("plan_id", "This plan is not available to you")
	}
	depIDs = dedupe(depIDs)
	if len(depIDs) > p.MaxDependants {
		if p.MaxDependants == 0 {
			return uuid.Nil, valErr("dependant_ids", p.Name+" covers the employee only")
		}
		return uuid.Nil, valErr("dependant_ids", fmt.Sprintf("%s covers at most %d dependants", p.Name, p.MaxDependants))
	}
	deps, err := loadDependants(ctx, db, tenant, e.ID, depIDs)
	if err != nil {
		return uuid.Nil, err
	}
	if len(deps) != len(depIDs) {
		return uuid.Nil, valErr("dependant_ids", "One or more dependants were not found")
	}
	var cur struct {
		ID        uuid.UUID
		PlanID    uuid.UUID
		Effective time.Time
	}
	var haveCur bool
	err = db.QueryRowContext(ctx, `SELECT id, plan_id, effective_date FROM benefit_enrolments WHERE tenant_id=$1 AND employee_id=$2 AND category=$3 AND status='active' FOR UPDATE`, tenant, e.ID, p.Category).Scan(&cur.ID, &cur.PlanID, &cur.Effective)
	switch {
	case err == sql.ErrNoRows:
	case err != nil:
		return uuid.Nil, err
	default:
		haveCur = true
		cur.Effective = day(cur.Effective)
	}
	w, err := openWindow(ctx, db, tenant, e.EntityID, now)
	if err != nil {
		return uuid.Nil, err
	}
	newJoiner := !e.Start.Before(now.AddDate(0, 0, -60))
	emp, er := p.premiums(len(depIDs))
	// same plan: only the covered dependants may change, and only while enrolment is open
	if haveCur && cur.PlanID == p.ID {
		if w == nil && !newJoiner {
			return uuid.Nil, errClosed
		}
		if _, err := db.ExecContext(ctx, `UPDATE benefit_enrolments SET employee_premium_minor=$3, employer_premium_minor=$4, dependants_count=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, cur.ID, emp, er, len(depIDs)); err != nil {
			return uuid.Nil, err
		}
		return cur.ID, linkDependants(ctx, db, tenant, cur.ID, depIDs)
	}
	if w == nil && !newJoiner {
		return uuid.Nil, errClosed
	}
	var eff time.Time
	var winID any
	if w != nil {
		eff, winID = w.Effective, w.ID
	} else {
		eff = firstOfNextMonth(now)
	}
	if haveCur {
		if _, err := db.ExecContext(ctx, `UPDATE benefit_enrolments SET status='cancelled', cancel_reason='Changed plan', updated_at=now(),
			end_date = CASE WHEN effective_date > $3::date - 1 THEN effective_date - 1 ELSE $3::date - 1 END WHERE tenant_id=$1 AND id=$2`, tenant, cur.ID, fmtDate(eff)); err != nil {
			return uuid.Nil, err
		}
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO benefit_enrolments (tenant_id, employee_id, entity_id, plan_id, category, window_id, effective_date, employee_premium_minor, employer_premium_minor, currency, dependants_count, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8,$9,$10,$11,$12) RETURNING id`,
		tenant, e.ID, e.EntityID, p.ID, p.Category, winID, fmtDate(eff), emp, er, p.Currency, len(depIDs), by).Scan(&id); err != nil {
		return uuid.Nil, err
	}
	return id, linkDependants(ctx, db, tenant, id, depIDs)
}

// cancelEnrolment ends a live enrolment. An enrolment that has already started ends yesterday; one that has
// not started ends the day before it would have started (it never costs anything).
func cancelEnrolment(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, reason string, now time.Time) error {
	res, err := db.ExecContext(ctx, `UPDATE benefit_enrolments SET status='cancelled', cancel_reason=$3, updated_at=now(),
		end_date = CASE WHEN effective_date > $4::date THEN effective_date - 1 ELSE $4::date END WHERE tenant_id=$1 AND id=$2 AND status='active'`, tenant, id, reason, fmtDate(now))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.ErrConflict("This enrolment has already ended")
	}
	return nil
}
