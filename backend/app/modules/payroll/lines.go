package payroll

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type lineOut struct {
	ID                   uuid.UUID `json:"id"`
	EmployeeID           uuid.UUID `json:"employee_id"`
	EmployeeName         string    `json:"employee_name"`
	EmployeeNumber       string    `json:"employee_number"`
	Department           string    `json:"department"`
	Currency             string    `json:"currency"`
	BasicMinor           int64     `json:"basic_minor"`
	AllowancesMinor      int64     `json:"allowances_minor"`
	BonusMinor           int64     `json:"bonus_minor"`
	GrossMinor           int64     `json:"gross_minor"`
	TaxMinor             int64     `json:"tax_minor"`
	PensionEmployeeMinor int64     `json:"pension_employee_minor"`
	PensionEmployerMinor int64     `json:"pension_employer_minor"`
	NHFMinor             int64     `json:"nhf_minor"`
	StatutoryOtherMinor  int64     `json:"statutory_other_minor"`
	LoansMinor           int64     `json:"loans_minor"`
	OtherDeductionsMinor int64     `json:"other_deductions_minor"`
	TotalDeductionsMinor int64     `json:"total_deductions_minor"`
	NetMinor             int64     `json:"net_minor"`
	EmployerCostMinor    int64     `json:"employer_cost_minor"`
	PrevNetMinor         *int64    `json:"prev_net_minor"`
	ChangeNote           string    `json:"change_note"`
	Warnings             []string  `json:"warnings"`
	BankName             string    `json:"bank_name"`
	BankAccount          string    `json:"bank_account"`
	PayStatus            string    `json:"pay_status"`
	FailureCode          *string   `json:"failure_code"`
	// BankStatus is ok, prior_in_use (a changed account is on hold, the previous one is paid), on_hold (no usable
	// account yet: not paid) or missing (no account: not paid). ExcludedFromPayment is true for the last two.
	BankStatus          string  `json:"bank_status"`
	ExcludedFromPayment bool    `json:"excluded_from_payment"`
	BankPendingFrom     *string `json:"bank_pending_from"`
}

const lineCols = `l.id, l.employee_id, l.employee_name, l.employee_number, l.department, l.currency, l.basic_minor, l.allowances_minor, l.bonus_minor, l.gross_minor,
	l.tax_minor, l.pension_employee_minor, l.pension_employer_minor, l.nhf_minor, l.statutory_other_minor, l.loans_minor, l.other_deductions_minor,
	l.total_deductions_minor, l.net_minor, l.employer_cost_minor, l.prev_net_minor, l.change_note, l.warnings, l.bank_name, l.bank_last4, l.pay_status, l.failure_code, l.bank_state, l.bank_pending_from`

func scanLine(r interface{ Scan(...any) error }) (lineOut, error) {
	var o lineOut
	var last4 string
	var pend sql.NullTime
	err := r.Scan(&o.ID, &o.EmployeeID, &o.EmployeeName, &o.EmployeeNumber, &o.Department, &o.Currency, &o.BasicMinor, &o.AllowancesMinor, &o.BonusMinor, &o.GrossMinor,
		&o.TaxMinor, &o.PensionEmployeeMinor, &o.PensionEmployerMinor, &o.NHFMinor, &o.StatutoryOtherMinor, &o.LoansMinor, &o.OtherDeductionsMinor,
		&o.TotalDeductionsMinor, &o.NetMinor, &o.EmployerCostMinor, &o.PrevNetMinor, &o.ChangeNote, scanStrings(&o.Warnings), &o.BankName, &last4, &o.PayStatus, &o.FailureCode, &o.BankStatus, &pend)
	o.ExcludedFromPayment = (o.BankStatus == bankOnHold || o.BankStatus == bankMissing) && o.PayStatus != "success"
	if pend.Valid {
		d := pend.Time.Format("2006-01-02")
		o.BankPendingFrom = &d
	}
	if last4 != "" {
		o.BankAccount = "******" + last4
	}
	o.Warnings = nonNilStrings(o.Warnings)
	return o, err
}

// ListLines handles GET /admin/payroll/runs/{id}/lines?q&department&include_descendants&cursor&limit (default 50): one row per employee,
// cursor paginated by (employee_name, id). Reading salary lines is an audited sensitive read.
func ListLines(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if ctx.Request().Query("limit") == "" {
		pq.Limit = 50
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	eid, err := runDetailLite(ctx, db, tenant, id, "payroll:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	args := []any{tenant, id}
	where := ` WHERE l.tenant_id=$1 AND l.run_id=$2`
	if q := strings.TrimSpace(ctx.Request().Query("q")); q != "" {
		if len(q) > 100 {
			return core.Fail(ctx, validation("q", "is too long"))
		}
		args = append(args, like(q))
		where += ` AND (l.employee_name ILIKE $3 OR l.employee_number ILIKE $3 OR l.department ILIKE $3)`
	}
	if v := strings.TrimSpace(ctx.Request().Query("department")); v != "" {
		did, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("department", "must be a department id"))
		}
		incl, err := core.IncludeDescendants(ctx)
		if err != nil {
			return core.Fail(ctx, err)
		}
		args = append(args, did)
		where += " AND " + core.DeptSnapshotFilterSQL("l.department_id", "l.department", "$"+strconv.Itoa(len(args)), incl)
	}
	if len(pq.Cursor) == 2 {
		cid, err := uuid.Parse(pq.Cursor[1])
		if err != nil {
			return core.Fail(ctx, validation("cursor", "is invalid"))
		}
		args = append(args, pq.Cursor[0], cid)
		where += fmt.Sprintf(" AND (l.employee_name, l.id) > ($%d,$%d)", len(args)-1, len(args))
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, validation("cursor", "is invalid"))
	}
	args = append(args, pq.Limit+1)
	rows, err := db.QueryContext(ctx, `SELECT `+lineCols+` FROM payroll_lines l`+where+` ORDER BY l.employee_name, l.id LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []lineOut{}
	for rows.Next() {
		o, err := scanLine(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.EmployeeName, last.ID.String())
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.lines.read", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &eid, Sensitive: true,
		Meta: map[string]any{"rows": len(out)}})
	return core.PageReply(ctx, out, info)
}

type varianceRow struct {
	LineID       uuid.UUID `json:"line_id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmployeeName string    `json:"employee_name"`
	Currency     string    `json:"currency"`
	PrevNetMinor *int64    `json:"prev_net_minor"`
	NetMinor     int64     `json:"net_minor"`
	DeltaMinor   int64     `json:"delta_minor"`
	DeltaPct     float64   `json:"delta_pct"`
	Flagged      bool      `json:"flagged"`
	Note         string    `json:"note"`
}

// GetVariance handles GET /admin/payroll/runs/{id}/variance: employees whose net changed against the previous
// run, joiners, and the leavers recorded at calculation time. Response is {data, summary{flagged, threshold_pct, ...}}.
func GetVariance(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	eid, err := runDetailLite(ctx, db, tenant, id, "payroll:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	st, err := loadSettings(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	var raw []byte
	var flagged int
	if err := db.QueryRowContext(ctx, `SELECT variance, flagged_count FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&raw, &flagged); err != nil {
		return core.Fail(ctx, internal(err))
	}
	extra := map[string]any{}
	_ = json.Unmarshal(raw, &extra)
	rows, err := db.QueryContext(ctx, `SELECT l.id, l.employee_id, l.employee_name, l.currency, l.prev_net_minor, l.net_minor, l.change_note
		FROM payroll_lines l WHERE l.tenant_id=$1 AND l.run_id=$2 AND (l.change_note <> '' OR l.prev_net_minor IS NULL)
		ORDER BY l.employee_name, l.id LIMIT 2000`, tenant, id)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	data := []varianceRow{}
	for rows.Next() {
		var v varianceRow
		if err := rows.Scan(&v.LineID, &v.EmployeeID, &v.EmployeeName, &v.Currency, &v.PrevNetMinor, &v.NetMinor, &v.Note); err != nil {
			return core.Fail(ctx, internal(err))
		}
		if v.PrevNetMinor == nil {
			v.Flagged = true
			v.DeltaMinor = v.NetMinor
			v.DeltaPct = 100
		} else {
			v.DeltaMinor = v.NetMinor - *v.PrevNetMinor
			if *v.PrevNetMinor > 0 {
				v.DeltaPct = float64(v.DeltaMinor) * 100 / float64(*v.PrevNetMinor)
			} else if v.DeltaMinor != 0 {
				v.DeltaPct = 100
			}
			abs := v.DeltaPct
			if abs < 0 {
				abs = -abs
			}
			v.Flagged = abs >= float64(st.VariancePct)
		}
		data = append(data, v)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.variance.read", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &eid, Sensitive: true})
	return core.JSON(ctx, 200, map[string]any{"data": data, "summary": map[string]any{
		"flagged": flagged, "threshold_pct": st.VariancePct, "leavers": extra["leavers"], "prev_period": extra["prev_period"], "totals": extra["totals"],
	}})
}
