package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func testKeys(t *testing.T, ids ...string) []DataKey {
	var ks []DataKey
	for _, id := range ids {
		ks = append(ks, DataKey{ID: id, Key: RandomBytes(32)})
	}
	return ks
}

func TestCryptoRoundTripAndBinding(t *testing.T) {
	c, err := NewCrypto(testKeys(t, "k1"))
	require.NoError(t, err)
	ta, tb := uuid.New(), uuid.New()
	env, err := c.EncryptString(ta, "people.bank.account", "0123456789")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(env, "enc:v1:k1:"))
	require.NotContains(t, env, "0123456789")
	got, err := c.DecryptString(ta, "people.bank.account", env)
	require.NoError(t, err)
	require.Equal(t, "0123456789", got)

	// bound to tenant and label
	_, err = c.DecryptString(tb, "people.bank.account", env)
	require.Error(t, err, "another tenant must not decrypt")
	_, err = c.DecryptString(ta, "people.bank.other", env)
	require.Error(t, err, "another label must not decrypt")
	// tampering is detected
	raw := []byte(env)
	raw[len(raw)-3] ^= 1
	_, err = c.Decrypt(ta, "people.bank.account", string(raw))
	require.Error(t, err)
	_, err = c.Decrypt(ta, "x", "not-an-envelope")
	require.Error(t, err)
	_, err = c.Decrypt(ta, "x", "enc:v1:unknown:AAAA")
	require.Error(t, err)

	// nonces are random
	env2, _ := c.EncryptString(ta, "people.bank.account", "0123456789")
	require.NotEqual(t, env, env2)

	kid, err := ParseKeyID(env)
	require.NoError(t, err)
	require.Equal(t, "k1", kid)
	_, err = ParseKeyID("plain")
	require.Error(t, err)
	_, err = ParseKeyID("enc:v1:")
	require.Error(t, err)
	require.Equal(t, "k1", c.ActiveKeyID())

	// distinct per-tenant keys
	k1, err := c.DeriveTenantKey("k1", ta)
	require.NoError(t, err)
	k2, _ := c.DeriveTenantKey("k1", tb)
	require.NotEqual(t, k1, k2)
	require.Len(t, k1, 32)
	_, err = c.DeriveTenantKey("nope", ta)
	require.Error(t, err)
}

func TestCryptoKeyRotation(t *testing.T) {
	old := testKeys(t, "old")
	oldC, _ := NewCrypto(old)
	tid := uuid.New()
	env, _ := oldC.EncryptString(tid, "l", "secret-value")

	rotated, err := NewCrypto(append(testKeys(t, "new"), old...))
	require.NoError(t, err)
	got, err := rotated.DecryptString(tid, "l", env)
	require.NoError(t, err, "old keys keep decrypting after rotation")
	require.Equal(t, "secret-value", got)
	re, err := rotated.Rewrap(tid, "l", env)
	require.NoError(t, err)
	kid, _ := ParseKeyID(re)
	require.Equal(t, "new", kid)
	got, _ = rotated.DecryptString(tid, "l", re)
	require.Equal(t, "secret-value", got)

	_, err = NewCrypto(nil)
	require.Error(t, err)
	bad := []DataKey{{ID: "short", Key: []byte("short")}}
	_, err = NewCrypto(bad)
	require.Error(t, err)
}

func TestBlindIndexMaskAndHMAC(t *testing.T) {
	c, _ := NewCrypto(testKeys(t, "k1"))
	ta, tb := uuid.New(), uuid.New()
	require.Equal(t, c.BlindIndex(ta, "nin", "A123"), c.BlindIndex(ta, "nin", "A123"))
	require.NotEqual(t, c.BlindIndex(ta, "nin", "A123"), c.BlindIndex(tb, "nin", "A123"))
	require.NotEqual(t, c.BlindIndex(ta, "nin", "A123"), c.BlindIndex(ta, "nin", "A124"))

	require.Equal(t, "******6789", MaskTail("0123456789", 4))
	require.Equal(t, "***", MaskTail("abc", 4))
	require.Equal(t, "", MaskTail("", 4))

	key := []byte("k")
	mac := HMACSHA256(key, []byte("msg"))
	require.True(t, VerifyHMAC(key, []byte("msg"), mac))
	require.False(t, VerifyHMAC(key, []byte("msG"), mac))
	require.Equal(t, HMACHex(key, "msg"), HMACHex(key, "msg"))
	require.True(t, ConstantTimeEqual("a", "a"))
	require.False(t, ConstantTimeEqual("a", "b"))
	require.True(t, ConstantTimeEqualBytes([]byte("a"), []byte("a")))
	require.Len(t, RandomBytes(16), 16)
	require.NotEqual(t, RandomToken(16), RandomToken(16))
	require.NotEqual(t, DeriveKey("s", "a"), DeriveKey("s", "b"))
	require.Len(t, SHA256Hex("x"), 64)
}

func TestPasswordHasher(t *testing.T) {
	h := NewPasswordHasher("pepper-pepper-pepper", 8192, 1, 1)
	enc, err := h.Hash("Correct-Horse-9!")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(enc, "$argon2id$"))
	ok, rehash := h.Verify("Correct-Horse-9!", enc)
	require.True(t, ok)
	require.False(t, rehash)
	ok, _ = h.Verify("wrong", enc)
	require.False(t, ok)
	ok, _ = h.Verify("x", "garbage")
	require.False(t, ok)
	// a different pepper never verifies
	other := NewPasswordHasher("another-pepper-xxxx", 8192, 1, 1)
	ok, _ = other.Verify("Correct-Horse-9!", enc)
	require.False(t, ok)
	// stronger parameters request a rehash
	stronger := NewPasswordHasher("pepper-pepper-pepper", 16384, 2, 1)
	ok, rehash = stronger.Verify("Correct-Horse-9!", enc)
	require.True(t, ok)
	require.True(t, rehash)
	h.DummyVerify("anything")
}

func TestPasswordPolicy(t *testing.T) {
	for pw, bad := range map[string]bool{
		"short1A!":               true,
		"password1234":           true,
		"alllowercaseletters":    true,
		"Correct-Horse-9!":       false,
		"tunde.bello-Pass1!":     true, // contains email name
		strings.Repeat("a", 200): true,
	} {
		err := ValidatePasswordPolicy(pw, "tunde.bello@cray.test")
		if bad {
			require.Error(t, err, pw)
		} else {
			require.NoError(t, err, pw)
		}
	}
}

func TestTOTPVectorsAndReplay(t *testing.T) {
	// RFC 6238 SHA1 test vector, secret "12345678901234567890" in base32
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	code, err := totpAt(secret, 59/30)
	require.NoError(t, err)
	require.Equal(t, "287082", code) // 6 digit truncation of 94287082
	_, err = totpAt("!!!notbase32", 1)
	require.Error(t, err)

	now := time.Unix(1_700_000_000, 0)
	c, _ := TOTPCode(secret, now)
	step, ok := VerifyTOTP(secret, c, now, 0)
	require.True(t, ok)
	_, ok = VerifyTOTP(secret, c, now, step)
	require.False(t, ok, "same step is a replay")
	_, ok = VerifyTOTP(secret, "12345", now, 0)
	require.False(t, ok)
	_, ok = VerifyTOTP(secret, "000000", now, 0)
	require.False(t, ok)
	prev, _ := TOTPCode(secret, now.Add(-30*time.Second))
	_, ok = VerifyTOTP(secret, prev, now, 0)
	require.True(t, ok, "one step of drift is tolerated")
	far, _ := TOTPCode(secret, now.Add(-5*time.Minute))
	_, ok = VerifyTOTP(secret, far, now, 0)
	require.False(t, ok)
	require.Contains(t, TOTPURI("Happy People", "a@b.co", secret), "otpauth://totp/")
	require.NotEmpty(t, NewTOTPSecret())
}

func TestMemoryLimiter(t *testing.T) {
	l := NewMemoryLimiter()
	defer l.Close()
	now := time.Now()
	l.now = func() time.Time { return now }
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		r, err := l.Allow(ctx, "k", 3, time.Minute)
		require.NoError(t, err)
		require.True(t, r.Allowed)
	}
	r, _ := l.Allow(ctx, "k", 3, time.Minute)
	require.False(t, r.Allowed)
	require.Greater(t, r.RetryAfter, time.Duration(0))
	// other keys unaffected, reset clears, window expiry clears
	r, _ = l.Allow(ctx, "other", 3, time.Minute)
	require.True(t, r.Allowed)
	require.NoError(t, l.Reset(ctx, "k"))
	r, _ = l.Allow(ctx, "k", 3, time.Minute)
	require.True(t, r.Allowed)
	for i := 0; i < 5; i++ {
		l.Allow(ctx, "e", 1, time.Second)
	}
	now = now.Add(2 * time.Second)
	r, _ = l.Allow(ctx, "e", 1, time.Second)
	require.True(t, r.Allowed)
	l.Close()
	l.Close()

	SetRateLimiter(NewMemoryLimiter())
	require.NoError(t, CheckRate(ctx, "unit", 1, time.Minute))
	err := CheckRate(ctx, "unit", 1, time.Minute)
	require.Error(t, err)
	require.Equal(t, 429, AsAppError(err).Status)
	require.NotEmpty(t, AsAppError(err).retryHeader())
}

type failingLimiter struct{}

func (failingLimiter) Allow(context.Context, string, int, time.Duration) (RateResult, error) {
	return RateResult{}, errors.New("redis down")
}
func (failingLimiter) Reset(context.Context, string) error { return nil }

func TestRateLimiterFailsClosed(t *testing.T) {
	prev := Limiter()
	defer SetRateLimiter(prev)
	SetRateLimiter(failingLimiter{})
	require.Error(t, CheckRate(context.Background(), "k", 100, time.Minute))
}

func TestErrors(t *testing.T) {
	e := ErrNotFound("User")
	require.Equal(t, 404, e.Status)
	require.Contains(t, e.Error(), "User")
	inner := errors.New("db exploded: password=hunter2")
	ie := ErrInternal(inner)
	require.Equal(t, 500, ie.Status)
	require.NotContains(t, ie.Message, "hunter2", "internal details never reach the client")
	require.ErrorIs(t, ie, inner)
	require.Equal(t, ie, AsAppError(ie))
	require.Equal(t, 500, AsAppError(errors.New("x")).Status)
	d := ErrConflict("dup").WithDetail("field", "email")
	require.Equal(t, "email", d.Details["field"])
	for _, c := range []struct {
		e    *AppError
		code int
	}{{ErrBadRequest("x"), 400}, {ErrUnauthenticated("x"), 401}, {ErrForbidden("x"), 403}, {ErrConflict("x"), 409},
		{ErrPayloadTooLarge(), 413}, {ErrUnsupportedMedia(), 415}, {ErrValidation(map[string]string{"a": "b"}), 422}, {ErrRateLimited(3), 429}} {
		require.Equal(t, c.code, c.e.Status)
	}
}

func TestValidationHelpers(t *testing.T) {
	require.True(t, IsSlug("acme-uk"))
	for _, s := range []string{"A", "ab", "-abc", "abc-", "has space", "UPPER", strings.Repeat("a", 50)} {
		require.False(t, IsSlug(s), s)
	}
	type in struct {
		Name  string `json:"name" validate:"required,notblank,max=5"`
		Email string `json:"email" validate:"required,email"`
		Slug  string `json:"slug" validate:"omitempty,slug"`
	}
	err := Validate(&in{Name: "   ", Email: "bad", Slug: "No Good"})
	require.Error(t, err)
	f := AsAppError(err).Details["fields"].(map[string]string)
	require.Contains(t, f, "name")
	require.Contains(t, f, "email")
	require.Contains(t, f, "slug")
	require.NoError(t, Validate(&in{Name: "ok", Email: "a@b.co"}))
	require.Error(t, Validate(&in{Name: "toolongname", Email: "a@b.co"}))

	dec := func(body, ct string) error {
		r := httptest.NewRequest("POST", "/x", strings.NewReader(body))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		var v in
		return DecodeJSONRequest(r, &v)
	}
	require.NoError(t, dec(`{"name":"a","email":"a@b.co"}`, "application/json"))
	require.NoError(t, dec(`{"name":"a","email":"a@b.co"}`, "application/json; charset=utf-8"))
	require.Equal(t, 415, AsAppError(dec(`{}`, "text/plain")).Status)
	require.Equal(t, 400, AsAppError(dec(`{`, "application/json")).Status)
	require.Equal(t, 400, AsAppError(dec(`{} {}`, "application/json")).Status, "trailing data rejected")
	require.Equal(t, 422, AsAppError(dec(`{"nope":1}`, "application/json")).Status, "unknown fields rejected")
	require.Equal(t, 422, AsAppError(dec(`{"name":5}`, "application/json")).Status, "wrong types rejected")
	require.Equal(t, 413, AsAppError(dec(`{"name":"`+strings.Repeat("a", 2<<20)+`"}`, "application/json")).Status)
}

func TestLoggingRedaction(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: redactAttr}))
	l.Info("x", "password", "hunter2", "refresh_token", "abc", "Authorization", "Bearer zzz", "salary", 100, "request_id", "r1", "email_domain", "cray.test")
	out := buf.String()
	for _, secret := range []string{"hunter2", "abc", "zzz"} {
		require.NotContains(t, out, secret)
	}
	require.Contains(t, out, "r1")
	require.Contains(t, out, "cray.test")
	require.NotNil(t, Log())
	require.NotNil(t, LogFor(context.Background()))
}

func TestConfigValidate(t *testing.T) {
	good := func() *Config {
		return &Config{Env: "production", JWTSecret: strings.Repeat("j", 40), PasswordPepper: strings.Repeat("p", 20), DataKeys: []DataKey{{ID: "k1", Key: RandomBytes(32)}},
			AppDomain: "cray.example", CORSOrigins: []string{"https://app.cray.example"}, CookieSecure: true, ArgonMemoryKB: 19456, ArgonTime: 2, ArgonThreads: 1}
	}
	require.NoError(t, good().Validate())
	for name, mutate := range map[string]func(*Config){
		"weak jwt":      func(c *Config) { c.JWTSecret = "short" },
		"weak pepper":   func(c *Config) { c.PasswordPepper = "x" },
		"no data key":   func(c *Config) { c.DataKeys = nil },
		"no domain":     func(c *Config) { c.AppDomain = "" },
		"no cors":       func(c *Config) { c.CORSOrigins = nil },
		"wildcard cors": func(c *Config) { c.CORSOrigins = []string{"*"} },
		"unsafe role":   func(c *Config) { c.AllowUnsafeDBRole = true },
		"insecure ck":   func(c *Config) { c.CookieSecure = false },
		"debug":         func(c *Config) { c.Debug = true },
		"argon":         func(c *Config) { c.ArgonTime = 0 },
	} {
		c := good()
		mutate(c)
		require.Error(t, c.Validate(), name)
	}
	dev := good()
	dev.Env, dev.CookieSecure, dev.AppDomain, dev.CORSOrigins = "local", false, "", nil
	require.NoError(t, dev.Validate())
	require.True(t, dev.IsDev())
	require.False(t, dev.IsProd())
	require.Contains(t, dev.DSN(), "postgres")
	dev.DBURL = "postgres://u:p@h/db"
	require.Equal(t, "postgres://u:p@h/db", dev.DSN())
	require.NotEmpty(t, dev.MigrateDSN())
}

func TestEnvHelpers(t *testing.T) {
	t.Setenv("T_STR", "v")
	t.Setenv("T_INT", "42")
	t.Setenv("T_BAD", "x")
	t.Setenv("T_BOOL", "true")
	t.Setenv("T_DUR", "90s")
	t.Setenv("T_DURN", "45")
	t.Setenv("T_LIST", "a, b ,,c")
	require.Equal(t, "v", Env("T_STR", "d"))
	require.Equal(t, "d", Env("T_MISSING", "d"))
	require.Equal(t, 42, EnvInt("T_INT", 1))
	require.Equal(t, 1, EnvInt("T_BAD", 1))
	require.True(t, EnvBool("T_BOOL", false))
	require.True(t, EnvBool("T_BAD", true))
	require.Equal(t, 90*time.Second, EnvDuration("T_DUR", 0))
	require.Equal(t, 45*time.Second, EnvDuration("T_DURN", 0))
	require.Equal(t, time.Minute, EnvDuration("T_BAD", time.Minute))
	require.Equal(t, []string{"a", "b", "c"}, EnvList("T_LIST"))

	k := base64.StdEncoding.EncodeToString(RandomBytes(32))
	ks, err := parseDataKeys(k, "k2", "k1:"+k)
	require.NoError(t, err)
	require.Len(t, ks, 2)
	_, err = parseDataKeys("not-base64-32", "k", "")
	require.Error(t, err)
	_, err = parseDataKeys(k, "k", "missingcolon")
	require.Error(t, err)
	_, err = parseDataKeys(k, "k", "id:short")
	require.Error(t, err)
}

func TestClientIPTrustsOnlyConfiguredProxies(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.9:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7")
	require.Equal(t, "203.0.113.9", ClientIP(r, 0), "XFF ignored without trusted proxies")
	require.Equal(t, "198.51.100.7", ClientIP(r, 1), "client-supplied prefix cannot spoof")
	require.Equal(t, "6.6.6.6", ClientIP(r, 2))
	require.Equal(t, "203.0.113.9", ClientIP(r, 5), "too few entries falls back to the socket address")
	r.Header.Set("X-Forwarded-For", "garbage")
	require.Equal(t, "203.0.113.9", ClientIP(r, 1))
	r.RemoteAddr = "noport"
	require.Equal(t, "noport", ClientIP(r, 0))
}

func TestClientIPHopCounts(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:4000"
	// browser sent a forged entry, the edge appended the real client, the web proxy appended the edge
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7, 100.64.0.1")
	require.Equal(t, "10.0.0.2", ClientIP(r, 0))
	require.Equal(t, "100.64.0.1", ClientIP(r, 1))
	require.Equal(t, "198.51.100.7", ClientIP(r, 2), "two trusted hops reach the real client, not the forged prefix")
	require.Equal(t, "6.6.6.6", ClientIP(r, 3))
	require.Equal(t, "10.0.0.2", ClientIP(r, 4))
	// several header lines count as one chain, IPv6 is normalised
	r.Header.Del("X-Forwarded-For")
	r.Header.Add("X-Forwarded-For", "6.6.6.6")
	r.Header.Add("X-Forwarded-For", "2001:db8:0:0:0:0:0:1")
	require.Equal(t, "2001:db8::1", ClientIP(r, 1))
	require.Equal(t, "6.6.6.6", ClientIP(r, 2))
}

func TestTrustedHopsDefaults(t *testing.T) {
	require.Equal(t, 1, DefaultTrustedHops("production"))
	require.Equal(t, 1, DefaultTrustedHops("staging"))
	require.Equal(t, 0, DefaultTrustedHops("local"))
	require.Equal(t, 0, DefaultTrustedHops("test"))
}

func TestCompressible(t *testing.T) {
	require.True(t, compressible("application/json; charset=utf-8"))
	require.True(t, compressible("text/csv"))
	require.False(t, compressible("image/png"))
	require.False(t, compressible("application/zip"))
}

func TestScopes(t *testing.T) {
	uid, ent1, ent2 := uuid.New(), uuid.New(), uuid.New()
	p := &Principal{UserID: uid, grants: map[string]*permGrant{
		"people:read":  {Group: true},
		"people:write": {Entities: map[uuid.UUID]bool{ent1: true, ent2: true}},
	}}
	_, ok := p.ScopeFor("payroll:run")
	require.False(t, ok, "no grant means deny")
	g, ok := p.ScopeFor("people:read")
	require.True(t, ok)
	require.Equal(t, ScopeGroup, g.Kind)
	sql, args := g.SQL("t.user_id", "t.entity_id", 1)
	require.Equal(t, "TRUE", sql)
	require.Empty(t, args)
	e, _ := p.ScopeFor("people:write")
	require.Equal(t, ScopeEntity, e.Kind)
	require.Len(t, e.Entities, 2)
	sql, args = e.SQL("t.user_id", "t.entity_id", 3)
	require.Contains(t, sql, "$3")
	require.NotEmpty(t, args)
	sql, _ = e.SQL("t.user_id", "", 1)
	require.Equal(t, "FALSE", sql)
	sql, _ = Scope{Kind: ScopeEntity}.SQL("u", "e", 1)
	require.Equal(t, "FALSE", sql)
	sql, _ = Scope{Kind: ScopeKind("bogus")}.SQL("u", "e", 1)
	require.Equal(t, "FALSE", sql, "unknown scope fails closed")

	s := SelfScope(p)
	sql, args = s.SQL("t.user_id", "", 2)
	require.Equal(t, "t.user_id = $2", sql)
	require.Equal(t, []any{uid}, args)
	rp := ReportsScope(p)
	sql, _ = rp.SQL("t.user_id", "", 1)
	require.Contains(t, sql, "manager_user_id")

	other := uuid.New()
	require.True(t, s.Allows(uid, nil, false))
	require.False(t, s.Allows(other, nil, true))
	require.True(t, rp.Allows(other, nil, true))
	require.False(t, rp.Allows(other, nil, false))
	require.True(t, g.Allows(other, nil, false))
	require.True(t, e.Allows(other, &ent1, false))
	require.False(t, e.Allows(other, &other, false))
	require.False(t, e.Allows(other, nil, false))
	require.False(t, Scope{Kind: ScopeKind("bogus")}.Allows(uid, nil, true))

	require.True(t, p.Has("people:read"))
	require.False(t, p.Has("nope"))
	require.Equal(t, []string{"people:read", "people:write"}, p.Permissions())
	p.Roles = []string{"hr_admin"}
	require.True(t, p.HasRole("hr_admin"))
	require.False(t, p.HasRole("finance"))
}

func TestImpersonationPathBlocklist(t *testing.T) {
	for _, p := range []string{"/api/v1/me/payslips", "/api/v1/admin/payroll/runs", "/api/v1/admin/payroll", "/api/v1/people/1/bank", "/api/v1/people/1/salary", "/api/v1/me/loans", "/api/v1/admin/payroll/statutory"} {
		require.True(t, impersonationBlocked.MatchString(p), p)
	}
	for _, p := range []string{"/api/v1/feed", "/api/v1/admin/users", "/api/v1/admin/tenant", "/api/v1/people/1"} {
		require.False(t, impersonationBlocked.MatchString(p), p)
	}
	require.True(t, isUnsafeMethod("POST"))
	require.True(t, isUnsafeMethod("DELETE"))
	require.False(t, isUnsafeMethod("GET"))
	require.False(t, isUnsafeMethod("OPTIONS"))
}

func TestChainHashDeterministicAndOrderSensitive(t *testing.T) {
	a := ChainHash(GenesisHash, "x", "y")
	require.Equal(t, a, ChainHash(GenesisHash, "x", "y"))
	require.NotEqual(t, a, ChainHash(GenesisHash, "y", "x"))
	require.NotEqual(t, a, ChainHash(GenesisHash, "xy"), "field boundaries are part of the hash")
	require.NotEqual(t, a, ChainHash("other", "x", "y"))
	ts := TimestampString(time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC))
	require.Contains(t, ts, "2026-01-02")
}

func TestDiffAndMasking(t *testing.T) {
	before := map[string]any{"name": "A", "salary": "100", "same": 1}
	after := map[string]any{"name": "B", "salary": "200", "same": 1, "new": true}
	b, a := Diff(before, after)
	require.NotContains(t, b, "same")
	require.Equal(t, "B", a["name"])
	require.Contains(t, a, "new")
	id := uuid.New()
	require.NotNil(t, uuidStr(&id))
	require.Equal(t, `a\%b\_c`, EscapeLike(`a%b_c`))
	require.Equal(t, "é", Truncate("éé", 2))
	require.Equal(t, "a@b.co", NormalizeEmail("  A@B.co "))
	require.Contains(t, KnownModules(), "content")
	m := ParseJSONMap([]byte(`{"a":1}`))
	require.EqualValues(t, 1, m["a"])
	require.Empty(t, ParseJSONMap([]byte(`bad`)))
}

func TestMailer(t *testing.T) {
	m := NewLogMailer(false)
	require.NoError(t, m.Send(context.Background(), Message{To: "A@b.co", Subject: "s", Body: "b"}))
	require.Len(t, m.Outbox(), 1)
	got, ok := m.LastTo("a@B.co")
	require.True(t, ok)
	require.Equal(t, "s", got.Subject)
	_, ok = m.LastTo("none@b.co")
	require.False(t, ok)
	for i := 0; i < 600; i++ {
		_ = m.Send(context.Background(), Message{To: "x@y.z"})
	}
	require.LessOrEqual(t, len(m.Outbox()), 500, "outbox is bounded")
	s := NewSMTPMailer("127.0.0.1:1", "u", "p", "from@x.test")
	require.Error(t, s.Send(context.Background(), Message{To: "a@b.co", Subject: "x", Body: "y"}))
	require.Error(t, s.Send(context.Background(), Message{To: "bad\r\nBcc: evil@x.test", Subject: "x", Body: "y"}), "header injection is refused")
}

func TestModuleRanges(t *testing.T) {
	for _, name := range []string{"core", "platform", "people", "content", "lifecycle", "reports"} {
		r, ok := moduleRanges[name]
		require.True(t, ok, name)
		require.Less(t, r[0], r[1])
	}
	// ranges never overlap
	for a, ra := range moduleRanges {
		for b, rb := range moduleRanges {
			if a != b {
				require.True(t, ra[1] < rb[0] || rb[1] < ra[0], "%s and %s overlap", a, b)
			}
		}
	}
	_ = http.StatusOK
}

func TestLoginAccountBudgetKnob(t *testing.T) {
	local := &Config{Env: "local", LoginAttemptsPerAccount: 500, LoginAccountWindow: time.Minute}
	require.Equal(t, 500, loginAcctLimit(local))
	require.Equal(t, time.Minute, loginAcctWindow(local))
	// never below the secure default, never longer than it, and ignored entirely in production-like environments
	require.Equal(t, 10, loginAcctLimit(&Config{Env: "local", LoginAttemptsPerAccount: 3}))
	require.Equal(t, 15*time.Minute, loginAcctWindow(&Config{Env: "local", LoginAccountWindow: time.Hour}))
	for _, env := range []string{"production", "staging"} {
		prod := &Config{Env: env, LoginAttemptsPerAccount: 100000, LoginAccountWindow: time.Second}
		require.Equal(t, 10, loginAcctLimit(prod), env)
		require.Equal(t, 15*time.Minute, loginAcctWindow(prod), env)
	}
	require.Equal(t, 10, loginAcctLimit(nil))
}
