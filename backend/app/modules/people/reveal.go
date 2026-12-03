package people

import (
	"context"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// mfaSecretLabel is the encryption label core binds to users.mfa_secret_enc (see CORE-REQUESTS.md: a core
// StepUp helper would remove this local copy).
const mfaSecretLabel = "users.mfa_secret"

// stepUpReuseWindow lets one authenticator code unlock several reveals in a row (for example bank, then
// national id) without waiting for the next 30 second code.
const stepUpReuseWindow = 90 * time.Second

var revealFields = map[string]bool{"bank_account": true, "national_id": true, "tax_id": true, "pension_pin": true, "date_of_birth": true}

// verifyStepUp checks a fresh TOTP code of the signed in admin. Replays of an older code are refused.
func verifyStepUp(ctx context.Context, db core.DBTX, p *core.Principal, code string) error {
	if err := core.CheckRate(ctx, "people:stepup:"+p.UserID.String(), 12, 10*time.Minute); err != nil {
		return err
	}
	var enabled bool
	var secEnc string
	if err := db.QueryRowContext(ctx, `SELECT mfa_enabled, coalesce(mfa_secret_enc,'') FROM users WHERE tenant_id = $1 AND id = $2`, p.TenantID, p.UserID).Scan(&enabled, &secEnc); err != nil {
		return err
	}
	if !enabled || secEnc == "" {
		return core.ErrForbidden("Enrol in multi-factor authentication before revealing sensitive data")
	}
	secret, err := core.Svc().Crypto.DecryptString(p.TenantID, mfaSecretLabel, secEnc)
	if err != nil {
		return err
	}
	var last int64
	var used time.Time
	err = db.QueryRowContext(ctx, `SELECT last_step, used_at FROM people_stepup WHERE tenant_id = $1 AND user_id = $2 FOR UPDATE`, p.TenantID, p.UserID).Scan(&last, &used)
	if err != nil && !isNoRows(err) {
		return err
	}
	floor := last
	if last > 0 && time.Since(used) < stepUpReuseWindow {
		floor = last - 1 // the same code may be used again inside the window
	}
	step, ok := core.VerifyTOTP(secret, code, time.Now(), floor)
	if !ok {
		return core.ErrValidation(map[string]string{"mfa_code": "Invalid or expired code"})
	}
	if step < last {
		step = last
	}
	_, err = db.ExecContext(ctx, `INSERT INTO people_stepup (tenant_id, user_id, last_step, used_at) VALUES ($1,$2,$3,now())
		ON CONFLICT (tenant_id, user_id) DO UPDATE SET last_step = EXCLUDED.last_step, used_at = now()`, p.TenantID, p.UserID, step)
	return err
}

// revealField returns one decrypted sensitive value after step-up MFA and writes the audit event.
func revealField(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, emp uuid.UUID, field, code string) (string, error) {
	e, err := getEmployeeScoped(ctx, db, p.TenantID, emp, scope)
	if err != nil {
		return "", err
	}
	if !revealFields[field] {
		msg := "must be one of bank_account, national_id, tax_id, pension_pin, date_of_birth"
		if field == "salary" {
			msg = "salary is held by payroll and is not available here"
		}
		return "", core.ErrValidation(map[string]string{"field": msg})
	}
	if err := verifyStepUp(ctx, db, p, code); err != nil {
		if ae := core.AsAppError(err); ae != nil && ae.Status == 422 {
			_ = core.Audit.Record(ctx, core.AuditEvent{Action: "people.sensitive.reveal", Result: core.ResultFailure, ObjectType: "employee", ObjectID: e.ID.String(), Sensitive: true, Meta: map[string]any{"field": field, "reason": "invalid_mfa"}})
		}
		return "", err
	}
	var value string
	if field == "bank_account" {
		b, err := activeBank(ctx, db, p.TenantID, emp)
		if err != nil {
			return "", err
		}
		if b != nil {
			if value, err = core.Svc().Crypto.DecryptString(p.TenantID, lblBank, b.Enc); err != nil {
				return "", err
			}
		}
	} else {
		pr, err := loadProfile(ctx, db, p.TenantID, emp)
		if err != nil {
			return "", err
		}
		if value, err = profileSecret(p.TenantID, pr, field); err != nil {
			return "", err
		}
	}
	if value == "" {
		return "", core.ErrNotFound("Value")
	}
	if err := recordAudit(ctx, "people.sensitive.reveal", e, nil, nil, true, map[string]any{"field": field}); err != nil {
		return "", err
	}
	return value, nil
}
