package benefits

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

const dateFmt = "2006-01-02"

func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
func today() time.Time           { return day(time.Now().UTC()) }
func fmtDate(t time.Time) string { return t.Format(dateFmt) }
func parseDate(s string) (time.Time, error) {
	t, err := time.Parse(dateFmt, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("must be a date like 2026-03-31")
	}
	return t, nil
}

// valErr is a 422 whose message is shown to the person as the form error.
func valErr(field, msg string) *core.AppError {
	e := core.ErrValidation(map[string]string{field: msg})
	e.Message = msg
	return e
}

func asApp(err error) error {
	if _, ok := err.(*core.AppError); ok {
		return err
	}
	return core.ErrInternal(err)
}

func parseUUID(s string) (uuid.UUID, bool) {
	id, err := uuid.Parse(s)
	return id, err == nil
}

func entityPtr(id uuid.UUID) *uuid.UUID { return &id }

// qb builds a parameterised WHERE clause; values are always bound.
type qb struct {
	args  []any
	where []string
}

func (b *qb) arg(v any) string {
	b.args = append(b.args, v)
	return "$" + strconv.Itoa(len(b.args))
}

func (b *qb) and(cond string, vals ...any) {
	ph := make([]any, len(vals))
	for i, v := range vals {
		ph[i] = b.arg(v)
	}
	b.where = append(b.where, fmt.Sprintf(cond, ph...))
}

func (b *qb) sql() string { return strings.Join(b.where, " AND ") }

func (b *qb) scope(s core.Scope, userCol, entityCol string) {
	frag, args := s.SQL(userCol, entityCol, len(b.args)+1)
	b.args = append(b.args, args...)
	b.where = append(b.where, "("+frag+")")
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ------------------------------------------------------------------------------------------ employee

type emp struct {
	ID         uuid.UUID
	EntityID   uuid.UUID
	UserID     *uuid.UUID
	ManagerID  *uuid.UUID
	Name       string
	Start      time.Time
	Status     string
	Currency   string
	GradeLevel int
}

const empSel = `SELECT e.id, e.entity_id, e.user_id, e.manager_id, e.first_name || ' ' || e.last_name, e.start_date, e.status, en.currency, coalesce(g.level, 0)
	FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id`

func scanEmp(r interface{ Scan(...any) error }) (*emp, error) {
	var e emp
	if err := r.Scan(&e.ID, &e.EntityID, &e.UserID, &e.ManagerID, &e.Name, &e.Start, &e.Status, &e.Currency, &e.GradeLevel); err != nil {
		return nil, err
	}
	e.Start = day(e.Start)
	return &e, nil
}

func empByUser(ctx context.Context, db core.DBTX, tenant, user uuid.UUID) (*emp, error) {
	e, err := scanEmp(db.QueryRowContext(ctx, empSel+` WHERE e.tenant_id=$1 AND e.user_id=$2`, tenant, user))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return e, err
}

func empByID(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (*emp, error) {
	e, err := scanEmp(db.QueryRowContext(ctx, empSel+` WHERE e.tenant_id=$1 AND e.id=$2`, tenant, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return e, err
}

func lockEmployee(ctx context.Context, db core.DBTX, tenant, employee uuid.UUID) error {
	_, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "benefits:"+tenant.String()+":"+employee.String())
	return err
}

// ------------------------------------------------------------------------------------------ plans

type plan struct {
	ID            uuid.UUID
	Name          string
	Category      string
	ProviderID    *uuid.UUID
	ProviderName  *string
	Description   string
	Currency      string
	Employee      int64
	Employer      int64
	PerDependant  int64
	MaxDependants int
	MinGrade      *int
	Active        bool
	EntityIDs     []uuid.UUID
	Enrolled      int
}

const planCols = `p.id, p.name, p.category, p.provider_id, pr.name, p.description, p.currency, p.employee_premium_minor, p.employer_premium_minor, p.per_dependant_minor, p.max_dependants, p.min_grade_level, p.active`
const planFrom = ` FROM benefit_plans p LEFT JOIN benefit_providers pr ON pr.tenant_id=p.tenant_id AND pr.id=p.provider_id`

func scanPlan(r interface{ Scan(...any) error }) (*plan, error) {
	var p plan
	if err := r.Scan(&p.ID, &p.Name, &p.Category, &p.ProviderID, &p.ProviderName, &p.Description, &p.Currency, &p.Employee, &p.Employer, &p.PerDependant, &p.MaxDependants, &p.MinGrade, &p.Active); err != nil {
		return nil, err
	}
	return &p, nil
}

// eligibleWhere restricts plans to those an employee may join: active, same currency as their entity,
// grade high enough, and (when the plan names entities) their entity listed.
const eligibleWhere = ` p.tenant_id=$1 AND p.active AND p.currency=$2 AND (p.min_grade_level IS NULL OR p.min_grade_level <= $3)
	AND (NOT EXISTS (SELECT 1 FROM benefit_plan_entities pe WHERE pe.tenant_id=p.tenant_id AND pe.plan_id=p.id)
	     OR EXISTS (SELECT 1 FROM benefit_plan_entities pe WHERE pe.tenant_id=p.tenant_id AND pe.plan_id=p.id AND pe.entity_id=$4))`

func eligiblePlans(ctx context.Context, db core.DBTX, tenant uuid.UUID, e *emp) ([]*plan, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+planCols+planFrom+` WHERE`+eligibleWhere+` ORDER BY p.category, p.employee_premium_minor, lower(p.name), p.id`, tenant, e.Currency, e.GradeLevel, e.EntityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func eligiblePlan(ctx context.Context, db core.DBTX, tenant uuid.UUID, e *emp, id uuid.UUID) (*plan, error) {
	p, err := scanPlan(db.QueryRowContext(ctx, `SELECT `+planCols+planFrom+` WHERE`+eligibleWhere+` AND p.id=$5`, tenant, e.Currency, e.GradeLevel, e.EntityID, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// premiums returns the employee and employer monthly amounts for a plan with n dependants.
func (p *plan) premiums(n int) (int64, int64) {
	return p.Employee + p.PerDependant*int64(n), p.Employer
}

// ------------------------------------------------------------------------------------------ windows

type window struct {
	ID        uuid.UUID
	Name      string
	Opens     time.Time
	Closes    time.Time
	Effective time.Time
	EntityID  *uuid.UUID
	Status    string
}

func (w *window) open(now time.Time) bool {
	return w.Status == "active" && !now.Before(w.Opens) && !now.After(w.Closes)
}

const winCols = `w.id, w.name, w.opens_on, w.closes_on, w.effective_date, w.entity_id, w.status`

func scanWindow(r interface{ Scan(...any) error }) (*window, error) {
	var w window
	if err := r.Scan(&w.ID, &w.Name, &w.Opens, &w.Closes, &w.Effective, &w.EntityID, &w.Status); err != nil {
		return nil, err
	}
	w.Opens, w.Closes, w.Effective = day(w.Opens), day(w.Closes), day(w.Effective)
	return &w, nil
}

// openWindow returns the window that is open today for an entity (entity-specific first), or nil.
func openWindow(ctx context.Context, db core.DBTX, tenant, entity uuid.UUID, now time.Time) (*window, error) {
	w, err := scanWindow(db.QueryRowContext(ctx, `SELECT `+winCols+` FROM benefit_open_enrolments w WHERE w.tenant_id=$1 AND w.status='active' AND w.opens_on <= $3::date AND w.closes_on >= $3::date
		AND (w.entity_id IS NULL OR w.entity_id=$2) ORDER BY (w.entity_id IS NULL), w.opens_on DESC, w.id LIMIT 1`, tenant, entity, fmtDate(now)))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return w, err
}

func firstOfNextMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
}
