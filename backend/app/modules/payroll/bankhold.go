package payroll

// Bank hold enforcement for payroll. The account a payout uses is never stored in the pay profile: it is resolved
// through app/lib/bankacct (the same function people uses), so the two can not drift. A changed account is held
// for 3 working days; until it takes effect the previous effective account is paid, and when there is none the line
// is excluded from every payment file and payout and raised as an exception the approver must acknowledge.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
	"crayhr/app/lib/payengine"
)

// Line bank states (payroll_lines.bank_state) and exception codes.
const (
	bankOK         = "ok"
	bankPriorInUse = "prior_in_use"
	bankOnHold     = "on_hold"
	bankMissing    = "missing"

	exBankOnHold       = "bank_on_hold"
	exBankMissing      = "bank_missing"
	exBankChangePend   = "bank_change_pending"
	exBankChangedAfter = "bank_changed_after_calculation"
)

// bankLine is the bank part of a payroll line as stored.
type bankLine struct {
	accountID, effective, state string
	pendingFrom, pendingLast4   string
	pendingName                 string
}

// referenceDay is the day a run's accounts are evaluated on: the pay date, or today when the pay date has passed
// (money cannot move in the past, so an account must be effective on the day it is really used).
func referenceDay(payDate, now time.Time) time.Time {
	pd, n := bankacct.Day(payDate), bankacct.Day(now)
	if n.After(pd) {
		return n
	}
	return pd
}

func dstr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// attachBanks resolves every member's account through the single source of truth.
func attachBanks(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, ms []member) ([]member, error) {
	if len(ms) == 0 {
		return ms, nil
	}
	ids := make([]uuid.UUID, len(ms))
	for i, m := range ms {
		ids[i] = m.empID
	}
	if err := adoptLegacyBanks(ctx, db, tenant, ids); err != nil {
		return nil, err
	}
	res, err := bankacct.ResolveMany(ctx, db, tenant, ids, referenceDay(r.PayDate, time.Now()))
	if err != nil {
		return nil, err
	}
	for i := range ms {
		x := res[ms[i].empID]
		ms[i].bank, ms[i].pending = x.Effective, x.Pending
		switch {
		case x.Effective == nil && x.HasAny:
			ms[i].bankState = bankOnHold
		case x.Effective == nil:
			ms[i].bankState = bankMissing
		case x.Pending != nil:
			ms[i].bankState = bankPriorInUse
		default:
			ms[i].bankState = bankOK
		}
	}
	return ms, nil
}

// adoptLegacyBanks moves an account kept in the old pay profile columns into the shared store, once, for an
// employee that has no account row yet (data from before the single source of truth). No API writes those columns
// any more, so this only ever sees pre-existing data; the account keeps being paid with no hold, as before.
func adoptLegacyBanks(ctx context.Context, db core.DBTX, tenant uuid.UUID, emps []uuid.UUID) error {
	strs := make([]string, len(emps))
	for i, e := range emps {
		strs[i] = e.String()
	}
	rows, err := db.QueryContext(ctx, `SELECT p.employee_id, p.bank_code, p.bank_name, p.account_name, p.currency, p.bank_enc FROM payroll_pay_profiles p
		WHERE p.tenant_id=$1 AND p.employee_id = ANY($2::uuid[]) AND p.bank_enc IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM employee_bank_accounts b WHERE b.tenant_id=p.tenant_id AND b.employee_id=p.employee_id)`, tenant, "{"+strings.Join(strs, ",")+"}")
	if err != nil {
		return err
	}
	type legacy struct {
		emp                          uuid.UUID
		code, name, holder, cur, enc string
	}
	var found []legacy
	for rows.Next() {
		var l legacy
		if err := rows.Scan(&l.emp, &l.code, &l.name, &l.holder, &l.cur, &l.enc); err != nil {
			rows.Close()
			return err
		}
		found = append(found, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range found {
		plain, err := core.Svc().Crypto.DecryptString(tenant, labelBank, l.enc)
		if err != nil {
			return fmt.Errorf("decrypt legacy bank: %w", err)
		}
		name := l.name
		if name == "" {
			name = "Bank"
		}
		holder := l.holder
		if holder == "" {
			holder = "Account holder"
		}
		if err := bankacct.AdoptLegacy(ctx, db, tenant, l.emp, bankacct.Input{BankCode: l.code, BankName: name, AccountName: holder, Currency: l.cur}, plain); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `UPDATE payroll_pay_profiles SET bank_enc=NULL, bank_code='', bank_name='', account_name='', account_last4='' WHERE tenant_id=$1 AND employee_id=$2`, tenant, l.emp); err != nil {
			return err
		}
	}
	if len(found) > 0 {
		_ = core.Audit.Record(ctx, core.AuditEvent{TenantID: tenant, Action: "payroll.bank.legacy_import", ObjectType: "payroll_pay_profile", Sensitive: true,
			Meta: map[string]any{"employees": len(found), "no_hold": true}})
	}
	return nil
}

func slipBank(a *bankacct.Account) payengine.BankAccount {
	if a == nil {
		return payengine.BankAccount{}
	}
	return payengine.BankAccount{BankCode: a.BankCode, BankName: a.BankName, AccountName: a.AccountName}
}

func bankLast4(a *bankacct.Account) string {
	if a == nil {
		return ""
	}
	return a.Last4
}

// lineBank builds the stored bank part of a line: the account re-encrypted under the line label (a copied
// ciphertext must not decrypt in another column) plus the state and the pending change.
func lineBank(tenant uuid.UUID, m member) (enc *string, name, last4 string, b bankLine, err error) {
	b.state = m.bankState
	if m.pending != nil {
		b.pendingFrom, b.pendingLast4, b.pendingName = dstr(m.pending.EffectiveFrom), m.pending.Last4, m.pending.BankName
	}
	if m.bank == nil {
		return nil, "", "", b, nil
	}
	plain, err := bankacct.Decrypt(tenant, m.bank)
	if err != nil {
		return nil, "", "", b, fmt.Errorf("decrypt bank: %w", err)
	}
	e, err := core.Svc().Crypto.EncryptString(tenant, labelLineBank, plain)
	if err != nil {
		return nil, "", "", b, err
	}
	b.accountID, b.effective = m.bank.ID.String(), dstr(m.bank.EffectiveFrom)
	return &e, m.bank.BankName, m.bank.Last4, b, nil
}

// ---------- release: what may be paid today ----------

type heldPay struct {
	Row   slipRow
	State string // on_hold or missing
}

// planRelease splits the lines of a run into those payable today and those held back. A line is payable when it
// carries an account that is effective today. Otherwise the employee's account is resolved again as of today: an
// account that has since taken effect is used (persist writes it to the line, audited), anything else is held. It
// is used by both the payment file and the payout, so the two always agree. Rows must have been loaded with the
// account numbers (withBank).
func planRelease(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, rows []slipRow, persist bool) (payable []slipRow, held []heldPay, switched int, err error) {
	today := bankacct.Today()
	var need []uuid.UUID
	for _, sr := range rows {
		if sr.Net <= 0 {
			continue
		}
		if sr.BankEnc == nil || bankacct.OnHold(sr.BankEff, today) {
			need = append(need, sr.EmployeeID)
		}
	}
	res := map[uuid.UUID]bankacct.Resolution{}
	if len(need) > 0 {
		if res, err = bankacct.ResolveMany(ctx, db, tenant, need, today); err != nil {
			return nil, nil, 0, err
		}
	}
	for _, sr := range rows {
		if sr.Net <= 0 {
			continue
		}
		if sr.BankEnc != nil && !bankacct.OnHold(sr.BankEff, today) {
			payable = append(payable, sr)
			continue
		}
		x := res[sr.EmployeeID]
		if x.Effective == nil {
			st := bankOnHold
			if !x.HasAny {
				st = bankMissing
			}
			held = append(held, heldPay{sr, st})
			continue
		}
		number, err := bankacct.Decrypt(tenant, x.Effective)
		if err != nil {
			return nil, nil, 0, err
		}
		sr.Slip.Employee.Bank = payengine.BankAccount{BankCode: x.Effective.BankCode, BankName: x.Effective.BankName, AccountName: x.Effective.AccountName, AccountNumber: number}
		if x.Effective.EffectiveFrom != nil {
			sr.Slip.Employee.Bank.EffectiveFrom = *x.Effective.EffectiveFrom
		}
		if persist {
			if err := releaseLine(ctx, db, tenant, r, sr, x.Effective, number); err != nil {
				return nil, nil, 0, err
			}
		}
		switched++
		payable = append(payable, sr)
	}
	return payable, held, switched, nil
}

// releaseLine writes the account now effective onto a line that had none (or one still on hold) and audits it.
func releaseLine(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, sr slipRow, a *bankacct.Account, number string) error {
	enc, err := core.Svc().Crypto.EncryptString(tenant, labelLineBank, number)
	if err != nil {
		return err
	}
	masked, _ := json.Marshal(payengine.BankAccount{BankCode: a.BankCode, BankName: a.BankName, AccountName: a.AccountName, AccountNumber: "******" + a.Last4})
	if _, err := db.ExecContext(ctx, `UPDATE payroll_lines SET bank_enc=$3, bank_name=$4, bank_last4=$5, bank_account_id=$6, bank_effective_from=$7, bank_state='ok',
			bank_pending_from=NULL, bank_pending_last4='', bank_pending_name='', slip=jsonb_set(slip, '{employee,bank}', $8::jsonb)
		WHERE tenant_id=$1 AND id=$2`, tenant, sr.LineID, enc, a.BankName, a.Last4, a.ID, a.EffectiveFrom, string(masked)); err != nil {
		return err
	}
	return core.Audit.Record(ctx, core.AuditEvent{TenantID: tenant, Action: "payroll.line.bank_released", ObjectType: "payroll_line", ObjectID: sr.LineID.String(), EntityID: &r.EntityID, Sensitive: true,
		Meta: map[string]any{"run_id": r.ID.String(), "employee_id": sr.EmployeeID.String(), "account_last4": a.Last4, "reason": "account effective on release day"}})
}

// ---------- exceptions ----------

type exAccount struct {
	BankName      string  `json:"bank_name"`
	AccountMasked string  `json:"account_masked"`
	EffectiveFrom *string `json:"effective_from"`
}

// exceptionOut is one bank exception of a run. Account numbers are always masked.
type exceptionOut struct {
	EmployeeID          uuid.UUID  `json:"employee_id"`
	EmployeeName        string     `json:"employee_name"`
	EmployeeNumber      string     `json:"employee_number"`
	Code                string     `json:"code"`
	Severity            string     `json:"severity"` // blocks_payment | warning
	Message             string     `json:"message"`
	ExcludedFromPayment bool       `json:"excluded_from_payment"`
	NetMinor            int64      `json:"net_minor"`
	Currency            string     `json:"currency"`
	PayingAccount       *exAccount `json:"paying_account"`
	PendingAccount      *exAccount `json:"pending_account"`
	Acknowledged        bool       `json:"acknowledged"`
	AcknowledgedBy      *string    `json:"acknowledged_by"`
	AcknowledgedAt      *time.Time `json:"acknowledged_at"`
}

type exceptionSummary struct {
	Count                int   `json:"count"`
	Unacknowledged       int   `json:"unacknowledged"`
	ExcludedCount        int   `json:"excluded_count"`
	ExcludedNetMinor     int64 `json:"excluded_net_minor"`
	RequiresAcknowledged bool  `json:"requires_acknowledgement"`
}

func summarize(ex []exceptionOut) *exceptionSummary {
	s := &exceptionSummary{Count: len(ex)}
	for _, e := range ex {
		if !e.Acknowledged {
			s.Unacknowledged++
		}
		if e.ExcludedFromPayment {
			s.ExcludedCount++
			s.ExcludedNetMinor += e.NetMinor
		}
	}
	s.RequiresAcknowledged = s.Unacknowledged > 0
	return s
}

func nullDate(t sql.NullTime) *string {
	if !t.Valid {
		return nil
	}
	d := t.Time.Format("2006-01-02")
	return &d
}

// runExceptions lists the bank exceptions of a run: the lines the calculation flagged, plus any account change made
// after the calculation (the line still pays the account that was calculated, but the approver must see the change).
func runExceptions(ctx context.Context, db core.DBTX, tenant uuid.UUID, o *runOut) ([]exceptionOut, error) {
	out := []exceptionOut{}
	if o.Status == StatusReversed {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT l.employee_id, l.employee_name, l.employee_number, l.net_minor, l.currency, l.bank_state, l.bank_name, l.bank_last4, l.bank_effective_from,
			l.bank_pending_name, l.bank_pending_last4, l.bank_pending_from, l.pay_status
		FROM payroll_lines l WHERE l.tenant_id=$1 AND l.run_id=$2 AND l.bank_state <> 'ok' ORDER BY l.employee_name, l.id LIMIT 500`, tenant, o.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e exceptionOut
		var state, bname, bl4, pname, pl4, pay string
		var beff, pfrom sql.NullTime
		if err := rows.Scan(&e.EmployeeID, &e.EmployeeName, &e.EmployeeNumber, &e.NetMinor, &e.Currency, &state, &bname, &bl4, &beff, &pname, &pl4, &pfrom, &pay); err != nil {
			rows.Close()
			return nil, err
		}
		if pname != "" || pl4 != "" {
			e.PendingAccount = &exAccount{BankName: pname, AccountMasked: bankacct.Mask(pl4), EffectiveFrom: nullDate(pfrom)}
		}
		if bl4 != "" {
			e.PayingAccount = &exAccount{BankName: bname, AccountMasked: bankacct.Mask(bl4), EffectiveFrom: nullDate(beff)}
		}
		until := "its effective date"
		if pfrom.Valid {
			until = pfrom.Time.Format("2006-01-02")
		}
		switch state {
		case bankOnHold:
			e.Code, e.Severity, e.ExcludedFromPayment = exBankOnHold, "blocks_payment", pay != "success"
			e.Message = "Bank on hold: the new account is not effective until " + until + " and there is no earlier account. Not paid and left out of the payment file."
		case bankMissing:
			e.Code, e.Severity, e.ExcludedFromPayment = exBankMissing, "blocks_payment", pay != "success"
			e.Message = "No bank account on record. Not paid and left out of the payment file."
		default:
			e.Code, e.Severity = exBankChangePend, "warning"
			e.Message = "Bank account changed and on hold until " + until + ". Paid to the previous account (" + bankacct.Mask(bl4) + ")."
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if o.CalculatedAt != nil && (o.Status == StatusCalculated || o.Status == StatusSubmitted || o.Status == StatusApproved) {
		crows, err := db.QueryContext(ctx, `SELECT DISTINCT ON (l.employee_id) l.employee_id, l.employee_name, l.employee_number, l.net_minor, l.currency, l.bank_name, l.bank_last4, l.bank_effective_from,
				b.bank_name, b.account_last4, b.effective_from
			FROM payroll_lines l JOIN employee_bank_accounts b ON b.tenant_id=l.tenant_id AND b.employee_id=l.employee_id AND b.created_at > $3
			WHERE l.tenant_id=$1 AND l.run_id=$2 AND l.pay_status <> 'success' AND l.bank_state IN ('ok','prior_in_use')
			ORDER BY l.employee_id, b.created_at DESC LIMIT 500`, tenant, o.ID, *o.CalculatedAt)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var e exceptionOut
			var bname, bl4, nname, nl4 string
			var beff, neff sql.NullTime
			if err := crows.Scan(&e.EmployeeID, &e.EmployeeName, &e.EmployeeNumber, &e.NetMinor, &e.Currency, &bname, &bl4, &beff, &nname, &nl4, &neff); err != nil {
				crows.Close()
				return nil, err
			}
			e.Code, e.Severity = exBankChangedAfter, "warning"
			e.PayingAccount = &exAccount{BankName: bname, AccountMasked: bankacct.Mask(bl4), EffectiveFrom: nullDate(beff)}
			e.PendingAccount = &exAccount{BankName: nname, AccountMasked: bankacct.Mask(nl4), EffectiveFrom: nullDate(neff)}
			e.Message = "Bank account changed after this run was calculated. Paid to the calculated account (" + bankacct.Mask(bl4) + "); recalculate to use the new account once it is effective."
			out = append(out, e)
		}
		crows.Close()
		if err := crows.Err(); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	arows, err := db.QueryContext(ctx, `SELECT a.employee_id, a.code, u.name, a.acknowledged_at FROM payroll_run_exception_acks a
		LEFT JOIN users u ON u.tenant_id=a.tenant_id AND u.id=a.acknowledged_by WHERE a.tenant_id=$1 AND a.run_id=$2 AND a.calc_version=$3`, tenant, o.ID, o.CalcVersion)
	if err != nil {
		return nil, err
	}
	defer arows.Close()
	type key struct {
		emp  uuid.UUID
		code string
	}
	acks := map[key]struct {
		by *string
		at time.Time
	}{}
	for arows.Next() {
		var k key
		var by *string
		var at time.Time
		if err := arows.Scan(&k.emp, &k.code, &by, &at); err != nil {
			return nil, err
		}
		acks[k] = struct {
			by *string
			at time.Time
		}{by, at}
	}
	if err := arows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if a, ok := acks[key{out[i].EmployeeID, out[i].Code}]; ok {
			at := a.at
			out[i].Acknowledged, out[i].AcknowledgedBy, out[i].AcknowledgedAt = true, a.by, &at
		}
	}
	return out, nil
}

// optionalBody reads a JSON body when one is sent (approve has always worked without a body).
func optionalBody(ctx contractshttp.Context, dst any) error {
	r := ctx.Request().Origin()
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, core.MaxJSONBytes+1))
	if err != nil {
		return core.ErrBadRequest("Could not read request body")
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return core.Bind(ctx, dst)
}

type approveReq struct {
	// AcknowledgeExceptions must be true to approve a run that has bank exceptions (held or missing accounts, accounts
	// changed in the hold window). The acknowledgement is recorded per exception with the checker and time, and audited.
	AcknowledgeExceptions bool   `json:"acknowledge_exceptions"`
	Note                  string `json:"note" validate:"max=500"`
}

// acknowledgeExceptions records the checker's explicit acknowledgement of every open exception of the run.
func acknowledgeExceptions(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, ex []exceptionOut, by uuid.UUID, note string) error {
	emp, code := make([]string, 0, len(ex)), make([]string, 0, len(ex))
	for _, e := range ex {
		if !e.Acknowledged {
			emp, code = append(emp, e.EmployeeID.String()), append(code, e.Code)
		}
	}
	if len(emp) == 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO payroll_run_exception_acks (tenant_id, run_id, employee_id, code, calc_version, acknowledged_by, note)
		SELECT $1, $2, t.e::uuid, t.c, $3, $4, $5 FROM unnest($6::text[], $7::text[]) AS t(e, c)
		ON CONFLICT (tenant_id, run_id, employee_id, code, calc_version) DO NOTHING`, tenant, r.ID, r.CalcVersion, by, core.Truncate(strings.TrimSpace(note), 500), emp, code); err != nil {
		return err
	}
	if err := recordEvent(ctx, db, tenant, r.ID, "exceptions_acknowledged", by, fmt.Sprintf("%d bank exceptions acknowledged", len(emp))); err != nil {
		return err
	}
	return core.Audit.Record(ctx, core.AuditEvent{TenantID: tenant, Action: "payroll.run.exceptions.acknowledge", ObjectType: "payroll_run", ObjectID: r.ID.String(), EntityID: &r.EntityID, Sensitive: true,
		Meta: map[string]any{"count": len(emp), "employee_ids": emp, "codes": code, "note": core.Truncate(strings.TrimSpace(note), 200), "calc_version": r.CalcVersion}})
}
