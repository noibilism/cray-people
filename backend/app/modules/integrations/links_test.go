package integrations_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
	"crayhr/app/testkit"
)

// FindAccount makes the scripted fake an AccountLookup: it can fail the "find" operation like any other.
var findCalls atomic.Int32

func (f *fakeProvider) FindAccount(ctx context.Context, email string) (string, bool, error) {
	n := int(findCalls.Add(1))
	if f.fail != nil {
		if err := f.fail("find", n); err != nil {
			return "", false, err
		}
	}
	return f.Provider.(providers.AccountLookup).FindAccount(ctx, email)
}

// connectApp connects an app of the acme tenant (simulated unless INTEGRATIONS_LIVE says otherwise).
func connectApp(t *testing.T, provider string) {
	t.Helper()
	u := login(t)
	r := call(t, "POST", "/admin/integrations/apps/"+provider+"/connect", u.acme, map[string]any{"token": "tok-" + testkit.Unique()})
	require.Equal(t, 200, r.Status, string(r.Body))
}

func disconnectApp(t *testing.T, provider string) {
	t.Helper()
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/apps/"+provider+"/disconnect", login(t).acme, nil).Status)
}

// employeeWithLogin creates an acme employee that the returned token belongs to.
func employeeWithLogin(t *testing.T, e tenantEnv, email string) (uuid.UUID, testkit.Tokens) {
	t.Helper()
	id, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	if email != "" {
		e.exec(t, `UPDATE employees SET work_email=$3 WHERE tenant_id=$1 AND id=$2`, e.id, id, email)
	}
	ue, pw := testkit.NewUser(t, "acme", "employee")
	e.exec(t, `UPDATE employees SET user_id=(SELECT id FROM users WHERE tenant_id=$1 AND lower(email)=lower($2)) WHERE tenant_id=$1 AND id=$3`, e.id, ue, id)
	return id, testkit.Login(t, "acme", ue, pw)
}

func appRow(t *testing.T, tok testkit.Tokens, provider string) map[string]any {
	t.Helper()
	r := call(t, "GET", "/me/apps", tok, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	for _, x := range r.List() {
		m := x.(map[string]any)
		if m["provider"] == provider {
			return m
		}
	}
	t.Fatalf("provider %s missing from /me/apps", provider)
	return nil
}

func TestSelfLinkEmailFoundNotFoundAndNotConnected(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	connectApp(t, "google_workspace")
	disconnectApp(t, "slack")
	id, tok := employeeWithLogin(t, e, "")
	ghost, gtok := employeeWithLogin(t, e, "ghost."+testkit.Unique()+"@acme.test")

	l := call(t, "GET", "/me/apps", tok, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Len(t, l.List(), 11)
	g := appRow(t, tok, "google_workspace")
	require.Equal(t, true, g["available"])
	require.Equal(t, "email", g["link_mode"])
	require.Equal(t, "not_linked", g["state"])
	require.Equal(t, "handle", appRow(t, tok, "github")["link_mode"])
	require.Equal(t, false, appRow(t, tok, "slack")["available"])

	// app not connected
	nc := call(t, "POST", "/me/apps/slack/link", tok, nil)
	require.Equal(t, 409, nc.Status, string(nc.Body))
	require.Equal(t, "app_not_connected", nc.ErrCode())
	require.Equal(t, 404, call(t, "POST", "/me/apps/nope/link", tok, nil).Status)

	// found: matched by the work email on the record
	r := call(t, "POST", "/me/apps/google_workspace/link", tok, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "active", r.Data()["state"])
	require.NotEmpty(t, r.Data()["external_id"])
	require.NotNil(t, r.Data()["linked_at"])
	ext := r.Data()["external_id"]
	// idempotent
	r2 := call(t, "POST", "/me/apps/google_workspace/link", tok, nil)
	require.Equal(t, 200, r2.Status, string(r2.Body))
	require.Equal(t, ext, r2.Data()["external_id"])
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='google_workspace'`, e.id, id))
	require.Equal(t, "active", appRow(t, tok, "google_workspace")["state"])
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='integrations.account.link' AND payload LIKE '%'||$2||'%'`, e.id, id.String()))

	// not found
	nf := call(t, "POST", "/me/apps/google_workspace/link", gtok, nil)
	require.Equal(t, 404, nf.Status, string(nf.Body))
	require.Equal(t, "account_not_found", nf.ErrCode())
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2`, e.id, ghost))

	// a client supplied email is never honoured: unknown fields are rejected and nothing is written
	bad := call(t, "POST", "/me/apps/google_workspace/link", gtok, map[string]any{"email": "someone@acme.test"})
	require.Equal(t, 422, bad.Status, string(bad.Body))
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2`, e.id, ghost))
	// nor does a handle turn an email app into somebody else's account
	h := call(t, "POST", "/me/apps/google_workspace/link", gtok, map[string]any{"handle": "someone@acme.test"})
	require.Equal(t, 404, h.Status, string(h.Body))
	// a verified link is never rewritten by the employee
	e.exec(t, `UPDATE integration_accounts SET state='suspended' WHERE tenant_id=$1 AND employee_id=$2 AND provider='google_workspace'`, e.id, id)
	back := call(t, "POST", "/me/apps/google_workspace/link", tok, nil)
	require.Equal(t, "suspended", back.Data()["state"])
}

func TestSelfLinkRequiresEmployeeRecordAndAuth(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "GET", Path: "/me/apps"}).Status)
	// a user with no employee record gets 404, never someone else's apps
	email, pw := testkit.NewUser(t, "acme", "employee")
	tok := testkit.Login(t, "acme", email, pw)
	require.Equal(t, 404, call(t, "GET", "/me/apps", tok, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/me/apps/google_workspace/link", tok, nil).Status)
}

func TestHandleLinkIsPendingAndIgnoredByLeaverUntilConfirmed(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "github")
	id, tok := employeeWithLogin(t, e, "")

	for _, h := range []string{"", "bad handle!", "-lead", strings.Repeat("a", 101), "semi;colon", "a/b"} {
		r := call(t, "POST", "/me/apps/github/link", tok, map[string]any{"handle": h})
		require.Equal(t, 422, r.Status, "%q %s", h, string(r.Body))
	}
	r := call(t, "POST", "/me/apps/github/link", tok, map[string]any{"handle": "octo-cat"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "pending", r.Data()["state"])
	require.Equal(t, "octo-cat", r.Data()["external_id"])
	require.Equal(t, "handle", r.Data()["link_mode"])
	// the same handle again is a no-op; a different one cannot replace it while HR has not decided (F2)
	r = call(t, "POST", "/me/apps/github/link", tok, map[string]any{"handle": "octo-cat"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "octo-cat", r.Data()["external_id"])
	r = call(t, "POST", "/me/apps/github/link", tok, map[string]any{"handle": "octocat"})
	require.Equal(t, 409, r.Status, string(r.Body))
	require.Equal(t, "handle_locked", r.ErrCode())
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='github' AND NOT verified AND state='pending'`, e.id, id))

	// the leaver plan does not act on an unconfirmed handle
	e.emit(t, "employee.terminated", map[string]any{"employee_id": id.String(), "last_day": day(midnight(-1))})
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='github'`, e.id, id))
	// the admin cannot disable it either until it is confirmed
	require.Equal(t, 409, call(t, "POST", "/admin/people/"+id.String()+"/accounts/github/disable", u.acme, nil).Status)

	var acct string
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id::text FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='github'`, e.id, id).Scan(&acct)
	})
	list := call(t, "GET", "/admin/people/"+id.String()+"/accounts", u.acme, nil)
	require.Equal(t, 200, list.Status, string(list.Body))
	require.Len(t, list.List(), 1)
	require.Equal(t, "pending", list.List()[0].(map[string]any)["state"])
	require.Equal(t, "octo-cat", list.List()[0].(map[string]any)["handle"], "the admin sees the submitted username")
	require.Equal(t, "https://github.com/octo-cat", list.List()[0].(map[string]any)["profile_url"])

	// confirming means sending back the username that was reviewed
	require.Equal(t, 422, call(t, "POST", "/admin/integrations/accounts/"+acct+"/confirm", u.acme, nil).Status)
	stale := call(t, "POST", "/admin/integrations/accounts/"+acct+"/confirm", u.acme, map[string]any{"handle": "octocat"})
	require.Equal(t, 409, stale.Status, string(stale.Body))
	require.Equal(t, "handle_changed", stale.ErrCode())
	cf := call(t, "POST", "/admin/integrations/accounts/"+acct+"/confirm", u.acme, map[string]any{"handle": "octo-cat"})
	require.Equal(t, 200, cf.Status, string(cf.Body))
	require.Equal(t, "active", cf.Data()["state"])
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/accounts/"+acct+"/confirm", u.acme, map[string]any{"handle": "octo-cat"}).Status, "confirm is idempotent")
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/accounts/"+acct+"/reject", u.acme, nil).Status, "a confirmed link cannot be rejected")

	// a new leaver plan (the date moved) now includes it, addressed by the handle
	e.emit(t, "provisioning.requested", map[string]any{"employee_id": id.String(), "kind": "leaver", "last_day": day(midnight(-2))})
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='github' AND kind='suspend' AND status='pending' AND user_spec->>'username'='octo-cat'`, e.id, id))
}

func TestRejectRemovesPendingLink(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "zoom")
	id, tok := employeeWithLogin(t, e, "")
	require.Equal(t, 200, call(t, "POST", "/me/apps/zoom/link", tok, map[string]any{"handle": "me@acme.test"}).Status)
	var acct string
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id::text FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='zoom'`, e.id, id).Scan(&acct)
	})
	require.Equal(t, 204, call(t, "POST", "/admin/integrations/accounts/"+acct+"/reject", u.acme, nil).Status)
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='zoom'`, e.id, id))
	require.Equal(t, "not_linked", appRow(t, tok, "zoom")["state"])
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/accounts/"+acct+"/reject", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/accounts/not-a-uuid/confirm", u.acme, nil).Status)
}

func TestLinkExistingDryRunRealRunAndIdempotency(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "google_workspace")
	connectApp(t, "slack")
	connectApp(t, "github")
	disconnectApp(t, "zoom")
	a, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	b, bEmail := e.newEmployee(t, "Engineering", midnight(-30), "active")
	e.exec(t, `UPDATE employees SET work_email='ghost.'||$3||'@acme.test' WHERE tenant_id=$1 AND id=$2`, e.id, b, testkit.Unique())
	_ = bEmail
	c, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'slack','UEXIST','active')`, e.id, c)
	ids := []string{a.String(), b.String(), c.String()}
	tally := func(rows []any) map[string]string {
		m := map[string]string{}
		for _, x := range rows {
			r := x.(map[string]any)
			m[r["employee_id"].(string)+"|"+r["provider"].(string)] = r["result"].(string)
		}
		return m
	}
	n0 := e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1`, e.id)

	// dry run: results but no writes, no audit
	dry := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": ids, "providers": []string{"google_workspace", "slack"}, "dry_run": true})
	require.Equal(t, 200, dry.Status, string(dry.Body))
	m := tally(dry.List())
	require.Equal(t, "linked", m[a.String()+"|google_workspace"])
	require.Equal(t, "linked", m[a.String()+"|slack"])
	require.Equal(t, "not_found", m[b.String()+"|google_workspace"])
	require.Equal(t, "not_found", m[b.String()+"|slack"])
	require.Equal(t, "linked", m[c.String()+"|google_workspace"])
	require.Equal(t, "already", m[c.String()+"|slack"])
	require.Equal(t, n0, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1`, e.id), "dry run writes nothing")
	require.Equal(t, true, dry.JSON()["summary"].(map[string]any)["dry_run"])
	auditBefore := e.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='integrations.account.link_existing'`, e.id)

	// real run
	real := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": ids, "providers": []string{"google_workspace", "slack"}})
	require.Equal(t, 200, real.Status, string(real.Body))
	m = tally(real.List())
	require.Equal(t, "linked", m[a.String()+"|google_workspace"])
	require.Equal(t, n0+3, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1`, e.id))
	require.Equal(t, 3, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND link_source='linked_email' AND verified AND state='active' AND external_id<>'' AND linked_at IS NOT NULL`, e.id)-
		e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND link_source='linked_email' AND verified AND state='active' AND external_id<>'' AND linked_at IS NOT NULL AND employee_id NOT IN ($2,$3,$4)`, e.id, a, b, c))
	require.Equal(t, auditBefore+1, e.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='integrations.account.link_existing'`, e.id))

	// idempotent: the second run links nothing new
	again := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": ids, "providers": []string{"google_workspace", "slack"}})
	require.Equal(t, 200, again.Status, string(again.Body))
	m = tally(again.List())
	require.Equal(t, "already", m[a.String()+"|google_workspace"])
	require.Equal(t, "already", m[c.String()+"|slack"])
	require.Equal(t, "not_found", m[b.String()+"|slack"])
	require.Equal(t, n0+3, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1`, e.id))

	// handle apps cannot be discovered
	h := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": []string{a.String()}, "providers": []string{"github"}})
	require.Equal(t, 200, h.Status, string(h.Body))
	require.Equal(t, "unsupported", h.List()[0].(map[string]any)["result"])

	// validation
	for _, body := range []map[string]any{
		{"providers": []string{"nope"}}, {"providers": []string{"zoom"}}, {"employee_ids": []string{"x"}},
		{"employee_ids": func() []string {
			s := make([]string, 2001)
			for i := range s {
				s[i] = uuid.NewString()
			}
			return s
		}()},
	} {
		require.Equal(t, 422, call(t, "POST", "/admin/integrations/link-existing", u.acme, body).Status)
	}
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": []string{uuid.NewString()}}).Status)
	// an employee of another tenant is indistinguishable from an unknown one
	cray := env(t, "cray")
	other, _ := cray.newEmployee(t, "Engineering", midnight(-30), "active")
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": []string{other.String()}}).Status)
}

func TestLinkExistingOneProviderErrorDoesNotAbortTheRest(t *testing.T) {
	findCalls.Store(0)
	liveJira(t, func(op string, n int) error {
		if op == "find" && n == 2 {
			return fmt.Errorf("%w: upstream 503", providers.ErrTransient)
		}
		return nil
	})
	e := env(t, "acme")
	u := login(t)
	var ids []string
	for i := 0; i < 3; i++ {
		id, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
		ids = append(ids, id.String())
	}
	r := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": ids, "providers": []string{"jira"}})
	require.Equal(t, 200, r.Status, string(r.Body))
	res := map[string]int{}
	for _, x := range r.List() {
		res[x.(map[string]any)["result"].(string)]++
	}
	require.Equal(t, 2, res["linked"], fmt.Sprint(res))
	require.Equal(t, 1, res["error"], fmt.Sprint(res))
	require.Equal(t, 2, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND provider='jira' AND employee_id = ANY($2::uuid[])`, e.id, "{"+strings.Join(ids, ",")+"}"))
	// the failed one is retried by simply running again
	r = call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": ids, "providers": []string{"jira"}})
	res = map[string]int{}
	for _, x := range r.List() {
		res[x.(map[string]any)["result"].(string)]++
	}
	require.Equal(t, 2, res["already"], fmt.Sprint(res))
	require.Equal(t, 1, res["linked"], fmt.Sprint(res))
}

func TestCoverageCounts(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "google_workspace")
	connectApp(t, "github")
	disconnectApp(t, "zoom")
	id, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	gone, _ := e.newEmployee(t, "Engineering", midnight(-30), "terminated")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'google_workspace','G1','active'), ($1,$3,'google_workspace','G2','active')`, e.id, id, gone)
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, handle, state, verified, link_source) VALUES ($1,$2,'github','h','pending',false,'linked_handle')`, e.id, id)

	r := call(t, "GET", "/admin/integrations/coverage", u.acme, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	byProv := map[string]map[string]any{}
	for _, x := range r.List() {
		m := x.(map[string]any)
		byProv[m["provider"].(string)] = m
	}
	require.NotContains(t, byProv, "zoom", "only connected apps are reported")
	total := e.count(t, `SELECT count(*) FROM employees WHERE tenant_id=$1 AND status<>'terminated'`, e.id)
	for prov, state := range map[string]string{"google_workspace": "state IN ('active','suspended')", "github": "state='pending'"} {
		m := byProv[prov]
		require.NotNil(t, m, prov)
		require.EqualValues(t, total, m["total"])
		cnt := e.count(t, `SELECT count(*) FROM integration_accounts a JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.employee_id WHERE a.tenant_id=$1 AND a.provider=$2 AND e.status<>'terminated' AND `+state, e.id, prov)
		key := map[string]string{"google_workspace": "active", "github": "pending"}[prov]
		require.EqualValues(t, cnt, m[key], prov)
		require.EqualValues(t, total, int(m["active"].(float64))+int(m["pending"].(float64))+int(m["not_linked"].(float64)), prov)
	}
	require.GreaterOrEqual(t, int(byProv["google_workspace"]["active"].(float64)), 1)
	require.GreaterOrEqual(t, int(byProv["github"]["pending"].(float64)), 1)
}

func TestLinkInvitesNoDuplicatesWithin7Days(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "google_workspace")
	id, tok := employeeWithLogin(t, e, "")
	noUser, _ := e.newEmployee(t, "Engineering", midnight(-30), "active")
	body := map[string]any{"employee_ids": []string{id.String(), noUser.String()}}

	r := call(t, "POST", "/admin/integrations/link-invites", u.acme, body)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.EqualValues(t, 1, r.Data()["invited"])
	require.EqualValues(t, 1, r.Data()["skipped"])
	n := call(t, "GET", "/me/notifications", tok, nil)
	require.Equal(t, 200, n.Status, string(n.Body))
	found := false
	for _, x := range n.List() {
		m := x.(map[string]any)
		if m["title"] == "Connect your apps to Happy People" {
			found = true
			require.Equal(t, "/employee/apps", m["link"])
		}
	}
	require.True(t, found)
	lm := core.Mail().(*core.LogMailer)
	email := e.scalar(t, `SELECT work_email FROM employees WHERE tenant_id=$1 AND id=$2`, e.id, id)
	// mail goes out after the transaction committed, off the request path
	require.Eventually(t, func() bool { _, ok := lm.LastTo(email); return ok }, 5*time.Second, 20*time.Millisecond)
	msg, _ := lm.LastTo(email)
	require.Contains(t, msg.Subject, "Connect your apps")
	require.Contains(t, msg.Body, "/employee/apps")

	// no duplicate within seven days
	r = call(t, "POST", "/admin/integrations/link-invites", u.acme, body)
	require.EqualValues(t, 0, r.Data()["invited"])
	require.EqualValues(t, 2, r.Data()["skipped"])
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_link_invites WHERE tenant_id=$1 AND employee_id=$2`, e.id, id))
	// ...but after the cooldown they are asked again
	e.exec(t, `UPDATE integration_link_invites SET invited_at = now() - interval '8 days' WHERE tenant_id=$1 AND employee_id=$2`, e.id, id)
	r = call(t, "POST", "/admin/integrations/link-invites", u.acme, body)
	require.EqualValues(t, 1, r.Data()["invited"])
	// someone with everything linked is not asked
	require.Equal(t, 200, call(t, "POST", "/me/apps/google_workspace/link", tok, nil).Status)
	e.exec(t, `DELETE FROM integration_link_invites WHERE tenant_id=$1 AND employee_id=$2`, e.id, id)
	for _, p := range []string{"slack", "jira", "microsoft_365", "github", "gitlab", "zoho_books", "notion", "figma", "zoom", "aws_iam"} {
		disconnectApp(t, p)
	}
	r = call(t, "POST", "/admin/integrations/link-invites", u.acme, map[string]any{"employee_ids": []string{id.String()}})
	require.EqualValues(t, 0, r.Data()["invited"])
	require.EqualValues(t, 1, r.Data()["skipped"])
}

func TestAccountLinkingTenantIsolationAndPermissions(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	u := login(t)
	cray := env(t, "cray")
	emp, _ := cray.newEmployee(t, "Engineering", midnight(-30), "active")
	cray.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, handle, state, verified, link_source) VALUES ($1,$2,'github','h','pending',false,'linked_handle')`, cray.id, emp)
	acct := cray.scalar(t, `SELECT id::text FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='github'`, cray.id, emp)

	// another tenant's account, person and employee are all plain 404s
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/accounts/"+acct+"/confirm", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/integrations/accounts/"+acct+"/reject", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/people/"+emp.String()+"/accounts", u.acme, nil).Status)
	require.Equal(t, 404, call(t, "POST", "/admin/people/"+emp.String()+"/accounts/github/disable", u.acme, nil).Status)
	require.Equal(t, 1, cray.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND id=$2 AND state='pending'`, cray.id, uuid.MustParse(acct)))

	// an employee cannot reach any admin route
	for _, rq := range [][2]string{
		{"GET", "/admin/integrations/coverage"}, {"POST", "/admin/integrations/link-existing"}, {"POST", "/admin/integrations/link-invites"},
		{"POST", "/admin/integrations/accounts/" + acct + "/confirm"}, {"POST", "/admin/integrations/accounts/" + acct + "/reject"},
		{"GET", "/admin/people/" + emp.String() + "/accounts"}, {"POST", "/admin/people/" + emp.String() + "/accounts/github/disable"},
	} {
		require.Equal(t, 403, call(t, rq[0], rq[1], u.emp, nil).Status, rq[0]+" "+rq[1])
	}
	// integrations:manage alone does not open a person's accounts (people:read is needed too)
	require.Equal(t, 403, call(t, "GET", "/admin/people/"+emp.String()+"/accounts", u.it, nil).Status)
	// unauthenticated
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "GET", Path: "/admin/integrations/coverage"}).Status)
}

func TestDisableFromPersonPage(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "google_workspace")
	id, tok := employeeWithLogin(t, e, "")
	require.Equal(t, 200, call(t, "POST", "/me/apps/google_workspace/link", tok, nil).Status)

	list := call(t, "GET", "/admin/people/"+id.String()+"/accounts", u.acme, nil)
	require.Equal(t, 200, list.Status, string(list.Body))
	require.Len(t, list.List(), 1)
	row := list.List()[0].(map[string]any)
	require.Equal(t, "google_workspace", row["provider"])
	require.Equal(t, "Google Workspace", row["name"])
	require.Equal(t, "active", row["state"])
	require.NotEmpty(t, row["external_id"])
	require.Contains(t, row, "last_action_at")

	// someone who is not leaving needs an explicit confirmation and a reason
	for _, body := range []any{nil, map[string]any{"confirm": true}, map[string]any{"reason": "contractor ended early"}, map[string]any{"confirm": true, "reason": "abcd"}} {
		require.Equal(t, 422, call(t, "POST", "/admin/people/"+id.String()+"/accounts/google_workspace/disable", u.acme, body).Status, fmt.Sprint(body))
	}
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND kind='suspend'`, e.id, id))
	d := call(t, "POST", "/admin/people/"+id.String()+"/accounts/google_workspace/disable", u.acme, map[string]any{"confirm": true, "reason": "Laptop reported stolen"})
	require.Equal(t, 200, d.Status, string(d.Body))
	require.Equal(t, "suspend", d.Data()["action"])
	require.Equal(t, "google_workspace", d.Data()["provider"])
	require.Equal(t, "queued", d.Data()["status"])
	require.Equal(t, id.String(), d.Data()["employee_id"])
	again := call(t, "POST", "/admin/people/"+id.String()+"/accounts/google_workspace/disable", u.acme, map[string]any{"confirm": true, "reason": "Laptop reported stolen"})
	require.Equal(t, d.Data()["id"], again.Data()["id"], "repeating while open returns the same action")
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND kind='suspend'`, e.id, id))
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='integrations.account.disable' AND payload LIKE '%'||$2||'%' AND payload LIKE '%Laptop reported stolen%'`, e.id, id.String()), "the reason is in the audit trail")

	require.GreaterOrEqual(t, runDue(t, e, time.Now().UTC().Add(time.Minute)), 1)
	require.Equal(t, "done", e.scalar(t, `SELECT status FROM integration_actions WHERE tenant_id=$1 AND id=$2`, e.id, d.Data()["id"]))
	require.Equal(t, "suspended", e.scalar(t, `SELECT state FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='google_workspace'`, e.id, id))
	require.Equal(t, 409, call(t, "POST", "/admin/people/"+id.String()+"/accounts/google_workspace/disable", u.acme, map[string]any{"confirm": true, "reason": "again please"}).Status, "already suspended")
	require.Equal(t, 404, call(t, "POST", "/admin/people/"+id.String()+"/accounts/slack/disable", u.acme, nil).Status, "no account in that app")
	require.Equal(t, 404, call(t, "POST", "/admin/people/"+id.String()+"/accounts/nope/disable", u.acme, nil).Status)
	// a mandatory Idempotency-Key guards the action
	require.Equal(t, 400, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + id.String() + "/accounts/google_workspace/disable", Token: u.acme.Access}).Status)
}

// An employee who already had Google and Slack before go-live is linked by the admin, then leaves:
// the leaver plan covers both accounts and the worker suspends them, then deletes them after the retention period.
func TestLeaverCoversLinkedExistingAccounts(t *testing.T) {
	t.Setenv("INTEGRATIONS_LIVE", "")
	e := env(t, "acme")
	u := login(t)
	connectApp(t, "google_workspace")
	connectApp(t, "slack")
	emp, _ := e.newEmployee(t, "Engineering", midnight(-400), "active")
	require.Equal(t, 0, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2`, e.id, emp), "starts with no managed accounts")

	r := call(t, "POST", "/admin/integrations/link-existing", u.acme, map[string]any{"employee_ids": []string{emp.String()}, "providers": []string{"google_workspace", "slack"}})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, 2, e.count(t, `SELECT count(*) FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND state='active'`, e.id, emp))

	last := midnight(-2)
	e.emit(t, "employee.terminated", map[string]any{"employee_id": emp.String(), "last_day": day(last)})
	st := statuses(t, e, emp)
	for _, p := range []string{"google_workspace", "slack"} {
		require.Equal(t, 1, st[p+"/suspend/pending"], fmt.Sprint(st))
		require.Equal(t, 1, st[p+"/delete/pending"], fmt.Sprint(st))
	}
	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack' AND kind='suspend' AND user_spec->>'external_id' = (SELECT external_id FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='slack')`, e.id, emp),
		"the action addresses the account that was linked")

	// the suspend is due on the last day: the worker disables both accounts
	require.GreaterOrEqual(t, runDue(t, e, time.Now().UTC()), 2)
	st = statuses(t, e, emp)
	require.Equal(t, 1, st["google_workspace/suspend/done"], fmt.Sprint(st))
	require.Equal(t, 1, st["slack/suspend/done"], fmt.Sprint(st))
	for _, p := range []string{"google_workspace", "slack"} {
		require.Equal(t, "suspended", e.scalar(t, `SELECT state FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider=$3`, e.id, emp, p))
	}
	// the delete runs after the 90 day retention
	runDue(t, e, time.Now().UTC().AddDate(0, 0, 100))
	for _, p := range []string{"google_workspace", "slack"} {
		require.Equal(t, "deleted", e.scalar(t, `SELECT state FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider=$3`, e.id, emp, p))
	}
}
