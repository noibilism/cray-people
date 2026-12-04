package payroll

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
	"crayhr/app/lib/payengine"
)

// lockRun loads and row-locks a run, honouring the entity scope of perm. Every transition goes through it, so
// concurrent approvals, payments and reversals serialise on the run row.
func lockRun(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, perm string) (*runInfo, error) {
	scope, sargs, ok := scopeSQL(ctx, perm, "r.entity_id", 3)
	if !ok {
		return nil, core.ErrForbidden("")
	}
	var r runInfo
	err := db.QueryRowContext(ctx, `SELECT r.id, r.entity_id, r.pay_group_id, r.period, r.currency, r.status, r.pay_date, r.created_by, r.calc_version, r.payout_status,
			en.country, en.code, en.name, g.code, g.name
		FROM payroll_runs r
		JOIN entities en ON en.tenant_id=r.tenant_id AND en.id=r.entity_id
		JOIN payroll_pay_groups g ON g.tenant_id=r.tenant_id AND g.id=r.pay_group_id
		WHERE r.tenant_id=$1 AND r.id=$2 AND `+scope+` FOR UPDATE OF r`, append([]any{tenant, id}, sargs...)...).
		Scan(&r.ID, &r.EntityID, &r.PayGroupID, &r.Period, &r.Currency, &r.Status, &r.PayDate, &r.CreatedBy, &r.CalcVersion, &r.PayoutState,
			&r.Country, &r.EntityCode, &r.EntityName, &r.GroupCode, &r.GroupName)
	if err != nil {
		if isNoRows(err) {
			return nil, notFound("Payroll run")
		}
		return nil, internal(err)
	}
	return &r, nil
}

func stateConflict(r *runInfo, action string) error {
	return core.ErrConflict(fmt.Sprintf("a %s run cannot be %s", r.Status, action)).WithDetail("status", r.Status)
}

func setStatus(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, to string, extra string, args ...any) error {
	if !ValidTransition(r.Status, to) {
		return stateConflict(r, "moved to "+to)
	}
	a := append([]any{tenant, r.ID, to}, args...)
	if _, err := db.ExecContext(ctx, `UPDATE payroll_runs SET status=$3, updated_at=now()`+extra+` WHERE tenant_id=$1 AND id=$2`, a...); err != nil {
		return err
	}
	r.Status = to
	return nil
}

func respondRun(ctx contractshttp.Context, id uuid.UUID, perm string) contractshttp.Response {
	o, err := runDetail(ctx, dbFor(ctx), core.TenantID(ctx), id, perm)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, o)
}

// ---------- calculate ----------

// CalculateRun handles POST /admin/payroll/runs/{id}/calculate (draft or calculated; recalculation replaces lines).
func CalculateRun(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if r.Status != StatusDraft && r.Status != StatusCalculated {
		return core.Fail(ctx, stateConflict(r, "calculated"))
	}
	p := actor(ctx)
	sum, err := calculateRun(ctx, db, tenant, r, calcOpts{Actor: p.UserID})
	if err != nil {
		return core.Fail(ctx, engineErr(err))
	}
	if err := setStatus(ctx, db, tenant, r, StatusCalculated, `, calculated_by=$4, calculated_at=now()`, p.UserID); err != nil {
		return core.Fail(ctx, err)
	}
	if err := recordEvent(ctx, db, tenant, id, "calculated", p.UserID, fmt.Sprintf("%d employees, %d issues", sum.Employees, sum.Issues)); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.calculate", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, Sensitive: true,
		After: map[string]any{"period": r.Period, "employees": sum.Employees, "issues": sum.Issues, "total_net": sum.Totals.Net, "mock_rules": sum.Mock}})
	return respondRun(ctx, id, "payroll:run")
}

// ---------- submit ----------

// SubmitRun handles POST /admin/payroll/runs/{id}/submit.
func SubmitRun(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if r.Status != StatusCalculated {
		return core.Fail(ctx, stateConflict(r, "submitted for approval"))
	}
	var n, issues int
	if err := db.QueryRowContext(ctx, `SELECT employee_count, issue_count FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&n, &issues); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if n == 0 {
		return core.Fail(ctx, core.ErrConflict("the run has no employees"))
	}
	if issues > 0 {
		return core.Fail(ctx, core.ErrConflict(fmt.Sprintf("%d calculation issues must be resolved before the run can be submitted", issues)).WithDetail("issue_count", issues))
	}
	p := actor(ctx)
	if err := setStatus(ctx, db, tenant, r, StatusSubmitted, `, submitted_by=$4, submitted_at=now(), reject_reason=NULL, rejected_by=NULL, rejected_at=NULL`, p.UserID); err != nil {
		return core.Fail(ctx, err)
	}
	if err := recordEvent(ctx, db, tenant, id, "submitted", p.UserID, ""); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.submit", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, After: map[string]any{"period": r.Period}})
	return respondRun(ctx, id, "payroll:run")
}

// ---------- maker-checker ----------

// preparers are the people who made or changed the run: its creator and everyone who edited inputs,
// calculated or submitted it. None of them may approve it.
func preparers(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo) (map[uuid.UUID]bool, error) {
	set := map[uuid.UUID]bool{r.CreatedBy: true}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT actor_id FROM payroll_run_events WHERE tenant_id=$1 AND run_id=$2 AND actor_id IS NOT NULL
		AND action IN ('created','input_added','input_removed','calculated','submitted')`, tenant, r.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		set[id] = true
	}
	return set, rows.Err()
}

// CheckMakerChecker enforces approver != creator and approver != anyone who edited inputs, calculated or
// submitted the run. It is exported so other flows (and tests) use the same rule.
func CheckMakerChecker(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, approver uuid.UUID) error {
	if err := payengine.CanApprove(r.CreatedBy.String(), approver.String()); err != nil {
		return engineErr(err)
	}
	set, err := preparers(ctx, db, tenant, r)
	if err != nil {
		return internal(err)
	}
	if set[approver] {
		return core.ErrForbidden("a payroll run cannot be approved by anyone who prepared it (maker-checker)")
	}
	return nil
}

// ---------- approve / reject ----------

func loadSlipsForRun(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID) ([]*payengine.Payslip, error) {
	rows, err := db.QueryContext(ctx, `SELECT slip FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 ORDER BY employee_name, id`, tenant, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*payengine.Payslip
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var s payengine.Payslip
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

func accrualJournal(r *runInfo, slips []*payengine.Payslip) (*payengine.Journal, error) {
	_, end, err := periodBounds(r.Period)
	if err != nil {
		return nil, err
	}
	return payengine.BuildPayrollJournal(slips, payengine.JournalOptions{
		EntityID: r.EntityID.String(), RunID: r.ID.String(), PayGroup: r.GroupCode,
		IdempotencyKey: "payroll-run-" + r.ID.String() + "-accrual",
		Description:    fmt.Sprintf("Payroll accrual %s %s", r.EntityCode, r.Period), Date: end,
	})
}

func queueRunJournal(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, kind string, j *payengine.Journal) error {
	oid, err := postJournalFor(ctx, db, tenant, r.EntityID, j, JournalSource{Type: "payroll_run", ID: r.ID})
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO payroll_run_journals (tenant_id, run_id, kind, outbox_id, idempotency_key) VALUES ($1,$2,$3,$4,$5)`, tenant, r.ID, kind, oid, j.IdempotencyKey)
	return err
}

// ApproveRun handles POST /admin/payroll/runs/{id}/approve (maker-checker).
func ApproveRun(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := actor(ctx)
	if r.Status != StatusSubmitted {
		return core.Fail(ctx, stateConflict(r, "approved"))
	}
	if err := CheckMakerChecker(ctx, db, tenant, r, p.UserID); err != nil {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.approve", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, Result: core.ResultDenied,
			Meta: map[string]any{"reason": "maker_checker"}})
		return core.Fail(ctx, err)
	}
	var req approveReq
	if err := optionalBody(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	// bank exceptions (held or missing accounts, accounts changed in the hold window) need the checker's explicit acknowledgement
	rd, err := runDetail(ctx, db, tenant, id, "payroll:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	exceptions, err := runExceptions(ctx, db, tenant, &rd)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if sum := summarize(exceptions); sum.Unacknowledged > 0 {
		if !req.AcknowledgeExceptions {
			_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.approve", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, Result: core.ResultDenied,
				Meta: map[string]any{"reason": "bank_exceptions_unacknowledged", "count": sum.Unacknowledged}})
			return core.Fail(ctx, core.ErrConflict(fmt.Sprintf("%d bank exceptions must be acknowledged before this run can be approved (send acknowledge_exceptions: true)", sum.Unacknowledged)).
				WithDetail("code", "exceptions_unacknowledged").WithDetail("unacknowledged", sum.Unacknowledged).WithDetail("excluded_count", sum.ExcludedCount))
		}
		if err := acknowledgeExceptions(ctx, db, tenant, r, exceptions, p.UserID, req.Note); err != nil {
			return core.Fail(ctx, internal(err))
		}
	}
	slips, err := loadSlipsForRun(ctx, db, tenant, id)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if len(slips) == 0 {
		return core.Fail(ctx, core.ErrConflict("the run has no employees"))
	}
	j, err := accrualJournal(r, slips)
	if err != nil {
		return core.Fail(ctx, engineErr(err))
	}
	if err := setStatus(ctx, db, tenant, r, StatusApproved, `, approved_by=$4, approved_at=now()`, p.UserID); err != nil {
		return core.Fail(ctx, err)
	}
	if err := queueRunJournal(ctx, db, tenant, r, "accrual", j); err != nil {
		return core.Fail(ctx, internal(err))
	}
	deducted := deductedByLoan(slips)
	if err := applyLoanDeductions(ctx, db, tenant, id, deducted); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordEvent(ctx, db, tenant, id, "approved", p.UserID, ""); err != nil {
		return core.Fail(ctx, internal(err))
	}
	var net int64
	var cur string
	if err := db.QueryRowContext(ctx, `SELECT total_net_minor, currency FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&net, &cur); err != nil {
		return core.Fail(ctx, internal(err))
	}
	actorID := p.UserID
	if err := core.Emit(ctx, db, tenant, core.DomainEvent{Name: "payroll.run.approved", EntityID: &r.EntityID, ObjectType: "payroll_run", ObjectID: id, ActorID: &actorID,
		Payload: map[string]any{"run_id": id.String(), "entity_id": r.EntityID.String(), "period": r.Period, "total_net_minor": net, "currency": cur}, IdempotencyKey: "approved-" + id.String()}); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Notify(ctx, r.CreatedBy, "payroll.run.approved", "Payroll run approved", fmt.Sprintf("%s payroll for %s was approved.", r.EntityName, r.Period), "/admin/payroll/runs/"+id.String())
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.approve", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, Sensitive: true,
		After: map[string]any{"period": r.Period, "total_net": net, "currency": cur}})
	return respondRun(ctx, id, "payroll:approve")
}

type reasonReq struct {
	Reason string `json:"reason" validate:"required,notblank,max=500"`
}

// RejectRun handles POST /admin/payroll/runs/{id}/reject {reason}: the run returns to draft with the reason.
func RejectRun(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req reasonReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if r.Status != StatusSubmitted {
		return core.Fail(ctx, stateConflict(r, "rejected"))
	}
	p := actor(ctx)
	reason := strings.TrimSpace(req.Reason)
	if err := setStatus(ctx, db, tenant, r, StatusDraft, `, rejected_by=$4, rejected_at=now(), reject_reason=$5`, p.UserID, reason); err != nil {
		return core.Fail(ctx, err)
	}
	if err := recordEvent(ctx, db, tenant, id, "rejected", p.UserID, reason); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Notify(ctx, r.CreatedBy, "payroll.run.rejected", "Payroll run rejected", fmt.Sprintf("%s payroll for %s was sent back: %s", r.EntityName, r.Period, core.Truncate(reason, 120)), "/admin/payroll/runs/"+id.String())
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.reject", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, After: map[string]any{"period": r.Period, "reason": reason}})
	return respondRun(ctx, id, "payroll:approve")
}

// ---------- pay ----------

type slipRow struct {
	LineID     uuid.UUID
	EmployeeID uuid.UUID
	Net        int64
	PayStatus  string
	BankEnc    *string
	BankEff    *time.Time // effective date of the account the line pays (nil: no hold)
	Slip       *payengine.Payslip
}

// loadSlipRows reads payslips of a run; with withBank the real account numbers are decrypted into the slips
// (needed only for bank files and payouts; never log or return them).
func loadSlipRows(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID, notPaidOnly, withBank bool) ([]slipRow, error) {
	q := `SELECT id, employee_id, net_minor, pay_status, bank_enc, bank_effective_from, slip FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2`
	if notPaidOnly {
		q += ` AND pay_status <> 'success'`
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY employee_name, id`, tenant, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []slipRow
	for rows.Next() {
		var sr slipRow
		var raw []byte
		var eff sql.NullTime
		if err := rows.Scan(&sr.LineID, &sr.EmployeeID, &sr.Net, &sr.PayStatus, &sr.BankEnc, &eff, &raw); err != nil {
			return nil, err
		}
		if eff.Valid {
			d := bankacct.Day(eff.Time)
			sr.BankEff = &d
		}
		var s payengine.Payslip
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		if withBank && sr.BankEnc != nil {
			acct, err := core.Svc().Crypto.DecryptString(tenant, labelLineBank, *sr.BankEnc)
			if err != nil {
				return nil, err
			}
			s.Employee.Bank.AccountNumber = acct
			if sr.BankEff != nil {
				s.Employee.Bank.EffectiveFrom = *sr.BankEff // checked again by bank files and every payout provider
			}
		}
		sr.Slip = &s
		out = append(out, sr)
	}
	return out, rows.Err()
}

// PayRun handles POST /admin/payroll/runs/{id}/pay: sends net pay through the tenant's PayoutProvider.
// A partial or failed batch keeps the run approved; calling pay again pays only the lines still unpaid.
func PayRun(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:pay")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if r.Status != StatusApproved {
		return core.Fail(ctx, stateConflict(r, "paid"))
	}
	p := actor(ctx)
	st, err := loadSettings(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	provider := payoutProvider(st.PayoutProvider)
	rows, err := loadSlipRows(ctx, db, tenant, id, true, true)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	// the bank hold is enforced here, at the moment money moves: only lines whose account is effective today are paid
	payRows, held, switched, err := planRelease(ctx, db, tenant, r, rows, true)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	slips := make([]*payengine.Payslip, 0, len(payRows))
	byEmp := map[string]slipRow{}
	for _, sr := range payRows {
		slips = append(slips, sr.Slip)
		byEmp[sr.Slip.Employee.ID] = sr
	}
	if len(slips) == 0 {
		if len(held) > 0 {
			return core.Fail(ctx, core.ErrConflict(fmt.Sprintf("nothing can be paid yet: %d employees have a bank account on hold or missing", len(held))).
				WithDetail("code", "bank_on_hold").WithDetail("held_count", len(held)))
		}
		return core.Fail(ctx, core.ErrConflict("nothing left to pay"))
	}
	ref := "SAL-" + r.Period + "-" + r.EntityCode
	if _, err := payengine.BankFile(r.Country, slips, payengine.BankFileOptions{Reference: ref, Narration: "Salary " + r.Period}); err != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"bank": "some employees have invalid or missing bank details: " + core.Truncate(bankProblem(err, rows), 300)}))
	}
	var attempt int
	if err := db.QueryRowContext(ctx, `SELECT coalesce(max(attempt),0)+1 FROM payroll_payouts WHERE tenant_id=$1 AND run_id=$2`, tenant, id).Scan(&attempt); err != nil {
		return core.Fail(ctx, internal(err))
	}
	key := fmt.Sprintf("payroll-run-%s-a%d", id, attempt)
	batch, err := payengine.PayoutBatchFromSlips(slips, id.String(), key, r.Currency, "Salary "+r.Period)
	if err != nil {
		return core.Fail(ctx, engineErr(err))
	}
	pctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	res, perr := provider.Pay(pctx, batch)
	cancel()
	if perr != nil {
		if isNotConfigured(perr) {
			return core.Fail(ctx, core.ErrConflict("the payout provider is not configured").WithDetail("code", "not_configured").WithDetail("provider", provider.Name()))
		}
		if engineErr(perr) != nil && !isInternalErr(perr) {
			return core.Fail(ctx, engineErr(perr))
		}
		core.Log().Error("payout provider failed", "run", id.String(), "provider", provider.Name(), "err", perr.Error())
		return core.Fail(ctx, internal(perr))
	}
	status := string(res.Status)
	if _, err := db.ExecContext(ctx, `INSERT INTO payroll_payouts (tenant_id, run_id, attempt, provider, idempotency_key, batch_ref, status, currency, total_minor, succeeded_minor, failed_minor, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, tenant, id, attempt, res.Provider, key, res.BatchRef, status, r.Currency, res.Total.Minor, res.Succeeded.Minor, res.Failed.Minor, p.UserID); err != nil {
		return core.Fail(ctx, internal(err))
	}
	lineIDs, stat, prov, fcode := make([]string, 0, len(res.Items)), make([]string, 0, len(res.Items)), make([]string, 0, len(res.Items)), make([]string, 0, len(res.Items))
	for _, it := range res.Items {
		sr, ok := byEmp[it.EmployeeID]
		if !ok {
			continue
		}
		lineIDs = append(lineIDs, sr.LineID.String())
		stat = append(stat, string(it.Status))
		prov = append(prov, it.ProviderRef)
		fcode = append(fcode, it.FailureCode)
	}
	if _, err := db.ExecContext(ctx, `UPDATE payroll_lines l SET pay_status=t.st, provider_ref=nullif(t.pr,''), failure_code=nullif(t.fc,''), paid_at=CASE WHEN t.st='success' THEN now() END
		FROM unnest($3::text[], $4::text[], $5::text[], $6::text[]) AS t(id, st, pr, fc)
		WHERE l.tenant_id=$1 AND l.run_id=$2 AND l.id=t.id::uuid`, tenant, id, lineIDs, stat, prov, fcode); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if res.Succeeded.Minor > 0 {
		pj, err := payengine.BuildPayoutJournal(res, st.CashAccount, payengine.JournalOptions{EntityID: r.EntityID.String(), Date: time.Now().UTC(),
			IdempotencyKey: key + "-payout", Description: fmt.Sprintf("Payroll payout %s %s", r.EntityCode, r.Period)})
		if err != nil {
			return core.Fail(ctx, engineErr(err))
		}
		if err := queueRunJournal(ctx, db, tenant, r, "payout", pj); err != nil {
			return core.Fail(ctx, internal(err))
		}
	}
	var unpaid int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND pay_status <> 'success'`, tenant, id).Scan(&unpaid); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if unpaid == 0 {
		if err := setStatus(ctx, db, tenant, r, StatusPaid, `, paid_by=$4, paid_at=now(), provider=$5, payout_status='completed'`, p.UserID, res.Provider); err != nil {
			return core.Fail(ctx, err)
		}
		if err := recordEvent(ctx, db, tenant, id, "paid", p.UserID, res.BatchRef); err != nil {
			return core.Fail(ctx, internal(err))
		}
		var net int64
		if err := db.QueryRowContext(ctx, `SELECT total_net_minor FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&net); err != nil {
			return core.Fail(ctx, internal(err))
		}
		actorID := p.UserID
		if err := core.Emit(ctx, db, tenant, core.DomainEvent{Name: "payroll.run.paid", EntityID: &r.EntityID, ObjectType: "payroll_run", ObjectID: id, ActorID: &actorID,
			Payload: map[string]any{"run_id": id.String(), "entity_id": r.EntityID.String(), "total_net_minor": net, "currency": r.Currency, "provider": res.Provider}, IdempotencyKey: "paid-" + id.String()}); err != nil {
			return core.Fail(ctx, internal(err))
		}
		_ = core.Notify(ctx, r.CreatedBy, "payroll.run.paid", "Payroll paid", fmt.Sprintf("%s payroll for %s was paid.", r.EntityName, r.Period), "/admin/payroll/runs/"+id.String())
	} else {
		ps := status
		if len(res.FailedRefs()) == 0 {
			ps = "partial" // everything sent was paid; only lines held for their bank account remain
		}
		if _, err := db.ExecContext(ctx, `UPDATE payroll_runs SET payout_status=$3, provider=$4, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, id, ps, res.Provider); err != nil {
			return core.Fail(ctx, internal(err))
		}
		if len(res.FailedRefs()) > 0 {
			if err := recordEvent(ctx, db, tenant, id, "payment_failed", p.UserID, fmt.Sprintf("%d of %d payments failed", len(res.FailedRefs()), len(res.Items))); err != nil {
				return core.Fail(ctx, internal(err))
			}
		}
		if len(held) > 0 {
			if err := recordEvent(ctx, db, tenant, id, "payment_held", p.UserID, fmt.Sprintf("%d lines not paid: bank account on hold or missing", len(held))); err != nil {
				return core.Fail(ctx, internal(err))
			}
		}
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.pay", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, Sensitive: true,
		After: map[string]any{"period": r.Period, "provider": res.Provider, "batch_ref": res.BatchRef, "status": status, "succeeded": res.Succeeded.Minor, "failed": res.Failed.Minor, "attempt": attempt,
			"held_bank_lines": len(held), "released_on_effective_account": switched}})
	return respondRun(ctx, id, "payroll:pay")
}

func bankProblem(err error, rows []slipRow) string {
	msg := err.Error()
	for _, sr := range rows {
		if strings.Contains(msg, sr.Slip.Employee.ID) {
			return strings.ReplaceAll(msg, sr.Slip.Employee.ID, sr.Slip.Employee.Name)
		}
	}
	return msg
}

func isNotConfigured(err error) bool {
	return strings.Contains(err.Error(), payengine.ErrNotConfigured.Error())
}

func isInternalErr(err error) bool {
	return core.AsAppError(err) != nil && core.AsAppError(err).Status >= 500
}

// ---------- reverse ----------

// ReverseRun handles POST /admin/payroll/runs/{id}/reverse {reason} for approved or paid runs.
func ReverseRun(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req reasonReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 5 {
		return core.Fail(ctx, validation("reason", "give a reason of at least 5 characters"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if r.Status != StatusApproved && r.Status != StatusPaid {
		return core.Fail(ctx, stateConflict(r, "reversed"))
	}
	p := actor(ctx)
	wasPaid := r.Status == StatusPaid
	if err := setStatus(ctx, db, tenant, r, StatusReversed, `, reversed_by=$4, reversed_at=now(), reverse_reason=$5`, p.UserID, reason); err != nil {
		return core.Fail(ctx, err)
	}
	if err := restoreLoanDeductions(ctx, db, tenant, id); err != nil {
		return core.Fail(ctx, internal(err))
	}
	// mirror every journal this run queued (accrual and payouts); mirrors post independently of the originals
	rows, err := db.QueryContext(ctx, `SELECT j.kind, b.payload FROM payroll_run_journals j JOIN ledger_outbox b ON b.tenant_id=j.tenant_id AND b.id=j.outbox_id
		WHERE j.tenant_id=$1 AND j.run_id=$2 AND j.kind IN ('accrual','payout') ORDER BY j.created_at, j.id`, tenant, id)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	type orig struct {
		kind string
		pl   outboxPayload
	}
	var origs []orig
	for rows.Next() {
		var kind string
		var raw []byte
		if err := rows.Scan(&kind, &raw); err != nil {
			rows.Close()
			return core.Fail(ctx, internal(err))
		}
		var pl outboxPayload
		if err := json.Unmarshal(raw, &pl); err != nil {
			rows.Close()
			return core.Fail(ctx, internal(err))
		}
		origs = append(origs, orig{kind, pl})
	}
	rows.Close()
	for _, o := range origs {
		mj := mirrorJournal(o.pl.Journal)
		if err := queueRunJournal(ctx, db, tenant, r, o.kind+"_reversal", mj); err != nil {
			return core.Fail(ctx, internal(err))
		}
	}
	if err := recordEvent(ctx, db, tenant, id, "reversed", p.UserID, reason); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Notify(ctx, r.CreatedBy, "payroll.run.reversed", "Payroll run reversed", fmt.Sprintf("%s payroll for %s was reversed: %s", r.EntityName, r.Period, core.Truncate(reason, 120)), "/admin/payroll/runs/"+id.String())
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.reverse", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &r.EntityID, Sensitive: true,
		After: map[string]any{"period": r.Period, "reason": reason, "was_paid": wasPaid}})
	return respondRun(ctx, id, "payroll:run")
}

// ---------- inputs ----------

type inputReq struct {
	EmployeeID  string `json:"employee_id" validate:"required,max=40"`
	Kind        string `json:"kind" validate:"required,oneof=addition deduction"`
	Label       string `json:"label" validate:"required,notblank,max=120"`
	AmountMinor int64  `json:"amount_minor" validate:"required,min=1"`
	Code        string `json:"code" validate:"omitempty,max=40"`
	Taxable     *bool  `json:"taxable"`
	PreTax      bool   `json:"pre_tax"`
}

const maxInputsPerRun = 20000

// AddRunInput handles POST /admin/payroll/runs/{id}/inputs: one-off additions and deductions for one employee.
// Adding an input to a calculated run makes its figures stale, so the run returns to draft.
func AddRunInput(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req inputReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	empID, err := uuid.Parse(req.EmployeeID)
	if err != nil {
		return core.Fail(ctx, validation("employee_id", "must be an employee id"))
	}
	if req.AmountMinor > maxGrossMinor {
		return core.Fail(ctx, validation("amount_minor", "is too large"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if r.Status != StatusDraft && r.Status != StatusCalculated {
		return core.Fail(ctx, stateConflict(r, "changed"))
	}
	var inRun int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_pay_profiles p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
		WHERE p.tenant_id=$1 AND p.employee_id=$2 AND p.pay_group_id=$3 AND e.entity_id=$4 AND p.status='active'`, tenant, empID, r.PayGroupID, r.EntityID).Scan(&inRun); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if inRun == 0 {
		return core.Fail(ctx, validation("employee_id", "the employee is not part of this run's pay group"))
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_run_inputs WHERE tenant_id=$1 AND run_id=$2`, tenant, id).Scan(&count); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if count >= maxInputsPerRun {
		return core.Fail(ctx, core.ErrConflict("too many inputs on this run"))
	}
	p := actor(ctx)
	inputID := uuid.New()
	code := strings.TrimSpace(req.Code)
	if code == "" {
		code = "I" + shortID(inputID)
	} else if !validCode(code, 40) {
		return core.Fail(ctx, validation("code", "may contain letters, digits, _ and - only"))
	}
	taxable := true
	if req.Taxable != nil {
		taxable = *req.Taxable
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO payroll_run_inputs (id, tenant_id, run_id, employee_id, kind, code, label, amount_minor, currency, taxable, pre_tax, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, inputID, tenant, id, empID, req.Kind, code, strings.TrimSpace(req.Label), req.AmountMinor, r.Currency, taxable, req.PreTax, p.UserID); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := markStale(ctx, db, tenant, r, "input_added", p.UserID, req.Kind+": "+req.Label); err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.input.add", ObjectType: "payroll_run_input", ObjectID: inputID.String(), EntityID: &r.EntityID, Sensitive: true,
		After: map[string]any{"run_id": id.String(), "employee_id": empID.String(), "kind": req.Kind, "label": req.Label, "salary_amount": req.AmountMinor}})
	o, err := runDetail(ctx, db, tenant, id, "payroll:run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, o)
}

func markStale(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, action string, actorID uuid.UUID, note string) error {
	if r.Status == StatusCalculated {
		if err := setStatus(ctx, db, tenant, r, StatusDraft, ``); err != nil {
			return err
		}
	}
	if err := recordEvent(ctx, db, tenant, r.ID, action, actorID, note); err != nil {
		return internal(err)
	}
	return nil
}

// RemoveRunInput handles DELETE /admin/payroll/runs/{id}/inputs/{input_id}.
func RemoveRunInput(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	inputID, err := pathID(ctx, "input_id", "Input")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	r, err := lockRun(ctx, db, tenant, id, "payroll:run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if r.Status != StatusDraft && r.Status != StatusCalculated {
		return core.Fail(ctx, stateConflict(r, "changed"))
	}
	res, err := db.ExecContext(ctx, `DELETE FROM payroll_run_inputs WHERE tenant_id=$1 AND run_id=$2 AND id=$3`, tenant, id, inputID)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, notFound("Input"))
	}
	p := actor(ctx)
	if err := markStale(ctx, db, tenant, r, "input_removed", p.UserID, ""); err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.input.remove", ObjectType: "payroll_run_input", ObjectID: inputID.String(), EntityID: &r.EntityID, Sensitive: true})
	return core.NoContent(ctx)
}

// ListRunInputs handles GET /admin/payroll/runs/{id}/inputs.
func ListRunInputs(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	if _, err := runDetailLite(ctx, db, tenant, id, "payroll:read"); err != nil {
		return core.Fail(ctx, err)
	}
	in, err := listInputs(ctx, db, tenant, id)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, in)
}

// runDetailLite checks existence and scope only.
func runDetailLite(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, perm string) (uuid.UUID, error) {
	scope, sargs, ok := scopeSQL(ctx, perm, "r.entity_id", 3)
	if !ok {
		return uuid.Nil, core.ErrForbidden("")
	}
	var eid uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT r.entity_id FROM payroll_runs r WHERE r.tenant_id=$1 AND r.id=$2 AND `+scope, append([]any{tenant, id}, sargs...)...).Scan(&eid); err != nil {
		if isNoRows(err) {
			return uuid.Nil, notFound("Payroll run")
		}
		return uuid.Nil, internal(err)
	}
	return eid, nil
}

// mirrorJournal returns the debit/credit mirror of a journal under a derived idempotency key.
func mirrorJournal(j ledgerJournal) *payengine.Journal {
	out := &payengine.Journal{IdempotencyKey: j.IdempotencyKey + "-reversal", RunID: j.Reference, Description: "Reversal of " + j.Description, Date: time.Now().UTC()}
	for _, p := range j.Postings {
		side := payengine.Debit
		if p.Side == "debit" {
			side = payengine.Credit
		}
		out.Postings = append(out.Postings, payengine.Posting{Account: p.Account, Side: side, Amount: payengine.M(p.Amount, p.Currency)})
	}
	return out
}

// deductedByLoan sums the loan repayment lines of a run per loan.
func deductedByLoan(slips []*payengine.Payslip) map[uuid.UUID]int64 {
	out := map[uuid.UUID]int64{}
	for _, s := range slips {
		for _, l := range s.Lines {
			if strings.HasPrefix(l.Code, "LOAN:") && l.Amount.Minor > 0 {
				if lid, err := uuid.Parse(strings.TrimPrefix(l.Code, "LOAN:")); err == nil {
					out[lid] += l.Amount.Minor
				}
			}
		}
	}
	return out
}
