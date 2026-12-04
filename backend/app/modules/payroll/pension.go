package payroll

import (
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

// Per employee pension override: a different employee or employer rate for the contributions the country rules let
// vary, or an opt out of the pension contributions. It lives in the encrypted pay secrets (the engine already reads
// it) so no migration is needed. Setting it is a payroll:run change and is audited.

type pensionOut struct {
	EmployeeBp *int64 `json:"employee_bp"`
	EmployerBp *int64 `json:"employer_bp"`
	OptOut     bool   `json:"opt_out"`
}

// pensionCodes are the rule codes of every pension contribution in any country rule set.
func pensionCodes() map[string]bool {
	out := map[string]bool{}
	rb, err := payengine.DefaultRules()
	if err != nil {
		return out
	}
	for _, rs := range rb.Versions() {
		for _, c := range rs.Contributions {
			if c.Category == "pension" {
				out[c.Code] = true
			}
		}
	}
	return out
}

func pensionOf(sec paySecrets) pensionOut {
	o := pensionOut{EmployeeBp: sec.PensionEmployeeBp, EmployerBp: sec.PensionEmployerBp}
	codes := pensionCodes()
	for _, c := range sec.SkipContributions {
		if codes[c] {
			o.OptOut = true
		}
	}
	return o
}

type pensionReq struct {
	EmployeeBp *int64 `json:"employee_bp" validate:"omitempty,min=0,max=10000"`
	EmployerBp *int64 `json:"employer_bp" validate:"omitempty,min=0,max=10000"`
	OptOut     bool   `json:"opt_out"`
	// Reason is required with opt_out and is kept only in the audit entry.
	Reason string `json:"reason" validate:"omitempty,max=500"`
}

// PutPensionOverride handles PUT /admin/payroll/profiles/{employee_id}/pension (payroll:run). The body replaces the
// whole override: an empty body (no rates, no opt out) clears it and the country default applies again.
func PutPensionOverride(ctx contractshttp.Context) contractshttp.Response {
	empID, err := pathID(ctx, "employee_id", "Pay profile")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req pensionReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.OptOut && (req.EmployeeBp != nil || req.EmployerBp != nil) {
		return core.Fail(ctx, validation("opt_out", "send either an opt out or rates, not both"))
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.OptOut && len([]rune(req.Reason)) < 5 {
		return core.Fail(ctx, validation("reason", "give a reason of at least 5 characters for the opt out"))
	}
	if !req.OptOut {
		req.Reason = ""
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var entityID uuid.UUID
	var country string
	if err := db.QueryRowContext(ctx, `SELECT entity_id, country FROM employees WHERE tenant_id=$1 AND id=$2`, tenant, empID).Scan(&entityID, &country); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Employee"))
		}
		return core.Fail(ctx, internal(err))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, notFound("Employee"))
	}
	if req.EmployeeBp != nil || req.EmployerBp != nil {
		if err := checkPensionRates(country, req); err != nil {
			return core.Fail(ctx, err)
		}
	}
	var id uuid.UUID
	var enc string
	if err := db.QueryRowContext(ctx, `SELECT id, pay_enc FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2 FOR UPDATE`, tenant, empID).Scan(&id, &enc); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, validation("pension", "set this employee's pay first"))
		}
		return core.Fail(ctx, internal(err))
	}
	sec, err := decryptSecrets(tenant, enc)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	before := pensionOf(sec)
	codes := pensionCodes()
	kept := []string{}
	for _, c := range sec.SkipContributions {
		if !codes[c] {
			kept = append(kept, c)
		}
	}
	sec.PensionEmployeeBp, sec.PensionEmployerBp = req.EmployeeBp, req.EmployerBp
	if req.OptOut {
		rb, err := payengine.DefaultRules()
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		rs, err := rb.Select(strings.ToUpper(strings.TrimSpace(country)), time.Now().UTC())
		if err != nil {
			return core.Fail(ctx, validation("opt_out", "no pension rules exist for this employee's country"))
		}
		// a pension contribution with a statutory minimum is mandatory: it cannot be opted out of
		for _, c := range rs.Contributions {
			if c.Category == "pension" && c.MinRateBp > 0 {
				return core.Fail(ctx, validation("opt_out", "pension is mandatory for this employee's country and cannot be opted out of"))
			}
		}
		for _, c := range rs.Contributions {
			if c.Category == "pension" {
				kept = append(kept, c.Code)
			}
		}
	}
	if len(kept) == 0 {
		kept = nil
	}
	sec.SkipContributions = kept
	payEnc, err := encryptSecrets(tenant, sec)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE payroll_pay_profiles SET pay_enc=$3, updated_by=$4, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, id, payEnc, actor(ctx).UserID); err != nil {
		return core.Fail(ctx, internal(err))
	}
	after := pensionOf(sec)
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.profile.pension", ObjectType: "payroll_pay_profile", ObjectID: id.String(), EntityID: &entityID, Sensitive: true,
		Before: map[string]any{"employee_bp": before.EmployeeBp, "employer_bp": before.EmployerBp, "opt_out": before.OptOut},
		After:  pensionAuditAfter(empID, after, req.Reason)})
	o, err := loadProfile(ctx, empID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, o)
}

// checkPensionRates refuses a rate the country rules do not allow to vary, or one below the statutory minimum.
func checkPensionRates(country string, req pensionReq) error {
	rb, err := payengine.DefaultRules()
	if err != nil {
		return internal(err)
	}
	rs, err := rb.Select(strings.ToUpper(strings.TrimSpace(country)), time.Now().UTC())
	if err != nil {
		return validation("pension", "no pension rules exist for this employee's country")
	}
	check := func(field string, bp *int64, party string) error {
		if bp == nil {
			return nil
		}
		found := false
		for _, c := range rs.Contributions {
			if c.Category != "pension" || !c.Overridable || string(c.Party) != party {
				continue
			}
			found = true
			if *bp < c.MinRateBp {
				return validation(field, "cannot be below the statutory minimum of "+bpText(c.MinRateBp))
			}
		}
		if !found {
			return validation(field, "this country does not allow a different "+party+" pension rate")
		}
		return nil
	}
	if err := check("employee_bp", req.EmployeeBp, "employee"); err != nil {
		return err
	}
	return check("employer_bp", req.EmployerBp, "employer")
}

func bpText(bp int64) string {
	whole, frac := bp/100, bp%100
	s := itoa(int(whole))
	if frac != 0 {
		s += "." + itoa(int(frac/10)) + itoa(int(frac%10))
	}
	return s + "%"
}

// pensionAuditAfter is the audit After of a pension change. The opt out reason lives here and nowhere else.
func pensionAuditAfter(empID uuid.UUID, after pensionOut, reason string) map[string]any {
	m := map[string]any{"employee_id": empID.String(), "employee_bp": after.EmployeeBp, "employer_bp": after.EmployerBp, "opt_out": after.OptOut}
	if after.OptOut && reason != "" {
		m["reason"] = reason
	}
	return m
}
