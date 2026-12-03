package timeoff

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// This file is the small read API other modules may call (see docs/CROSS-MODULE.md).

// Balance is one leave type balance of an employee for a year (days, derived from the ledger).
type Balance = balanceOut

// Balances returns the leave balances of an employee for a year. It reads only.
func Balances(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID, year int) ([]Balance, error) {
	e, err := employeeByID(ctx, db, tenantID, employeeID)
	if err != nil || e == nil {
		return nil, err
	}
	return computeBalances(ctx, db, tenantID, e, year, today())
}

// OutOfOffice is an employee on approved leave on a date.
type OutOfOffice struct {
	EmployeeID uuid.UUID
	Name       string
	EntityID   uuid.UUID
	Until      time.Time
	HalfDay    string
}

// OutOn lists employees with approved leave covering date (for dashboards and "who is out today").
// The leave type is deliberately not exposed.
func OutOn(ctx context.Context, db core.DBTX, tenantID uuid.UUID, date time.Time, entityID *uuid.UUID, limit int) ([]OutOfOffice, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	var ent any
	if entityID != nil {
		ent = *entityID
	}
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.first_name || ' ' || e.last_name, e.entity_id, r.end_date, coalesce(r.half_day,'')
		FROM leave_requests r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
		WHERE r.tenant_id=$1 AND r.status='approved' AND r.start_date <= $2::date AND r.end_date >= $2::date AND ($3::uuid IS NULL OR r.entity_id = $3::uuid)
		ORDER BY e.last_name, e.first_name, e.id LIMIT $4`, tenantID, fmtDate(date), ent, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutOfOffice
	for rows.Next() {
		var o OutOfOffice
		if err := rows.Scan(&o.EmployeeID, &o.Name, &o.EntityID, &o.Until, &o.HalfDay); err != nil {
			return nil, err
		}
		o.Until = day(o.Until)
		out = append(out, o)
	}
	return out, rows.Err()
}

// RunProvisioning brings leave grants, monthly accruals and carry-over expiry up to date for every employee
// (optionally limited to a scope) and returns how many were processed. Idempotent and safe to run twice;
// it is what the scheduled monthly job and POST /admin/leave/accruals/run call.
func RunProvisioning(ctx context.Context, db core.DBTX, tenantID uuid.UUID, scope *core.Scope, asOf time.Time) (int, error) {
	pols, err := loadPolicies(ctx, db, tenantID)
	if err != nil {
		return 0, err
	}
	b := &qb{}
	b.and("e.tenant_id = %s", tenantID)
	b.and("e.status <> 'terminated'")
	b.and("e.start_date <= %s::date", fmtDate(asOf))
	if scope != nil {
		b.scope(*scope, "e.user_id", "e.entity_id")
	}
	rows, err := db.QueryContext(ctx, `SELECT `+empCols+` FROM employees e WHERE `+b.sql()+` ORDER BY e.id`, b.args...)
	if err != nil {
		return 0, err
	}
	var emps []*empRow
	for rows.Next() {
		e, err := scanEmp(rows)
		if err != nil {
			rows.Close()
			return 0, err
		}
		emps = append(emps, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for _, e := range emps {
		if err := lockEmployee(ctx, db, tenantID, e.ID); err != nil {
			return 0, err
		}
		if err := provisionEmployee(ctx, db, tenantID, e, pols, asOf); err != nil {
			return 0, err
		}
	}
	return len(emps), nil
}

// UnpaidDays returns, per employee of one entity, the working days of approved unpaid leave that fall inside
// [from, to] (inclusive). Weekends and the employee's public holidays do not count and a half day counts 0.5.
// Payroll uses it to reduce pay for a period. Employees without unpaid leave are absent from the map.
func UnpaidDays(ctx context.Context, db core.DBTX, tenantID, entityID uuid.UUID, from, to time.Time) (map[uuid.UUID]float64, error) {
	from, to = day(from), day(to)
	out := map[uuid.UUID]float64{}
	if to.Before(from) {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT r.employee_id, e.country, r.start_date, r.end_date, r.half_day IS NOT NULL
		FROM leave_requests r JOIN leave_types t ON t.tenant_id=r.tenant_id AND t.id=r.leave_type_id JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
		WHERE r.tenant_id=$1 AND r.entity_id=$2 AND r.status='approved' AND NOT t.paid AND r.start_date <= $4::date AND r.end_date >= $3::date
		ORDER BY r.employee_id, r.start_date, r.id`, tenantID, entityID, fmtDate(from), fmtDate(to))
	if err != nil {
		return nil, err
	}
	type item struct {
		emp     uuid.UUID
		country string
		s, e    time.Time
		half    bool
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.emp, &it.country, &it.s, &it.e, &it.half); err != nil {
			rows.Close()
			return nil, err
		}
		it.s, it.e = day(it.s), day(it.e)
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	hol := map[string]map[time.Time]string{}
	for _, it := range items {
		h, ok := hol[it.country]
		if !ok {
			var err error
			if h, err = loadHolidays(ctx, db, tenantID, strings.TrimSpace(it.country), from, to); err != nil {
				return nil, err
			}
			hol[it.country] = h
		}
		s, e := it.s, it.e
		if s.Before(from) {
			s = from
		}
		if e.After(to) {
			e = to
		}
		if d := workingDays(s, e, h, it.half).total(); d > 0 {
			out[it.emp] += d.Float()
		}
	}
	return out, nil
}
