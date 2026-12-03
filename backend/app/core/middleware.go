package core

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"
)

type mw struct {
	sig string
	fn  func(ctx contractshttp.Context)
}

func (m *mw) Signature() string                { return m.sig }
func (m *mw) Handle(ctx contractshttp.Context) { m.fn(ctx) }

func next(ctx contractshttp.Context) { ctx.Request().Next() }

// impersonationBlocked are path fragments an impersonating (support) session can never reach.
// SEC-008: also bulk exports, file and receipt downloads, and the impersonated person's own personal data.
var impersonationBlocked = regexp.MustCompile(`(?i)/(payroll|payslips?|pay-summary|bank|salary|salaries|loans|deductions|bonuses|statutory|export|receipts?|download|documents?|files|dependants|change-requests)(/|$)|/me/(profile|expenses|benefits|leave)(/|$)`)

// authenticate validates the access token and loads the principal. required=false
// lets anonymous requests through (principal stays nil) but still rejects bad tokens.
func authenticate(ctx contractshttp.Context, required bool) bool {
	r := ctx.Request().Origin()
	st := stateFrom(ctx)
	if st == nil {
		Abort(ctx, ErrInternal(errors.New("request state missing")))
		return false
	}
	b := accessTokenFrom(r)
	if b.token == "" {
		if required {
			Abort(ctx, ErrUnauthenticated(""))
			return false
		}
		return true
	}
	claims, err := ParseClaims(b.token, TypAccess, AudTenant)
	if err != nil {
		Abort(ctx, ErrUnauthenticated(""))
		return false
	}
	tid, _ := uuid.Parse(claims.TID)
	uid, _ := uuid.Parse(claims.Subject)
	if tid == uuid.Nil || uid == uuid.Nil {
		Abort(ctx, ErrUnauthenticated(""))
		return false
	}
	// A token from tenant A must not work on tenant B's host.
	if slug := RequestedTenantSlug(r); slug != "" {
		ref, terr := TenantBySlug(ctx, slug)
		if terr != nil || ref.ID != tid {
			Abort(ctx, ErrUnauthenticated(""))
			return false
		}
	}
	imp := claims.ImpBy != ""
	realm := RealmTenant
	if imp {
		realm = RealmImpersonation
	}
	if err := st.setSecurity(tid, realm, uid, imp); err != nil {
		Abort(ctx, ErrUnauthenticated(""))
		return false
	}
	p, err := loadPrincipal(ctx, DBFor(ctx), claims)
	if err != nil {
		if errors.Is(err, errSessionInvalid) {
			Abort(ctx, ErrUnauthenticated(""))
		} else {
			Abort(ctx, ErrInternal(err))
		}
		return false
	}
	if imp != p.Impersonating {
		Abort(ctx, ErrUnauthenticated(""))
		return false
	}
	if b.fromCookie && isUnsafeMethod(r.Method) {
		if err := csrfCheck(ctx, p.SessionID.String()); err != nil {
			Abort(ctx, err)
			return false
		}
	}
	if p.Impersonating {
		if isUnsafeMethod(r.Method) {
			Abort(ctx, ErrForbidden("Support access is read-only"))
			return false
		}
		if impersonationBlocked.MatchString(r.URL.Path) {
			releaseTx(st)
			_ = Audit.Record(ctx, AuditEvent{TenantID: tid, Action: "support.access.blocked", Result: ResultDenied, Meta: map[string]any{"path": r.URL.Path}})
			Abort(ctx, ErrForbidden("Support access cannot view this data"))
			return false
		}
		// Every request made through support access is visible to the tenant.
		releaseTx(st)
		_ = Audit.Record(ctx, AuditEvent{TenantID: tid, Action: "support.access.request", Meta: map[string]any{"method": r.Method, "path": r.URL.Path}})
	}
	st.Principal = p
	st.CookieAuthed = b.fromCookie
	return true
}

// releaseTx ends the request transaction so a second connection can be used without holding two.
func releaseTx(st *ReqState) {
	if st != nil && st.tx != nil && st.tx.open() {
		_ = st.tx.finish(true)
		st.tx = &txState{opts: st.tx.opts, base: st.tx.base}
	}
}

// RequireAuth authenticates the request (bearer or cookie), enforces CSRF for
// cookie auth, rejects suspended tenants, revoked sessions and, for support
// sessions, every write.
func RequireAuth() contractshttp.Middleware {
	return &mw{"core:require-auth", func(ctx contractshttp.Context) {
		if authenticate(ctx, true) {
			next(ctx)
		}
	}}
}

// OptionalAuth authenticates when credentials are present.
func OptionalAuth() contractshttp.Middleware {
	return &mw{"core:optional-auth", func(ctx contractshttp.Context) {
		if authenticate(ctx, false) {
			next(ctx)
		}
	}}
}

var denyAuditLimit = struct{ n int }{10}

func deny(ctx contractshttp.Context, p *Principal, reason, perm string) {
	st := stateFrom(ctx)
	releaseTx(st)
	if p != nil && CheckRate(ctx, "deny-audit:"+p.UserID.String(), denyAuditLimit.n, time.Minute) == nil {
		_ = Audit.Record(ctx, AuditEvent{TenantID: p.TenantID, Action: "authz.denied", Result: ResultDenied,
			Meta: map[string]any{"permission": perm, "reason": reason, "method": ctx.Request().Method(), "path": ctx.Request().Path()}})
	}
	if reason == "mfa_required" {
		Abort(ctx, ErrForbidden("Multi-factor authentication is required for this action").WithDetail("reason", "mfa_required"))
		return
	}
	Abort(ctx, ErrForbidden(""))
}

// RequireAnyAdmin requires the principal to hold at least one admin permission
// and a MFA-verified session. Use it on the /admin group; routes still add RequirePerm.
func RequireAnyAdmin() contractshttp.Middleware {
	return &mw{"core:require-any-admin", func(ctx contractshttp.Context) {
		p := PrincipalFrom(ctx)
		if p == nil {
			Abort(ctx, ErrUnauthenticated(""))
			return
		}
		if !p.IsAdmin() {
			deny(ctx, p, "not_admin", "*")
			return
		}
		if !p.MFAVerified && !p.Impersonating {
			deny(ctx, p, "mfa_required", "*")
			return
		}
		next(ctx)
	}}
}

// RequirePerm requires one specific permission (deny by default). Admin
// permissions additionally need an MFA-verified session.
func RequirePerm(perm string) contractshttp.Middleware {
	return &mw{"core:require-perm:" + perm, func(ctx contractshttp.Context) {
		p := PrincipalFrom(ctx)
		if p == nil {
			Abort(ctx, ErrUnauthenticated(""))
			return
		}
		if !p.Has(perm) {
			deny(ctx, p, "missing_permission", perm)
			return
		}
		if IsAdminPermission(perm) && !p.MFAVerified && !p.Impersonating {
			deny(ctx, p, "mfa_required", perm)
			return
		}
		next(ctx)
	}}
}

// RequireAnyPerm passes when the principal holds at least one of perms.
func RequireAnyPerm(perms ...string) contractshttp.Middleware {
	return &mw{"core:require-any-perm:" + strings.Join(perms, "|"), func(ctx contractshttp.Context) {
		p := PrincipalFrom(ctx)
		if p == nil {
			Abort(ctx, ErrUnauthenticated(""))
			return
		}
		for _, perm := range perms {
			if p.Has(perm) {
				if IsAdminPermission(perm) && !p.MFAVerified && !p.Impersonating {
					continue
				}
				next(ctx)
				return
			}
		}
		deny(ctx, p, "missing_permission", strings.Join(perms, "|"))
	}}
}

// RequireNotImpersonating blocks support (impersonation) sessions from a route.
func RequireNotImpersonating() contractshttp.Middleware {
	return &mw{"core:not-impersonating", func(ctx contractshttp.Context) {
		if p := PrincipalFrom(ctx); p != nil && p.Impersonating {
			Abort(ctx, ErrForbidden("Not available in a support session"))
			return
		}
		next(ctx)
	}}
}

// RequireModule returns 403 module_disabled when the tenant's plan/settings disable a module.
func RequireModule(name string) contractshttp.Middleware {
	return &mw{"core:module:" + name, func(ctx contractshttp.Context) {
		p := PrincipalFrom(ctx)
		if p == nil {
			Abort(ctx, ErrUnauthenticated(""))
			return
		}
		if !p.Tenant.Modules[name] {
			Abort(ctx, ErrForbidden("This module is not enabled for your organisation").WithDetail("reason", "module_disabled"))
			return
		}
		next(ctx)
	}}
}

// RateLimit limits a route per client IP and, when authenticated, per user. name
// separates budgets (for example "export", "search").
func RateLimit(name string, limit int, window time.Duration) contractshttp.Middleware {
	return &mw{"core:ratelimit:" + name, func(ctx contractshttp.Context) {
		st := stateFrom(ctx)
		key := "rl:" + name + ":ip:" + st.IP
		if err := CheckRate(ctx, key, limit, window); err != nil {
			Abort(ctx, err)
			return
		}
		if p := st.Principal; p != nil {
			if err := CheckRate(ctx, "rl:"+name+":u:"+p.UserID.String(), limit, window); err != nil {
				Abort(ctx, err)
				return
			}
		}
		next(ctx)
	}}
}

// PublicTenant resolves /public/{tenantSlug}/... to a tenant (404 if unknown or not
// active) and binds the request transaction to it, without a principal.
func PublicTenant() contractshttp.Middleware {
	return &mw{"core:public-tenant", func(ctx contractshttp.Context) {
		st := stateFrom(ctx)
		ref, err := TenantBySlug(ctx, ctx.Request().Route("tenantSlug"))
		if err != nil || ref.Status != "active" {
			Abort(ctx, ErrNotFound("Organisation"))
			return
		}
		if err := CheckRate(ctx, "public:"+st.IP, 120, time.Minute); err != nil {
			Abort(ctx, err)
			return
		}
		if err := st.setSecurity(ref.ID, RealmTenant, uuid.Nil, false); err != nil {
			Abort(ctx, ErrInternal(err))
			return
		}
		next(ctx)
	}}
}

// ---------- router helpers ----------

// Authed is r with RequireAuth (shared read APIs such as /directory, /feed).
func Authed(r route.Router) route.Router { return r.Middleware(RequireAuth()) }

// Me is /me with RequireAuth. Employee self-service only: data is always the caller's own.
func Me(r route.Router) route.Router { return r.Prefix("/me").Middleware(RequireAuth()) }

// Team is /team for managers: RequireAuth and the team:access permission.
func Team(r route.Router) route.Router {
	return r.Prefix("/team").Middleware(RequireAuth(), RequirePerm(PermTeamAccess))
}

// Admin is /admin: RequireAuth and RequireAnyAdmin. Each route must still add
// WithPerm(admin, "module:action") (deny by default).
func Admin(r route.Router) route.Router {
	return r.Prefix("/admin").Middleware(RequireAuth(), RequireAnyAdmin())
}

// WithPerm adds RequirePerm to a router.
func WithPerm(r route.Router, perm string) route.Router { return r.Middleware(RequirePerm(perm)) }

// Public is /public/{tenantSlug}: tenant by slug, rate limited, no auth.
func Public(r route.Router) route.Router {
	return r.Prefix("/public/{tenantSlug}").Middleware(PublicTenant())
}

var _ = context.Background
