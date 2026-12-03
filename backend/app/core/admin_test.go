package core_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func owner(t *testing.T) testkit.Tokens { return testkit.Demo(t, "cray", "owner@cray.test") }

func TestAdminTenantGetAndPatch(t *testing.T) {
	o := owner(t)
	r := testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: o.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "cray", r.Data()["slug"])

	p := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/tenant", Token: o.Access, Body: map[string]any{
		"branding": map[string]any{"primary_color": "#0B2E66", "accent_color": "#F6CD58"},
		"settings": map[string]any{"mfa_policy": "optional", "retention_days": 365}}})
	require.Equal(t, 200, p.Status, string(p.Body))
	// unknown field and bad colour are rejected
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/tenant", Token: o.Access, Body: map[string]any{"plan_id": "enterprise"}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/tenant", Token: o.Access, Body: map[string]any{"branding": map[string]any{"logo_url": "javascript:alert(1)"}}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/tenant", Token: o.Access, Body: map[string]any{"settings": map[string]any{"retention_days": 1}}}).Status)
}

func TestReferenceDataCRUD(t *testing.T) {
	o := owner(t)
	code := "T" + testkit.Unique()
	type spec struct {
		path   string
		create map[string]any
		patch  map[string]any
	}
	for _, s := range []spec{
		{"entities", map[string]any{"code": code, "name": "Test Entity", "country": "ng", "currency": "ngn"}, map[string]any{"name": "Renamed Entity"}},
		{"departments", map[string]any{"code": code, "name": "Dept"}, map[string]any{"name": "Dept 2", "active": false}},
		{"grades", map[string]any{"code": code, "name": "Grade", "level": 3}, map[string]any{"level": 4}},
		{"locations", map[string]any{"code": code, "name": "Lagos HQ", "city": "Lagos", "country": "NG"}, map[string]any{"address": "1 Marina"}},
		{"cost-centres", map[string]any{"code": code, "name": "CC"}, map[string]any{"name": "CC 2"}},
	} {
		t.Run(s.path, func(t *testing.T) {
			c := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/" + s.path, Token: o.Access, Body: s.create})
			require.Equal(t, 201, c.Status, string(c.Body))
			id, _ := c.Data()["id"].(string)
			require.NotEmpty(t, id)
			// duplicate code conflicts
			require.Equal(t, 409, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/" + s.path, Token: o.Access, Body: s.create}).Status)
			u := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/" + s.path + "/" + id, Token: o.Access, Body: s.patch})
			require.Equal(t, 200, u.Status, string(u.Body))
			l := testkit.Do(t, testkit.Req{Path: "/admin/" + s.path + "?q=" + code + "&limit=5", Token: o.Access})
			require.Equal(t, 200, l.Status, string(l.Body))
			require.Contains(t, string(l.Body), id)
			// validation and unknown fields
			require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/" + s.path, Token: o.Access, Body: map[string]any{"name": "no code"}}).Status)
			require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/" + s.path + "/" + id, Token: o.Access, Body: map[string]any{"tenant_id": "00000000-0000-0000-0000-000000000000"}}).Status)
			require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/" + s.path + "/00000000-0000-0000-0000-000000000000", Token: o.Access, Body: s.patch}).Status)
			require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/" + s.path + "/not-a-uuid", Token: o.Access, Body: s.patch}).Status)
			// the other tenant cannot see or change it
			acme := testkit.Demo(t, "acme", "admin@acme.test")
			require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/" + s.path + "/" + id, Token: acme.Access, Body: s.patch}).Status)
			require.NotContains(t, string(testkit.Do(t, testkit.Req{Path: "/admin/" + s.path + "?q=" + code, Token: acme.Access}).Body), id)
		})
	}
	// pagination: page walk through entities returns each id once and reports the total
	seen := map[string]bool{}
	var total float64
	for page := 1; page < 30; page++ {
		r := testkit.Do(t, testkit.Req{Path: fmt.Sprintf("/admin/entities?limit=2&page=%d", page), Token: o.Access})
		require.Equal(t, 200, r.Status, string(r.Body))
		items := r.List()
		pg, _ := r.JSON()["page"].(map[string]any)
		total, _ = pg["total"].(float64)
		for _, it := range items {
			id := it.(map[string]any)["id"].(string)
			require.False(t, seen[id], "duplicate across pages")
			seen[id] = true
		}
		if len(items) < 2 {
			break
		}
	}
	require.GreaterOrEqual(t, len(seen), 7)
	require.Equal(t, int(total), len(seen))
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/entities?limit=100000", Token: o.Access}).Status, "oversized limit is clamped")
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Path: "/admin/entities?page=0", Token: o.Access}).Status)
}

func TestRolesAndUsersAdministration(t *testing.T) {
	o := owner(t)
	pl := testkit.Do(t, testkit.Req{Path: "/admin/permissions", Token: o.Access})
	require.Equal(t, 200, pl.Status, string(pl.Body))
	require.Contains(t, string(pl.Body), "settings")
	rl := testkit.Do(t, testkit.Req{Path: "/admin/roles", Token: o.Access})
	require.Equal(t, 200, rl.Status)
	require.Contains(t, string(rl.Body), "hr_admin")

	key := "custom_" + testkit.Unique()
	c := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/roles", Token: o.Access, Body: map[string]any{"key": key, "name": "Custom", "permissions": []string{"me:access", "people:read"}}})
	require.Equal(t, 201, c.Status, string(c.Body))
	rid, _ := c.Data()["id"].(string)
	require.Equal(t, 409, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/roles", Token: o.Access, Body: map[string]any{"key": key, "name": "Custom", "permissions": []string{"me:access"}}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/roles", Token: o.Access, Body: map[string]any{"key": key + "x", "name": "Bad", "permissions": []string{"not:a:perm"}}}).Status)
	up := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/roles/" + rid, Token: o.Access, Body: map[string]any{"name": "Custom 2", "permissions": []string{"me:access", "people:read", "people:write"}}})
	require.Equal(t, 200, up.Status, string(up.Body))

	// create a user, grant the custom role, manage it
	email := fmt.Sprintf("adm%s@cray.test", testkit.Unique())
	cu := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users", Token: o.Access, Body: map[string]any{"email": email, "name": "Managed User"}})
	require.Equal(t, 201, cu.Status, string(cu.Body))
	uid, _ := cu.Data()["id"].(string)
	require.Equal(t, 409, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users", Token: o.Access, Body: map[string]any{"email": email, "name": "Dup"}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users", Token: o.Access, Body: map[string]any{"email": email + "x", "name": "R", "roles": []string{"ghost_role"}}}).Status)

	sr := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + uid + "/roles", Token: o.Access, Body: map[string]any{"roles": []map[string]any{{"role": "employee"}, {"role": key}}}})
	require.Equal(t, 200, sr.Status, string(sr.Body))
	uniq := "Renamed" + testkit.Unique()
	pu := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/users/" + uid, Token: o.Access, Body: map[string]any{"name": "Managed " + uniq}})
	require.Equal(t, 200, pu.Status, string(pu.Body))
	lu := testkit.Do(t, testkit.Req{Path: "/admin/users?q=" + uniq + "&limit=10&status=invited", Token: o.Access})
	require.Equal(t, 200, lu.Status, string(lu.Body))
	require.Contains(t, string(lu.Body), uid)

	for _, a := range []string{"lock", "unlock", "reset-mfa", "resend-invite"} {
		r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + uid + "/" + a, Token: o.Access, Body: map[string]any{}})
		require.Less(t, r.Status, 300, "%s: %s", a, r.Body)
	}
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/00000000-0000-0000-0000-000000000009/lock", Token: o.Access, Body: map[string]any{}}).Status)

	// guard rails: nobody edits their own roles, and the last tenant owner cannot be demoted
	me := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: o.Access})
	myID := me.JSON()["user"].(map[string]any)["id"].(string)
	self := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + myID + "/roles", Token: o.Access, Body: map[string]any{"roles": []map[string]any{{"role": "employee"}}}})
	require.Equal(t, 403, self.Status, string(self.Body))
	require.GreaterOrEqual(t, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + myID + "/lock", Token: o.Access, Body: map[string]any{}}).Status, 400, "an admin cannot lock themselves out")
}

func TestNoPrivilegeEscalation(t *testing.T) {
	// an HR admin cannot hand out permissions they do not hold
	hr := testkit.Demo(t, "cray", "amina.okafor@cray.test")
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/roles", Token: hr.Access, Body: map[string]any{"key": "sneaky" + testkit.Unique(), "name": "Sneaky", "permissions": []string{"payroll:run"}}})
	require.Contains(t, []int{403, 422}, r.Status, string(r.Body))
}

func TestAuditEndpointsAndChain(t *testing.T) {
	o := owner(t)
	// generate a few entries
	for i := 0; i < 3; i++ {
		testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: o.Access, Body: map[string]any{"code": "AU" + testkit.Unique(), "name": "Audit dept"}})
	}
	l := testkit.Do(t, testkit.Req{Path: "/admin/audit?limit=10", Token: o.Access})
	require.Equal(t, 200, l.Status, string(l.Body))
	require.NotEmpty(t, l.List())
	f := testkit.Do(t, testkit.Req{Path: "/admin/audit?action=admin.department.create&limit=5", Token: o.Access})
	require.Equal(t, 200, f.Status, string(f.Body))
	require.Contains(t, string(f.Body), "admin.department.create")
	v := testkit.Do(t, testkit.Req{Path: "/admin/audit/verify", Token: o.Access})
	require.Equal(t, 200, v.Status, string(v.Body))
	require.Equal(t, true, v.Data()["ok"])
	require.NotContains(t, string(l.Body), "password_hash")
}

func TestNotifications(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	tk := testkit.Login(t, "cray", email, pw)
	me := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: tk.Access})
	uid := me.JSON()["user"].(map[string]any)["id"].(string)
	_ = uid
	l := testkit.Do(t, testkit.Req{Path: "/me/notifications?unread=true&limit=5", Token: tk.Access})
	require.Equal(t, 200, l.Status, string(l.Body))
	if items := l.List(); len(items) > 0 {
		id := items[0].(map[string]any)["id"].(string)
		require.Less(t, testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/notifications/" + id + "/read", Token: tk.Access, Body: map[string]any{}}).Status, 300)
	}
	require.Less(t, testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/notifications/read-all", Token: tk.Access, Body: map[string]any{}}).Status, 300)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/notifications/00000000-0000-0000-0000-000000000003/read", Token: tk.Access, Body: map[string]any{}}).Status)
}

func TestHealthAndHeaders(t *testing.T) {
	h := testkit.Do(t, testkit.Req{Path: "/healthz"})
	require.Equal(t, 200, h.Status)
	rd := testkit.Do(t, testkit.Req{Path: "/readyz"})
	require.Equal(t, 200, rd.Status, string(rd.Body))
	for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer"} {
		require.Equal(t, v, h.Header.Get(k), k)
	}
	require.NotEmpty(t, h.Header.Get("X-Request-Id"))
	require.Contains(t, h.Header.Get("Content-Security-Policy"), "default-src 'none'")
	// unknown route is a JSON 404 and never leaks internals
	nf := testkit.Do(t, testkit.Req{Path: "/does/not/exist"})
	require.Equal(t, 404, nf.Status)
	require.Equal(t, "not_found", nf.ErrCode(), string(nf.Body))
	_ = core.CodeNotFound
}

func TestCORSAllowlist(t *testing.T) {
	ok := testkit.Do(t, testkit.Req{Method: "OPTIONS", Path: "/auth/me", Headers: map[string]string{"Origin": "http://localhost:3001", "Access-Control-Request-Method": "GET"}})
	require.Less(t, ok.Status, 300)
	require.Equal(t, "http://localhost:3001", ok.Header.Get("Access-Control-Allow-Origin"))
	require.Equal(t, "true", ok.Header.Get("Access-Control-Allow-Credentials"))
	bad := testkit.Do(t, testkit.Req{Method: "OPTIONS", Path: "/auth/me", Headers: map[string]string{"Origin": "https://evil.example", "Access-Control-Request-Method": "GET"}})
	require.Empty(t, bad.Header.Get("Access-Control-Allow-Origin"))
	get := testkit.Do(t, testkit.Req{Path: "/feed", Headers: map[string]string{"Origin": "https://evil.example"}})
	require.Empty(t, get.Header.Get("Access-Control-Allow-Origin"))
}

func TestBodyLimitAndContentType(t *testing.T) {
	big := make([]byte, 2<<20)
	for i := range big {
		big[i] = 'a'
	}
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", IP: "10.70.0.1", Raw: append([]byte(`{"email":"a@b.co","password":"`), append(big, []byte(`"}`)...)...)})
	require.Equal(t, 413, r.Status, string(r.Body))
	ct := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", IP: "10.70.0.2", Raw: []byte(`{"email":"a@b.co","password":"x"}`), Headers: map[string]string{"Content-Type": "text/plain"}})
	require.Equal(t, 415, ct.Status, string(ct.Body))
}

// SEC-002: a settings-only admin must not reset MFA, lock, disable or demote users who hold permissions
// the admin lacks (tenant owner, finance and payroll approvers).
func TestSettingsAdminCannotActOnMorePrivilegedUsers(t *testing.T) {
	o := owner(t)
	hr := testkit.Demo(t, "cray", "amina.okafor@cray.test")
	idOf := func(email string) string {
		r := testkit.Do(t, testkit.Req{Path: "/admin/users?q=" + email + "&limit=5", Token: o.Access})
		require.Equal(t, 200, r.Status, string(r.Body))
		for _, it := range r.List() {
			m := it.(map[string]any)
			if m["email"] == email {
				return m["id"].(string)
			}
		}
		t.Fatalf("user %s not found", email)
		return ""
	}
	ownerID := idOf("owner@cray.test")
	financeID := idOf("ngozi.amadi@cray.test")
	for _, target := range []string{ownerID, financeID} {
		for _, a := range []string{"reset-mfa", "lock"} {
			r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + target + "/" + a, Token: hr.Access, Body: map[string]any{}})
			require.Equal(t, 403, r.Status, "%s on %s: %s", a, target, r.Body)
		}
		r := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/users/" + target, Token: hr.Access, Body: map[string]any{"status": "disabled"}})
		require.Equal(t, 403, r.Status, string(r.Body))
		r = testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + target + "/roles", Token: hr.Access, Body: map[string]any{"roles": []map[string]any{{"role": "employee"}}}})
		require.Equal(t, 403, r.Status, string(r.Body))
	}
	// the owner may still manage the finance user, and the HR admin may manage a peer with no more rights
	require.Equal(t, 204, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + financeID + "/unlock", Token: o.Access, Body: map[string]any{}}).Status)
	email, _ := testkit.NewUser(t, "cray", "employee")
	low := idOf(email)
	require.Equal(t, 204, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/users/" + low + "/reset-mfa", Token: hr.Access, Body: map[string]any{}}).Status)
}
