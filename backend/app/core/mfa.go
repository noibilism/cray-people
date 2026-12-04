package core

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

const (
	mfaSecretLabel = "users.mfa_secret"
	recoveryAlpha  = "abcdefghjkmnpqrstuvwxyz23456789"
)

type mfaVerifyReq struct {
	MFAToken      string `json:"mfa_token" validate:"required,max=2048"`
	Code          string `json:"code" validate:"omitempty,max=16"`
	RecoveryCode  string `json:"recovery_code" validate:"omitempty,max=32"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

type mfaConfirmReq struct {
	MFAToken      string `json:"mfa_token" validate:"omitempty,max=2048"`
	Code          string `json:"code" validate:"required,max=16"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

type mfaEnrolReq struct {
	MFAToken string `json:"mfa_token" validate:"omitempty,max=2048"`
}

func newRecoveryCodes(n int) []string {
	out := make([]string, n)
	for i := range out {
		b := RandomBytes(10)
		var sb strings.Builder
		for j, c := range b {
			if j == 5 {
				sb.WriteByte('-')
			}
			sb.WriteByte(recoveryAlpha[int(c)%len(recoveryAlpha)])
		}
		out[i] = sb.String()
	}
	return out
}

func recoveryHash(code string) string {
	code = strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(code))
	return HMACHex(DeriveKey(AppConfig().JWTSecret, "recovery-code"), code)
}

func stepFromToken(ctx contractshttp.Context, token, typ string) (tenant, user uuid.UUID, jti string, err error) {
	c, perr := ParseClaims(token, typ, AudTenant)
	if perr != nil {
		return uuid.Nil, uuid.Nil, "", ErrUnauthenticated("Invalid or expired token")
	}
	tenant, e1 := uuid.Parse(c.TID)
	user, e2 := uuid.Parse(c.Subject)
	if e1 != nil || e2 != nil {
		return uuid.Nil, uuid.Nil, "", ErrUnauthenticated("Invalid or expired token")
	}
	return tenant, user, c.ID, nil
}

// MFAVerify handles POST /auth/mfa/verify (second step of login).
func MFAVerify(ctx contractshttp.Context) contractshttp.Response {
	var req mfaVerifyReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	if err := OriginGuard(ctx); err != nil {
		return Fail(ctx, err)
	}
	if (req.Code == "") == (req.RecoveryCode == "") {
		return Fail(ctx, ErrValidation(map[string]string{"code": "provide either code or recovery_code"}))
	}
	st := stateFrom(ctx)
	if err := CheckRate(ctx, "mfa:ip:"+st.IP, 30, time.Minute); err != nil {
		return Fail(ctx, err)
	}
	tid, uid, jti, err := stepFromToken(ctx, req.MFAToken, TypMFA)
	if err != nil {
		return Fail(ctx, err)
	}
	if err := CheckRate(ctx, "mfa:jti:"+jti, 5, 10*time.Minute); err != nil {
		return Fail(ctx, err)
	}
	if err := CheckRate(ctx, "mfa:user:"+uid.String(), 8, 5*time.Minute); err != nil {
		return Fail(ctx, err)
	}
	ref, err := TenantByID(ctx, tid)
	if err != nil || ref.Status != "active" {
		return Fail(ctx, ErrUnauthenticated("Invalid or expired token"))
	}
	s := Svc()
	var out *sessionOut
	var failure error
	var post []AuditEvent
	err = WithTenantTx(ctx, tid, func(c context.Context, db DBTX) error {
		u, qerr := scanUserAuth(db.QueryRowContext(c, `SELECT `+userAuthCols+` FROM users WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tid, uid))
		if qerr != nil || u.Status != "active" || u.locked(time.Now()) || !u.MFAEnabled || !u.MFASecret.Valid {
			failure = ErrUnauthenticated("Invalid or expired token")
			return nil
		}
		ok, usedRecovery := false, false
		if req.Code != "" {
			secret, derr := s.Crypto.DecryptString(tid, mfaSecretLabel, u.MFASecret.String)
			if derr == nil {
				if step, vok := VerifyTOTP(secret, req.Code, time.Now(), u.MFAStep); vok {
					ok = true
					if _, e := db.ExecContext(c, `UPDATE users SET mfa_last_step=$3 WHERE tenant_id=$1 AND id=$2`, tid, uid, step); e != nil {
						return e
					}
				}
			}
		} else {
			res, e := db.ExecContext(c, `UPDATE mfa_recovery_codes SET used_at=now() WHERE tenant_id=$1 AND user_id=$2 AND code_hash=$3 AND used_at IS NULL`, tid, uid, recoveryHash(req.RecoveryCode))
			if e != nil {
				return e
			}
			if n, _ := res.RowsAffected(); n == 1 {
				ok, usedRecovery = true, true
			}
		}
		if !ok {
			_, _, ferr := registerFailure(c, db, tid, uid)
			if ferr != nil {
				return ferr
			}
			post = append(post, AuditEvent{TenantID: tid, Action: "auth.mfa.verify", Result: ResultFailure, ActorType: ActorUser, ActorID: uid, ActorLabel: u.Email})
			failure = ErrUnauthenticated("Invalid verification code")
			return nil
		}
		o, e := establishSession(c, db, ref, u, true, st.IP, st.UserAgent, req.TokenDelivery == "body")
		if e != nil {
			return e
		}
		out = o
		action := "auth.login"
		meta := map[string]any{"mfa": true}
		if usedRecovery {
			meta["recovery_code"] = true
			_ = notifyTx(c, db, tid, uid, "security", "A recovery code was used", "One of your MFA recovery codes was used to sign in.", "")
		}
		post = append(post, AuditEvent{TenantID: tid, Action: action, ActorType: ActorUser, ActorID: uid, ActorLabel: u.Email, Meta: meta, Sensitive: usedRecovery})
		return nil
	})
	for _, ev := range post {
		_ = Audit.Record(ctx, ev)
	}
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if failure != nil {
		return Fail(ctx, failure)
	}
	_ = Limiter().Reset(ctx, "mfa:user:"+uid.String())
	return sessionReply(ctx, out, req.TokenDelivery == "body")
}

// resolveMFASubject finds who is enrolling: the authenticated principal or an enrol-step token.
func resolveMFASubject(ctx contractshttp.Context, token string) (tenant, user uuid.UUID, viaToken bool, jti string, err error) {
	if p := PrincipalFrom(ctx); p != nil {
		if p.Impersonating {
			return uuid.Nil, uuid.Nil, false, "", ErrForbidden("Read-only support session")
		}
		return p.TenantID, p.UserID, false, "", nil
	}
	if token == "" {
		return uuid.Nil, uuid.Nil, false, "", ErrUnauthenticated("")
	}
	t, u, j, e := stepFromToken(ctx, token, TypMFAEnrol)
	if e != nil {
		return uuid.Nil, uuid.Nil, false, "", e
	}
	return t, u, true, j, nil
}

// MFAEnrol handles POST /auth/mfa/enroll: creates a pending TOTP secret.
func MFAEnrol(ctx contractshttp.Context) contractshttp.Response {
	var req mfaEnrolReq
	if r := ctx.Request().Origin(); r.ContentLength != 0 {
		if err := Bind(ctx, &req); err != nil {
			return Fail(ctx, err)
		}
	}
	tid, uid, viaToken, jti, err := resolveMFASubject(ctx, req.MFAToken)
	if err != nil {
		return Fail(ctx, err)
	}
	if viaToken {
		if err := OriginGuard(ctx); err != nil {
			return Fail(ctx, err)
		}
		if err := CheckRate(ctx, "mfa:jti:"+jti, 10, 10*time.Minute); err != nil {
			return Fail(ctx, err)
		}
	}
	s := Svc()
	secret := NewTOTPSecret()
	enc, err := s.Crypto.EncryptString(tid, mfaSecretLabel, secret)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	var email string
	var already bool
	err = WithTenantTx(ctx, tid, func(c context.Context, db DBTX) error {
		if e := db.QueryRowContext(c, `SELECT email, mfa_enabled FROM users WHERE tenant_id=$1 AND id=$2 AND status='active'`, tid, uid).Scan(&email, &already); e != nil {
			return e
		}
		if already {
			return nil
		}
		_, e := db.ExecContext(c, `UPDATE users SET mfa_pending_secret_enc=$3 WHERE tenant_id=$1 AND id=$2`, tid, uid, enc)
		return e
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Fail(ctx, ErrUnauthenticated(""))
	}
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if already {
		return Fail(ctx, ErrConflict("MFA is already enabled. Ask an administrator to reset it."))
	}
	return Raw(ctx, 200, map[string]any{"secret": secret, "otpauth_uri": TOTPURI("Happy People", email, secret), "issuer": "Happy People", "account": email})
}

// MFAConfirm handles POST /auth/mfa/confirm: proves possession, enables MFA and returns recovery codes once.
func MFAConfirm(ctx contractshttp.Context) contractshttp.Response {
	var req mfaConfirmReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	tid, uid, viaToken, jti, err := resolveMFASubject(ctx, req.MFAToken)
	if err != nil {
		return Fail(ctx, err)
	}
	st := stateFrom(ctx)
	if viaToken {
		if err := OriginGuard(ctx); err != nil {
			return Fail(ctx, err)
		}
		if err := CheckRate(ctx, "mfa:jti:"+jti, 10, 10*time.Minute); err != nil {
			return Fail(ctx, err)
		}
	}
	if err := CheckRate(ctx, "mfa:user:"+uid.String(), 8, 5*time.Minute); err != nil {
		return Fail(ctx, err)
	}
	s := Svc()
	ref, err := TenantByID(ctx, tid)
	if err != nil || ref.Status != "active" {
		return Fail(ctx, ErrUnauthenticated(""))
	}
	var failure error
	var out *sessionOut
	var codes []string
	var post []AuditEvent
	err = WithTenantTx(ctx, tid, func(c context.Context, db DBTX) error {
		u, qerr := scanUserAuth(db.QueryRowContext(c, `SELECT `+userAuthCols+` FROM users WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tid, uid))
		if qerr != nil || u.Status != "active" {
			failure = ErrUnauthenticated("")
			return nil
		}
		if u.MFAEnabled {
			failure = ErrConflict("MFA is already enabled")
			return nil
		}
		if !u.MFAPending.Valid {
			failure = ErrBadRequest("Start enrolment first")
			return nil
		}
		secret, derr := s.Crypto.DecryptString(tid, mfaSecretLabel, u.MFAPending.String)
		if derr != nil {
			return derr
		}
		step, ok := VerifyTOTP(secret, req.Code, time.Now(), 0)
		if !ok {
			failure = ErrValidation(map[string]string{"code": "is incorrect"})
			return nil
		}
		if _, e := db.ExecContext(c, `UPDATE users SET mfa_enabled=true, mfa_secret_enc=mfa_pending_secret_enc, mfa_pending_secret_enc=NULL, mfa_last_step=$3, mfa_enrolled_at=now(), updated_at=now() WHERE tenant_id=$1 AND id=$2`, tid, uid, step); e != nil {
			return e
		}
		codes = newRecoveryCodes(recoveryCodeCnt)
		if _, e := db.ExecContext(c, `DELETE FROM mfa_recovery_codes WHERE tenant_id=$1 AND user_id=$2`, tid, uid); e != nil {
			return e
		}
		for _, code := range codes {
			if _, e := db.ExecContext(c, `INSERT INTO mfa_recovery_codes (tenant_id, user_id, code_hash) VALUES ($1,$2,$3)`, tid, uid, recoveryHash(code)); e != nil {
				return e
			}
		}
		if viaToken {
			o, e := establishSession(c, db, ref, u, true, st.IP, st.UserAgent, req.TokenDelivery == "body")
			if e != nil {
				return e
			}
			out = o
		} else if p := PrincipalFrom(ctx); p != nil {
			if _, e := db.ExecContext(c, `UPDATE sessions SET mfa_verified=true WHERE tenant_id=$1 AND id=$2`, tid, p.SessionID); e != nil {
				return e
			}
		}
		post = append(post, AuditEvent{TenantID: tid, Action: "auth.mfa.enrolled", ActorType: ActorUser, ActorID: uid, ActorLabel: u.Email, ObjectType: "user", ObjectID: uid.String(), Sensitive: true})
		return nil
	})
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if failure != nil {
		return Fail(ctx, failure)
	}
	for _, ev := range post {
		_ = Audit.Record(ctx, ev)
	}
	InvalidateUser(uid)
	_ = Limiter().Reset(ctx, "mfa:user:"+uid.String())
	if out != nil {
		access, refresh := out.AccessToken, out.RefreshToken
		body := req.TokenDelivery == "body"
		resp := map[string]any{"user": out.User, "permissions": out.Permissions, "tenant": out.Tenant, "csrf_token": out.CSRFToken, "recovery_codes": codes, "expires_in": out.ExpiresIn}
		if body {
			resp["access_token"], resp["refresh_token"] = access, refresh
		}
		r := JSON(ctx, 200, resp)
		if !body {
			setAuthCookies(r, access, refresh, out.CSRFToken)
		}
		return r
	}
	return Raw(ctx, 200, map[string]any{"status": "mfa_enabled", "recovery_codes": codes})
}

// ResetUserMFA clears a user's MFA (admin action) and revokes their sessions. db: tenant tx.
func ResetUserMFA(ctx context.Context, db DBTX, tenant, user uuid.UUID) error {
	if _, err := db.ExecContext(ctx, `UPDATE users SET mfa_enabled=false, mfa_secret_enc=NULL, mfa_pending_secret_enc=NULL, mfa_last_step=0, mfa_enrolled_at=NULL, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, user); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM mfa_recovery_codes WHERE tenant_id=$1 AND user_id=$2`, tenant, user); err != nil {
		return err
	}
	return revokeUserSessions(ctx, db, tenant, user, uuid.Nil, "mfa_reset")
}
