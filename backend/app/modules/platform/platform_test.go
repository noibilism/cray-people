package platform_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

type tenant struct {
	ID, Slug string
	Owner    testkit.Tokens
	Email    string
}

// newTenant creates a tenant through the platform API, completes the owner invite and MFA enrolment.
func newTenant(t *testing.T) tenant {
	t.Helper()
	pt := testkit.Platform(t)
	slug := "t" + testkit.Unique()
	email := "owner@" + slug + ".test"
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants", Token: pt.Access, Body: map[string]any{
		"name": "Test " + slug, "slug": slug, "plan_id": "growth", "admin": map[string]any{"email": email, "name": "Owner"}}})
	require.Equal(t, 201, r.Status, string(r.Body))
	id, _ := r.Data()["id"].(string)
	require.NotEmpty(t, id)

	pw := "Own3r-Pass-" + testkit.Unique() + "!"
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/reset", Tenant: slug, Body: map[string]any{"token": testkit.MailToken(t, email), "password": pw}}).Status)
	login := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: slug, Body: map[string]any{"email": email, "password": pw}})
	require.Equal(t, 200, login.Status, string(login.Body))
	require.Equal(t, true, login.JSON()["mfa_enrol_required"], "tenant owner holds admin permissions so MFA is mandatory")
	step := login.Str("mfa_token")
	enrol := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/enroll", Tenant: slug, Body: map[string]any{"mfa_token": step}})
	require.Equal(t, 200, enrol.Status, string(enrol.Body))
	code, err := core.TOTPCode(enrol.Str("secret"), time.Now())
	require.NoError(t, err)
	conf := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/confirm", Tenant: slug, Body: map[string]any{"mfa_token": step, "code": code, "token_delivery": "body"}})
	require.Equal(t, 200, conf.Status, string(conf.Body))
	return tenant{ID: id, Slug: slug, Email: email, Owner: testkit.Tokens{Access: conf.Str("access_token"), Refresh: conf.Str("refresh_token")}}
}

func TestPlatformLoginAlwaysRequiresMFA(t *testing.T) {
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/auth/login", IP: "10.9.0.1", Body: map[string]any{"email": testkit.SuperEmail, "password": testkit.DemoPassword}})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, true, r.JSON()["mfa_required"])
	require.Empty(t, r.Str("access_token"))
	step := r.Str("mfa_token")
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/platform/tenants", Token: step}).Status, "step token is not a session")

	bad := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/auth/login", IP: "10.9.0.2", Body: map[string]any{"email": testkit.SuperEmail, "password": "wrong-password-1"}})
	none := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/auth/login", IP: "10.9.0.3", Body: map[string]any{"email": "nobody@x.test", "password": "wrong-password-1"}})
	require.Equal(t, 401, bad.Status)
	require.Equal(t, string(bad.Body)[:60], string(none.Body)[:60])
}

func TestRealmsAreSeparated(t *testing.T) {
	pt := testkit.Platform(t)
	// platform token on tenant APIs
	for _, p := range []string{"/auth/me", "/admin/users", "/feed"} {
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: p, Token: pt.Access, Tenant: "cray"}).Status, p)
	}
	// tenant admin token on platform APIs
	owner := testkit.Demo(t, "cray", "owner@cray.test")
	for _, p := range []string{"/platform/tenants", "/platform/plans", "/platform/audit", "/platform/admins", "/platform/health"} {
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: p, Token: owner.Access}).Status, p)
	}
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/platform/tenants", Token: pt.Access}).Status)
}

func TestTenantLifecycleSuspendIsImmediate(t *testing.T) {
	pt := testkit.Platform(t)
	tn := newTenant(t)

	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: tn.Owner.Access}).Status)
	// duplicate slug is a conflict
	dup := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants", Token: pt.Access, Body: map[string]any{"name": "Dup", "slug": tn.Slug, "plan_id": "growth"}})
	require.Equal(t, 409, dup.Status, string(dup.Body))

	s := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants/" + tn.ID + "/suspend", Token: pt.Access, Body: map[string]any{"reason": "unpaid invoice"}})
	require.Equal(t, 200, s.Status, string(s.Body))
	// the very next request with an already issued token is rejected
	r := testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: tn.Owner.Access})
	require.Contains(t, []int{401, 403}, r.Status, string(r.Body))
	r = testkit.Do(t, testkit.Req{Path: "/auth/me", Token: tn.Owner.Access})
	require.Contains(t, []int{401, 403}, r.Status)
	// refresh and login are refused too
	rf := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: tn.Slug, Body: map[string]any{"refresh_token": tn.Owner.Refresh, "token_delivery": "body"}})
	require.GreaterOrEqual(t, rf.Status, 400)
	lg := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: tn.Slug, IP: "10.9.1.1", Body: map[string]any{"email": tn.Email, "password": "whatever-1234"}})
	require.GreaterOrEqual(t, lg.Status, 400)

	// reactivation restores access for the same token
	ra := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants/" + tn.ID + "/reactivate", Token: pt.Access, Body: map[string]any{"reason": "payment received"}})
	require.Equal(t, 200, ra.Status, string(ra.Body))
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: tn.Owner.Access}).Status)

	// scheduling deletion blocks access as well and can be cancelled
	sd := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants/" + tn.ID + "/schedule-deletion", Token: pt.Access, Body: map[string]any{"reason": "customer requested closure"}})
	require.Equal(t, 200, sd.Status, string(sd.Body))
	require.Contains(t, []int{401, 403}, testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: tn.Owner.Access}).Status)
	cd := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants/" + tn.ID + "/cancel-deletion", Token: pt.Access, Body: map[string]any{"reason": "changed their mind"}})
	require.Equal(t, 200, cd.Status, string(cd.Body))
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: tn.Owner.Access}).Status)

	g := testkit.Do(t, testkit.Req{Path: "/platform/tenants/" + tn.ID, Token: pt.Access})
	require.Equal(t, 200, g.Status)
	u := testkit.Do(t, testkit.Req{Path: "/platform/tenants/" + tn.ID + "/usage", Token: pt.Access})
	require.Equal(t, 200, u.Status, string(u.Body))
	require.NotContains(t, string(u.Body), "salary")
}

func TestImpersonationIsReadOnlyAuditedAndOptIn(t *testing.T) {
	pt := testkit.Platform(t)
	tn := newTenant(t)
	path := "/platform/tenants/" + tn.ID + "/impersonate"
	body := map[string]any{"reason": "investigating ticket 4521", "minutes": 10}

	// not enabled by the tenant: refused
	if r := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/tenant", Token: tn.Owner.Access, Body: map[string]any{"allow_support_access": false}}); r.Status != 200 {
		t.Fatalf("patch tenant: %d %s", r.Status, r.Body)
	}
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: pt.Access, Body: body}).Status)

	require.Equal(t, 200, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/tenant", Token: tn.Owner.Access, Body: map[string]any{"allow_support_access": true}}).Status)
	// a reason is mandatory
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: pt.Access, Body: map[string]any{"minutes": 10}}).Status)
	// an unauthenticated or tenant caller cannot impersonate
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Body: body}).Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: tn.Owner.Access, Body: body}).Status)

	r := testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: pt.Access, Body: body})
	require.Equal(t, 200, r.Status, string(r.Body))
	imp, _ := r.Data()["access_token"].(string)
	require.NotEmpty(t, imp)

	// reads work
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: imp}).Status)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/feed", Token: imp}).Status)
	// every write is refused
	for _, w := range []struct{ m, p string }{{"POST", "/admin/news"}, {"PATCH", "/admin/tenant"}, {"POST", "/admin/users"}, {"DELETE", "/admin/news/" + "00000000-0000-0000-0000-000000000000"}} {
		wr := testkit.Do(t, testkit.Req{Method: w.m, Path: w.p, Token: imp, Body: map[string]any{"title": "x", "name": "x"}})
		require.Equal(t, 403, wr.Status, "%s %s: %s", w.m, w.p, wr.Body)
	}
	// payroll is never visible to a support session: the path blocklist refuses the routes and the dashboard carries no payroll block
	for _, pp := range []string{"/admin/payroll/runs", "/me/payslips"} {
		pr := testkit.Do(t, testkit.Req{Path: pp, Token: imp})
		require.Equal(t, 403, pr.Status, "support session reached %s: %s", pp, pr.Body)
	}
	if dr := testkit.Do(t, testkit.Req{Path: "/admin/dashboard", Token: imp}); dr.Status == 200 {
		require.NotContains(t, string(dr.Body), "payroll_by_entity")
		require.NotContains(t, string(dr.Body), "payroll_run")
	}
	// an impersonation token cannot be refreshed and does not reach the platform API
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/platform/tenants", Token: imp}).Status)

	// the tenant sees it: audit trail and owner notification
	au := testkit.Do(t, testkit.Req{Path: "/admin/audit?limit=100", Token: tn.Owner.Access})
	require.Equal(t, 200, au.Status, string(au.Body))
	require.Contains(t, string(au.Body), "support.access.started")
	require.Contains(t, string(au.Body), "support.access.request")
	nt := testkit.Do(t, testkit.Req{Path: "/me/notifications", Token: tn.Owner.Access})
	require.Equal(t, 200, nt.Status, string(nt.Body))
	require.Contains(t, string(nt.Body), "support access")

	// the platform trail records it too and its chain verifies
	pa := testkit.Do(t, testkit.Req{Path: "/platform/audit?limit=50", Token: pt.Access})
	require.Equal(t, 200, pa.Status, string(pa.Body))
	require.Contains(t, string(pa.Body), "platform.impersonate")
	// the action filter takes the full name, a dotted prefix or a trailing segment, and nothing unrelated
	for _, f := range []string{"platform.impersonate", "platform", "impersonate"} {
		fa := testkit.Do(t, testkit.Req{Path: "/platform/audit?limit=50&action=" + f, Token: pt.Access})
		require.Equal(t, 200, fa.Status, string(fa.Body))
		require.Contains(t, string(fa.Body), "platform.impersonate", "action=%s", f)
	}
	na := testkit.Do(t, testkit.Req{Path: "/platform/audit?limit=50&action=nonexistent.verb", Token: pt.Access})
	require.Equal(t, 200, na.Status, string(na.Body))
	require.NotContains(t, string(na.Body), "platform.impersonate")
	vf := testkit.Do(t, testkit.Req{Path: "/platform/audit/verify", Token: pt.Access})
	require.Equal(t, 200, vf.Status, string(vf.Body))
	require.Equal(t, true, vf.Data()["ok"])
}

func TestPlansAdminsAndHealth(t *testing.T) {
	pt := testkit.Platform(t)
	id := "p" + testkit.Unique()
	c := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/plans", Token: pt.Access, Body: map[string]any{"id": id, "name": "Plan " + id, "limits": map[string]any{"max_employees": 10}, "modules": []string{"people"}}})
	require.Equal(t, 201, c.Status, string(c.Body))
	require.Equal(t, 409, testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/plans", Token: pt.Access, Body: map[string]any{"id": id, "name": "Dup"}}).Status)
	p := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/platform/plans/" + id, Token: pt.Access, Body: map[string]any{"name": "Renamed"}})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/platform/plans/nope-" + id, Token: pt.Access, Body: map[string]any{"name": "x"}}).Status)
	l := testkit.Do(t, testkit.Req{Path: "/platform/plans", Token: pt.Access})
	require.Equal(t, 200, l.Status)
	require.Contains(t, string(l.Body), id)

	email := fmt.Sprintf("admin%s@cray-platform.test", testkit.Unique())
	a := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/admins", Token: pt.Access, Body: map[string]any{"email": email, "name": "Second Admin"}})
	require.Equal(t, 201, a.Status, string(a.Body))
	require.Equal(t, 409, testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/admins", Token: pt.Access, Body: map[string]any{"email": email, "name": "Again"}}).Status)
	la := testkit.Do(t, testkit.Req{Path: "/platform/admins", Token: pt.Access})
	require.Equal(t, 200, la.Status)
	require.NotContains(t, string(la.Body), "password_hash")
	require.NotContains(t, string(la.Body), "mfa_secret")

	h := testkit.Do(t, testkit.Req{Path: "/platform/health", Token: pt.Access})
	require.Equal(t, 200, h.Status, string(h.Body))
	require.Contains(t, string(h.Body), "migrations")
}

func TestTenantListCarriesEmployeeAndEntityCounts(t *testing.T) {
	pt := testkit.Platform(t)
	r := testkit.Do(t, testkit.Req{Path: "/platform/tenants?q=cray&limit=20", Token: pt.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	var found bool
	for _, it := range r.List() {
		m := it.(map[string]any)
		if m["slug"] != "cray" {
			continue
		}
		found = true
		require.GreaterOrEqual(t, m["employee_count"].(float64), float64(268))
		require.GreaterOrEqual(t, m["entity_count"].(float64), float64(1))
		_, hasHR := m["salary"]
		require.False(t, hasHR, "counts only")
	}
	require.True(t, found, string(r.Body))
}
