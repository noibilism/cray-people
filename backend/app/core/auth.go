package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

// Cookie names.
const (
	CookieAccess  = "cray_at"
	CookieRefresh = "cray_rt"
	CookieCSRF    = "cray_csrf"
)

const (
	lockThreshold   = 5
	sessionAbsolute = 30 * 24 * time.Hour
	recoveryCodeCnt = 10
)

// errGenericLogin is returned for every login failure so accounts cannot be enumerated.
func errGenericLogin() *AppError { return ErrUnauthenticated("Invalid email or password") }

// ---------- DTOs ----------

type loginReq struct {
	Email         string `json:"email" validate:"required,email,max=254"`
	Password      string `json:"password" validate:"required,min=1,max=256"`
	Tenant        string `json:"tenant" validate:"omitempty,max=40"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

// SessionInfo is the JSON describing an authenticated session.
type sessionOut struct {
	User         any      `json:"user"`
	Permissions  []string `json:"permissions"`
	Tenant       any      `json:"tenant"`
	CSRFToken    string   `json:"csrf_token,omitempty"`
	AccessToken  string   `json:"access_token,omitempty"`
	RefreshToken string   `json:"refresh_token,omitempty"`
	ExpiresIn    int      `json:"expires_in,omitempty"`
}

type userAuth struct {
	ID          uuid.UUID
	Email       string
	Name        string
	Hash        sql.NullString
	Status      string
	AdminLocked bool
	LockedUntil sql.NullTime
	Failed      int
	MFAEnabled  bool
	MFASecret   sql.NullString
	MFAPending  sql.NullString
	MFAStep     int64
	EntityID    uuid.NullUUID
	MustChange  bool
}

const userAuthCols = `id, email, name, password_hash, status, admin_locked, locked_until, failed_attempts, mfa_enabled, mfa_secret_enc, mfa_pending_secret_enc, mfa_last_step, entity_id, must_change_password`

// employmentEnded reports whether the user's linked employee has left (SEC2-001); such a login is treated as inactive.
func employmentEnded(ctx context.Context, db DBTX, tenant, user uuid.UUID) (bool, error) {
	var ended bool
	err := db.QueryRowContext(ctx, `SELECT `+employmentEndedSQL+` FROM users u WHERE u.tenant_id=$1 AND u.id=$2`, tenant, user).Scan(&ended)
	return ended, err
}

func scanUserAuth(row interface{ Scan(...any) error }) (userAuth, error) {
	var u userAuth
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Hash, &u.Status, &u.AdminLocked, &u.LockedUntil, &u.Failed, &u.MFAEnabled, &u.MFASecret, &u.MFAPending, &u.MFAStep, &u.EntityID, &u.MustChange)
	return u, err
}

func (u userAuth) locked(now time.Time) bool {
	return u.AdminLocked || (u.LockedUntil.Valid && u.LockedUntil.Time.After(now))
}

// ---------- tenant resolution for unauthenticated calls ----------

func resolveLoginTenant(ctx contractshttp.Context, bodySlug string) (TenantRef, error) {
	hint := RequestedTenantSlug(ctx.Request().Origin())
	slug := strings.ToLower(strings.TrimSpace(bodySlug))
	if slug != "" && hint != "" && slug != hint {
		return TenantRef{}, ErrUnauthenticated("") // host and body disagree: reveal nothing
	}
	if slug == "" {
		slug = hint
	}
	if slug == "" {
		return TenantRef{}, ErrValidation(map[string]string{"tenant": "is required"})
	}
	return TenantBySlug(ctx, slug)
}

func emailKey(prefix string, t TenantRef, email string) string {
	return prefix + ":" + t.ID.String() + ":" + SHA256Hex(normEmail(email))[:24]
}

// ---------- LOGIN ----------

const (
	defaultLoginAttempts = 10
	defaultLoginWindow   = 15 * time.Minute
)

// loginAcctLimit is the per-account login budget. Production-like environments always use the secure default;
// elsewhere LOGIN_ATTEMPTS_PER_ACCOUNT may raise it (never below the default).
func loginAcctLimit(c *Config) int {
	if c == nil || c.IsProd() || c.LoginAttemptsPerAccount < defaultLoginAttempts {
		return defaultLoginAttempts
	}
	return c.LoginAttemptsPerAccount
}

// loginAcctWindow is the per-account login window, with the same production rule as loginAcctLimit.
func loginAcctWindow(c *Config) time.Duration {
	if c == nil || c.IsProd() || c.LoginAccountWindow <= 0 || c.LoginAccountWindow > defaultLoginWindow {
		return defaultLoginWindow
	}
	return c.LoginAccountWindow
}

// Login handles POST /auth/login.
func Login(ctx contractshttp.Context) contractshttp.Response {
	var req loginReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	if err := OriginGuard(ctx); err != nil {
		return Fail(ctx, err)
	}
	st := stateFrom(ctx)
	ip := st.IP
	if err := CheckRate(ctx, "login:ip:"+ip, 20, time.Minute); err != nil {
		return Fail(ctx, err)
	}
	s := Svc()
	email := normEmail(req.Email)
	ref, err := resolveLoginTenant(ctx, req.Tenant)
	if err != nil {
		var ae *AppError
		if errors.As(err, &ae) && ae.Code == CodeValidation {
			return Fail(ctx, err)
		}
		s.Hasher.DummyVerify(req.Password)
		return Fail(ctx, errGenericLogin())
	}
	if err := CheckRate(ctx, emailKey("login:acct", ref, email), loginAcctLimit(s.Cfg), loginAcctWindow(s.Cfg)); err != nil {
		return Fail(ctx, err)
	}
	if ref.Status != "active" {
		s.Hasher.DummyVerify(req.Password)
		if ref.Status == "suspended" || ref.Status == "pending_deletion" {
			return Fail(ctx, ErrForbidden("This workspace is not available. Contact your administrator."))
		}
		return Fail(ctx, errGenericLogin())
	}

	// Phase 1: look the user up and run the argon2id check (about 30 ms of CPU, 19 MiB of memory, and it may queue
	// behind other hashes) WITHOUT holding a database connection: with the check inside the transaction every login in
	// flight pinned a pooled connection for its whole hash, and at five logins a second the pool (25) queued ordinary
	// reads behind them. Phase 2 re-reads the row and only trusts the result when the stored hash is unchanged.
	var pre userAuth
	var preErr error
	_ = WithTenantTx(ctx, ref.ID, func(c context.Context, db DBTX) error {
		pre, preErr = scanUserAuth(db.QueryRowContext(c, `SELECT `+userAuthCols+` FROM users WHERE tenant_id=$1 AND lower(email)=$2`, ref.ID, email))
		return nil
	})
	var vOK, vRehash, vDone bool
	var vNewHash string
	switch {
	case errors.Is(preErr, sql.ErrNoRows) || (preErr == nil && (!pre.Hash.Valid || pre.Status != "active")):
		s.Hasher.DummyVerify(req.Password)
	case preErr != nil:
		// surfaced by phase 2
	case pre.locked(time.Now()):
		s.Hasher.DummyVerify(req.Password)
	default:
		vOK, vRehash = s.Hasher.Verify(req.Password, pre.Hash.String)
		vDone = true
		if vOK && vRehash {
			if h, herr := s.Hasher.Hash(req.Password); herr == nil {
				vNewHash = h
			}
		}
	}

	var out *sessionOut
	var mfaStep *mfaStepOut
	var failure error
	var post []AuditEvent // written after the transaction ends: never hold two connections at once
	err = WithTenantTx(ctx, ref.ID, func(c context.Context, db DBTX) error {
		u, qerr := scanUserAuth(db.QueryRowContext(c, `SELECT `+userAuthCols+` FROM users WHERE tenant_id=$1 AND lower(email)=$2`, ref.ID, email))
		now := time.Now()
		if errors.Is(qerr, sql.ErrNoRows) || (qerr == nil && (!u.Hash.Valid || u.Status != "active")) {
			if vDone {
				s.Hasher.DummyVerify(req.Password) // the user changed state during phase 1: keep the timing uniform
			}
			post = append(post, AuditEvent{TenantID: ref.ID, Action: "auth.login", Result: ResultFailure, ActorType: ActorUser, ActorLabel: email, Meta: map[string]any{"reason": "unknown_or_inactive"}})
			failure = errGenericLogin()
			return nil
		}
		if qerr != nil {
			return qerr
		}
		if ended, eerr := employmentEnded(c, db, ref.ID, u.ID); eerr != nil {
			return eerr
		} else if ended {
			post = append(post, AuditEvent{TenantID: ref.ID, Action: "auth.login", Result: ResultDenied, ActorType: ActorUser, ActorID: u.ID, ActorLabel: u.Email, Meta: map[string]any{"reason": "employment_ended"}})
			failure = errGenericLogin()
			return nil
		}
		if u.locked(now) {
			if vDone {
				s.Hasher.DummyVerify(req.Password)
			}
			post = append(post, AuditEvent{TenantID: ref.ID, Action: "auth.login", Result: ResultDenied, ActorType: ActorUser, ActorID: u.ID, ActorLabel: u.Email, Meta: map[string]any{"reason": "locked"}})
			failure = errGenericLogin()
			return nil
		}
		ok, rehash := vOK, vRehash
		if !vDone || preErr != nil || u.Hash.String != pre.Hash.String {
			// phase 1 did not verify this exact stored hash (state changed in between): verify now, the rare slow path
			ok, rehash = s.Hasher.Verify(req.Password, u.Hash.String)
			vNewHash = ""
		}
		if !ok {
			failed, locked, ferr := registerFailure(c, db, ref.ID, u.ID)
			if ferr != nil {
				return ferr
			}
			meta := map[string]any{"reason": "bad_password", "failed_attempts": failed}
			if locked {
				meta["locked"] = true
			}
			post = append(post, AuditEvent{TenantID: ref.ID, Action: "auth.login", Result: ResultFailure, ActorType: ActorUser, ActorID: u.ID, ActorLabel: u.Email, Meta: meta})
			failure = errGenericLogin()
			return nil
		}
		if rehash {
			h := vNewHash
			if h == "" {
				if nh, herr := s.Hasher.Hash(req.Password); herr == nil {
					h = nh
				}
			}
			if h != "" {
				_, _ = db.ExecContext(c, `UPDATE users SET password_hash=$1 WHERE tenant_id=$2 AND id=$3`, h, ref.ID, u.ID)
			}
		}
		_ = Limiter().Reset(c, emailKey("login:acct", ref, email))
		isAdmin, perr := userIsAdmin(c, db, ref.ID, u.ID)
		if perr != nil {
			return perr
		}
		policyAll := tenantRequiresMFA(c, db, ref.ID)
		switch {
		case u.MFAEnabled:
			tok, terr := SignClaims(Claims{Typ: TypMFA, TID: ref.ID.String(), RegisteredClaims: regClaims(u.ID.String(), AudTenant)}, s.Cfg.MFATokenTTL)
			if terr != nil {
				return terr
			}
			mfaStep = &mfaStepOut{MFARequired: true, MFAToken: tok}
		case isAdmin || policyAll:
			tok, terr := SignClaims(Claims{Typ: TypMFAEnrol, TID: ref.ID.String(), RegisteredClaims: regClaims(u.ID.String(), AudTenant)}, s.Cfg.MFATokenTTL)
			if terr != nil {
				return terr
			}
			mfaStep = &mfaStepOut{MFAEnrolRequired: true, MFAToken: tok}
		default:
			o, serr := establishSession(c, db, ref, u, false, ip, st.UserAgent, req.TokenDelivery == "body")
			if serr != nil {
				return serr
			}
			out = o
			post = append(post, AuditEvent{TenantID: ref.ID, Action: "auth.login", ActorType: ActorUser, ActorID: u.ID, ActorLabel: u.Email, Meta: map[string]any{"mfa": false}})
		}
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
	if mfaStep != nil {
		return Raw(ctx, 200, mfaStep)
	}
	return sessionReply(ctx, out, req.TokenDelivery == "body")
}

type mfaStepOut struct {
	MFARequired      bool   `json:"mfa_required,omitempty"`
	MFAEnrolRequired bool   `json:"mfa_enrol_required,omitempty"`
	MFAToken         string `json:"mfa_token"`
}

func regClaims(sub, aud string) (rc registered) {
	rc.Subject = sub
	rc.Audience = []string{aud}
	return rc
}

// registered aliases jwt.RegisteredClaims to keep call sites short.
type registered = jwtRegistered

// registerFailure atomically increments the failure counter and applies exponential lockout.
func registerFailure(ctx context.Context, db DBTX, tenant, user uuid.UUID) (failed int, locked bool, err error) {
	var until sql.NullTime
	err = db.QueryRowContext(ctx, `UPDATE users SET failed_attempts = failed_attempts + 1,
		locked_until = CASE WHEN failed_attempts + 1 >= $3 THEN now() + make_interval(mins => LEAST(60, (1 << LEAST(GREATEST(failed_attempts + 1 - $3, 0), 6)))) ELSE locked_until END,
		updated_at = now()
		WHERE tenant_id=$1 AND id=$2 RETURNING failed_attempts, locked_until`, tenant, user, lockThreshold).Scan(&failed, &until)
	if err != nil {
		return 0, false, err
	}
	locked = until.Valid && until.Time.After(time.Now())
	if locked {
		InvalidateUser(user)
	}
	return failed, locked, nil
}

func userIsAdmin(ctx context.Context, db DBTX, tenant, user uuid.UUID) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM user_roles ur JOIN role_permissions rp ON rp.tenant_id=ur.tenant_id AND rp.role_id=ur.role_id
		JOIN permissions p ON p.key = rp.perm WHERE ur.tenant_id=$1 AND ur.user_id=$2 AND p.admin`, tenant, user).Scan(&n)
	return n > 0, err
}

func tenantRequiresMFA(ctx context.Context, db DBTX, tenant uuid.UUID) bool {
	var pol string
	if err := db.QueryRowContext(ctx, `SELECT coalesce(settings->>'mfa_policy','') FROM tenants WHERE id=$1`, tenant).Scan(&pol); err != nil {
		return false
	}
	return pol == "required"
}

// establishSession creates the session row and returns the response (tokens in cookies or body).
func establishSession(ctx context.Context, db DBTX, ref TenantRef, u userAuth, mfaVerified bool, ip, ua string, body bool) (*sessionOut, error) {
	s := Svc()
	sid := NewID()
	refresh, rhash := newOpaque(ref.ID, sid)
	now := time.Now()
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions (id, tenant_id, user_id, kind, refresh_hash, refresh_expires_at, absolute_expires_at, mfa_verified, ip, user_agent)
		VALUES ($1,$2,$3,'user',$4,$5,$6,$7,$8,$9)`, sid, ref.ID, u.ID, rhash, now.Add(s.Cfg.RefreshTTL), now.Add(sessionAbsolute), mfaVerified, ip, truncate(ua, 256)); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE users SET last_login_at=now(), last_seen_at=now(), failed_attempts=0, locked_until=NULL WHERE tenant_id=$1 AND id=$2`, ref.ID, u.ID); err != nil {
		return nil, err
	}
	access, err := SignClaims(Claims{Typ: TypAccess, TID: ref.ID.String(), SID: sid.String(), Realm: RealmTenant, RegisteredClaims: regClaims(u.ID.String(), AudTenant)}, s.Cfg.AccessTTL)
	if err != nil {
		return nil, err
	}
	out, err := buildSessionOut(ctx, db, ref.ID, u.ID)
	if err != nil {
		return nil, err
	}
	out.CSRFToken = newCSRF(sid.String())
	out.ExpiresIn = int(s.Cfg.AccessTTL.Seconds())
	out.AccessToken, out.RefreshToken = access, refresh // stripped for cookie delivery by sessionReply
	return out, nil
}

func buildSessionOut(ctx context.Context, db DBTX, tenant, user uuid.UUID) (*sessionOut, error) {
	var u struct {
		ID, Email, Name  string
		Entity, Employee uuid.NullUUID
		MFA, MustChange  bool
	}
	err := db.QueryRowContext(ctx, `SELECT id::text, email, name, entity_id, employee_id, mfa_enabled, must_change_password FROM users WHERE tenant_id=$1 AND id=$2`, tenant, user).Scan(&u.ID, &u.Email, &u.Name, &u.Entity, &u.Employee, &u.MFA, &u.MustChange)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT rp.perm FROM user_roles ur JOIN role_permissions rp ON rp.tenant_id=ur.tenant_id AND rp.role_id=ur.role_id WHERE ur.tenant_id=$1 AND ur.user_id=$2 ORDER BY 1`, tenant, user)
	if err != nil {
		return nil, err
	}
	perms := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		perms = append(perms, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rrows, err := db.QueryContext(ctx, `SELECT r.key FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id WHERE ur.tenant_id=$1 AND ur.user_id=$2 GROUP BY r.key ORDER BY 1`, tenant, user)
	if err != nil {
		return nil, err
	}
	roles := []string{}
	for rrows.Next() {
		var k string
		if err := rrows.Scan(&k); err != nil {
			rrows.Close()
			return nil, err
		}
		roles = append(roles, k)
	}
	rrows.Close()
	if err := rrows.Err(); err != nil {
		return nil, err
	}
	var tn struct {
		ID, Slug, Name, Currency, Country string
		Branding                          []byte
		Modules                           []byte
	}
	var cur, cty sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT id::text, slug, name, default_currency, country, branding, to_json(modules)::text FROM tenants WHERE id=$1`, tenant).Scan(&tn.ID, &tn.Slug, &tn.Name, &cur, &cty, &tn.Branding, &tn.Modules); err != nil {
		return nil, err
	}
	userOut := map[string]any{"id": u.ID, "email": u.Email, "name": u.Name, "roles": roles, "mfa_enabled": u.MFA, "must_change_password": u.MustChange}
	if u.Entity.Valid {
		userOut["entity_id"] = u.Entity.UUID.String()
	}
	if u.Employee.Valid {
		userOut["employee_id"] = u.Employee.UUID.String()
	}
	return &sessionOut{
		User:        userOut,
		Permissions: perms,
		Tenant: map[string]any{"id": tn.ID, "slug": tn.Slug, "name": tn.Name, "default_currency": cur.String, "country": cty.String,
			"branding": rawJSON(tn.Branding), "modules": rawJSON(tn.Modules)},
	}, nil
}

// sessionReply writes the session response and, for cookie delivery, the auth cookies.
func sessionReply(ctx contractshttp.Context, out *sessionOut, body bool) contractshttp.Response {
	access, refresh := out.AccessToken, out.RefreshToken
	if !body {
		out.AccessToken, out.RefreshToken = "", ""
	}
	r := JSON(ctx, 200, out)
	if !body {
		setAuthCookies(r, access, refresh, out.CSRFToken)
	}
	return r
}

func baseCookie(name, value string, maxAge int, path string, httpOnly bool) cookieSpec {
	cfg := Svc().Cfg
	return cookieSpec{Name: name, Value: value, MaxAge: maxAge, Path: path, Domain: cfg.CookieDomain, Secure: cfg.CookieSecure, HttpOnly: httpOnly, SameSite: "lax"}
}

func setAuthCookies(r *Reply, access, refresh, csrf string) {
	cfg := Svc().Cfg
	r.Cookie(baseCookie(CookieAccess, access, int(cfg.AccessTTL.Seconds()), "/", true))
	r.Cookie(baseCookie(CookieRefresh, refresh, int(cfg.RefreshTTL.Seconds()), "/api/v1/auth", true))
	r.Cookie(baseCookie(CookieCSRF, csrf, int(cfg.RefreshTTL.Seconds()), "/", false))
}

func clearAuthCookies(r *Reply) {
	r.Cookie(baseCookie(CookieAccess, "", -1, "/", true))
	r.Cookie(baseCookie(CookieRefresh, "", -1, "/api/v1/auth", true))
	r.Cookie(baseCookie(CookieCSRF, "", -1, "/", false))
}

// ---------- REFRESH / LOGOUT / ME / SESSIONS ----------

type refreshReq struct {
	RefreshToken  string `json:"refresh_token" validate:"omitempty,max=256"`
	TokenDelivery string `json:"token_delivery" validate:"omitempty,oneof=cookie body"`
}

// refreshTokenFrom reads the refresh token from the body or the cookie.
func readRefresh(ctx contractshttp.Context, optionalBody bool) (token string, fromCookie bool, delivery string, err error) {
	var req refreshReq
	r := ctx.Request().Origin()
	if r.ContentLength != 0 && r.Body != nil && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if err = Bind(ctx, &req); err != nil {
			return "", false, "", err
		}
	}
	if req.RefreshToken != "" {
		return req.RefreshToken, false, req.TokenDelivery, nil
	}
	if c, cerr := r.Cookie(CookieRefresh); cerr == nil && c.Value != "" {
		return c.Value, true, req.TokenDelivery, nil
	}
	return "", false, "", ErrUnauthenticated("")
}

// Refresh handles POST /auth/refresh: rotates the refresh token; reuse of an old token revokes the family.
func Refresh(ctx contractshttp.Context) contractshttp.Response {
	st := stateFrom(ctx)
	if err := CheckRate(ctx, "refresh:ip:"+st.IP, 60, time.Minute); err != nil {
		return Fail(ctx, err)
	}
	tok, fromCookie, delivery, err := readRefresh(ctx, true)
	if err != nil {
		return Fail(ctx, err)
	}
	op, err := parseOpaque(tok)
	if err != nil {
		return Fail(ctx, ErrUnauthenticated(""))
	}
	if fromCookie {
		if err := csrfCheck(ctx, op.ID.String()); err != nil {
			return Fail(ctx, err)
		}
	}
	ref, err := TenantByID(ctx, op.Tenant)
	if err != nil || ref.Status != "active" {
		return Fail(ctx, ErrUnauthenticated(""))
	}
	s := Svc()
	var out *sessionOut
	var reuse bool
	var invalid bool
	var reuseEv *AuditEvent
	err = WithTenantTx(ctx, ref.ID, func(c context.Context, db DBTX) error {
		var (
			uid       uuid.UUID
			cur, prev sql.NullString
			refExp    sql.NullTime
			absExp    time.Time
			revoked   sql.NullTime
			kind      string
			mfaV      bool
		)
		qerr := db.QueryRowContext(c, `SELECT user_id, refresh_hash, prev_refresh_hash, refresh_expires_at, absolute_expires_at, revoked_at, kind, mfa_verified
			FROM sessions WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, op.ID, ref.ID).Scan(&uid, &cur, &prev, &refExp, &absExp, &revoked, &kind, &mfaV)
		if errors.Is(qerr, sql.ErrNoRows) {
			invalid = true
			return nil
		}
		if qerr != nil {
			return qerr
		}
		now := time.Now()
		if revoked.Valid || kind != "user" || !cur.Valid || !now.Before(absExp) {
			invalid = true
			return nil
		}
		h := tokenHash(op.Secret)
		switch {
		case ConstantTimeEqual(h, cur.String):
			if !refExp.Valid || !now.Before(refExp.Time) {
				invalid = true
				return nil
			}
		case prev.Valid && ConstantTimeEqual(h, prev.String):
			// An already rotated token was presented again: theft or replay. Kill the family.
			reuse = true
			if _, e := db.ExecContext(c, `UPDATE sessions SET revoked_at=now(), revoke_reason='refresh_reuse' WHERE id=$1 AND tenant_id=$2`, op.ID, ref.ID); e != nil {
				return e
			}
			InvalidateSession(op.ID)
			reuseEv = &AuditEvent{TenantID: ref.ID, Action: "auth.refresh.reuse_detected", Result: ResultDenied, ActorType: ActorUser, ActorID: uid, ObjectType: "session", ObjectID: op.ID.String(), Sensitive: true}
			return nil
		default:
			invalid = true
			return nil
		}
		u, e := scanUserAuth(db.QueryRowContext(c, `SELECT `+userAuthCols+` FROM users WHERE tenant_id=$1 AND id=$2`, ref.ID, uid))
		if e != nil || u.Status != "active" || u.locked(now) {
			invalid = true
			return nil
		}
		if ended, eerr := employmentEnded(c, db, ref.ID, uid); eerr != nil || ended {
			invalid = true
			return nil
		}
		newTok, newHash := newOpaque(ref.ID, op.ID)
		exp := now.Add(s.Cfg.RefreshTTL)
		if exp.After(absExp) {
			exp = absExp
		}
		if _, e := db.ExecContext(c, `UPDATE sessions SET prev_refresh_hash=refresh_hash, refresh_hash=$3, refresh_expires_at=$4, rotated_at=now(), last_used_at=now() WHERE id=$1 AND tenant_id=$2`, op.ID, ref.ID, newHash, exp); e != nil {
			return e
		}
		access, e := SignClaims(Claims{Typ: TypAccess, TID: ref.ID.String(), SID: op.ID.String(), Realm: RealmTenant, RegisteredClaims: regClaims(uid.String(), AudTenant)}, s.Cfg.AccessTTL)
		if e != nil {
			return e
		}
		o, e := buildSessionOut(c, db, ref.ID, uid)
		if e != nil {
			return e
		}
		o.AccessToken, o.RefreshToken = access, newTok
		o.CSRFToken = newCSRF(op.ID.String())
		o.ExpiresIn = int(s.Cfg.AccessTTL.Seconds())
		out = o
		return nil
	})
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if reuseEv != nil {
		_ = Audit.Record(ctx, *reuseEv)
	}
	if reuse || invalid || out == nil {
		r := errorReply(ctx, ErrUnauthenticated("Session expired"))
		clearAuthCookies(r)
		return r
	}
	body := delivery == "body" || !fromCookie
	return sessionReply(ctx, out, body)
}

// Logout handles POST /auth/logout: revokes the session identified by the refresh token or access token.
func Logout(ctx contractshttp.Context) contractshttp.Response {
	if err := OriginGuard(ctx); err != nil {
		return Fail(ctx, err)
	}
	var tenant, sid uuid.UUID
	cookieCred := false
	if tok, fromCookie, _, err := readRefresh(ctx, true); err == nil {
		if op, perr := parseOpaque(tok); perr == nil {
			tenant, sid, cookieCred = op.Tenant, op.ID, fromCookie
		}
	}
	if sid == uuid.Nil {
		if at := accessTokenFrom(ctx.Request().Origin()); at.token != "" {
			if c, err := ParseClaims(at.token, TypAccess, AudTenant); err == nil {
				tenant, _ = uuid.Parse(c.TID)
				sid, _ = uuid.Parse(c.SID)
				cookieCred = at.fromCookie
			}
		}
	}
	// SEC-014: a browser session (cookie credential) needs the double-submit CSRF token like every other unsafe route.
	if sid != uuid.Nil && cookieCred {
		if err := csrfCheck(ctx, sid.String()); err != nil {
			return Fail(ctx, err)
		}
	}
	if sid != uuid.Nil && tenant != uuid.Nil {
		_ = WithTenantTx(ctx, tenant, func(c context.Context, db DBTX) error {
			var uid uuid.UUID
			err := db.QueryRowContext(c, `UPDATE sessions SET revoked_at=now(), revoke_reason='logout' WHERE id=$1 AND tenant_id=$2 AND revoked_at IS NULL RETURNING user_id`, sid, tenant).Scan(&uid)
			if err == nil {
				_ = Audit.Record(c, AuditEvent{TenantID: tenant, Action: "auth.logout", ActorType: ActorUser, ActorID: uid, ObjectType: "session", ObjectID: sid.String()})
			}
			return nil
		})
		InvalidateSession(sid)
	}
	r := NoContent(ctx)
	clearAuthCookies(r)
	return r
}

// AuthMe handles GET /auth/me.
func AuthMe(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	out, err := buildSessionOut(ctx, DBFor(ctx), p.TenantID, p.UserID)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	extra := map[string]any{"session_id": p.SessionID.String(), "mfa_verified": p.MFAVerified, "is_admin": p.IsAdmin(), "impersonating": p.Impersonating}
	if p.Impersonating {
		extra["read_only"] = true
		out.Permissions = p.Permissions() // already filtered
	}
	return Raw(ctx, 200, map[string]any{"user": out.User, "permissions": out.Permissions, "tenant": out.Tenant, "session": extra})
}

// Sessions handles GET /auth/sessions.
func Sessions(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	rows, err := DBFor(ctx).QueryContext(ctx, `SELECT id, kind, ip, user_agent, created_at, last_used_at, mfa_verified FROM sessions
		WHERE tenant_id=$1 AND user_id=$2 AND revoked_at IS NULL AND absolute_expires_at > now() ORDER BY last_used_at DESC LIMIT 50`, p.TenantID, p.UserID)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var kind, ip, ua string
		var created, last time.Time
		var mfa bool
		var ipN, uaN sql.NullString
		if err := rows.Scan(&id, &kind, &ipN, &uaN, &created, &last, &mfa); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		ip, ua = ipN.String, uaN.String
		out = append(out, map[string]any{"id": id, "kind": kind, "ip": ip, "user_agent": ua, "created_at": created, "last_used_at": last, "mfa_verified": mfa, "current": id == p.SessionID})
	}
	return OK(ctx, out)
}

// RevokeSession handles DELETE /auth/sessions/{id}.
func RevokeSession(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("Session"))
	}
	res, err := DBFor(ctx).ExecContext(ctx, `UPDATE sessions SET revoked_at=now(), revoke_reason='user_revoked' WHERE id=$1 AND tenant_id=$2 AND user_id=$3 AND revoked_at IS NULL`, id, p.TenantID, p.UserID)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Fail(ctx, ErrNotFound("Session"))
	}
	InvalidateSession(id)
	_ = Audit.Record(ctx, AuditEvent{Action: "auth.session.revoke", ObjectType: "session", ObjectID: id.String()})
	r := NoContent(ctx)
	if id == p.SessionID {
		clearAuthCookies(r)
	}
	return r
}

// revokeUserSessions revokes every session of a user (optionally sparing one) and drops caches.
func revokeUserSessions(ctx context.Context, db DBTX, tenant, user uuid.UUID, except uuid.UUID, reason string) error {
	_, err := db.ExecContext(ctx, `UPDATE sessions SET revoked_at=now(), revoke_reason=$4 WHERE tenant_id=$1 AND user_id=$2 AND revoked_at IS NULL AND id <> $3`, tenant, user, except, reason)
	InvalidateUser(user)
	return err
}

// ---------- PASSWORD ----------

type forgotReq struct {
	Email  string `json:"email" validate:"required,email,max=254"`
	Tenant string `json:"tenant" validate:"omitempty,max=40"`
}

type resetReq struct {
	Token    string `json:"token" validate:"required,max=256"`
	Password string `json:"password" validate:"required,max=256"`
}

type changeReq struct {
	CurrentPassword string `json:"current_password" validate:"required,max=256"`
	NewPassword     string `json:"new_password" validate:"required,max=256"`
}

// PasswordForgot handles POST /auth/password/forgot. It always answers 202.
func PasswordForgot(ctx contractshttp.Context) contractshttp.Response {
	var req forgotReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	if err := OriginGuard(ctx); err != nil {
		return Fail(ctx, err)
	}
	st := stateFrom(ctx)
	if err := CheckRate(ctx, "forgot:ip:"+st.IP, 10, time.Hour); err != nil {
		return Fail(ctx, err)
	}
	email := normEmail(req.Email)
	accepted := Raw(ctx, 202, map[string]any{"status": "accepted", "message": "If the account exists, an email with instructions has been sent."})
	ref, err := resolveLoginTenant(ctx, req.Tenant)
	if err != nil || ref.Status != "active" {
		return accepted
	}
	if err := CheckRate(ctx, emailKey("forgot:acct", ref, email), 3, time.Hour); err != nil {
		return accepted // silently drop: no oracle
	}
	_ = WithTenantTx(ctx, ref.ID, func(c context.Context, db DBTX) error {
		var uid uuid.UUID
		var name string
		err := db.QueryRowContext(c, `SELECT id, name FROM users WHERE tenant_id=$1 AND lower(email)=$2 AND status IN ('active','invited')`, ref.ID, email).Scan(&uid, &name)
		if err != nil {
			return nil
		}
		if err := sendAuthToken(c, db, ref, uid, email, name, "password_reset"); err != nil {
			Log().Error("password reset mail failed", "err", err.Error())
		}
		return nil
	})
	return accepted
}

// InviteTTL is how long an invite link stays valid.
const InviteTTL = 7 * 24 * time.Hour

// issueAuthToken stores a one-time token (retiring any earlier unused one of the same purpose) and returns the
// opaque token, its expiry and the web link. Only an HMAC of the secret is stored.
func issueAuthToken(ctx context.Context, db DBTX, ref TenantRef, uid uuid.UUID, purpose string) (tok, link string, exp time.Time, err error) {
	s := Svc()
	id := NewID()
	tok, hash := newOpaque(ref.ID, id)
	ttl := s.Cfg.ResetTokenTTL
	path := "/reset-password"
	if purpose == "invite" {
		ttl, path = InviteTTL, "/accept-invite"
	}
	exp = time.Now().Add(ttl)
	if _, err = db.ExecContext(ctx, `UPDATE auth_tokens SET used_at=now() WHERE tenant_id=$1 AND user_id=$2 AND purpose=$3 AND used_at IS NULL`, ref.ID, uid, purpose); err != nil {
		return
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO auth_tokens (id, tenant_id, user_id, purpose, token_hash, expires_at) VALUES ($1,$2,$3,$4,$5,$6)`, id, ref.ID, uid, purpose, hash, exp); err != nil {
		return
	}
	link = strings.TrimRight(s.Cfg.WebURL, "/") + path + "?token=" + url.QueryEscape(tok)
	return
}

// sendAuthToken stores a one-time token and emails the link.
func sendAuthToken(ctx context.Context, db DBTX, ref TenantRef, uid uuid.UUID, email, name, purpose string) error {
	_, link, exp, err := issueAuthToken(ctx, db, ref, uid, purpose)
	if err != nil {
		return err
	}
	return sendInviteOrResetMail(ctx, ref, email, name, purpose, link, exp)
}

// sendInviteMail emails an employee invite link.
func sendInviteMail(ctx context.Context, ref TenantRef, email, name, link string, exp time.Time) error {
	return sendInviteOrResetMail(ctx, ref, email, name, "invite", link, exp)
}

func sendInviteOrResetMail(ctx context.Context, ref TenantRef, email, name, purpose, link string, exp time.Time) error {
	ttl := time.Until(exp)
	subject, lead := "Reset your Happy People password", "We received a request to reset your password."
	if purpose == "invite" {
		subject, lead = "You have been invited to Happy People", "You have been invited to "+ref.Name+" on Happy People."
	}
	body := fmt.Sprintf("Hello %s,\n\n%s\n\nOpen this link to set your password (valid %s, single use):\n%s\n\nIf you did not expect this email, ignore it.\n", name, lead, ttl.Round(time.Minute), link)
	return Mail().Send(ctx, Message{To: email, Subject: subject, Body: body})
}

// SendInvite creates an invite token for a user and emails it. db must be a tenant tx.
func SendInvite(ctx context.Context, db DBTX, ref TenantRef, uid uuid.UUID, email, name string) error {
	return sendAuthToken(ctx, db, ref, uid, email, name, "invite")
}

// PasswordReset handles POST /auth/password/reset (also completes invites).
func PasswordReset(ctx contractshttp.Context) contractshttp.Response {
	var req resetReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	if err := OriginGuard(ctx); err != nil {
		return Fail(ctx, err)
	}
	st := stateFrom(ctx)
	if err := CheckRate(ctx, "reset:ip:"+st.IP, 20, time.Hour); err != nil {
		return Fail(ctx, err)
	}
	bad := ErrBadRequest("This link is invalid or has expired")
	op, err := parseOpaque(req.Token)
	if err != nil {
		return Fail(ctx, bad)
	}
	ref, err := TenantByID(ctx, op.Tenant)
	if err != nil || ref.Status != "active" {
		return Fail(ctx, bad)
	}
	s := Svc()
	var result error
	err = WithTenantTx(ctx, ref.ID, func(c context.Context, db DBTX) error {
		var uid uuid.UUID
		var hash, purpose string
		var exp time.Time
		var used sql.NullTime
		qerr := db.QueryRowContext(c, `SELECT user_id, token_hash, purpose, expires_at, used_at FROM auth_tokens WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, op.ID, ref.ID).Scan(&uid, &hash, &purpose, &exp, &used)
		if qerr != nil {
			result = bad
			return nil
		}
		if used.Valid || time.Now().After(exp) || !ConstantTimeEqual(hash, tokenHash(op.Secret)) {
			result = bad
			return nil
		}
		var email, ustatus string
		var adminLocked bool
		if qerr := db.QueryRowContext(c, `SELECT email, status, admin_locked FROM users WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, ref.ID, uid).Scan(&email, &ustatus, &adminLocked); qerr != nil {
			result = bad
			return nil
		}
		// A disabled or locked person can never use an old link, and an invite only works while the user is still invited.
		if ustatus == "disabled" || adminLocked || (purpose == "invite" && ustatus != "invited") {
			_, _ = db.ExecContext(c, `UPDATE auth_tokens SET used_at=now() WHERE id=$1 AND tenant_id=$2`, op.ID, ref.ID)
			result = bad
			return nil
		}
		if perr := ValidatePasswordPolicy(req.Password, email); perr != nil {
			result = ErrValidation(map[string]string{"password": perr.Error()})
			return nil
		}
		h, herr := s.Hasher.Hash(req.Password)
		if herr != nil {
			return herr
		}
		if _, e := db.ExecContext(c, `UPDATE auth_tokens SET used_at=now() WHERE id=$1 AND tenant_id=$2`, op.ID, ref.ID); e != nil {
			return e
		}
		if _, e := db.ExecContext(c, `UPDATE users SET password_hash=$3, password_changed_at=now(), must_change_password=false, failed_attempts=0, locked_until=NULL,
			status = CASE WHEN status='invited' THEN 'active' ELSE status END, updated_at=now() WHERE tenant_id=$1 AND id=$2`, ref.ID, uid, h); e != nil {
			return e
		}
		if e := revokeUserSessions(c, db, ref.ID, uid, uuid.Nil, "password_reset"); e != nil {
			return e
		}
		_ = Audit.Record(c, AuditEvent{TenantID: ref.ID, Action: "auth.password." + map[string]string{"password_reset": "reset", "invite": "set_by_invite"}[purpose], ActorType: ActorUser, ActorID: uid, ActorLabel: email, ObjectType: "user", ObjectID: uid.String(), Sensitive: true})
		return nil
	})
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if result != nil {
		return Fail(ctx, result)
	}
	return Raw(ctx, 200, map[string]any{"status": "password_updated"})
}

// PasswordChange handles POST /auth/password/change (authenticated).
func PasswordChange(ctx contractshttp.Context) contractshttp.Response {
	var req changeReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	p := PrincipalFrom(ctx)
	if err := CheckRate(ctx, "pwchange:"+p.UserID.String(), 5, 15*time.Minute); err != nil {
		return Fail(ctx, err)
	}
	s := Svc()
	var hash sql.NullString
	if err := DBFor(ctx).QueryRowContext(ctx, `SELECT password_hash FROM users WHERE tenant_id=$1 AND id=$2`, p.TenantID, p.UserID).Scan(&hash); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	ok, _ := s.Hasher.Verify(req.CurrentPassword, hash.String)
	if !ok {
		return Fail(ctx, ErrValidation(map[string]string{"current_password": "is incorrect"}))
	}
	if req.NewPassword == req.CurrentPassword {
		return Fail(ctx, ErrValidation(map[string]string{"new_password": "must differ from the current password"}))
	}
	if err := ValidatePasswordPolicy(req.NewPassword, p.Email); err != nil {
		return Fail(ctx, ErrValidation(map[string]string{"new_password": err.Error()}))
	}
	h, err := s.Hasher.Hash(req.NewPassword)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	db := DBFor(ctx)
	if _, err := db.ExecContext(ctx, `UPDATE users SET password_hash=$3, password_changed_at=now(), must_change_password=false, updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, p.UserID, h); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if err := revokeUserSessions(ctx, db, p.TenantID, p.UserID, p.SessionID, "password_changed"); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "auth.password.change", ObjectType: "user", ObjectID: p.UserID.String(), Sensitive: true})
	return Raw(ctx, 200, map[string]any{"status": "password_updated"})
}
