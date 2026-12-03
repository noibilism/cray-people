package core

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

// Exported primitives for the platform (super admin) realm and other modules
// that need the same token, CSRF and hash-chain machinery.

// GenesisHash is the previous-hash of the first row of every chain.
const GenesisHash = genesisHash

// SessionAbsoluteTTL is the hard lifetime of a refresh-token family.
const SessionAbsoluteTTL = sessionAbsolute

// ChainHash computes the next hash of a hash chain.
func ChainHash(prev string, fields ...string) string { return chainHash(prev, fields...) }

// TimestampString formats a time the way chain hashes encode it (UTC, microseconds).
func TimestampString(t time.Time) string { return tsStr(t) }

// NewOpaqueToken makes a refresh/reset style token "v1.<tenant>.<id>.<secret>" and its stored hash.
func NewOpaqueToken(tenant, id uuid.UUID) (token, hash string) { return newOpaque(tenant, id) }

// ParseOpaqueToken splits an opaque token.
func ParseOpaqueToken(tok string) (tenant, id uuid.UUID, secret string, err error) {
	op, err := parseOpaque(tok)
	return op.Tenant, op.ID, op.Secret, err
}

// OpaqueTokenHash hashes a token secret for comparison with the stored hash.
func OpaqueTokenHash(secret string) string { return tokenHash(secret) }

// NewCSRFToken returns a double-submit token bound to a session id.
func NewCSRFToken(sid string) string { return newCSRF(sid) }

// ValidCSRFToken verifies a CSRF token against a session id.
func ValidCSRFToken(tok, sid string) bool { return validCSRF(tok, sid) }

// NewRecoveryCodes returns n fresh MFA recovery codes.
func NewRecoveryCodes(n int) []string { return newRecoveryCodes(n) }

// RecoveryCodeHash hashes a recovery code for storage.
func RecoveryCodeHash(code string) string { return recoveryHash(code) }

// ReleaseTx ends the request transaction early (commit) so a second connection can be used safely.
func ReleaseTx(ctx contractshttp.Context) { releaseTx(stateFrom(ctx)) }

// BindPlatform marks the request as a platform-realm request for admin id.
func BindPlatform(ctx contractshttp.Context, p *PlatformPrincipal) error {
	st := stateFrom(ctx)
	if st == nil {
		return ErrInternal(nil)
	}
	if err := st.setSecurity(uuid.Nil, RealmPlatform, p.AdminID, false); err != nil {
		return err
	}
	st.Platform = p
	return nil
}

// AccessToken reads the bearer or cookie token named cookieName.
func AccessToken(r *http.Request, cookieName string) (token string, fromCookie bool) {
	if h := r.Header.Get("Authorization"); h != "" {
		if len(h) > 7 && (h[:7] == "Bearer " || h[:7] == "bearer ") {
			return h[7:], false
		}
		return "", false
	}
	if c, err := r.Cookie(cookieName); err == nil {
		return c.Value, true
	}
	return "", false
}

// CSRFCheck validates origin and the double-submit token (cookie named csrfCookie) for a session.
func CSRFCheck(ctx contractshttp.Context, sid, csrfCookie string) error {
	r := ctx.Request().Origin()
	if err := OriginGuard(ctx); err != nil {
		return err
	}
	hdr := r.Header.Get("X-CSRF-Token")
	ck, err := r.Cookie(csrfCookie)
	if err != nil || hdr == "" || !ConstantTimeEqual(hdr, ck.Value) || !validCSRF(hdr, sid) {
		return ErrForbidden("CSRF validation failed")
	}
	return nil
}

// Cookie builds a cookie with the platform defaults (Secure outside dev, SameSite=Lax).
func Cookie(name, value string, maxAge int, path string, httpOnly bool) cookieSpec {
	return baseCookie(name, value, maxAge, path, httpOnly)
}

// SetCookies attaches cookies to a Reply.
func (r *Reply) SetCookies(cs ...cookieSpec) *Reply {
	for _, c := range cs {
		r.Cookie(c)
	}
	return r
}

// RegisteredClaims builds the sub/aud claims for SignClaims.
func RegisteredClaims(sub, aud string) jwtRegistered { return regClaims(sub, aud) }

// IsUnsafeMethod reports whether the HTTP method can change state.
func IsUnsafeMethod(m string) bool { return isUnsafeMethod(m) }

// Escape LIKE wildcards in user search input.
func EscapeLike(s string) string { return escapeLike(s) }

// ParseJSONMap decodes a JSON object (empty map on failure).
func ParseJSONMap(b []byte) map[string]any { return parseJSONMap(b) }

// RawJSON wraps stored JSON for output.
func RawJSON(b []byte) any { return rawJSON(b) }

// Truncate shortens s to n bytes.
func Truncate(s string, n int) string { return truncate(s, n) }

// NormalizeEmail lowercases and trims an email address.
func NormalizeEmail(e string) string { return normEmail(e) }

// AppConfigRequired returns the config or panics (after Init).
func AppConfigRequired() *Config { return Svc().Cfg }

// SystemRealmTenantRoles seeds the system roles for a tenant inside a tenant transaction.
var _ = SeedTenantRoles

// KnownModules lists the tenant-facing module keys that can be enabled per tenant.
func KnownModules() []string {
	names := allModuleNames()
	sortStrings(names)
	return names
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ForgetTenant invalidates every cache entry for a tenant (suspension, deletion, plan change).
func ForgetTenant(id uuid.UUID) { InvalidateTenant(id) }
