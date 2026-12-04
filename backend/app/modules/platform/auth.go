package platform

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// Cookie names of the platform realm (distinct from the tenant realm).
const (
	cookieAccess  = "cray_pat"
	cookieRefresh = "cray_prt"
	cookieCSRF    = "cray_pcsrf"
	authPath      = "/api/v1/platform/auth"

	mfaLabel = "platform.mfa_secret"
)

// cryptoID is the fixed key-derivation scope of the platform realm.
var cryptoID = uuid.MustParse("00000000-0000-0000-0000-00000000f001")

type adminRow struct {
	ID         uuid.UUID
	Email      string
	Name       string
	Hash       sql.NullString
	Status     string
	Failed     int
	Locked     sql.NullTime
	MFAEnabled bool
	MFASecret  sql.NullString
	MFAPending sql.NullString
	MFAStep    int64
}

const adminCols = `id, email, name, password_hash, status, failed_attempts, locked_until, mfa_enabled, mfa_secret_enc, mfa_pending_secret_enc, mfa_last_step`

func scanAdmin(row interface{ Scan(...any) error }) (adminRow, error) {
	var a adminRow
	err := row.Scan(&a.ID, &a.Email, &a.Name, &a.Hash, &a.Status, &a.Failed, &a.Locked, &a.MFAEnabled, &a.MFASecret, &a.MFAPending, &a.MFAStep)
	return a, err
}

func (a adminRow) locked(now time.Time) bool { return a.Locked.Valid && a.Locked.Time.After(now) }

func pTx(ctx context.Context, fn func(ctx context.Context, db core.DBTX) error) error {
	return core.WithTx(ctx, core.TxOptions{Realm: core.RealmPlatform}, fn)
}

type loginReq struct {
	Email         string `json:"email" validate:"required,email,max=254"`
	Password      string `json:"password" validate:"required,min=1,max=256"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

func genericLogin() *core.AppError { return core.ErrUnauthenticated("Invalid email or password") }

func regClaims(sub string) core.Claims {
	return core.Claims{RegisteredClaims: core.RegisteredClaims(sub, core.AudPlatform)}
}

// Login handles POST /platform/auth/login. A session is only ever issued after MFA.
func Login(ctx contractshttp.Context) contractshttp.Response {
	var req loginReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := core.OriginGuard(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	st := core.State(ctx)
	s := core.Svc()
	if err := core.CheckRate(ctx, "plat-login:ip:"+st.IP, 10, time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	email := core.NormalizeEmail(req.Email)
	if err := core.CheckRate(ctx, "plat-login:acct:"+core.SHA256Hex(email)[:24], 8, 15*time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	var out map[string]any
	var failure error
	var ev *pevent
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		a, qerr := scanAdmin(db.QueryRowContext(c, `SELECT `+adminCols+` FROM platform_admins WHERE lower(email)=$1`, email))
		if errors.Is(qerr, sql.ErrNoRows) || (qerr == nil && (!a.Hash.Valid || a.Status != "active")) {
			s.Hasher.DummyVerify(req.Password)
			ev = &pevent{Action: "platform.login", Result: core.ResultFailure, ActorLabel: email, Meta: map[string]any{"reason": "unknown_or_inactive"}}
			failure = genericLogin()
			return nil
		}
		if qerr != nil {
			return qerr
		}
		if a.locked(time.Now()) {
			s.Hasher.DummyVerify(req.Password)
			ev = &pevent{Action: "platform.login", Result: core.ResultDenied, ActorID: a.ID, ActorLabel: a.Email, Meta: map[string]any{"reason": "locked"}}
			failure = genericLogin()
			return nil
		}
		ok, rehash := s.Hasher.Verify(req.Password, a.Hash.String)
		if !ok {
			if err := failAttempt(c, db, a.ID); err != nil {
				return err
			}
			ev = &pevent{Action: "platform.login", Result: core.ResultFailure, ActorID: a.ID, ActorLabel: a.Email, Meta: map[string]any{"reason": "bad_password"}}
			failure = genericLogin()
			return nil
		}
		if rehash {
			if h, e := s.Hasher.Hash(req.Password); e == nil {
				_, _ = db.ExecContext(c, `UPDATE platform_admins SET password_hash=$2 WHERE id=$1`, a.ID, h)
			}
		}
		typ, key := core.TypPlatMFA, "mfa_required"
		if !a.MFAEnabled {
			typ, key = core.TypPlatEnrol, "mfa_enrol_required"
		}
		cl := regClaims(a.ID.String())
		cl.Typ = typ
		tok, e := core.SignClaims(cl, s.Cfg.MFATokenTTL)
		if e != nil {
			return e
		}
		out = map[string]any{key: true, "mfa_token": tok}
		return nil
	})
	if ev != nil {
		recordStandalone(ctx, *ev)
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if failure != nil {
		return core.Fail(ctx, failure)
	}
	return core.Raw(ctx, 200, out)
}

func failAttempt(ctx context.Context, db core.DBTX, id uuid.UUID) error {
	_, err := db.ExecContext(ctx, `UPDATE platform_admins SET failed_attempts = failed_attempts + 1,
		locked_until = CASE WHEN failed_attempts + 1 >= 5 THEN now() + make_interval(mins => LEAST(60, (1 << LEAST(GREATEST(failed_attempts + 1 - 5, 0), 6)))) ELSE locked_until END
		WHERE id=$1`, id)
	return err
}

func adminFromStepToken(token, typ string) (uuid.UUID, string, error) {
	c, err := core.ParseClaims(token, typ, core.AudPlatform)
	if err != nil {
		return uuid.Nil, "", core.ErrUnauthenticated("Invalid or expired token")
	}
	id, err := uuid.Parse(c.Subject)
	if err != nil {
		return uuid.Nil, "", core.ErrUnauthenticated("Invalid or expired token")
	}
	return id, c.ID, nil
}

type sessionOut struct {
	Admin        map[string]any `json:"admin"`
	CSRFToken    string         `json:"csrf_token,omitempty"`
	AccessToken  string         `json:"access_token,omitempty"`
	RefreshToken string         `json:"refresh_token,omitempty"`
	ExpiresIn    int            `json:"expires_in"`
}

// newSession creates a platform session row and tokens (MFA already verified).
func newSession(ctx context.Context, db core.DBTX, a adminRow, ip, ua string) (*sessionOut, error) {
	s := core.Svc()
	sid := core.NewID()
	refresh, rhash := core.NewOpaqueToken(uuid.Nil, sid)
	now := time.Now()
	if _, err := db.ExecContext(ctx, `INSERT INTO platform_sessions (id, admin_id, refresh_hash, refresh_expires_at, absolute_expires_at, mfa_verified, ip, user_agent) VALUES ($1,$2,$3,$4,$5,true,$6,$7)`,
		sid, a.ID, rhash, now.Add(s.Cfg.RefreshTTL), now.Add(core.SessionAbsoluteTTL), ip, core.Truncate(ua, 256)); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE platform_admins SET failed_attempts=0, locked_until=NULL, last_login_at=now() WHERE id=$1`, a.ID); err != nil {
		return nil, err
	}
	cl := regClaims(a.ID.String())
	cl.Typ, cl.SID, cl.Realm = core.TypPlatAcc, sid.String(), core.RealmPlatform
	access, err := core.SignClaims(cl, s.Cfg.AccessTTL)
	if err != nil {
		return nil, err
	}
	return &sessionOut{Admin: map[string]any{"id": a.ID, "email": a.Email, "name": a.Name, "mfa_enabled": true}, CSRFToken: core.NewCSRFToken(sid.String()),
		AccessToken: access, RefreshToken: refresh, ExpiresIn: int(s.Cfg.AccessTTL.Seconds())}, nil
}

func sessionReply(ctx contractshttp.Context, out *sessionOut, body bool, extra map[string]any) *core.Reply {
	access, refresh := out.AccessToken, out.RefreshToken
	payload := map[string]any{"admin": out.Admin, "csrf_token": out.CSRFToken, "expires_in": out.ExpiresIn}
	for k, v := range extra {
		payload[k] = v
	}
	if body {
		payload["access_token"], payload["refresh_token"] = access, refresh
	}
	r := core.JSON(ctx, 200, payload)
	if !body {
		cfg := core.Svc().Cfg
		r.SetCookies(
			core.Cookie(cookieAccess, access, int(cfg.AccessTTL.Seconds()), "/", true),
			core.Cookie(cookieRefresh, refresh, int(cfg.RefreshTTL.Seconds()), authPath, true),
			core.Cookie(cookieCSRF, out.CSRFToken, int(cfg.RefreshTTL.Seconds()), "/", false),
		)
	}
	return r
}

type verifyReq struct {
	MFAToken      string `json:"mfa_token" validate:"required,max=2048"`
	Code          string `json:"code" validate:"omitempty,max=16"`
	RecoveryCode  string `json:"recovery_code" validate:"omitempty,max=32"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

// MFAVerify handles POST /platform/auth/mfa/verify.
func MFAVerify(ctx contractshttp.Context) contractshttp.Response {
	var req verifyReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := core.OriginGuard(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	if (req.Code == "") == (req.RecoveryCode == "") {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"code": "provide either code or recovery_code"}))
	}
	st := core.State(ctx)
	if err := core.CheckRate(ctx, "plat-mfa:ip:"+st.IP, 20, time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	id, jti, err := adminFromStepToken(req.MFAToken, core.TypPlatMFA)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if err := core.CheckRate(ctx, "plat-mfa:jti:"+jti, 5, 10*time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	if err := core.CheckRate(ctx, "plat-mfa:admin:"+id.String(), 8, 5*time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	s := core.Svc()
	var out *sessionOut
	var failure error
	var ev *pevent
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		a, qerr := scanAdmin(db.QueryRowContext(c, `SELECT `+adminCols+` FROM platform_admins WHERE id=$1 FOR UPDATE`, id))
		if qerr != nil || a.Status != "active" || a.locked(time.Now()) || !a.MFAEnabled || !a.MFASecret.Valid {
			failure = core.ErrUnauthenticated("Invalid or expired token")
			return nil
		}
		ok := false
		if req.Code != "" {
			if secret, e := s.Crypto.DecryptString(cryptoID, mfaLabel, a.MFASecret.String); e == nil {
				if step, vok := core.VerifyTOTP(secret, req.Code, time.Now(), a.MFAStep); vok {
					ok = true
					if _, e := db.ExecContext(c, `UPDATE platform_admins SET mfa_last_step=$2 WHERE id=$1`, id, step); e != nil {
						return e
					}
				}
			}
		} else {
			res, e := db.ExecContext(c, `UPDATE platform_recovery_codes SET used_at=now() WHERE admin_id=$1 AND code_hash=$2 AND used_at IS NULL`, id, core.RecoveryCodeHash(req.RecoveryCode))
			if e != nil {
				return e
			}
			n, _ := res.RowsAffected()
			ok = n == 1
		}
		if !ok {
			if e := failAttempt(c, db, id); e != nil {
				return e
			}
			ev = &pevent{Action: "platform.mfa.verify", Result: core.ResultFailure, ActorID: id, ActorLabel: a.Email}
			failure = core.ErrUnauthenticated("Invalid verification code")
			return nil
		}
		o, e := newSession(c, db, a, st.IP, st.UserAgent)
		if e != nil {
			return e
		}
		out = o
		return record(c, db, pevent{Action: "platform.login", ActorID: id, ActorLabel: a.Email, Meta: map[string]any{"mfa": true}})
	})
	if ev != nil {
		recordStandalone(ctx, *ev)
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if failure != nil {
		return core.Fail(ctx, failure)
	}
	return sessionReply(ctx, out, req.TokenDelivery == "body", nil)
}

type enrolReq struct {
	MFAToken string `json:"mfa_token" validate:"omitempty,max=2048"`
}

type confirmReq struct {
	MFAToken      string `json:"mfa_token" validate:"omitempty,max=2048"`
	Code          string `json:"code" validate:"required,max=16"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

func enrolSubject(ctx contractshttp.Context, token string) (uuid.UUID, bool, string, error) {
	if p := core.PlatformFrom(ctx); p != nil {
		return p.AdminID, false, "", nil
	}
	if token == "" {
		return uuid.Nil, false, "", core.ErrUnauthenticated("")
	}
	id, jti, err := adminFromStepToken(token, core.TypPlatEnrol)
	return id, true, jti, err
}

// MFAEnrol handles POST /platform/auth/mfa/enroll.
func MFAEnrol(ctx contractshttp.Context) contractshttp.Response {
	var req enrolReq
	if ctx.Request().Origin().ContentLength != 0 {
		if err := core.Bind(ctx, &req); err != nil {
			return core.Fail(ctx, err)
		}
	}
	id, viaToken, jti, err := enrolSubject(ctx, req.MFAToken)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if viaToken {
		if err := core.OriginGuard(ctx); err != nil {
			return core.Fail(ctx, err)
		}
		if err := core.CheckRate(ctx, "plat-mfa:jti:"+jti, 10, 10*time.Minute); err != nil {
			return core.Fail(ctx, err)
		}
	}
	secret := core.NewTOTPSecret()
	enc, err := core.Svc().Crypto.EncryptString(cryptoID, mfaLabel, secret)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var email string
	var already bool
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		if e := db.QueryRowContext(c, `SELECT email, mfa_enabled FROM platform_admins WHERE id=$1 AND status='active'`, id).Scan(&email, &already); e != nil {
			return e
		}
		if already {
			return nil
		}
		_, e := db.ExecContext(c, `UPDATE platform_admins SET mfa_pending_secret_enc=$2 WHERE id=$1`, id, enc)
		return e
	})
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrUnauthenticated(""))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if already {
		return core.Fail(ctx, core.ErrConflict("MFA is already enabled"))
	}
	return core.Raw(ctx, 200, map[string]any{"secret": secret, "otpauth_uri": core.TOTPURI("Happy People Platform", email, secret), "issuer": "Happy People Platform", "account": email})
}

// MFAConfirm handles POST /platform/auth/mfa/confirm: enables MFA and returns recovery codes once.
func MFAConfirm(ctx contractshttp.Context) contractshttp.Response {
	var req confirmReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	id, viaToken, jti, err := enrolSubject(ctx, req.MFAToken)
	if err != nil {
		return core.Fail(ctx, err)
	}
	st := core.State(ctx)
	if viaToken {
		if err := core.OriginGuard(ctx); err != nil {
			return core.Fail(ctx, err)
		}
		if err := core.CheckRate(ctx, "plat-mfa:jti:"+jti, 10, 10*time.Minute); err != nil {
			return core.Fail(ctx, err)
		}
	}
	if err := core.CheckRate(ctx, "plat-mfa:admin:"+id.String(), 8, 5*time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	s := core.Svc()
	var out *sessionOut
	var failure error
	var codes []string
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		a, qerr := scanAdmin(db.QueryRowContext(c, `SELECT `+adminCols+` FROM platform_admins WHERE id=$1 FOR UPDATE`, id))
		if qerr != nil || a.Status != "active" {
			failure = core.ErrUnauthenticated("")
			return nil
		}
		if a.MFAEnabled {
			failure = core.ErrConflict("MFA is already enabled")
			return nil
		}
		if !a.MFAPending.Valid {
			failure = core.ErrBadRequest("Start enrolment first")
			return nil
		}
		secret, e := s.Crypto.DecryptString(cryptoID, mfaLabel, a.MFAPending.String)
		if e != nil {
			return e
		}
		step, ok := core.VerifyTOTP(secret, req.Code, time.Now(), 0)
		if !ok {
			failure = core.ErrValidation(map[string]string{"code": "is incorrect"})
			return nil
		}
		if _, e := db.ExecContext(c, `UPDATE platform_admins SET mfa_enabled=true, mfa_secret_enc=mfa_pending_secret_enc, mfa_pending_secret_enc=NULL, mfa_last_step=$2, updated_at=now() WHERE id=$1`, id, step); e != nil {
			return e
		}
		codes = core.NewRecoveryCodes(10)
		if _, e := db.ExecContext(c, `DELETE FROM platform_recovery_codes WHERE admin_id=$1`, id); e != nil {
			return e
		}
		for _, code := range codes {
			if _, e := db.ExecContext(c, `INSERT INTO platform_recovery_codes (admin_id, code_hash) VALUES ($1,$2)`, id, core.RecoveryCodeHash(code)); e != nil {
				return e
			}
		}
		if viaToken {
			o, e := newSession(c, db, a, st.IP, st.UserAgent)
			if e != nil {
				return e
			}
			out = o
		} else if p := core.PlatformFrom(ctx); p != nil {
			if _, e := db.ExecContext(c, `UPDATE platform_sessions SET mfa_verified=true WHERE id=$1`, p.SessionID); e != nil {
				return e
			}
		}
		return record(c, db, pevent{Action: "platform.mfa.enrolled", ActorID: id, ActorLabel: a.Email})
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if failure != nil {
		return core.Fail(ctx, failure)
	}
	if out != nil {
		return sessionReply(ctx, out, req.TokenDelivery == "body", map[string]any{"recovery_codes": codes})
	}
	return core.Raw(ctx, 200, map[string]any{"status": "mfa_enabled", "recovery_codes": codes})
}

type refreshReq struct {
	RefreshToken  string `json:"refresh_token" validate:"omitempty,max=256"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

func readRefresh(ctx contractshttp.Context) (tok string, fromCookie bool, delivery string, err error) {
	var req refreshReq
	r := ctx.Request().Origin()
	if r.ContentLength != 0 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if err = core.Bind(ctx, &req); err != nil {
			return "", false, "", err
		}
	}
	if req.RefreshToken != "" {
		return req.RefreshToken, false, req.TokenDelivery, nil
	}
	if c, e := r.Cookie(cookieRefresh); e == nil && c.Value != "" {
		return c.Value, true, req.TokenDelivery, nil
	}
	return "", false, "", core.ErrUnauthenticated("")
}

// Refresh handles POST /platform/auth/refresh with rotation and reuse detection.
func Refresh(ctx contractshttp.Context) contractshttp.Response {
	st := core.State(ctx)
	if err := core.CheckRate(ctx, "plat-refresh:ip:"+st.IP, 30, time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	tok, fromCookie, delivery, err := readRefresh(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_, sid, secret, perr := core.ParseOpaqueToken(tok)
	if perr != nil {
		return core.Fail(ctx, core.ErrUnauthenticated(""))
	}
	if fromCookie {
		if err := core.CSRFCheck(ctx, sid.String(), cookieCSRF); err != nil {
			return core.Fail(ctx, err)
		}
	}
	s := core.Svc()
	var out *sessionOut
	var bad, reused bool
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		var aid uuid.UUID
		var cur, prev sql.NullString
		var refExp sql.NullTime
		var absExp time.Time
		var revoked sql.NullTime
		qerr := db.QueryRowContext(c, `SELECT admin_id, refresh_hash, prev_refresh_hash, refresh_expires_at, absolute_expires_at, revoked_at FROM platform_sessions WHERE id=$1 FOR UPDATE`, sid).Scan(&aid, &cur, &prev, &refExp, &absExp, &revoked)
		if qerr != nil {
			bad = true
			return nil
		}
		now := time.Now()
		if revoked.Valid || !cur.Valid || !now.Before(absExp) {
			bad = true
			return nil
		}
		h := core.OpaqueTokenHash(secret)
		switch {
		case core.ConstantTimeEqual(h, cur.String):
			if !refExp.Valid || !now.Before(refExp.Time) {
				bad = true
				return nil
			}
		case prev.Valid && core.ConstantTimeEqual(h, prev.String):
			reused = true
			if _, e := db.ExecContext(c, `UPDATE platform_sessions SET revoked_at=now(), revoke_reason='refresh_reuse' WHERE id=$1`, sid); e != nil {
				return e
			}
			return record(c, db, pevent{Action: "platform.refresh.reuse_detected", Result: core.ResultDenied, ActorID: aid})
		default:
			bad = true
			return nil
		}
		a, e := scanAdmin(db.QueryRowContext(c, `SELECT `+adminCols+` FROM platform_admins WHERE id=$1`, aid))
		if e != nil || a.Status != "active" || a.locked(now) {
			bad = true
			return nil
		}
		newTok, newHash := core.NewOpaqueToken(uuid.Nil, sid)
		exp := now.Add(s.Cfg.RefreshTTL)
		if exp.After(absExp) {
			exp = absExp
		}
		if _, e := db.ExecContext(c, `UPDATE platform_sessions SET prev_refresh_hash=refresh_hash, refresh_hash=$2, refresh_expires_at=$3, last_used_at=now() WHERE id=$1`, sid, newHash, exp); e != nil {
			return e
		}
		cl := regClaims(aid.String())
		cl.Typ, cl.SID, cl.Realm = core.TypPlatAcc, sid.String(), core.RealmPlatform
		access, e := core.SignClaims(cl, s.Cfg.AccessTTL)
		if e != nil {
			return e
		}
		out = &sessionOut{Admin: map[string]any{"id": a.ID, "email": a.Email, "name": a.Name, "mfa_enabled": true}, CSRFToken: core.NewCSRFToken(sid.String()),
			AccessToken: access, RefreshToken: newTok, ExpiresIn: int(s.Cfg.AccessTTL.Seconds())}
		return nil
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if bad || reused || out == nil {
		return core.Fail(ctx, core.ErrUnauthenticated("Session expired"))
	}
	return sessionReply(ctx, out, delivery == "body" || !fromCookie, nil)
}

// Logout handles POST /platform/auth/logout.
func Logout(ctx contractshttp.Context) contractshttp.Response {
	if err := core.OriginGuard(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	var sid uuid.UUID
	if tok, _, _, err := readRefresh(ctx); err == nil {
		if _, id, _, perr := core.ParseOpaqueToken(tok); perr == nil {
			sid = id
		}
	}
	if sid == uuid.Nil {
		if at, _ := core.AccessToken(ctx.Request().Origin(), cookieAccess); at != "" {
			if c, err := core.ParseClaims(at, core.TypPlatAcc, core.AudPlatform); err == nil {
				sid, _ = uuid.Parse(c.SID)
			}
		}
	}
	if sid != uuid.Nil {
		_ = pTx(ctx, func(c context.Context, db core.DBTX) error {
			_, e := db.ExecContext(c, `UPDATE platform_sessions SET revoked_at=now(), revoke_reason='logout' WHERE id=$1 AND revoked_at IS NULL`, sid)
			return e
		})
	}
	cfg := core.Svc().Cfg
	_ = cfg
	return core.NoContent(ctx).SetCookies(
		core.Cookie(cookieAccess, "", -1, "/", true),
		core.Cookie(cookieRefresh, "", -1, authPath, true),
		core.Cookie(cookieCSRF, "", -1, "/", false),
	)
}

// Me handles GET /platform/auth/me.
func Me(ctx contractshttp.Context) contractshttp.Response {
	p := core.PlatformFrom(ctx)
	return core.Raw(ctx, 200, map[string]any{"admin": map[string]any{"id": p.AdminID, "email": p.Email, "name": p.Name, "mfa_verified": p.MFAVerified}})
}

type resetReq struct {
	Token    string `json:"token" validate:"required,max=256"`
	Password string `json:"password" validate:"required,max=256"`
}

// PasswordReset handles POST /platform/auth/password/reset (completes an admin invite).
func PasswordReset(ctx contractshttp.Context) contractshttp.Response {
	var req resetReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := core.OriginGuard(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	st := core.State(ctx)
	if err := core.CheckRate(ctx, "plat-reset:ip:"+st.IP, 10, time.Hour); err != nil {
		return core.Fail(ctx, err)
	}
	bad := core.ErrBadRequest("This link is invalid or has expired")
	_, tokID, secret, err := core.ParseOpaqueToken(req.Token)
	if err != nil {
		return core.Fail(ctx, bad)
	}
	var result error
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		var aid uuid.UUID
		var hash string
		var exp time.Time
		var used sql.NullTime
		if e := db.QueryRowContext(c, `SELECT admin_id, token_hash, expires_at, used_at FROM platform_tokens WHERE id=$1 FOR UPDATE`, tokID).Scan(&aid, &hash, &exp, &used); e != nil {
			result = bad
			return nil
		}
		if used.Valid || time.Now().After(exp) || !core.ConstantTimeEqual(hash, core.OpaqueTokenHash(secret)) {
			result = bad
			return nil
		}
		var email string
		if e := db.QueryRowContext(c, `SELECT email FROM platform_admins WHERE id=$1`, aid).Scan(&email); e != nil {
			result = bad
			return nil
		}
		if perr := core.ValidatePasswordPolicy(req.Password, email); perr != nil {
			result = core.ErrValidation(map[string]string{"password": perr.Error()})
			return nil
		}
		h, e := core.Svc().Hasher.Hash(req.Password)
		if e != nil {
			return e
		}
		if _, e := db.ExecContext(c, `UPDATE platform_tokens SET used_at=now() WHERE id=$1`, tokID); e != nil {
			return e
		}
		if _, e := db.ExecContext(c, `UPDATE platform_admins SET password_hash=$2, status=CASE WHEN status='invited' THEN 'active' ELSE status END, failed_attempts=0, locked_until=NULL, updated_at=now() WHERE id=$1`, aid, h); e != nil {
			return e
		}
		if _, e := db.ExecContext(c, `UPDATE platform_sessions SET revoked_at=now(), revoke_reason='password_reset' WHERE admin_id=$1 AND revoked_at IS NULL`, aid); e != nil {
			return e
		}
		return record(c, db, pevent{Action: "platform.password.set", ActorID: aid, ActorLabel: email, ObjectType: "platform_admin", ObjectID: aid.String()})
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if result != nil {
		return core.Fail(ctx, result)
	}
	return core.Raw(ctx, 200, map[string]any{"status": "password_updated"})
}

// sendAdminInvite stores a token and emails the link.
func sendAdminInvite(ctx context.Context, db core.DBTX, adminID uuid.UUID, email, name string) error {
	id := core.NewID()
	tok, hash := core.NewOpaqueToken(uuid.Nil, id)
	if _, err := db.ExecContext(ctx, `INSERT INTO platform_tokens (id, admin_id, purpose, token_hash, expires_at) VALUES ($1,$2,'invite',$3,$4)`, id, adminID, hash, time.Now().Add(72*time.Hour)); err != nil {
		return err
	}
	link := strings.TrimRight(core.Svc().Cfg.WebURL, "/") + "/platform/set-password?token=" + url.QueryEscape(tok)
	return core.Mail().Send(ctx, core.Message{To: email, Subject: "Your Happy People platform account",
		Body: "Hello " + name + ",\n\nYou have been added as a platform administrator. Set your password (valid 72 hours, single use):\n" + link + "\n"})
}

// ---------- middleware ----------

type requireMW struct{}

func (requireMW) Signature() string { return "platform:require-admin" }

func (requireMW) Handle(ctx contractshttp.Context) {
	r := ctx.Request().Origin()
	tok, fromCookie := core.AccessToken(r, cookieAccess)
	if tok == "" {
		core.Abort(ctx, core.ErrUnauthenticated(""))
		return
	}
	c, err := core.ParseClaims(tok, core.TypPlatAcc, core.AudPlatform)
	if err != nil {
		core.Abort(ctx, core.ErrUnauthenticated(""))
		return
	}
	aid, e1 := uuid.Parse(c.Subject)
	sid, e2 := uuid.Parse(c.SID)
	if e1 != nil || e2 != nil {
		core.Abort(ctx, core.ErrUnauthenticated(""))
		return
	}
	var p core.PlatformPrincipal
	var status string
	var locked, revoked sql.NullTime
	var absExp time.Time
	var mfa bool
	err = pTx(ctx, func(cx context.Context, db core.DBTX) error {
		return db.QueryRowContext(cx, `SELECT a.status, a.email, a.name, a.locked_until, s.revoked_at, s.absolute_expires_at, s.mfa_verified
			FROM platform_sessions s JOIN platform_admins a ON a.id = s.admin_id WHERE s.id=$1 AND s.admin_id=$2`, sid, aid).Scan(&status, &p.Email, &p.Name, &locked, &revoked, &absExp, &mfa)
	})
	if err != nil || status != "active" || revoked.Valid || !time.Now().Before(absExp) || (locked.Valid && locked.Time.After(time.Now())) {
		core.Abort(ctx, core.ErrUnauthenticated(""))
		return
	}
	p.AdminID, p.SessionID, p.MFAVerified = aid, sid, mfa
	if fromCookie && core.IsUnsafeMethod(r.Method) {
		if err := core.CSRFCheck(ctx, sid.String(), cookieCSRF); err != nil {
			core.Abort(ctx, err)
			return
		}
	}
	// Only the MFA endpoints may run on a session that has not completed MFA (it cannot exist: sessions are born verified).
	if !p.MFAVerified {
		core.Abort(ctx, core.ErrForbidden("Multi-factor authentication is required"))
		return
	}
	if err := core.BindPlatform(ctx, &p); err != nil {
		core.Abort(ctx, core.ErrUnauthenticated(""))
		return
	}
	ctx.Request().Next()
}

// RequirePlatform authenticates a platform super admin (MFA-verified session only).
func RequirePlatform() contractshttp.Middleware { return requireMW{} }

// optionalMW authenticates when a token is present (MFA enrolment may use a step token instead).
type optionalMW struct{}

func (optionalMW) Signature() string { return "platform:optional-admin" }
func (optionalMW) Handle(ctx contractshttp.Context) {
	tok, _ := core.AccessToken(ctx.Request().Origin(), cookieAccess)
	if tok == "" {
		ctx.Request().Next()
		return
	}
	requireMW{}.Handle(ctx)
}
