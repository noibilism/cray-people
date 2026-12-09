package career

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// Quarterly check-ins (v1.1). One check-in per plan per calendar quarter (UTC). The employee and the manager line confirm
// on their own; HR may also confirm, which only records that the mapping or promotion conversation happened. A confirmation
// is final. Status is always derived, never stored. Nothing here changes level, pay or title.

const maxNote = 1000

var periodRe = regexp.MustCompile(`^(\d{4})-Q([1-4])$`)

// periodOf returns the label and the first and last day of the calendar quarter holding t (UTC).
func periodOf(t time.Time) (string, time.Time, time.Time) {
	t = t.UTC()
	q := (int(t.Month()) - 1) / 3
	start := time.Date(t.Year(), time.Month(q*3+1), 1, 0, 0, 0, 0, time.UTC)
	return fmt.Sprintf("%d-Q%d", t.Year(), q+1), start, start.AddDate(0, 3, -1)
}

// parsePeriod reads a label such as 2026-Q4.
func parsePeriod(s string) (string, time.Time, time.Time, bool) {
	m := periodRe.FindStringSubmatch(s)
	if m == nil {
		return "", time.Time{}, time.Time{}, false
	}
	y, _ := strconv.Atoi(m[1])
	q, _ := strconv.Atoi(m[2])
	if y < 2000 || y > 2100 {
		return "", time.Time{}, time.Time{}, false
	}
	start := time.Date(y, time.Month((q-1)*3+1), 1, 0, 0, 0, 0, time.UTC)
	return s, start, start.AddDate(0, 3, -1), true
}

func dayOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// checkinStatus is derived from the two confirmations that count. HR confirmation never changes it.
func checkinStatus(employee, manager bool) string {
	switch {
	case employee && manager:
		return "confirmed"
	case employee:
		return "waiting_for_manager"
	case manager:
		return "waiting_for_employee"
	}
	return "open"
}

type confirmOut struct {
	Confirmed   bool       `json:"confirmed"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	ByName      *string    `json:"by_name"`
	Note        *string    `json:"note"`
}

type checkinOut struct {
	ID          *uuid.UUID `json:"id"`
	Period      string     `json:"period"`
	PeriodStart string     `json:"period_start"`
	PeriodEnd   string     `json:"period_end"`
	Status      string     `json:"status"`
	Employee    confirmOut `json:"employee"`
	Manager     confirmOut `json:"manager"`
	HR          confirmOut `json:"hr"`
}

const checkinSelect = `SELECT c.id, c.period, c.period_start, c.period_end, p.status,
	c.employee_confirmed_at, eu.name, c.employee_note,
	c.manager_confirmed_at, mu.name, c.manager_note,
	c.hr_confirmed_at, hu.name, c.hr_note
	FROM career_checkins c
	JOIN career_plans p ON p.tenant_id=c.tenant_id AND p.id=c.plan_id
	LEFT JOIN users eu ON eu.tenant_id=c.tenant_id AND eu.id=c.employee_confirmed_by
	LEFT JOIN users mu ON mu.tenant_id=c.tenant_id AND mu.id=c.manager_confirmed_by
	LEFT JOIN users hu ON hu.tenant_id=c.tenant_id AND hu.id=c.hr_confirmed_by`

func scanCheckin(r rowScanner) (checkinOut, string, error) {
	var c checkinOut
	var id uuid.UUID
	var start, end time.Time
	var planStatus string
	var ea, ma, ha *time.Time
	var en, mn, hn, enote, mnote, hnote *string
	if err := r.Scan(&id, &c.Period, &start, &end, &planStatus, &ea, &en, &enote, &ma, &mn, &mnote, &ha, &hn, &hnote); err != nil {
		return c, "", err
	}
	c.ID = &id
	c.PeriodStart, c.PeriodEnd = start.UTC().Format(dateFmt), end.UTC().Format(dateFmt)
	c.Employee = confirmOut{Confirmed: ea != nil, ConfirmedAt: ea, ByName: en, Note: enote}
	c.Manager = confirmOut{Confirmed: ma != nil, ConfirmedAt: ma, ByName: mn, Note: mnote}
	c.HR = confirmOut{Confirmed: ha != nil, ConfirmedAt: ha, ByName: hn, Note: hnote}
	c.Status = checkinStatus(c.Employee.Confirmed, c.Manager.Confirmed)
	return c, planStatus, nil
}

// maxCheckinHistory bounds one list (about ten years of quarters).
const maxCheckinHistory = 40

// listCheckins returns the check-ins of an employee, newest period first: the current period (a virtual row with id null
// when the active plan has none yet, so a read never writes) and the history across all of the employee's plans.
func listCheckins(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, emp uuid.UUID, now time.Time) ([]checkinOut, error) {
	rows, err := db.QueryContext(ctx, checkinSelect+` WHERE c.tenant_id=$1 AND p.employee_id=$2
		ORDER BY c.period_start DESC, (p.status='active') DESC, c.created_at DESC LIMIT $3`, tenant, emp, maxCheckinHistory*2)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []checkinOut{}
	seen := map[string]bool{}
	for rows.Next() {
		c, _, err := scanCheckin(rows)
		if err != nil {
			return nil, core.ErrInternal(err)
		}
		if seen[c.Period] { // an older plan of the same quarter: the newer plan's row wins
			continue
		}
		seen[c.Period] = true
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	if len(out) > maxCheckinHistory {
		out = out[:maxCheckinHistory]
	}
	label, start, end := periodOf(now)
	if !seen[label] {
		pr, err := openPlan(ctx, db, tenant, emp, false)
		if err != nil {
			return nil, err
		}
		if pr != nil && pr.Status == "active" {
			v := checkinOut{Period: label, PeriodStart: start.Format(dateFmt), PeriodEnd: end.Format(dateFmt), Status: "open"}
			out = append([]checkinOut{v}, out...)
		}
	}
	return out, nil
}

type confirmReq struct {
	Note *string `json:"note" validate:"omitempty,max=4000"`
}

// confirmCheckin records one confirmation (role employee, manager or hr) on the check-in of the person's active plan for a
// period, creating the check-in on the way when it does not exist yet. Confirming again changes nothing and is a 200.
func confirmCheckin(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, p *person, actor uuid.UUID, role, periodArg string, req confirmReq, now time.Time) (*checkinOut, error) {
	fe := fieldErrs{}
	_, note := fe.optText("note", req.Note, maxNote)
	if err := fe.err(); err != nil {
		return nil, err
	}
	label, start, end, ok := parsePeriod(strings.TrimSpace(periodArg))
	if !ok {
		return nil, core.ErrValidation(map[string]string{"period": "must look like 2026-Q4"})
	}
	if start.After(dayOf(now)) {
		return nil, core.ErrValidation(map[string]string{"period": "is in the future"})
	}
	pr, err := openPlan(ctx, db, tenant, p.ID, true)
	if err != nil {
		return nil, err
	}
	if pr == nil {
		return nil, core.ErrConflict("There is no development plan to check in on").WithDetail("reason", "no_plan")
	}
	if pr.Status != "active" {
		return nil, core.ErrConflict("Only an active development plan can be checked in on").WithDetail("reason", "plan_not_active")
	}
	if _, firstStart, _ := periodOf(pr.CreatedAt); start.Before(firstStart) {
		return nil, core.ErrValidation(map[string]string{"period": "is before the plan was created"})
	}
	var cid uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO career_checkins (tenant_id, plan_id, period, period_start, period_end) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, plan_id, period) DO UPDATE SET period=EXCLUDED.period RETURNING id`, tenant, pr.ID, label, start, end).Scan(&cid); err != nil {
		return nil, core.ErrInternal(err)
	}
	var q string
	switch role {
	case "employee":
		q = `UPDATE career_checkins SET employee_confirmed_at=now(), employee_confirmed_by=$3, employee_note=$4 WHERE tenant_id=$1 AND id=$2 AND employee_confirmed_at IS NULL`
	case "manager":
		q = `UPDATE career_checkins SET manager_confirmed_at=now(), manager_confirmed_by=$3, manager_note=$4 WHERE tenant_id=$1 AND id=$2 AND manager_confirmed_at IS NULL`
	default:
		q = `UPDATE career_checkins SET hr_confirmed_at=now(), hr_confirmed_by=$3, hr_note=$4 WHERE tenant_id=$1 AND id=$2 AND hr_confirmed_at IS NULL`
	}
	res, err := db.ExecContext(ctx, q, tenant, cid, actor, note)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if n, _ := res.RowsAffected(); n == 1 {
		ent := p.EntityID
		// ids and period only: the note text never goes to the audit log
		recordEvent(ctx, "career.checkin.confirm", "career_checkin", cid, &ent, nil, map[string]any{"role": role, "period": label},
			map[string]any{"employee_id": p.ID.String(), "plan_id": pr.ID.String(), "period": label, "role": role})
	}
	c, _, err := scanCheckin(db.QueryRowContext(ctx, checkinSelect+` WHERE c.tenant_id=$1 AND c.id=$2`, tenant, cid))
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &c, nil
}

// ---------- employee ----------

// MyCheckins handles GET /me/career/checkins.
func MyCheckins(ctx contractshttp.Context) contractshttp.Response {
	p, _, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out, err := listCheckins(ctx, core.DBFor(ctx), core.TenantID(ctx), p.ID, time.Now())
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, out)
}

// MyConfirmCheckin handles POST /me/career/plan/checkins/{period}/confirm.
func MyConfirmCheckin(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := meContext(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req confirmReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	c, err := confirmCheckin(ctx, core.DBFor(ctx), core.TenantID(ctx), p, uid, "employee", ctx.Request().Route("period"), req, time.Now())
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, c)
}

// ---------- manager ----------

// TeamCheckins handles GET /team/career/{employee_id}/checkins. Audited as a view of the plan.
func TeamCheckins(ctx contractshttp.Context) contractshttp.Response {
	p, _, err := teamTarget(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out, err := listCheckins(ctx, core.DBFor(ctx), core.TenantID(ctx), p.ID, time.Now())
	if err != nil {
		return core.Fail(ctx, err)
	}
	auditView(ctx, p, "manager")
	return core.OK(ctx, out)
}

// TeamConfirmCheckin handles POST /team/career/{employee_id}/plan/checkins/{period}/confirm.
func TeamConfirmCheckin(ctx contractshttp.Context) contractshttp.Response {
	p, uid, err := teamTarget(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req confirmReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	c, err := confirmCheckin(ctx, core.DBFor(ctx), core.TenantID(ctx), p, uid, "manager", ctx.Request().Route("period"), req, time.Now())
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, c)
}

// ---------- admin ----------

// AdminCheckins handles GET /admin/career/employees/{id}/checkins. Audited as a view of the plan.
func AdminCheckins(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, err := adminPerson(ctx, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out, err := listCheckins(ctx, core.DBFor(ctx), core.TenantID(ctx), p.ID, time.Now())
	if err != nil {
		return core.Fail(ctx, err)
	}
	auditView(ctx, p, "hr")
	return core.OK(ctx, out)
}

// AdminHRConfirmCheckin handles POST /admin/career/employees/{id}/checkins/{period}/hr-confirm.
func AdminHRConfirmCheckin(ctx contractshttp.Context) contractshttp.Response {
	pr, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, err := adminPerson(ctx, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req confirmReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	c, err := confirmCheckin(ctx, core.DBFor(ctx), core.TenantID(ctx), p, pr.UserID, "hr", ctx.Request().Route("period"), req, time.Now())
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, c)
}
