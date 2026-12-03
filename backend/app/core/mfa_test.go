package core_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func TestAdminMFAEnrolmentAndVerify(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray", core.RoleHRAdmin)
	login := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw, "token_delivery": "body"}})
	require.Equal(t, 200, login.Status, string(login.Body))
	require.Equal(t, true, login.JSON()["mfa_enrol_required"], "admins must enrol MFA before getting a session")
	require.Empty(t, login.Str("access_token"))
	step := login.Str("mfa_token")

	// no session may be used with the step token
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/admin/users", Token: step}).Status)

	enrol := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/enroll", Tenant: "cray", Body: map[string]any{"mfa_token": step}})
	require.Equal(t, 200, enrol.Status, string(enrol.Body))
	secret := enrol.Str("secret")
	require.NotEmpty(t, secret)

	now := time.Now()
	code, err := core.TOTPCode(secret, now)
	require.NoError(t, err)
	bad := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/confirm", Tenant: "cray", Body: map[string]any{"mfa_token": step, "code": "000000", "token_delivery": "body"}})
	require.Equal(t, 422, bad.Status, string(bad.Body))
	ok := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/confirm", Tenant: "cray", Body: map[string]any{"mfa_token": step, "code": code, "token_delivery": "body"}})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	codes, _ := ok.JSON()["recovery_codes"].([]any)
	require.Len(t, codes, 10)
	access := ok.Str("access_token")
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/users", Token: access}).Status)

	// second login: MFA required; a replay of the already used code is rejected
	l2 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw, "token_delivery": "body"}})
	require.Equal(t, true, l2.JSON()["mfa_required"])
	replay := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/verify", Tenant: "cray", Body: map[string]any{"mfa_token": l2.Str("mfa_token"), "code": code}})
	require.Equal(t, 401, replay.Status, "a TOTP code must not be accepted twice")
	next, _ := core.TOTPCode(secret, now.Add(30*time.Second))
	good := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/verify", Tenant: "cray", Body: map[string]any{"mfa_token": l2.Str("mfa_token"), "code": next, "token_delivery": "body"}})
	require.Equal(t, 200, good.Status, string(good.Body))

	// recovery codes work exactly once
	rc := codes[0].(string)
	l3 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw}})
	r1 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/verify", Tenant: "cray", Body: map[string]any{"mfa_token": l3.Str("mfa_token"), "recovery_code": rc, "token_delivery": "body"}})
	require.Equal(t, 200, r1.Status, string(r1.Body))
	l4 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw}})
	r2 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/verify", Tenant: "cray", Body: map[string]any{"mfa_token": l4.Str("mfa_token"), "recovery_code": rc}})
	require.Equal(t, 401, r2.Status)
}

func TestMFATokenIsNotAnAccessToken(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray", core.RoleITAdmin)
	login := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw}})
	tok := login.Str("mfa_token")
	require.NotEmpty(t, tok)
	for _, p := range []string{"/auth/me", "/admin/users", "/feed"} {
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: p, Token: tok}).Status, p)
	}
}
