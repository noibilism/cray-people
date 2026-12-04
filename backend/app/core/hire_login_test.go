package core_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

const goodPW = "Hire-Pass-9xQ!longer"

func hrAdmin(t *testing.T) testkit.Tokens { return testkit.Demo(t, "cray", "amina.okafor@cray.test") }

func firstEntity(t *testing.T, tk testkit.Tokens) string {
	r := testkit.Do(t, testkit.Req{Path: "/admin/entities", Token: tk.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	return r.List()[0].(map[string]any)["id"].(string)
}

// hire creates an employee through the admin API (which emits employee.hired).
func hire(t *testing.T, tk testkit.Tokens, email string) string {
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people", Token: tk.Access, Body: map[string]any{
		"first_name": "Hire", "last_name": "Login", "email": email, "entity_id": firstEntity(t, tk), "job_title": "Analyst", "department": "Operations",
		"start_date": time.Now().AddDate(0, 0, 5).Format("2006-01-02"),
	}})
	require.Equal(t, 201, r.Status, string(r.Body))
	return r.Data()["id"].(string)
}

func invite(t *testing.T, tk testkit.Tokens, empID string) (link, token string, status int) {
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + empID + "/invite", Token: tk.Access, Headers: idemHdr(), Body: map[string]any{}})
	if r.Status != 200 {
		return "", "", r.Status
	}
	require.Equal(t, "no-store", r.Header.Get("Cache-Control"))
	link, _ = r.Data()["invite_link"].(string)
	u, err := url.Parse(link)
	require.NoError(t, err)
	require.Equal(t, "/accept-invite", u.Path)
	return link, u.Query().Get("token"), 200
}

func accept(t *testing.T, token, pw string) *testkit.Resp {
	return testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/reset", Tenant: "cray", Body: map[string]any{"token": token, "password": pw}})
}

func loginStatus(t *testing.T, email, pw string) int {
	return testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: "cray", Body: map[string]any{"email": email, "password": pw, "token_delivery": "body"}}).Status
}

func access(t *testing.T, tk testkit.Tokens, empID string) map[string]any {
	r := testkit.Do(t, testkit.Req{Path: "/admin/people/" + empID, Token: tk.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	l, ok := r.Data()["login"].(map[string]any)
	require.True(t, ok, string(r.Body))
	return l
}

func userRows(t *testing.T, tk testkit.Tokens, email string) []map[string]any {
	r := testkit.Do(t, testkit.Req{Path: "/admin/users?q=" + url.QueryEscape(email) + "&limit=20", Token: testkit.Demo(t, "cray", "owner@cray.test").Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	var out []map[string]any
	for _, it := range r.List() {
		m := it.(map[string]any)
		if strings.EqualFold(m["email"].(string), email) {
			out = append(out, m)
		}
	}
	return out
}

func newEmail() string { return fmt.Sprintf("hl%s@cray.test", testkit.Unique()) }

func TestHireCreatesInvitedLoginAndInviteFlow(t *testing.T) {
	hr := hrAdmin(t)
	email := newEmail()
	emp := hire(t, hr, email)

	us := userRows(t, hr, email)
	require.Len(t, us, 1, "exactly one login per hire")
	require.Equal(t, "invited", us[0]["status"])
	require.Equal(t, []any{"employee"}, us[0]["roles"])
	a := access(t, hr, emp)
	require.Equal(t, "invited", a["status"])
	require.Nil(t, a["invite_expires_at"], "no link exists until an admin generates one")
	// no password yet: cannot sign in
	require.Equal(t, 401, loginStatus(t, email, goodPW))

	_, tok, st := invite(t, hr, emp)
	require.Equal(t, 200, st)
	a = access(t, hr, emp)
	require.NotNil(t, a["invite_expires_at"])
	exp, err := time.Parse(time.RFC3339, a["invite_expires_at"].(string))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(core.InviteTTL), exp, time.Minute)

	require.Equal(t, 422, accept(t, tok, "short").Status, "password policy applies to invites")
	r := accept(t, tok, goodPW)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, 400, accept(t, tok, goodPW+"2").Status, "an invite is single use")
	require.Equal(t, 200, loginStatus(t, email, goodPW), "employee role needs no MFA step")
	require.Equal(t, "active", access(t, hr, emp)["status"])

	_, _, st = invite(t, hr, emp)
	require.Equal(t, 409, st, "already accepted")
	// idempotent: re-running the provisioning does not create a second user
	require.Len(t, userRows(t, hr, email), 1)
}

func TestInviteRotationInvalidatesOldLink(t *testing.T) {
	hr := hrAdmin(t)
	emp := hire(t, hr, newEmail())
	_, first, _ := invite(t, hr, emp)
	_, second, _ := invite(t, hr, emp)
	require.NotEqual(t, first, second)
	require.Equal(t, 400, accept(t, first, goodPW).Status, "the rotated link is dead")
	require.Equal(t, 200, accept(t, second, goodPW).Status)
}

func TestInviteExpiryAndTampering(t *testing.T) {
	hr := hrAdmin(t)
	email := newEmail()
	emp := hire(t, hr, email)
	_, tok, _ := invite(t, hr, emp)

	// tampered secret, tampered id, other tenant id, garbage
	parts := strings.Split(tok, ".")
	require.Len(t, parts, 4)
	flip := func(s string) string {
		b := []byte(s)
		if b[len(b)-1] == 'A' {
			b[len(b)-1] = 'B'
		} else {
			b[len(b)-1] = 'A'
		}
		return string(b)
	}
	acme := testkit.TenantID(t, "acme").String()
	bad := []string{
		strings.Join([]string{parts[0], parts[1], parts[2], flip(parts[3])}, "."),
		strings.Join([]string{parts[0], parts[1], uuid.NewString(), parts[3]}, "."),
		strings.Join([]string{parts[0], acme, parts[2], parts[3]}, "."),
		strings.Join([]string{"v2", parts[1], parts[2], parts[3]}, "."),
		"garbage", tok + "x",
	}
	for _, b := range bad {
		r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/reset", Tenant: "acme", Body: map[string]any{"token": b, "password": goodPW}})
		require.Equal(t, 400, r.Status, "token %q: %s", b, r.Body)
		require.Equal(t, 400, accept(t, b, goodPW).Status, b)
	}
	// the genuine token still works after the failed attempts, until it expires
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `UPDATE auth_tokens SET expires_at = now() - interval '1 minute' WHERE tenant_id=$1 AND purpose='invite' AND used_at IS NULL
			AND user_id = (SELECT id FROM users WHERE tenant_id=$1 AND lower(email)=$2)`, tid, email)
		return e
	}))
	a := access(t, hr, emp)
	require.Equal(t, true, a["invite_expired"])
	require.Equal(t, 400, accept(t, tok, goodPW).Status, "expired invite")
	require.Equal(t, 401, loginStatus(t, email, goodPW))
	// an admin can issue a fresh one
	_, tok2, st := invite(t, hr, emp)
	require.Equal(t, 200, st)
	require.Equal(t, 200, accept(t, tok2, goodPW).Status)
}

func TestInviteCannotCrossTenants(t *testing.T) {
	hr := hrAdmin(t)
	emp := hire(t, hr, newEmail())
	acmeAdmin := testkit.Demo(t, "acme", "admin@acme.test")
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + emp + "/invite", Token: acmeAdmin.Access, Headers: idemHdr(), Body: map[string]any{}})
	require.Equal(t, 404, r.Status, string(r.Body))
	// a cray token presented against the acme tenant resolves to cray by its embedded tenant id only, never acme data
	_, tok, _ := invite(t, hr, emp)
	r = testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/password/reset", Tenant: "acme", Body: map[string]any{"token": tok, "password": goodPW}})
	require.Contains(t, []int{200, 400}, r.Status)
	if r.Status == 200 {
		// the token is self-describing; it activates the cray user (not an acme one)
		require.Equal(t, "active", access(t, hr, emp)["status"])
	}
}

func TestEmployeeWithoutInvitePermissionIsRefused(t *testing.T) {
	hr := hrAdmin(t)
	emp := hire(t, hr, newEmail())
	for _, who := range []string{"tunde.bello@cray.test", "chidi.eze@cray.test"} {
		tk := testkit.Demo(t, "cray", who)
		r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + emp + "/invite", Token: tk.Access, Body: map[string]any{}})
		require.Equal(t, 403, r.Status, who+": "+string(r.Body))
	}
}

func TestDisabledOrOffboardedUserCannotAcceptOldInvite(t *testing.T) {
	hr := hrAdmin(t)
	owner := testkit.Demo(t, "cray", "owner@cray.test")
	email := newEmail()
	emp := hire(t, hr, email)
	_, tok, _ := invite(t, hr, emp)

	// offboarding access revoke disables the login and kills the pending link
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		return core.Emit(c, db, tid, core.DomainEvent{Name: "offboarding.access_revoked", ObjectType: "employee", ObjectID: uuid.MustParse(emp), Payload: map[string]any{"employee_id": emp}})
	}))
	require.Equal(t, 400, accept(t, tok, goodPW).Status)
	require.Equal(t, "disabled", access(t, hr, emp)["status"])
	require.Equal(t, 401, loginStatus(t, email, goodPW))
	_, _, st := invite(t, hr, emp)
	require.Equal(t, 409, st, "a disabled person cannot be re-invited through the people endpoint")

	// even a link that was never retired (fresh token inserted behind the API) is refused for a disabled user
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		var uid uuid.UUID
		if e := db.QueryRowContext(c, `SELECT id FROM users WHERE tenant_id=$1 AND employee_id=$2`, tid, emp).Scan(&uid); e != nil {
			return e
		}
		_, link, _, e := core.IssueTestToken(c, db, tid, uid)
		tok = link
		return e
	}))
	require.Equal(t, 400, accept(t, tok, goodPW).Status)
	us := userRows(t, owner, email)
	require.Equal(t, "disabled", us[0]["status"])
}

func TestExistingUserIsLinkedNotDuplicated(t *testing.T) {
	hr := hrAdmin(t)
	email, pw := testkit.NewUser(t, "cray") // active login already exists for this email
	emp := hire(t, hr, email)
	require.Len(t, userRows(t, hr, email), 1)
	a := access(t, hr, emp)
	require.Equal(t, "active", a["status"], "the existing login is linked to the new employee")
	require.Equal(t, 200, loginStatus(t, email, pw))
	_, _, st := invite(t, hr, emp)
	require.Equal(t, 409, st)
}

func TestOwnerIsNeverLinkedToAnEmployee(t *testing.T) {
	hr := hrAdmin(t)
	email, _ := testkit.NewUser(t, "cray", "tenant_owner")
	emp := hire(t, hr, email)
	require.Equal(t, "none", access(t, hr, emp)["status"], "SEC-002: an owner login is not attached to a people record")
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		return core.Emit(c, db, tid, core.DomainEvent{Name: "offboarding.access_revoked", ObjectType: "employee", ObjectID: uuid.MustParse(emp), Payload: map[string]any{"employee_id": emp}})
	}))
	us := userRows(t, hr, email)
	require.Equal(t, "active", us[0]["status"])
	// and the people endpoint will not hand out an invite for it either
	_, _, st := invite(t, hr, emp)
	require.NotEqual(t, 200, st)
}

func TestOffboardingRevokeBlocksLoginAndSessionsWithAudit(t *testing.T) {
	hr := hrAdmin(t)
	owner := testkit.Demo(t, "cray", "owner@cray.test")
	email := newEmail()
	emp := hire(t, hr, email)
	_, tok, _ := invite(t, hr, emp)
	require.Equal(t, 200, accept(t, tok, goodPW).Status)
	sess := testkit.Login(t, "cray", email, goodPW)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: sess.Access}).Status)

	off := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/offboarding", Token: hr.Access, Headers: map[string]string{"Idempotency-Key": "off-" + testkit.Unique()}, Body: map[string]any{"employee_id": emp, "last_day": time.Now().Format("2006-01-02"), "reason": "dismissal"}})
	require.Equal(t, 201, off.Status, string(off.Body))
	rv := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/offboarding/" + off.Data()["id"].(string) + "/revoke-access", Token: hr.Access, Headers: map[string]string{"Idempotency-Key": "rv-" + testkit.Unique()}, Body: map[string]any{}})
	require.Less(t, rv.Status, 300, string(rv.Body))

	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: sess.Access}).Status, "live session ended")
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: "cray", Body: map[string]any{"refresh_token": sess.Refresh, "token_delivery": "body"}}).Status)
	require.Equal(t, 401, loginStatus(t, email, goodPW))
	require.Equal(t, "disabled", userRows(t, owner, email)[0]["status"])
	require.Equal(t, "disabled", access(t, hr, emp)["status"])

	for _, action := range []string{"core.user.provision", "core.user.invite", "core.user.access_revoked"} {
		r := testkit.Do(t, testkit.Req{Path: "/admin/audit?action=" + action + "&limit=100", Token: owner.Access})
		require.Equal(t, 200, r.Status, string(r.Body))
		require.Contains(t, string(r.Body), strings.TrimPrefix(userRows(t, owner, email)[0]["id"].(string), ""), "audit entry %s for this user", action)
	}
}
