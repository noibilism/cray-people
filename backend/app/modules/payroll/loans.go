package payroll

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

type loanOut struct {
	ID               uuid.UUID `json:"id"`
	EmployeeID       uuid.UUID `json:"employee_id"`
	EmployeeName     string    `json:"employee_name"`
	Label            string    `json:"label"`
	PrincipalMinor   int64     `json:"principal_minor"`
	InstalmentMinor  int64     `json:"instalment_minor"`
	BalanceMinor     int64     `json:"balance_minor"`
	Currency         string    `json:"currency"`
	InterestBp       int       `json:"interest_bp"`
	StartPeriod      string    `json:"start_period"`
	InstalmentsTotal int       `json:"instalments_total"`
	InstalmentsLeft  int       `json:"instalments_left"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
	Schedule         []instOut `json:"schedule,omitempty"`
}

type instOut struct {
	Period        string `json:"period"`
	AmountMinor   int64  `json:"amount_minor"`
	DeductedMinor int64  `json:"deducted_minor"`
	Status        string `json:"status"`
}

const loanSelect = `SELECT l.id, l.employee_id, e.first_name || ' ' || e.last_name, l.label, l.principal_minor, l.instalment_minor, l.currency, l.interest_bp,
	l.start_period, l.status, l.created_at,
	coalesce((SELECT sum(i.amount_minor - i.deducted_minor) FROM payroll_loan_installments i WHERE i.tenant_id=l.tenant_id AND i.loan_id=l.id AND i.status <> 'deducted'),0)::bigint,
	(SELECT count(*) FROM payroll_loan_installments i WHERE i.tenant_id=l.tenant_id AND i.loan_id=l.id)::int,
	(SELECT count(*) FROM payroll_loan_installments i WHERE i.tenant_id=l.tenant_id AND i.loan_id=l.id AND i.status <> 'deducted')::int
	FROM payroll_loans l JOIN employees e ON e.tenant_id=l.tenant_id AND e.id=l.employee_id`

func scanLoan(r interface{ Scan(...any) error }) (loanOut, error) {
	var l loanOut
	err := r.Scan(&l.ID, &l.EmployeeID, &l.EmployeeName, &l.Label, &l.PrincipalMinor, &l.InstalmentMinor, &l.Currency, &l.InterestBp,
		&l.StartPeriod, &l.Status, &l.CreatedAt, &l.BalanceMinor, &l.InstalmentsTotal, &l.InstalmentsLeft)
	return l, err
}

// ListLoans handles GET /admin/payroll/loans?employee_id&status.
func ListLoans(ctx contractshttp.Context) contractshttp.Response {
	pg, err := pageOf(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "e.entity_id", 2)
	if !ok {
		return core.Fail(ctx, core.ErrForbidden(""))
	}
	where := ` WHERE l.tenant_id=$1 AND ` + scope
	args := append([]any{tenant}, sargs...)
	if v := ctx.Request().Query("employee_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("employee_id", "must be an employee id"))
		}
		args = append(args, id)
		where += fmt.Sprintf(" AND l.employee_id=$%d", len(args))
	}
	if v := ctx.Request().Query("status"); v != "" {
		if v != "active" && v != "cleared" && v != "cancelled" {
			return core.Fail(ctx, validation("status", "must be active, cleared or cancelled"))
		}
		args = append(args, v)
		where += fmt.Sprintf(" AND l.status=$%d", len(args))
	}
	db := dbFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_loans l JOIN employees e ON e.tenant_id=l.tenant_id AND e.id=l.employee_id`+where, args...).Scan(&total); err != nil {
		return core.Fail(ctx, internal(err))
	}
	args = append(args, pg.limit, pg.offset)
	rows, err := db.QueryContext(ctx, loanSelect+where+fmt.Sprintf(" ORDER BY l.created_at DESC, l.id DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []loanOut{}
	for rows.Next() {
		l, err := scanLoan(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, out, pg.info(total))
}

// GetLoan handles GET /admin/payroll/loans/{id} (with the repayment schedule).
func GetLoan(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Loan")
	if err != nil {
		return core.Fail(ctx, err)
	}
	l, err := loadLoan(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, l)
}

func loadLoan(ctx contractshttp.Context, id uuid.UUID) (loanOut, error) {
	tenant := core.TenantID(ctx)
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "e.entity_id", 3)
	if !ok {
		return loanOut{}, core.ErrForbidden("")
	}
	db := dbFor(ctx)
	l, err := scanLoan(db.QueryRowContext(ctx, loanSelect+` WHERE l.tenant_id=$1 AND l.id=$2 AND `+scope, append([]any{tenant, id}, sargs...)...))
	if err != nil {
		if isNoRows(err) {
			return l, notFound("Loan")
		}
		return l, internal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT period, amount_minor, deducted_minor, status FROM payroll_loan_installments WHERE tenant_id=$1 AND loan_id=$2 ORDER BY period`, tenant, id)
	if err != nil {
		return l, internal(err)
	}
	defer rows.Close()
	l.Schedule = []instOut{}
	for rows.Next() {
		var i instOut
		if err := rows.Scan(&i.Period, &i.AmountMinor, &i.DeductedMinor, &i.Status); err != nil {
			return l, internal(err)
		}
		l.Schedule = append(l.Schedule, i)
	}
	return l, rows.Err()
}

type loanReq struct {
	EmployeeID      string `json:"employee_id" validate:"required,max=40"`
	Label           string `json:"label" validate:"omitempty,max=120"`
	PrincipalMinor  int64  `json:"principal_minor" validate:"required,min=1"`
	InstalmentMinor int64  `json:"instalment_minor" validate:"required,min=1"`
	InterestBp      int    `json:"interest_bp" validate:"min=0,max=100000"`
	Currency        string `json:"currency" validate:"omitempty,len=3"`
	StartDate       string `json:"start_date" validate:"omitempty,max=10"`
	StartPeriod     string `json:"start_period" validate:"omitempty,max=7"`
}

// BuildInstalments turns loan terms into a repayment schedule. With no interest it repeats the instalment
// and the last one takes the remainder; with interest it uses the engine's flat-interest equal schedule.
func BuildInstalments(principal, instalment int64, interestBp int64, currency, start string) ([]payengine.Installment, error) {
	if principal <= 0 || instalment <= 0 {
		return nil, fmt.Errorf("principal and instalment must be positive")
	}
	n := (principal + instalment - 1) / instalment
	if n > 600 {
		return nil, fmt.Errorf("the schedule would have more than 600 instalments")
	}
	if interestBp > 0 {
		return payengine.BuildLoanSchedule(payengine.M(principal, currency), int(n), start, interestBp)
	}
	out := make([]payengine.Installment, 0, n)
	left := principal
	for i := int64(0); i < n; i++ {
		p, err := payengine.NextPeriod(start, int(i))
		if err != nil {
			return nil, err
		}
		amt := instalment
		if left < amt {
			amt = left
		}
		out = append(out, payengine.Installment{Period: p, Amount: payengine.M(amt, currency)})
		left -= amt
	}
	return out, nil
}

// CreateLoan handles POST /admin/payroll/loans.
func CreateLoan(ctx contractshttp.Context) contractshttp.Response {
	var req loanReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	empID, err := uuid.Parse(req.EmployeeID)
	if err != nil {
		return core.Fail(ctx, validation("employee_id", "must be an employee id"))
	}
	if req.PrincipalMinor > maxGrossMinor {
		return core.Fail(ctx, validation("principal_minor", "is too large"))
	}
	start := req.StartPeriod
	if start == "" && req.StartDate != "" {
		t, err := time.Parse("2006-01-02", req.StartDate)
		if err != nil {
			return core.Fail(ctx, validation("start_date", "must be YYYY-MM-DD"))
		}
		start = t.Format("2006-01")
	}
	if start == "" {
		start = time.Now().UTC().Format("2006-01")
	}
	if !ValidPeriod(start) {
		return core.Fail(ctx, validation("start_period", "must be YYYY-MM"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var entityID uuid.UUID
	var cur string
	err = db.QueryRowContext(ctx, `SELECT e.entity_id, p.currency FROM employees e JOIN payroll_pay_profiles p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id
		WHERE e.tenant_id=$1 AND e.id=$2`, tenant, empID).Scan(&entityID, &cur)
	if err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, validation("employee_id", "employee not found or has no pay profile"))
		}
		return core.Fail(ctx, internal(err))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, validation("employee_id", "employee not found or has no pay profile"))
	}
	if req.Currency != "" && strings.ToUpper(req.Currency) != cur {
		return core.Fail(ctx, validation("currency", "must equal the employee's pay currency "+cur))
	}
	sched, err := BuildInstalments(req.PrincipalMinor, req.InstalmentMinor, int64(req.InterestBp), cur, start)
	if err != nil {
		return core.Fail(ctx, validation("instalment_minor", err.Error()))
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = "Staff loan"
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO payroll_loans (tenant_id, employee_id, label, principal_minor, instalment_minor, interest_bp, currency, start_period, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, tenant, empID, label, req.PrincipalMinor, req.InstalmentMinor, req.InterestBp, cur, start, actor(ctx).UserID).Scan(&id); err != nil {
		return core.Fail(ctx, internal(err))
	}
	periods, amounts := make([]string, len(sched)), make([]int64, len(sched))
	for i, s := range sched {
		periods[i], amounts[i] = s.Period, s.Amount.Minor
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO payroll_loan_installments (tenant_id, loan_id, period, amount_minor)
		SELECT $1, $2, p, a FROM unnest($3::text[], $4::bigint[]) AS t(p, a)`, tenant, id, periods, amounts); err != nil {
		return core.Fail(ctx, internal(err))
	}
	l, err := loadLoan(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.loan.create", ObjectType: "payroll_loan", ObjectID: id.String(), EntityID: &entityID, Sensitive: true,
		After: map[string]any{"employee_id": empID.String(), "salary_principal": req.PrincipalMinor, "instalments": len(sched), "start_period": start}})
	return core.Created(ctx, l)
}

type loanPatch struct {
	Status string `json:"status" validate:"required,oneof=cancelled"`
}

// PatchLoan handles PATCH /admin/payroll/loans/{id}: only cancellation (remaining instalments stop being deducted).
func PatchLoan(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Loan")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req loanPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	l, err := loadLoan(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if l.Status != "active" {
		return core.Fail(ctx, core.ErrConflict("only an active loan can be cancelled"))
	}
	// an instalment already inside an open run keeps its place; the run is the maker-checker point
	var open int
	if err := dbFor(ctx).QueryRowContext(ctx, `SELECT count(*) FROM payroll_lines ln JOIN payroll_runs r ON r.tenant_id=ln.tenant_id AND r.id=ln.run_id
		WHERE ln.tenant_id=$1 AND ln.employee_id=$2 AND r.status IN ('calculated','submitted')`, core.TenantID(ctx), l.EmployeeID).Scan(&open); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if open > 0 {
		return core.Fail(ctx, core.ErrConflict("the employee is part of a payroll run awaiting approval; reject or finish it first"))
	}
	if _, err := dbFor(ctx).ExecContext(ctx, `UPDATE payroll_loans SET status='cancelled', updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id); err != nil {
		return core.Fail(ctx, internal(err))
	}
	l.Status = "cancelled"
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.loan.cancel", ObjectType: "payroll_loan", ObjectID: id.String(), Sensitive: true})
	return core.OK(ctx, l)
}

// applyLoanDeductions records what a run actually deducted per loan (the engine caps deductions at net pay).
// Shortfall stays on the instalment (status partial) and is collected by the next run.
func applyLoanDeductions(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID, deducted map[uuid.UUID]int64) error {
	for loanID, amt := range deducted {
		rows, err := db.QueryContext(ctx, `SELECT id, amount_minor, deducted_minor FROM payroll_loan_installments
			WHERE tenant_id=$1 AND loan_id=$2 AND status IN ('pending','partial') ORDER BY period FOR UPDATE`, tenant, loanID)
		if err != nil {
			return err
		}
		type inst struct {
			id          uuid.UUID
			amount, ded int64
		}
		var list []inst
		for rows.Next() {
			var i inst
			if err := rows.Scan(&i.id, &i.amount, &i.ded); err != nil {
				rows.Close()
				return err
			}
			list = append(list, i)
		}
		rows.Close()
		left := amt
		for _, i := range list {
			if left <= 0 {
				break
			}
			room := i.amount - i.ded
			take := room
			if left < take {
				take = left
			}
			st := "partial"
			if take == room {
				st = "deducted"
			}
			if _, err := db.ExecContext(ctx, `UPDATE payroll_loan_installments SET deducted_minor=deducted_minor+$3, status=$4, run_id=$5 WHERE tenant_id=$1 AND id=$2`,
				tenant, i.id, take, st, runID); err != nil {
				return err
			}
			left -= take
		}
		if _, err := db.ExecContext(ctx, `UPDATE payroll_loans SET status='cleared', updated_at=now() WHERE tenant_id=$1 AND id=$2 AND status='active'
			AND NOT EXISTS (SELECT 1 FROM payroll_loan_installments i WHERE i.tenant_id=$1 AND i.loan_id=$2 AND i.status <> 'deducted')`, tenant, loanID); err != nil {
			return err
		}
	}
	return nil
}

// restoreLoanDeductions undoes applyLoanDeductions for a reversed run.
func restoreLoanDeductions(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID) error {
	if _, err := db.ExecContext(ctx, `UPDATE payroll_loan_installments SET deducted_minor=0, status='pending', run_id=NULL WHERE tenant_id=$1 AND run_id=$2`, tenant, runID); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `UPDATE payroll_loans SET status='active', updated_at=now() WHERE tenant_id=$1 AND status='cleared'
		AND EXISTS (SELECT 1 FROM payroll_loan_installments i WHERE i.tenant_id=$1 AND i.loan_id=payroll_loans.id AND i.status <> 'deducted')`, tenant)
	return err
}

// ---------- recurring bonus / deduction assignments ----------

type recurringOut struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmployeeName string    `json:"employee_name"`
	Kind         string    `json:"kind"`
	ItemID       uuid.UUID `json:"item_id"`
	ItemName     string    `json:"item_name"`
	ItemCode     string    `json:"item_code"`
	AmountMinor  *int64    `json:"amount_minor"`
	Currency     string    `json:"currency"`
	StartPeriod  string    `json:"start_period"`
	EndPeriod    *string   `json:"end_period"`
	Status       string    `json:"status"`
}

const recurringSelect = `SELECT r.id, r.employee_id, e.first_name || ' ' || e.last_name, r.kind, coalesce(r.bonus_id, r.deduction_id), coalesce(b.name, d.name), coalesce(b.code, d.code),
	r.amount_minor, coalesce(b.currency, d.currency), r.start_period, r.end_period, r.status
	FROM payroll_recurring_items r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
	LEFT JOIN payroll_bonuses b ON b.tenant_id=r.tenant_id AND b.id=r.bonus_id
	LEFT JOIN payroll_deductions d ON d.tenant_id=r.tenant_id AND d.id=r.deduction_id`

func scanRecurring(r interface{ Scan(...any) error }) (recurringOut, error) {
	var o recurringOut
	err := r.Scan(&o.ID, &o.EmployeeID, &o.EmployeeName, &o.Kind, &o.ItemID, &o.ItemName, &o.ItemCode, &o.AmountMinor, &o.Currency, &o.StartPeriod, &o.EndPeriod, &o.Status)
	return o, err
}

// ListRecurring handles GET /admin/payroll/recurring-items?employee_id&kind&status.
func ListRecurring(ctx contractshttp.Context) contractshttp.Response {
	pg, err := pageOf(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "e.entity_id", 2)
	if !ok {
		return core.Fail(ctx, core.ErrForbidden(""))
	}
	where := ` WHERE r.tenant_id=$1 AND ` + scope
	args := append([]any{tenant}, sargs...)
	if v := ctx.Request().Query("employee_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("employee_id", "must be an employee id"))
		}
		args = append(args, id)
		where += fmt.Sprintf(" AND r.employee_id=$%d", len(args))
	}
	if v := ctx.Request().Query("kind"); v != "" {
		if v != "bonus" && v != "deduction" {
			return core.Fail(ctx, validation("kind", "must be bonus or deduction"))
		}
		args = append(args, v)
		where += fmt.Sprintf(" AND r.kind=$%d", len(args))
	}
	if v := ctx.Request().Query("status"); v != "" {
		if v != "active" && v != "stopped" {
			return core.Fail(ctx, validation("status", "must be active or stopped"))
		}
		args = append(args, v)
		where += fmt.Sprintf(" AND r.status=$%d", len(args))
	}
	db := dbFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_recurring_items r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id`+where, args...).Scan(&total); err != nil {
		return core.Fail(ctx, internal(err))
	}
	args = append(args, pg.limit, pg.offset)
	rows, err := db.QueryContext(ctx, recurringSelect+where+fmt.Sprintf(" ORDER BY e.last_name, e.first_name, r.created_at, r.id LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []recurringOut{}
	for rows.Next() {
		o, err := scanRecurring(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, out, pg.info(total))
}

type recurringReq struct {
	EmployeeID  string `json:"employee_id" validate:"required,max=40"`
	Kind        string `json:"kind" validate:"required,oneof=bonus deduction"`
	ItemID      string `json:"item_id" validate:"required,max=40"`
	AmountMinor *int64 `json:"amount_minor" validate:"omitempty,min=1"`
	StartPeriod string `json:"start_period" validate:"omitempty,max=7"`
	EndPeriod   string `json:"end_period" validate:"omitempty,max=7"`
}

// CreateRecurring handles POST /admin/payroll/recurring-items.
func CreateRecurring(ctx contractshttp.Context) contractshttp.Response {
	var req recurringReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	empID, e1 := uuid.Parse(req.EmployeeID)
	itemID, e2 := uuid.Parse(req.ItemID)
	if e1 != nil {
		return core.Fail(ctx, validation("employee_id", "must be an employee id"))
	}
	if e2 != nil {
		return core.Fail(ctx, validation("item_id", "must be a bonus or deduction id"))
	}
	start := req.StartPeriod
	if start == "" {
		start = time.Now().UTC().Format("2006-01")
	}
	if !ValidPeriod(start) || (req.EndPeriod != "" && (!ValidPeriod(req.EndPeriod) || req.EndPeriod < start)) {
		return core.Fail(ctx, validation("start_period", "periods must be YYYY-MM and the end must not precede the start"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var entityID uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT entity_id FROM employees WHERE tenant_id=$1 AND id=$2`, tenant, empID).Scan(&entityID); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, validation("employee_id", "employee not found"))
		}
		return core.Fail(ctx, internal(err))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, validation("employee_id", "employee not found"))
	}
	table := "payroll_bonuses"
	col := "bonus_id"
	if req.Kind == "deduction" {
		table, col = "payroll_deductions", "deduction_id"
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id=$1 AND id=$2 AND status='active'`, tenant, itemID).Scan(&n); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if n == 0 {
		return core.Fail(ctx, validation("item_id", "item not found"))
	}
	var end any
	if req.EndPeriod != "" {
		end = req.EndPeriod
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO payroll_recurring_items (tenant_id, employee_id, kind, `+col+`, amount_minor, start_period, end_period, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, tenant, empID, req.Kind, itemID, req.AmountMinor, start, end, actor(ctx).UserID).Scan(&id); err != nil {
		return core.Fail(ctx, internal(err))
	}
	o, err := scanRecurring(db.QueryRowContext(ctx, recurringSelect+` WHERE r.tenant_id=$1 AND r.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.recurring.create", ObjectType: "payroll_recurring_item", ObjectID: id.String(), EntityID: &entityID, Sensitive: true,
		After: map[string]any{"employee_id": empID.String(), "kind": req.Kind, "item": o.ItemCode}})
	return core.Created(ctx, o)
}

// StopRecurring handles DELETE /admin/payroll/recurring-items/{id} (stops it; history is kept).
func StopRecurring(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Recurring item")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var entityID uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT e.entity_id FROM payroll_recurring_items r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
		WHERE r.tenant_id=$1 AND r.id=$2`, tenant, id).Scan(&entityID); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Recurring item"))
		}
		return core.Fail(ctx, internal(err))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, notFound("Recurring item"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE payroll_recurring_items SET status='stopped' WHERE tenant_id=$1 AND id=$2`, tenant, id); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.recurring.stop", ObjectType: "payroll_recurring_item", ObjectID: id.String(), EntityID: &entityID})
	return core.NoContent(ctx)
}
