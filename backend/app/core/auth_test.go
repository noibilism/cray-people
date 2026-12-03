package core_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestLoginAndMe(t *testing.T) {
	tk := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	require.NotEmpty(t, tk.Access)
	r := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: tk.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me"}).Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: "garbage"}).Status)
}

func TestMeCarriesEmployeeID(t *testing.T) {
	tk := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	r := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: tk.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	var me struct {
		User map[string]any `json:"user"`
	}
	require.NoError(t, json.Unmarshal(r.Body, &me))
	user := me.User
	require.NotEmpty(t, user["employee_id"], "a login linked to an employee record exposes employee_id: %s", string(r.Body))
	// the owner login has no employee record: the field is simply absent
	o := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: testkit.Demo(t, "cray", "owner@cray.test").Access})
	require.Equal(t, 200, o.Status, string(o.Body))
}

func TestLoginErrorsAreGeneric(t *testing.T) {
	bad := func(tenant, email, pw, ip string) *testkit.Resp {
		return testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: tenant, IP: ip, Body: map[string]any{"email": email, "password": pw}})
	}
	a := bad("cray", "tunde.bello@cray.test", "wrong-password-1", "10.1.0.1")
	b := bad("cray", "nobody@cray.test", "wrong-password-1", "10.1.0.2")
	c := bad("no-such-tenant", "nobody@cray.test", "wrong-password-1", "10.1.0.3")
	for _, r := range []*testkit.Resp{a, b, c} {
		require.Equal(t, 401, r.Status, string(r.Body))
		require.Equal(t, "unauthenticated", r.ErrCode())
	}
	require.Equal(t, a.JSON()["error"].(map[string]any)["message"], b.JSON()["error"].(map[string]any)["message"])
	require.Equal(t, a.JSON()["error"].(map[string]any)["message"], c.JSON()["error"].(map[string]any)["message"])
}

func TestLoginValidationStrict(t *testing.T) {
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Raw: []byte(`{"email":"a@b.co","password":"x","evil":1}`)})
	require.Equal(t, 422, r.Status, string(r.Body))
	r = testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Raw: []byte(`{"email":"not-an-email","password":"x"}`)})
	require.Equal(t, 422, r.Status, string(r.Body))
	r = testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Raw: []byte(`{bad json`)})
	require.Equal(t, 400, r.Status)
}

func TestLockoutAfterRepeatedFailures(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	for i := 0; i < 5; i++ {
		r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", IP: "10.2.0.1", Body: map[string]any{"email": email, "password": "wrong-password-xx"}})
		require.Equal(t, 401, r.Status, string(r.Body))
	}
	// the correct password is now refused while locked, with the same generic error
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", IP: "10.2.0.2", Body: map[string]any{"email": email, "password": pw}})
	require.Equal(t, 401, r.Status, string(r.Body))
	require.Equal(t, "unauthenticated", r.ErrCode())
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	tk := testkit.Login(t, "cray", email, pw)
	require.NotEmpty(t, tk.Refresh)

	r1 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: "cray", Body: map[string]any{"refresh_token": tk.Refresh, "token_delivery": "body"}})
	require.Equal(t, 200, r1.Status, string(r1.Body))
	newRefresh := r1.Str("refresh_token")
	newAccess := r1.Str("access_token")
	require.NotEmpty(t, newRefresh)
	require.NotEqual(t, tk.Refresh, newRefresh)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: newAccess}).Status)

	// replaying the old refresh token is theft: rejected and the whole session revoked
	r2 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: "cray", Body: map[string]any{"refresh_token": tk.Refresh, "token_delivery": "body"}})
	require.Equal(t, 401, r2.Status, string(r2.Body))
	r3 := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: "cray", Body: map[string]any{"refresh_token": newRefresh, "token_delivery": "body"}})
	require.Equal(t, 401, r3.Status, string(r3.Body))
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: newAccess}).Status, "access token of a revoked session must stop working")
}

func TestLogoutRevokesSession(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	tk := testkit.Login(t, "cray", email, pw)
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/logout", Token: tk.Access, Tenant: "cray", Body: map[string]any{"refresh_token": tk.Refresh}})
	require.Less(t, r.Status, 300, string(r.Body))
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: tk.Access}).Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: "cray", Body: map[string]any{"refresh_token": tk.Refresh, "token_delivery": "body"}}).Status)
}

func TestCookieDeliveryAndCSRF(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw}})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Empty(t, r.Str("access_token"), "cookie delivery must not put tokens in the body")
	var at, csrf *http.Cookie
	for _, c := range r.Cookies {
		switch c.Name {
		case "cray_at":
			at = c
			require.True(t, c.HttpOnly)
			require.Equal(t, http.SameSiteLaxMode, c.SameSite)
		case "cray_rt":
			require.True(t, c.HttpOnly)
			require.Equal(t, "/api/v1/auth", c.Path)
		case "cray_csrf":
			csrf = c
			require.False(t, c.HttpOnly, "csrf cookie must be readable by the SPA")
		}
	}
	require.NotNil(t, at)
	require.NotNil(t, csrf)

	// safe method with cookie only works
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/auth/me", Cookies: []*http.Cookie{at}}).Status)
	// unsafe method without CSRF header is refused
	body := map[string]any{"current_password": pw, "new_password": "An0ther-Str0ng-Pass!"}
	nr := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/change", Cookies: []*http.Cookie{at, csrf}, Body: body})
	require.Equal(t, 403, nr.Status, string(nr.Body))
	// wrong header value is refused
	nr = testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/change", Cookies: []*http.Cookie{at, csrf}, Headers: map[string]string{"X-CSRF-Token": "forged"}, Body: body})
	require.Equal(t, 403, nr.Status, string(nr.Body))
	// correct double submit passes CSRF and reaches the handler
	nr = testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/change", Cookies: []*http.Cookie{at, csrf}, Headers: map[string]string{"X-CSRF-Token": csrf.Value}, Body: body})
	require.Equal(t, 200, nr.Status, string(nr.Body))
	// a cross-site origin is refused even with valid credentials
	nr = testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/change", Cookies: []*http.Cookie{at, csrf}, Headers: map[string]string{"X-CSRF-Token": csrf.Value, "Origin": "https://evil.example"}, Body: body})
	require.Equal(t, 403, nr.Status, string(nr.Body))
}

func TestPasswordPolicyAndForgotIsUniform(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	tk := testkit.Login(t, "cray", email, pw)
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/change", Token: tk.Access, Body: map[string]any{"current_password": pw, "new_password": "short"}})
	require.Equal(t, 422, r.Status, string(r.Body))
	r = testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/change", Token: tk.Access, Body: map[string]any{"current_password": "not-my-password", "new_password": "An0ther-Str0ng-Pass!"}})
	require.GreaterOrEqual(t, r.Status, 400)

	known := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/forgot", Tenant: "cray", IP: "10.3.0.1", Body: map[string]any{"email": email}})
	unknown := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/forgot", Tenant: "cray", IP: "10.3.0.2", Body: map[string]any{"email": "ghost@cray.test"}})
	require.Equal(t, known.Status, unknown.Status, "forgot must not reveal whether the account exists")
	require.Equal(t, string(known.Body), string(unknown.Body))

	// reset through the mailed token, then login with the new password; the token is single use
	tok := testkit.MailToken(t, email)
	np := "Br4nd-New-Pass-99!"
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/reset", Tenant: "cray", Body: map[string]any{"token": tok, "password": np}}).Status)
	require.Equal(t, 400, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/reset", Tenant: "cray", Body: map[string]any{"token": tok, "password": np + "x"}}).Status)
	require.NotEmpty(t, testkit.Login(t, "cray", email, np).Access)
}

func TestSessionsListAndRevoke(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	a := testkit.Login(t, "cray", email, pw)
	b := testkit.Login(t, "cray", email, pw)
	r := testkit.Do(t, testkit.Req{Path: "/auth/sessions", Token: a.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	list := r.List()
	require.GreaterOrEqual(t, len(list), 2)
	var other string
	for _, it := range list {
		m := it.(map[string]any)
		if m["current"] != true {
			other = m["id"].(string)
		}
	}
	require.NotEmpty(t, other)
	dr := testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/auth/sessions/" + other, Token: a.Access})
	require.Less(t, dr.Status, 300, string(dr.Body))
	// exactly one of the two sessions died
	sa := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: a.Access}).Status
	sb := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: b.Access}).Status
	require.ElementsMatch(t, []int{200, 401}, []int{sa, sb})
}

// SEC-014: logging out a cookie session needs the CSRF double-submit token; bearer logout does not.
func TestLogoutNeedsCSRFForCookieSessions(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw}})
	require.Equal(t, 200, r.Status, string(r.Body))
	var at, csrf *http.Cookie
	for _, c := range r.Cookies {
		switch c.Name {
		case "cray_at":
			at = c
		case "cray_csrf":
			csrf = c
		}
	}
	require.NotNil(t, at)
	require.NotNil(t, csrf)
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/logout", Cookies: []*http.Cookie{at, csrf}}).Status, "no CSRF header")
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/logout", Cookies: []*http.Cookie{at, csrf}, Headers: map[string]string{"X-CSRF-Token": "forged"}}).Status)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/auth/me", Cookies: []*http.Cookie{at}}).Status, "the session survives a forged logout")
	require.Equal(t, 204, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/logout", Cookies: []*http.Cookie{at, csrf}, Headers: map[string]string{"X-CSRF-Token": csrf.Value}}).Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Cookies: []*http.Cookie{at}}).Status)
}
