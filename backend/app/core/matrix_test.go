package core_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/facades"
	"crayhr/app/testkit"
)

var paramRe = regexp.MustCompile(`\{[^}]+\}|:[A-Za-z_]+`)

func concrete(p string) string {
	return paramRe.ReplaceAllString(p, "00000000-0000-0000-0000-000000000001")
}

// publicRoutes are the only routes reachable without a session.
var publicRoutes = map[string]bool{
	"POST /api/v1/auth/login": true, "POST /api/v1/auth/refresh": true, "POST /api/v1/auth/logout": true,
	"POST /api/v1/auth/password/forgot": true, "POST /api/v1/auth/password/reset": true,
	"POST /api/v1/auth/mfa/verify": true, "POST /api/v1/auth/mfa/enroll": true, "POST /api/v1/auth/mfa/confirm": true,
	"POST /api/v1/platform/auth/login": true, "POST /api/v1/platform/auth/mfa/verify": true,
	"POST /api/v1/platform/auth/mfa/enroll": true, "POST /api/v1/platform/auth/mfa/confirm": true,
	"POST /api/v1/platform/auth/refresh": true, "POST /api/v1/platform/auth/logout": true,
	"POST /api/v1/platform/auth/password/reset": true,
}

// Employee tokens must get 403 on every /admin route and be rejected on every /platform route;
// anonymous callers get 401 on everything that is not explicitly public.
func TestPermissionMatrix(t *testing.T) {
	testkit.Boot(t)
	emp := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	mgr := testkit.Demo(t, "cray", "kwame.mensah@cray.test")
	routes := facades.Route().GetRoutes()
	require.Greater(t, len(routes), 30)

	var admin, plat, other int
	for _, ri := range routes {
		method, path := strings.Split(ri.Method, "|")[0], ri.Path
		if !strings.HasPrefix(path, "/api/v1/") {
			continue
		}
		key := method + " " + path
		if strings.Contains(path, "/_t/") {
			continue // test probes
		}
		if method == "HEAD" || method == "OPTIONS" {
			continue
		}
		rel := strings.TrimPrefix(concrete(path), "/api/v1")
		var body any
		if method != "GET" && method != "DELETE" {
			body = map[string]any{}
		}
		call := func(token string) *testkit.Resp {
			return testkit.Do(t, testkit.Req{Method: method, Path: rel, Token: token, Body: body, Tenant: "cray", IP: "10.50.0.1"})
		}
		switch {
		case strings.HasPrefix(path, "/api/v1/admin/"):
			admin++
			require.Equal(t, 403, call(emp.Access).Status, "employee must get 403 on %s", key)
			require.Equal(t, 403, call(mgr.Access).Status, "manager without admin rights must get 403 on %s", key)
			require.Equal(t, 401, call("").Status, "anonymous must get 401 on %s", key)
		case strings.HasPrefix(path, "/api/v1/platform/"):
			plat++
			if publicRoutes[key] {
				continue
			}
			require.Equal(t, 401, call(emp.Access).Status, "tenant token must be rejected on %s", key)
			require.Equal(t, 401, call("").Status, "anonymous must get 401 on %s", key)
		default:
			other++
			if publicRoutes[key] || strings.Contains(path, "/public/") {
				continue
			}
			require.Equal(t, 401, call("").Status, "anonymous must get 401 on %s", key)
		}
	}
	require.Greater(t, admin, 15, "expected the admin routes to be enumerated")
	require.Greater(t, plat, 15)
	require.Greater(t, other, 10)
}

// An employee must be able to use the self service surface.
func TestEmployeeSelfServiceWorks(t *testing.T) {
	emp := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	for _, p := range []string{"/auth/me", "/feed", "/me/notifications"} {
		require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: p, Token: emp.Access}).Status, p)
	}
}

func TestAdminReadsNeedTheRightPermission(t *testing.T) {
	// finance holds admin permissions (so it passes RequireAnyAdmin) but not settings or user management
	fin := testkit.Demo(t, "cray", "ngozi.amadi@cray.test")
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/entities", Token: fin.Access, Body: map[string]any{"code": "X1", "name": "X", "country": "NG", "currency": "NGN"}}).Status)
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: fin.Access, Body: map[string]any{"title": "x"}}).Status)
}

func TestTenantIsolationThroughTheAPI(t *testing.T) {
	cray := testkit.Demo(t, "cray", "owner@cray.test")
	acme := testkit.Demo(t, "acme", "admin@acme.test")
	cu := testkit.Do(t, testkit.Req{Path: "/admin/users?limit=100", Token: cray.Access})
	au := testkit.Do(t, testkit.Req{Path: "/admin/users?limit=100", Token: acme.Access})
	require.Equal(t, 200, cu.Status)
	require.Equal(t, 200, au.Status)
	require.Contains(t, string(cu.Body), "cray.test")
	require.NotContains(t, string(cu.Body), "acme.test")
	require.Contains(t, string(au.Body), "acme.test")
	require.NotContains(t, string(au.Body), "cray.test")

	// a cray token presented with an acme host header is refused (tid cross-check)
	r := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: cray.Access, Tenant: "acme"})
	require.Contains(t, []int{401, 403}, r.Status, string(r.Body))
	// cray user ids are not addressable from acme
	for _, it := range cu.List() {
		id := it.(map[string]any)["id"].(string)
		require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/users/" + id, Token: acme.Access, Body: map[string]any{"name": "pwn"}}).Status)
		break
	}
}
