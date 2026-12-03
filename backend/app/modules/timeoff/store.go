package timeoff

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

// qb builds a parameterised WHERE clause. Values are always bound, never concatenated.
type qb struct {
	args  []any
	where []string
}

func (b *qb) arg(v any) string {
	b.args = append(b.args, v)
	return "$" + strconv.Itoa(len(b.args))
}

// and adds a condition; every %s is replaced by a placeholder bound to the matching value.
func (b *qb) and(cond string, vals ...any) {
	ph := make([]any, len(vals))
	for i, v := range vals {
		ph[i] = b.arg(v)
	}
	b.where = append(b.where, fmt.Sprintf(cond, ph...))
}

func (b *qb) sql() string { return strings.Join(b.where, " AND ") }

// dec renders hundredths of a day as an exact decimal string for a numeric parameter.
func dec(d Days) string {
	sign := ""
	if d < 0 {
		sign = "-"
		d = -d
	}
	return fmt.Sprintf("%s%d.%02d", sign, d/100, d%100)
}

// Money-like column helper: numeric days to hundredths.
const hundFmt = "round(%s*100)::bigint"

func hund(col string) string { return fmt.Sprintf(hundFmt, col) }

type empRow struct {
	ID        uuid.UUID
	EntityID  uuid.UUID
	GradeID   *uuid.UUID
	ManagerID *uuid.UUID
	UserID    *uuid.UUID
	Country   string
	Status    string
	Start     time.Time
	FirstName string
	LastName  string
}

func (e *empRow) Name() string { return strings.TrimSpace(e.FirstName + " " + e.LastName) }

const empCols = `e.id, e.entity_id, e.grade_id, e.manager_id, e.user_id, e.country, e.status, e.start_date, e.first_name, e.last_name`

func scanEmp(r interface{ Scan(...any) error }) (*empRow, error) {
	var e empRow
	if err := r.Scan(&e.ID, &e.EntityID, &e.GradeID, &e.ManagerID, &e.UserID, &e.Country, &e.Status, &e.Start, &e.FirstName, &e.LastName); err != nil {
		return nil, err
	}
	e.Start = day(e.Start)
	return &e, nil
}

// employeeByUser finds the employee record of a login (nil when the user has none).
func employeeByUser(ctx context.Context, db core.DBTX, tenant, user uuid.UUID) (*empRow, error) {
	e, err := scanEmp(db.QueryRowContext(ctx, `SELECT `+empCols+` FROM employees e WHERE e.tenant_id=$1 AND e.user_id=$2`, tenant, user))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return e, err
}

func employeeByID(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (*empRow, error) {
	e, err := scanEmp(db.QueryRowContext(ctx, `SELECT `+empCols+` FROM employees e WHERE e.tenant_id=$1 AND e.id=$2`, tenant, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return e, err
}

type typeRow struct {
	ID          uuid.UUID
	Code        string
	Name        string
	Description string
	Paid        bool
	AllowHalf   bool
	AttachAfter *Days
	Backdate    int
	Private     bool
	Color       string
	Sort        int
	Active      bool
}

var typeCols = `t.id, t.code, t.name, t.description, t.paid, t.allow_half_day, ` + `CASE WHEN t.attachment_after_days IS NULL THEN NULL ELSE ` + hund("t.attachment_after_days") + ` END` + `, t.backdate_days, t.is_private, t.color, t.sort_order, t.active`

func scanType(r interface{ Scan(...any) error }) (*typeRow, error) {
	var t typeRow
	var aa sql.NullInt64
	if err := r.Scan(&t.ID, &t.Code, &t.Name, &t.Description, &t.Paid, &t.AllowHalf, &aa, &t.Backdate, &t.Private, &t.Color, &t.Sort, &t.Active); err != nil {
		return nil, err
	}
	if aa.Valid {
		d := Days(aa.Int64)
		t.AttachAfter = &d
	}
	return &t, nil
}

func loadTypes(ctx context.Context, db core.DBTX, tenant uuid.UUID, activeOnly bool) ([]*typeRow, error) {
	q := `SELECT ` + typeCols + ` FROM leave_types t WHERE t.tenant_id=$1`
	if activeOnly {
		q += ` AND t.active`
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY t.sort_order, t.name, t.id`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*typeRow
	for rows.Next() {
		t, err := scanType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// typeByRef resolves a leave type by code or uuid.
func typeByRef(ctx context.Context, db core.DBTX, tenant uuid.UUID, ref string) (*typeRow, error) {
	var t *typeRow
	var err error
	if id, perr := uuid.Parse(ref); perr == nil {
		t, err = scanType(db.QueryRowContext(ctx, `SELECT `+typeCols+` FROM leave_types t WHERE t.tenant_id=$1 AND t.id=$2`, tenant, id))
	} else {
		t, err = scanType(db.QueryRowContext(ctx, `SELECT `+typeCols+` FROM leave_types t WHERE t.tenant_id=$1 AND t.code=$2`, tenant, strings.ToLower(ref)))
	}
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return t, err
}

var policyCols = `p.id, p.leave_type_id, p.entity_id, p.grade_id, p.name, ` + hund("p.annual_days") + `, p.accrual, ` + hund("p.carry_over_max") + `, p.carry_over_expiry_months, ` +
	`CASE WHEN p.balance_cap IS NULL THEN NULL ELSE ` + hund("p.balance_cap") + ` END, p.enforce_balance, ` +
	`CASE WHEN p.max_days_per_request IS NULL THEN NULL ELSE ` + hund("p.max_days_per_request") + ` END, p.effective_from`

func scanPolicy(r interface{ Scan(...any) error }) (*policy, error) {
	var p policy
	var annual, carry int64
	var cp, mx sql.NullInt64
	if err := r.Scan(&p.ID, &p.TypeID, &p.EntityID, &p.GradeID, &p.Name, &annual, &p.Accrual, &carry, &p.CarryExpiryMonths, &cp, &p.Enforce, &mx, &p.EffectiveFrom); err != nil {
		return nil, err
	}
	p.Annual, p.CarryMax = Days(annual), Days(carry)
	if cp.Valid {
		d := Days(cp.Int64)
		p.Cap = &d
	}
	if mx.Valid {
		d := Days(mx.Int64)
		p.MaxPerRequest = &d
	}
	p.EffectiveFrom = day(p.EffectiveFrom)
	return &p, nil
}

// loadPolicies returns every active policy of the tenant (a handful of rows).
func loadPolicies(ctx context.Context, db core.DBTX, tenant uuid.UUID) ([]policy, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+policyCols+` FROM leave_policies p WHERE p.tenant_id=$1 AND p.active`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []policy
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// loadHolidays returns the holidays of a country in [from,to] keyed by date.
func loadHolidays(ctx context.Context, db core.DBTX, tenant uuid.UUID, country string, from, to time.Time) (map[time.Time]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT holiday_date, name FROM public_holidays WHERE tenant_id=$1 AND country=$2 AND holiday_date BETWEEN $3::date AND $4::date`,
		tenant, country, fmtDate(from), fmtDate(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[time.Time]string{}
	for rows.Next() {
		var d time.Time
		var n string
		if err := rows.Scan(&d, &n); err != nil {
			return nil, err
		}
		out[day(d)] = n
	}
	return out, rows.Err()
}

// lockEmployee serialises balance-changing work for one employee for the rest of the transaction.
func lockEmployee(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) error {
	_, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "leave:"+tenant.String()+":"+emp.String())
	return err
}

// ledgerSum is the balance of one (employee, type, year): the sum of its ledger rows.
func ledgerSum(ctx context.Context, db core.DBTX, tenant, emp, typeID uuid.UUID, year int) (Days, error) {
	var n int64
	err := db.QueryRowContext(ctx, `SELECT coalesce(`+hund("sum(days)")+`,0) FROM leave_ledger WHERE tenant_id=$1 AND employee_id=$2 AND leave_type_id=$3 AND period_year=$4`,
		tenant, emp, typeID, year).Scan(&n)
	return Days(n), err
}

// pendingReserved is the number of days of pending requests that already reserve balance in a year.
func pendingReserved(ctx context.Context, db core.DBTX, tenant, emp, typeID uuid.UUID, year int, exclude *uuid.UUID) (Days, error) {
	var n int64
	var ex any
	if exclude != nil {
		ex = *exclude
	}
	err := db.QueryRowContext(ctx, `SELECT coalesce(round(sum((v.value)::numeric)*100),0)::bigint
		FROM leave_requests r CROSS JOIN LATERAL jsonb_each_text(r.year_days) v
		WHERE r.tenant_id=$1 AND r.employee_id=$2 AND r.leave_type_id=$3 AND r.status='pending' AND v.key=$4 AND ($5::uuid IS NULL OR r.id <> $5::uuid)`,
		tenant, emp, typeID, strconv.Itoa(year), ex).Scan(&n)
	return Days(n), err
}

func insertEntry(ctx context.Context, db core.DBTX, tenant, emp, typeID uuid.UUID, e entry, requestID *uuid.UUID, by *uuid.UUID) (bool, error) {
	var ref, exp any
	if e.RefKey != "" {
		ref = e.RefKey
	}
	if e.Expires != nil {
		exp = fmtDate(*e.Expires)
	}
	res, err := db.ExecContext(ctx, `INSERT INTO leave_ledger (tenant_id, employee_id, leave_type_id, period_year, entry_type, days, effective_date, expires_on, request_id, ref_key, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::date,$8::date,$9,$10,$11,$12) ON CONFLICT DO NOTHING`,
		tenant, emp, typeID, e.Year, e.Type, dec(e.Days), fmtDate(e.Effective), exp, requestID, ref, e.Note, by)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// scope appends the SQL for an admin scope (entity or group) over the given user and entity columns.
func (b *qb) scope(s core.Scope, userCol, entityCol string) {
	frag, args := s.SQL(userCol, entityCol, len(b.args)+1)
	b.args = append(b.args, args...)
	b.where = append(b.where, "("+frag+")")
}

func parseUUID(s string) (uuid.UUID, bool) {
	id, err := uuid.Parse(s)
	return id, err == nil
}
