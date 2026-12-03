package benefits

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// Deduction is one benefit premium to take from an employee's pay for a period. The payroll module reads these
// through BenefitDeductions and turns each into a deduction line (and the employer part into a cost line).
type Deduction struct {
	EmployeeID          uuid.UUID
	EnrolmentID         uuid.UUID
	PlanID              uuid.UUID
	PlanName            string
	Category            string // hmo, pension_addon, life, wellness
	ProviderName        string
	Code                string // BEN-HMO, BEN-PENSION_ADDON, BEN-LIFE, BEN-WELLNESS
	EmployeeAmountMinor int64
	EmployerAmountMinor int64
	Currency            string
	EffectiveDate       time.Time
	EndDate             *time.Time
}

// BenefitDeductions returns the premiums to deduct for one entity and one period ("YYYY-MM").
//
// Rule: an enrolment is charged for a whole month when it is in force on the last day of that month
// (effective_date <= last day, and end_date is empty or >= last day). Amounts are the premium snapshot taken
// when the employee enrolled, so a later plan price change does not alter an existing enrolment. Rows are
// ordered by employee then category so a payroll run is reproducible. Call it with the payroll run's own
// transaction (db) so RLS applies; entityID narrows to the pay group's legal entity.
func BenefitDeductions(ctx context.Context, db core.DBTX, entityID uuid.UUID, period string) ([]Deduction, error) {
	if !monthRe.MatchString(period) {
		return nil, valErr("period", "must be YYYY-MM")
	}
	end, _ := monthEnd(period)
	return deductions(ctx, db, `en.entity_id = $1`, []any{entityID}, end)
}

// EmployeeDeductions is BenefitDeductions for one employee (payslip preview, final pay).
func EmployeeDeductions(ctx context.Context, db core.DBTX, employeeID uuid.UUID, period string) ([]Deduction, error) {
	if !monthRe.MatchString(period) {
		return nil, valErr("period", "must be YYYY-MM")
	}
	end, _ := monthEnd(period)
	return deductions(ctx, db, `en.employee_id = $1`, []any{employeeID}, end)
}

func deductions(ctx context.Context, db core.DBTX, where string, args []any, end time.Time) ([]Deduction, error) {
	args = append(args, fmtDate(end))
	rows, err := db.QueryContext(ctx, `SELECT en.employee_id, en.id, en.plan_id, p.name, en.category, coalesce(pr.name,''), en.employee_premium_minor, en.employer_premium_minor, en.currency, en.effective_date, en.end_date
		FROM benefit_enrolments en JOIN benefit_plans p ON p.tenant_id=en.tenant_id AND p.id=en.plan_id
		LEFT JOIN benefit_providers pr ON pr.tenant_id=p.tenant_id AND pr.id=p.provider_id
		WHERE `+where+` AND en.effective_date <= $2::date AND (en.end_date IS NULL OR en.end_date >= $2::date)
		ORDER BY en.employee_id, en.category, en.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Deduction
	for rows.Next() {
		var d Deduction
		var eff time.Time
		var endD *time.Time
		if err := rows.Scan(&d.EmployeeID, &d.EnrolmentID, &d.PlanID, &d.PlanName, &d.Category, &d.ProviderName, &d.EmployeeAmountMinor, &d.EmployerAmountMinor, &d.Currency, &eff, &endD); err != nil {
			return nil, err
		}
		d.Currency = strings.TrimSpace(d.Currency)
		d.Code = "BEN-" + strings.ToUpper(d.Category)
		d.EffectiveDate = day(eff)
		if endD != nil {
			e := day(*endD)
			d.EndDate = &e
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
