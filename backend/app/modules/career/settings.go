package career

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// The plan due date (v1.1) is one company wide date: by then everyone mapped should have a development plan with at least one
// goal. It is information only. Nothing is ever blocked because a person is overdue.

// sqlToday is today's date in UTC, the same clock the check-in quarters use.
const sqlToday = `(now() AT TIME ZONE 'UTC')::date`

// planDueSQL reads the due date for an employee row alias e.
const planDueSQL = `(SELECT cs.plan_due_date FROM career_settings cs WHERE cs.tenant_id=e.tenant_id)`

// planOverdueSQL is true when the due date has passed, the employee is mapped (el is career_employee_levels) and they have no
// non-archived plan with at least one goal (p is that plan, or null).
const planOverdueSQL = `(coalesce(` + planDueSQL + ` < ` + sqlToday + `, false) AND el.employee_id IS NOT NULL
	AND NOT EXISTS (SELECT 1 FROM career_goals cg WHERE cg.tenant_id=e.tenant_id AND cg.plan_id=p.id))`

// loadPlanDue reads the tenant's due date (nil when not set).
func loadPlanDue(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID) (*time.Time, error) {
	var d *time.Time
	err := db.QueryRowContext(ctx, `SELECT plan_due_date FROM career_settings WHERE tenant_id=$1`, tenant).Scan(&d)
	if err != nil && !talent.IsNoRows(err) {
		return nil, core.ErrInternal(err)
	}
	return d, nil
}

// planOverdueFor says whether one employee is overdue today.
func planOverdueFor(ctx contractshttp.Context, db core.DBTX, tenant, emp uuid.UUID) (bool, error) {
	var overdue bool
	err := db.QueryRowContext(ctx, `SELECT `+planOverdueSQL+` FROM employees e
		LEFT JOIN career_employee_levels el ON el.tenant_id=e.tenant_id AND el.employee_id=e.id
		LEFT JOIN career_plans p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id AND p.status<>'archived'
		WHERE e.tenant_id=$1 AND e.id=$2`, tenant, emp).Scan(&overdue)
	if err != nil {
		return false, core.ErrInternal(err)
	}
	return overdue, nil
}

type settingsOut struct {
	PlanDueDate *string    `json:"plan_due_date"`
	UpdatedAt   *time.Time `json:"updated_at"`
	UpdatedBy   *string    `json:"updated_by_name"`
}

func loadSettings(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID) (*settingsOut, error) {
	out := &settingsOut{}
	var d *time.Time
	err := db.QueryRowContext(ctx, `SELECT s.plan_due_date, s.updated_at, u.name FROM career_settings s
		LEFT JOIN users u ON u.tenant_id=s.tenant_id AND u.id=s.updated_by WHERE s.tenant_id=$1`, tenant).Scan(&d, &out.UpdatedAt, &out.UpdatedBy)
	if err != nil && !talent.IsNoRows(err) {
		return nil, core.ErrInternal(err)
	}
	out.PlanDueDate = dateOut(d)
	return out, nil
}

// AdminSettings handles GET /admin/career/settings.
func AdminSettings(ctx contractshttp.Context) contractshttp.Response {
	if _, _, err := adminScope(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	out, err := loadSettings(ctx, core.DBFor(ctx), core.TenantID(ctx))
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, out)
}

type settingsReq struct {
	// PlanDueDate must be present: a date as YYYY-MM-DD, or null to clear it.
	PlanDueDate json.RawMessage `json:"plan_due_date"`
}

// AdminPutSettings handles PUT /admin/career/settings {plan_due_date: "YYYY-MM-DD" | null}. Group wide administrators only.
func AdminPutSettings(ctx contractshttp.Context) contractshttp.Response {
	pr, err := groupAdmin(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req settingsReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	var due *time.Time
	switch raw := strings.TrimSpace(string(req.PlanDueDate)); raw {
	case "":
		return core.Fail(ctx, core.ErrValidation(map[string]string{"plan_due_date": "is required: send a date as YYYY-MM-DD or null"}))
	case "null":
	default:
		var s string
		if err := json.Unmarshal(req.PlanDueDate, &s); err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"plan_due_date": "must be a date as YYYY-MM-DD or null"}))
		}
		d, err := time.Parse(dateFmt, strings.TrimSpace(s))
		if err != nil || d.Year() < 2000 || d.Year() > 2100 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"plan_due_date": "must be a date as YYYY-MM-DD or null"}))
		}
		due = &d
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	before, err := loadPlanDue(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO career_settings (tenant_id, plan_due_date, updated_by, updated_at) VALUES ($1,$2,$3,now())
		ON CONFLICT (tenant_id) DO UPDATE SET plan_due_date=EXCLUDED.plan_due_date, updated_by=EXCLUDED.updated_by, updated_at=now()`, tenant, due, pr.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	recordEvent(ctx, "career.settings.update", "career_settings", tenant, nil, map[string]any{"plan_due_date": dateOut(before)}, map[string]any{"plan_due_date": dateOut(due)}, nil)
	out, err := loadSettings(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, out)
}
