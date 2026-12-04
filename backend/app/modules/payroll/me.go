package payroll

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

// myEmployeeID resolves the signed-in user's employee record (404 when the user has none).
func myEmployeeID(ctx context.Context, db core.DBTX, tenant, user uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT id FROM employees WHERE tenant_id=$1 AND user_id=$2`, tenant, user).Scan(&id); err != nil {
		if isNoRows(err) {
			return uuid.Nil, notFound("Payslip")
		}
		return uuid.Nil, internal(err)
	}
	return id, nil
}

type payslipItem struct {
	ID         uuid.UUID `json:"id"`
	RunID      uuid.UUID `json:"run_id"`
	Period     string    `json:"period"`
	PayDate    string    `json:"pay_date"`
	Currency   string    `json:"currency"`
	Locked     bool      `json:"locked"`
	Status     string    `json:"status"`
	GrossMinor *int64    `json:"gross_minor,omitempty"`
	NetMinor   *int64    `json:"net_minor,omitempty"`
}

// slipLocked: a payslip opens only once the run is paid and its pay day has arrived.
func slipLocked(status string, payDate time.Time, now time.Time) bool {
	if status != StatusPaid {
		return true
	}
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return payDate.After(d)
}

// ListMyPayslips handles GET /me/payslips: newest first; locked rows carry no amounts.
func ListMyPayslips(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	emp, err := myEmployeeID(ctx, db, tenant, actor(ctx).UserID)
	if err != nil {
		return core.PageReply(ctx, []payslipItem{}, core.PageInfo{Limit: pq.Limit})
	}
	args := []any{tenant, emp}
	where := ``
	if len(pq.Cursor) == 2 {
		cid, err := uuid.Parse(pq.Cursor[1])
		if err != nil || !ValidPeriod(pq.Cursor[0]) {
			return core.Fail(ctx, validation("cursor", "is invalid"))
		}
		args = append(args, pq.Cursor[0], cid)
		where = ` AND (r.period, l.id) < ($3,$4)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, validation("cursor", "is invalid"))
	}
	args = append(args, pq.Limit+1)
	rows, err := db.QueryContext(ctx, `SELECT l.id, r.id, r.period, r.pay_date, l.currency, r.status, l.gross_minor, l.net_minor
		FROM payroll_lines l JOIN payroll_runs r ON r.tenant_id=l.tenant_id AND r.id=l.run_id
		WHERE l.tenant_id=$1 AND l.employee_id=$2 AND r.status IN ('approved','paid')`+where+` ORDER BY r.period DESC, l.id DESC LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	now := time.Now()
	out := []payslipItem{}
	for rows.Next() {
		var it payslipItem
		var pd time.Time
		var gross, net int64
		if err := rows.Scan(&it.ID, &it.RunID, &it.Period, &pd, &it.Currency, &it.Status, &gross, &net); err != nil {
			return core.Fail(ctx, internal(err))
		}
		it.PayDate = pd.Format("2006-01-02")
		it.Locked = slipLocked(it.Status, pd, now)
		if !it.Locked {
			it.GrossMinor, it.NetMinor = &gross, &net
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.Period, last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

type slipAmount struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
}

type payslipDetail struct {
	payslipItem
	Earnings              []slipAmount `json:"earnings"`
	Deductions            []slipAmount `json:"deductions"`
	EmployerContributions []slipAmount `json:"employer_contributions"`
	TaxMinor              int64        `json:"tax_minor"`
	PensionMinor          int64        `json:"pension_minor"`
	TotalDeductionsMinor  int64        `json:"total_deductions_minor"`
	BankAccount           string       `json:"bank_account"`
	BankName              string       `json:"bank_name"`
	EntityName            string       `json:"entity_name"`
}

type myLine struct {
	item  payslipItem
	slip  *payengine.Payslip
	pd    time.Time
	last4 string
	bank  string
	ent   string
}

func loadMyLine(ctx contractshttp.Context) (*myLine, error) {
	lid, err := pathID(ctx, "id", "Payslip")
	if err != nil {
		return nil, err
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	emp, err := myEmployeeID(ctx, db, tenant, actor(ctx).UserID)
	if err != nil {
		return nil, err
	}
	var m myLine
	var raw []byte
	var gross, net int64
	err = db.QueryRowContext(ctx, `SELECT l.id, r.id, r.period, r.pay_date, l.currency, r.status, l.gross_minor, l.net_minor, l.slip, l.bank_last4, l.bank_name, en.name
		FROM payroll_lines l JOIN payroll_runs r ON r.tenant_id=l.tenant_id AND r.id=l.run_id
		JOIN entities en ON en.tenant_id=r.tenant_id AND en.id=r.entity_id
		WHERE l.tenant_id=$1 AND l.id=$2 AND l.employee_id=$3 AND r.status IN ('approved','paid')`, tenant, lid, emp).
		Scan(&m.item.ID, &m.item.RunID, &m.item.Period, &m.pd, &m.item.Currency, &m.item.Status, &gross, &net, &raw, &m.last4, &m.bank, &m.ent)
	if err != nil {
		if isNoRows(err) {
			return nil, notFound("Payslip")
		}
		return nil, internal(err)
	}
	m.item.PayDate = m.pd.Format("2006-01-02")
	m.item.Locked = slipLocked(m.item.Status, m.pd, time.Now())
	if m.item.Locked {
		return nil, core.ErrForbidden("this payslip opens on your pay day").WithDetail("locked", true).WithDetail("pay_date", m.item.PayDate)
	}
	m.item.GrossMinor, m.item.NetMinor = &gross, &net
	var s payengine.Payslip
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, internal(err)
	}
	m.slip = &s
	return &m, nil
}

// GetMyPayslip handles GET /me/payslips/{id}; a locked payslip is 403, another employee's is 404.
func GetMyPayslip(ctx contractshttp.Context) contractshttp.Response {
	m, err := loadMyLine(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d := payslipDetail{payslipItem: m.item, Earnings: []slipAmount{}, Deductions: []slipAmount{}, EmployerContributions: []slipAmount{}, BankName: m.bank, EntityName: m.ent}
	if m.last4 != "" {
		d.BankAccount = "******" + m.last4
	}
	for _, l := range m.slip.Lines {
		a := slipAmount{Code: l.Code, Label: l.Label, AmountMinor: l.Amount.Minor}
		switch l.Kind {
		case payengine.KindEarning:
			d.Earnings = append(d.Earnings, a)
		case payengine.KindDeduction:
			d.Deductions = append(d.Deductions, a)
			if l.Category == "pension" {
				d.PensionMinor += a.AmountMinor
			}
		case payengine.KindEmployer:
			d.EmployerContributions = append(d.EmployerContributions, a)
		}
	}
	d.TaxMinor = m.slip.Totals.PAYE.Minor
	d.TotalDeductionsMinor = m.slip.Totals.TotalDeductions.Minor
	return core.OK(ctx, d)
}

// GetMyPayslipPDF handles GET /me/payslips/{id}/pdf.
func GetMyPayslipPDF(ctx contractshttp.Context) contractshttp.Response {
	m, err := loadMyLine(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b, err := payengine.RenderPayslipPDF(m.slip, payengine.Branding{CompanyName: m.ent, Footer: "Confidential. Generated by Happy People."})
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.payslip.download", ObjectType: "payroll_line", ObjectID: m.item.ID.String(), Sensitive: true})
	return core.Bytes(ctx, 200, "application/pdf", b).Header("Content-Disposition", `attachment; filename="payslip-`+m.item.Period+`.pdf"`).Header("Cache-Control", "no-store")
}

// GetMyPaySummary handles GET /me/pay-summary?year= : year-to-date totals of paid payslips.
func GetMyPaySummary(ctx contractshttp.Context) contractshttp.Response {
	year := time.Now().Year()
	if v := ctx.Request().Query("year"); v != "" {
		y, err := strconv.Atoi(v)
		if err != nil || y < 2000 || y > 2100 {
			return core.Fail(ctx, validation("year", "must be a 4 digit year"))
		}
		year = y
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	out := map[string]any{"year": year, "currency": "", "ytd": map[string]int64{"gross_minor": 0, "tax_minor": 0, "pension_minor": 0, "net_minor": 0}}
	emp, err := myEmployeeID(ctx, db, tenant, actor(ctx).UserID)
	if err != nil {
		return core.OK(ctx, out)
	}
	lo, hi, _ := yearRange(strconv.Itoa(year))
	rows, err := db.QueryContext(ctx, `SELECT l.currency, sum(l.gross_minor), sum(l.tax_minor), sum(l.pension_employee_minor), sum(l.net_minor)
		FROM payroll_lines l JOIN payroll_runs r ON r.tenant_id=l.tenant_id AND r.id=l.run_id
		WHERE l.tenant_id=$1 AND l.employee_id=$2 AND r.status='paid' AND r.pay_date <= current_date AND r.period >= $3 AND r.period <= $4
		GROUP BY l.currency ORDER BY max(r.period) DESC`, tenant, emp, lo, hi)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	if rows.Next() {
		var cur string
		var g, t, p, n int64
		if err := rows.Scan(&cur, &g, &t, &p, &n); err != nil {
			return core.Fail(ctx, internal(err))
		}
		out["currency"] = cur
		out["ytd"] = map[string]int64{"gross_minor": g, "tax_minor": t, "pension_minor": p, "net_minor": n}
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, out)
}
