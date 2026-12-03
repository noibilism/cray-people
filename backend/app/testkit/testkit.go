// Package testkit boots the full application in-process against the cray_people_test
// database and offers small HTTP helpers. It is imported by tests only.
package testkit

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/facades"
	"crayhr/app/modules"
	"crayhr/bootstrap"
	"crayhr/routes"
)

// Demo credentials created by the seed (SEED=true).
const (
	DemoPassword = "CrayDemo#2025!"
	TOTPSecret   = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP" // #nosec G101 -- documented dev TOTP seed used only by the test kit
	SuperEmail   = "super@cray-platform.test"
)

var (
	testLock *sql.Conn // never closed: released when the test process exits
	once     sync.Once
	handler  http.Handler
	bootErr  error
	counter  int64
	cmu      sync.Mutex
)

// Boot starts the application once per test binary.
func Boot(t testing.TB) http.Handler {
	t.Helper()
	once.Do(func() { handler, bootErr = boot() })
	require.NoError(t, bootErr)
	return handler
}

func boot() (http.Handler, error) {
	root, err := backendRoot()
	if err != nil {
		return nil, err
	}
	if err := os.Chdir(root); err != nil {
		return nil, err
	}
	core.LoadDotEnv(root)
	set := func(k, v string) { os.Setenv(k, v) }
	set("APP_ENV", "test")
	set("DB_DATABASE", core.Env("TEST_DB_DATABASE", "cray_people_test"))
	os.Unsetenv("DATABASE_URL")
	os.Unsetenv("DATABASE_MIGRATE_URL")
	set("AUTO_MIGRATE", "true")
	set("SEED", "true")
	set("SEED_TOTP_SECRET", TOTPSecret)
	set("SEED_DEMO_PASSWORD", DemoPassword)
	set("RATE_LIMIT_IP_PER_MIN", "1000000")
	set("ARGON_MEMORY_KB", "8192")
	set("ARGON_TIME", "1")
	set("COOKIE_SECURE", "false")
	set("CORS_ALLOWED_ORIGINS", "http://localhost:3001")
	set("LOG_LEVEL", "error")
	cfg, err := core.LoadConfig()
	if err != nil {
		return nil, err
	}
	if err := core.Init(cfg); err != nil {
		return nil, err
	}
	modules.Install()
	ctx := context.Background()
	// Test binaries of different packages share one database and the same seeded accounts
	// (MFA replay guard, lockout counters). Hold a session advisory lock for the life of the
	// process so `go test ./...` runs them one after another instead of interleaved.
	lockConn, err := core.Pool().Conn(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := lockConn.ExecContext(ctx, `SELECT pg_advisory_lock(7412203992)`); err != nil {
		return nil, err
	}
	testLock = lockConn
	if err := core.Bootstrap(ctx); err != nil {
		return nil, err
	}
	// The TOTP replay guard persists across test runs: reset it so a fresh run can log in within the same 30s step.
	for _, slug := range []string{"cray", "acme"} {
		ti, err := core.TenantBySlug(ctx, slug)
		if err != nil {
			return nil, err
		}
		if err := core.WithTenantTx(ctx, ti.ID, func(c context.Context, db core.DBTX) error {
			_, e := db.ExecContext(c, `UPDATE users SET mfa_last_step = 0, failed_attempts = 0, locked_until = NULL, admin_locked = false, status = 'active' WHERE status IN ('active','locked')`)
			return e
		}); err != nil {
			return nil, err
		}
	}
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `UPDATE tenants SET status = 'active' WHERE slug IN ('cray','acme')`)
		if e != nil {
			return e
		}
		_, e = db.ExecContext(c, `UPDATE platform_admins SET mfa_last_step = 0, failed_attempts = 0, locked_until = NULL`)
		return e
	}); err != nil {
		return nil, err
	}
	routes.Extra = append(routes.Extra, probeRoutes)
	bootstrap.Boot()
	return core.NewHandler(facades.Route(), cfg), nil
}

func backendRoot() (string, error) {
	d, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		p := filepath.Dir(d)
		if p == d {
			return "", fmt.Errorf("go.mod not found")
		}
		d = p
	}
}

// Unique returns a short unique suffix for slugs and emails.
func Unique() string {
	cmu.Lock()
	defer cmu.Unlock()
	counter++
	return fmt.Sprintf("%s%d", strings.ToLower(uuid.NewString()[:6]), counter)
}

// Resp is a recorded response.
type Resp struct {
	Status  int
	Body    []byte
	Header  http.Header
	Cookies []*http.Cookie
}

// JSON decodes the body into a generic map.
func (r *Resp) JSON() map[string]any {
	var m map[string]any
	_ = json.Unmarshal(r.Body, &m)
	return m
}

// Data returns the "data" member as a map (or nil).
func (r *Resp) Data() map[string]any {
	m, _ := r.JSON()["data"].(map[string]any)
	return m
}

// List returns the "data" member as a slice.
func (r *Resp) List() []any {
	l, _ := r.JSON()["data"].([]any)
	return l
}

// ErrCode returns error.code.
func (r *Resp) ErrCode() string {
	e, _ := r.JSON()["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

// Str returns a top-level string member.
func (r *Resp) Str(k string) string {
	s, _ := r.JSON()[k].(string)
	return s
}

// Req describes a request.
type Req struct {
	Method, Path string
	Body         any
	Token        string
	Tenant       string
	Headers      map[string]string
	Cookies      []*http.Cookie
	IP           string
	Raw          []byte
}

// Do performs the request in-process.
func Do(t testing.TB, r Req) *Resp {
	t.Helper()
	h := Boot(t)
	var rd *bytes.Reader
	switch {
	case r.Raw != nil:
		rd = bytes.NewReader(r.Raw)
	case r.Body != nil:
		b, err := json.Marshal(r.Body)
		require.NoError(t, err)
		rd = bytes.NewReader(b)
	default:
		rd = bytes.NewReader(nil)
	}
	if r.Method == "" {
		r.Method = "GET"
	}
	req := httptest.NewRequest(r.Method, "/api/v1"+r.Path, rd)
	if r.Path == "/healthz" || r.Path == "/readyz" {
		req = httptest.NewRequest(r.Method, r.Path, rd)
	}
	if r.Body != nil || r.Raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.Token != "" {
		req.Header.Set("Authorization", "Bearer "+r.Token)
	}
	if r.Tenant != "" {
		req.Header.Set("X-Tenant", r.Tenant)
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	for _, c := range r.Cookies {
		req.AddCookie(c)
	}
	if r.IP == "" {
		// every call gets its own client address so per-IP login and rate limits never couple unrelated tests
		cmu.Lock()
		counter++
		n := counter
		cmu.Unlock()
		r.IP = fmt.Sprintf("172.%d.%d.%d", 16+(n>>16)&0x0f, (n>>8)&0xff, n&0xff)
	}
	req.RemoteAddr = r.IP + ":1234"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	res := w.Result()
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	return &Resp{Status: res.StatusCode, Body: buf.Bytes(), Header: res.Header, Cookies: res.Cookies()}
}

// Code returns the current TOTP code for the dev secret.
func Code(t testing.TB) string {
	c, err := core.TOTPCode(TOTPSecret, time.Now())
	require.NoError(t, err)
	return c
}

// Tokens are body-delivered session tokens.
type Tokens struct {
	Access, Refresh, CSRF string
	Resp                  *Resp
}

func tokensFrom(r *Resp) Tokens {
	j := r.JSON()
	s := func(k string) string { v, _ := j[k].(string); return v }
	return Tokens{Access: s("access_token"), Refresh: s("refresh_token"), CSRF: s("csrf_token"), Resp: r}
}

// Login logs a tenant user in with body token delivery, completing MFA with the dev secret when asked.
func Login(t testing.TB, tenant, email, password string) Tokens {
	t.Helper()
	r := Do(t, Req{Method: "POST", Path: "/auth/login", Tenant: tenant, Body: map[string]any{"email": email, "password": password, "token_delivery": "body"}})
	require.Equal(t, 200, r.Status, string(r.Body))
	if r.JSON()["mfa_required"] == true {
		mr := Do(t, Req{Method: "POST", Path: "/auth/mfa/verify", Tenant: tenant, Body: map[string]any{"mfa_token": r.Str("mfa_token"), "code": Code(t), "token_delivery": "body"}})
		require.Equal(t, 200, mr.Status, string(mr.Body))
		return tokensFrom(mr)
	}
	return tokensFrom(r)
}

var (
	cacheMu sync.Mutex
	cache   = map[string]Tokens{}
)

// Demo logs in a seeded demo user. Tokens are cached for the test binary because an
// MFA code can be used once per 30 second step (replay guard); use Login for a fresh session.
func Demo(t testing.TB, tenant, email string) Tokens {
	t.Helper()
	cacheMu.Lock()
	defer cacheMu.Unlock()
	k := tenant + "/" + email
	if tk, ok := cache[k]; ok {
		return tk
	}
	tk := Login(t, tenant, email, DemoPassword)
	cache[k] = tk
	return tk
}

// Forget drops a cached login (after logout or revocation).
func Forget(tenant, email string) {
	cacheMu.Lock()
	delete(cache, tenant+"/"+email)
	cacheMu.Unlock()
}

var tokenRe = regexp.MustCompile(`token=([A-Za-z0-9%._~-]+)`)

// MailToken returns the token from the latest email to addr (invite or reset link).
func MailToken(t testing.TB, addr string) string {
	t.Helper()
	lm, ok := core.Mail().(*core.LogMailer)
	require.True(t, ok, "log mailer expected")
	m, ok := lm.LastTo(addr)
	require.True(t, ok, "no mail to %s", addr)
	g := tokenRe.FindStringSubmatch(m.Body)
	require.Len(t, g, 2, m.Body)
	tok, err := url.QueryUnescape(g[1])
	require.NoError(t, err)
	return tok
}

// NewUser creates a user through the admin API as owner, completes the invite with a
// fresh password and returns the email and password.
func NewUser(t testing.TB, tenant string, roles ...string) (email, password string) {
	t.Helper()
	owner := Demo(t, tenant, ownerEmail(tenant))
	email = fmt.Sprintf("u%s@%s.test", Unique(), tenant)
	password = "Str0ng-Pass-" + Unique() + "!"
	r := Do(t, Req{Method: "POST", Path: "/admin/users", Token: owner.Access, Tenant: tenant, Body: map[string]any{"email": email, "name": "Test User", "roles": roles}})
	require.Equal(t, 201, r.Status, string(r.Body))
	rr := Do(t, Req{Method: "POST", Path: "/auth/password/reset", Tenant: tenant, Body: map[string]any{"token": MailToken(t, email), "password": password}})
	require.Equal(t, 200, rr.Status, string(rr.Body))
	return email, password
}

func ownerEmail(tenant string) string {
	if tenant == "acme" {
		return "admin@acme.test"
	}
	return "owner@cray.test"
}

// Platform logs the seeded super admin in (always MFA).
func Platform(t testing.TB) Tokens {
	t.Helper()
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if tk, ok := cache["platform"]; ok {
		return tk
	}
	tk := platformLogin(t)
	cache["platform"] = tk
	return tk
}

func platformLogin(t testing.TB) Tokens {
	t.Helper()
	r := Do(t, Req{Method: "POST", Path: "/platform/auth/login", Body: map[string]any{"email": SuperEmail, "password": DemoPassword, "token_delivery": "body"}})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, true, r.JSON()["mfa_required"])
	mr := Do(t, Req{Method: "POST", Path: "/platform/auth/mfa/verify", Body: map[string]any{"mfa_token": r.Str("mfa_token"), "code": Code(t), "token_delivery": "body"}})
	require.Equal(t, 200, mr.Status, string(mr.Body))
	return tokensFrom(mr)
}

// TenantID looks a tenant up by slug.
func TenantID(t testing.TB, slug string) uuid.UUID {
	t.Helper()
	ti, err := core.TenantBySlug(context.Background(), slug)
	require.NoError(t, err)
	return ti.ID
}
