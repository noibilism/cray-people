package core_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func TestHostSlug(t *testing.T) {
	for host, want := range map[string]string{
		"acme.cray-people.app":      "acme",
		"acme.cray-people.app:8443": "acme",
		"ACME.Cray-People.App":      "acme",
		"api.cray-people.app":       "",
		"www.cray-people.app":       "",
		"cray-people.app":           "",
		"a.b.cray-people.app":       "",
		"acme.evil.example":         "",
		"bad_label.cray-people.app": "",
	} {
		require.Equal(t, want, core.HostSlug(host, "cray-people.app"), host)
	}
	require.Equal(t, "", core.HostSlug("acme.cray-people.app", ""))
}

func TestTenantLookups(t *testing.T) {
	testkit.Boot(t)
	ctx := context.Background()
	_, err := core.TenantByID(ctx, uuid.New())
	require.ErrorIs(t, err, core.ErrTenantUnknown)
	_, err = core.TenantBySlug(ctx, "no-such-tenant")
	require.ErrorIs(t, err, core.ErrTenantUnknown)
	ref, err := core.TenantBySlug(ctx, "cray")
	require.NoError(t, err)
	byID, err := core.TenantByID(ctx, ref.ID)
	require.NoError(t, err)
	require.Equal(t, ref.Slug, byID.Slug)
}

func TestReferenceDataFilters(t *testing.T) {
	o := owner(t)
	ents := testkit.Do(t, testkit.Req{Path: "/admin/entities?status=active", Token: o.Access})
	require.Equal(t, 200, ents.Status, string(ents.Body))
	eid := ents.List()[0].(map[string]any)["id"].(string)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Path: "/admin/entities?status=bogus", Token: o.Access}).Status)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/departments?active=true&entity_id=" + eid, Token: o.Access}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Path: "/admin/departments?active=maybe", Token: o.Access}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Path: "/admin/departments?entity_id=nope", Token: o.Access}).Status)
	// field validation messages
	bad := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/locations", Token: o.Access, Body: map[string]any{"code": "bad code!", "name": "x", "country": "NGA"}})
	require.Equal(t, 422, bad.Status)
	require.Contains(t, string(bad.Body), "code")
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/grades", Token: o.Access, Body: map[string]any{"code": "G1", "name": "x", "level": "high"}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: o.Access, Body: map[string]any{"code": "D1", "name": "x", "entity_id": "not-a-uuid"}}).Status)
	// a foreign key to another tenant's entity is refused
	acme := testkit.Demo(t, "acme", "admin@acme.test")
	ae := testkit.Do(t, testkit.Req{Path: "/admin/entities", Token: acme.Access})
	aid := ae.List()[0].(map[string]any)["id"].(string)
	fk := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: o.Access, Body: map[string]any{"code": "X" + testkit.Unique(), "name": "cross", "entity_id": aid}})
	require.GreaterOrEqual(t, fk.Status, 400, "cross-tenant references must fail: %s", fk.Body)
}

func TestSupportSessionVisibleToTenantAndLimited(t *testing.T) {
	pt := testkit.Platform(t)
	o := owner(t)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/tenant", Token: o.Access, Body: map[string]any{"allow_support_access": true}}).Status)
	tid := testkit.TenantID(t, "cray").String()
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/platform/tenants/" + tid + "/impersonate", Token: pt.Access, Body: map[string]any{"reason": "reproduce reported bug", "minutes": 5}})
	require.Equal(t, 200, r.Status, string(r.Body))
	imp := r.Data()["access_token"].(string)

	// permissions seen through support access never include pay or reveal rights
	me := testkit.Do(t, testkit.Req{Path: "/auth/me", Token: imp})
	require.Equal(t, 200, me.Status, string(me.Body))
	for _, p := range me.JSON()["permissions"].([]any) {
		s := p.(string)
		require.NotContains(t, s, "payroll:")
		require.NotEqual(t, "people:reveal", s)
		require.NotEqual(t, "audit:read", s)
	}
	// the tenant owner sees the session with its reason
	tv := testkit.Do(t, testkit.Req{Path: "/admin/tenant", Token: o.Access})
	require.Equal(t, 200, tv.Status)
	require.Contains(t, string(tv.Body), "reproduce reported bug")
	// payroll-like paths are blocked for support sessions while normal users reach them
	for _, p := range []string{"/_t/payslips", "/_t/payroll/runs", "/_t/bank"} {
		require.Equal(t, 403, testkit.Do(t, testkit.Req{Path: p, Token: imp}).Status, p)
	}
	emp := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/_t/payslips", Token: emp.Access}).Status)
	// SEC-008: bulk exports, receipts, downloads and the impersonated person's own data are blocked on the real routes
	for _, p := range []string{"/admin/people/export", "/admin/audit/export", "/admin/expenses/00000000-0000-0000-0000-000000000001/receipts/00000000-0000-0000-0000-000000000002",
		"/admin/people/00000000-0000-0000-0000-000000000001/documents/00000000-0000-0000-0000-000000000002/download", "/me/profile", "/me/documents"} {
		r := testkit.Do(t, testkit.Req{Path: p, Token: imp})
		require.Equal(t, 403, r.Status, "%s: %s", p, r.Body)
		require.Contains(t, string(r.Body), "Support access cannot view this data", p)
	}
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/people?limit=1", Token: imp}).Status, "ordinary directory reads stay available")
	// logging out of the support session revokes it
	lo := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/logout", Token: imp, Body: map[string]any{}})
	require.Less(t, lo.Status, 300, string(lo.Body))
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: imp}).Status)
}

func TestResponseHelpersAndErrorsNeverLeakInternals(t *testing.T) {
	// a malformed UUID in a path is a 404, not a 500 with a database error
	o := owner(t)
	r := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/users/xyz", Token: o.Access, Body: map[string]any{"name": "x"}})
	require.Equal(t, 404, r.Status, string(r.Body))
	require.NotContains(t, string(r.Body), "SQLSTATE")
	require.NotContains(t, string(r.Body), "pq:")
	// SQL metacharacters in search are treated as data
	s := testkit.Do(t, testkit.Req{Path: "/admin/users?q=%27%3B%20DROP%20TABLE%20users%3B--", Token: o.Access})
	require.Equal(t, 200, s.Status, string(s.Body))
	s = testkit.Do(t, testkit.Req{Path: "/admin/entities?q=%25%5C", Token: o.Access})
	require.Equal(t, 200, s.Status, string(s.Body))
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/admin/users?limit=1", Token: o.Access}).Status, "users table is intact")
}
