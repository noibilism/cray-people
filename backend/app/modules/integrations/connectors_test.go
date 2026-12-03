package integrations_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestAppsListAndConnectNeverLeaksSecrets(t *testing.T) {
	u := login(t)
	l := call(t, "GET", "/admin/integrations/apps", u.it, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Len(t, l.List(), 11)
	require.NotNil(t, l.JSON()["summary"])

	secret := "xoxb-very-secret-" + testkit.Unique()
	c := call(t, "POST", "/admin/integrations/apps/slack/connect", u.it, map[string]any{"token": secret, "config": map[string]string{"team_id": "T0123"}})
	require.Equal(t, 200, c.Status, string(c.Body))
	require.NotContains(t, string(c.Body), secret)
	require.Equal(t, true, c.Data()["credentials_set"])
	require.Equal(t, "simulated", c.Data()["mode"], "live needs INTEGRATIONS_LIVE")
	require.NotEmpty(t, c.Data()["secret_mask"])

	again := call(t, "GET", "/admin/integrations/apps", u.it, nil)
	require.NotContains(t, string(again.Body), secret)

	// the stored value is ciphertext
	e := env(t, "cray")
	stored := e.scalar(t, `SELECT secrets_enc FROM integration_connectors WHERE tenant_id=$1 AND provider='slack'`, e.id)
	require.NotEmpty(t, stored)
	require.NotContains(t, stored, secret)

	tr := call(t, "POST", "/admin/integrations/apps/slack/test", u.it, nil)
	require.Equal(t, 200, tr.Status, string(tr.Body))
	require.Equal(t, true, tr.Data()["ok"])

	// the audit trail has the connect event and never the secret
	au := call(t, "GET", "/admin/audit?action=integrations.connector.connect&limit=3", u.owner, nil)
	require.Equal(t, 200, au.Status, string(au.Body))
	require.NotContains(t, string(au.Body), secret)

	d := call(t, "POST", "/admin/integrations/apps/slack/disconnect", u.it, nil)
	require.Equal(t, 200, d.Status, string(d.Body))
	require.Equal(t, "disconnected", d.Data()["status"])
	require.Equal(t, false, d.Data()["credentials_set"])
	require.Empty(t, e.scalar(t, `SELECT coalesce(secrets_enc,'') FROM integration_connectors WHERE tenant_id=$1 AND provider='slack'`, e.id))
	// disconnected apps cannot be tested
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/apps/slack/test", u.it, nil).Status)
	// connecting again with no token keeps the app simulated
	re := call(t, "POST", "/admin/integrations/apps/slack/connect", u.it, map[string]any{})
	require.Equal(t, 200, re.Status, string(re.Body))
	require.Equal(t, "simulated", re.Data()["mode"])
}

func TestConnectValidationAndSSRF(t *testing.T) {
	u := login(t)
	p := "/admin/integrations/apps/"
	require.Equal(t, 404, call(t, "POST", p+"nope/connect", u.it, map[string]any{}).Status)
	require.Equal(t, 404, call(t, "POST", p+"nope/test", u.it, nil).Status)
	require.Equal(t, 422, call(t, "POST", p+"slack/connect", u.it, map[string]any{"bogus": 1}).Status)
	require.Equal(t, 422, call(t, "POST", p+"slack/connect", u.it, map[string]any{"config": map[string]string{"not_a_key": "x"}}).Status)
	require.Equal(t, 400, testkit.Do(t, testkit.Req{Method: "POST", Path: p + "slack/connect", Token: u.it.Access, Raw: []byte("{bad"), Headers: map[string]string{"Idempotency-Key": "t-" + testkit.Unique() + "-key"}}).Status)
	// a tenant can never point an adapter at an arbitrary host
	for _, host := range []string{"http://169.254.169.254/latest", "https://localhost", "http://localhost:8080", "https://10.0.0.5", "https://intranet", "https://user:pw@x.example.com"} {
		r := call(t, "POST", p+"jira/connect", u.it, map[string]any{"config": map[string]string{"site_url": host}})
		require.Equal(t, 422, r.Status, host+" "+string(r.Body))
	}
	// base_url is a platform concern, not a tenant one
	r := call(t, "POST", p+"github/connect", u.it, map[string]any{"config": map[string]string{"base_url": "https://evil.example.com"}})
	require.Equal(t, 422, r.Status, string(r.Body))
}

func TestIntegrationsAuthorisationMatrix(t *testing.T) {
	u := login(t)
	e := env(t, "cray")
	id := e.scalar(t, `SELECT id::text FROM integration_actions WHERE tenant_id=$1 LIMIT 1`, e.id)
	routes := []struct{ method, path string }{
		{"GET", "/admin/integrations/apps"},
		{"POST", "/admin/integrations/apps/slack/connect"},
		{"POST", "/admin/integrations/apps/slack/test"},
		{"POST", "/admin/integrations/apps/slack/disconnect"},
		{"POST", "/admin/integrations/apps/slack/webhook"},
		{"DELETE", "/admin/integrations/apps/slack/webhook"},
		{"GET", "/admin/integrations/access-packs"},
		{"POST", "/admin/integrations/access-packs"},
		{"POST", "/admin/integrations/access-packs/preview"},
		{"GET", "/admin/integrations/access-packs/" + id},
		{"PATCH", "/admin/integrations/access-packs/" + id},
		{"GET", "/admin/integrations/activity"},
		{"GET", "/admin/integrations/activity/" + id},
		{"POST", "/admin/integrations/activity/" + id + "/retry"},
		{"POST", "/admin/integrations/activity/" + id + "/approve"},
		{"POST", "/admin/integrations/activity/" + id + "/cancel"},
		{"GET", "/admin/integrations/manual-tasks"},
		{"POST", "/admin/integrations/manual-tasks"},
		{"POST", "/admin/integrations/manual-tasks/" + id + "/complete"},
	}
	for _, r := range routes {
		anon := testkit.Do(t, testkit.Req{Method: r.method, Path: r.path})
		require.Equal(t, 401, anon.Status, r.method+" "+r.path)
		for name, tok := range map[string]testkit.Tokens{"employee": u.emp, "hr_admin": u.hr} {
			// neither plain employees nor HR admins hold integrations:manage
			resp := call(t, r.method, r.path, tok, nil)
			require.Equal(t, 403, resp.Status, name+" "+r.method+" "+r.path+" "+string(resp.Body))
		}
		// no 5xx on an empty body for an authorised caller
		require.Less(t, call(t, r.method, r.path, u.it, nil).Status, 500, r.method+" "+r.path)
	}
}

func TestWebhookEnableReceiveReplayAndTenantIsolation(t *testing.T) {
	u := login(t)
	e := env(t, "cray")
	base := "/admin/integrations/apps/github/webhook"
	require.Equal(t, 422, call(t, "POST", "/admin/integrations/apps/zoom/webhook", u.it, nil).Status, "zoom has no webhooks")
	require.Equal(t, 200, call(t, "POST", "/admin/integrations/apps/github/connect", u.it, map[string]any{}).Status)
	en := call(t, "POST", base, u.it, nil)
	require.Equal(t, 200, en.Status, string(en.Body))
	token, secret := en.Data()["token"].(string), en.Data()["secret"].(string)
	require.NotEmpty(t, token)
	require.NotEmpty(t, secret)
	path := "/public/cray/integrations/webhooks/github/" + token
	body := []byte(`{"action":"member_removed","membership":{"user":{"id":4242}}}`)
	sign := githubSig(secret, body)

	// an account the webhook can suspend
	empID, _ := e.newEmployee(t, "Engineering", midnight(-10), "active")
	e.exec(t, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state) VALUES ($1,$2,'github','4242','active')`, e.id, empID)

	hdr := func(delivery, sig string) map[string]string {
		return map[string]string{"X-Hub-Signature-256": sig, "X-GitHub-Delivery": delivery, "X-GitHub-Event": "organization"}
	}
	bad := testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: hdr("d-bad-"+testkit.Unique(), "sha256=00")})
	require.Equal(t, 401, bad.Status, string(bad.Body))
	require.NotContains(t, string(bad.Body), secret)
	delivery := "d-" + testkit.Unique()
	ok := testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: hdr(delivery, sign)})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	require.Equal(t, "applied", ok.Data()["status"])
	require.Equal(t, "suspended", e.scalar(t, `SELECT state FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider='github'`, e.id, empID))
	// the same delivery id is a replay
	dup := testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: hdr(delivery, sign)})
	require.Equal(t, 200, dup.Status)
	require.Equal(t, "duplicate", dup.Data()["status"])
	require.EqualValues(t, "1", e.scalar(t, `SELECT count(*)::text FROM audit_log WHERE tenant_id=$1 AND action='integrations.webhook.replayed'`, e.id), "SEC-016: a replay is audited")
	// a missing delivery header is rejected
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: map[string]string{"X-Hub-Signature-256": sign}}).Status)
	// wrong token, wrong tenant slug, unsupported provider: all plain 404
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "POST", Path: "/public/cray/integrations/webhooks/github/" + strings.Repeat("a", 43), Raw: body, Headers: hdr("x", sign)}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "POST", Path: "/public/acme/integrations/webhooks/github/" + token, Raw: body, Headers: hdr("y"+testkit.Unique(), sign)}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "POST", Path: "/public/cray/integrations/webhooks/zoom/" + token, Raw: body}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "POST", Path: "/public/cray/integrations/webhooks/github/short", Raw: body}).Status)

	// rotating the token kills the old URL
	require.Equal(t, 422, call(t, "POST", base, u.it, map[string]any{"secret": "a-chosen-secret-0123456789"}).Status, "SEC-016: a chosen secret needs 32+ characters")
	en2 := call(t, "POST", base, u.it, map[string]any{"secret": "a-chosen-secret-0123456789-abcdefghij"})
	require.Equal(t, 200, en2.Status, string(en2.Body))
	require.Nil(t, en2.Data()["secret"], "a supplied secret is never echoed")
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: hdr("z"+testkit.Unique(), sign)}).Status)
	require.Equal(t, 204, call(t, "DELETE", base, u.it, nil).Status)
}

func TestWebhookSchemes(t *testing.T) {
	u := login(t)
	for _, tc := range []struct{ provider, event string }{{"jira", "user_deleted"}, {"gitlab", "user_block"}, {"slack", ""}} {
		require.Equal(t, 200, call(t, "POST", "/admin/integrations/apps/"+tc.provider+"/connect", u.it, map[string]any{}).Status)
		en := call(t, "POST", "/admin/integrations/apps/"+tc.provider+"/webhook", u.it, nil)
		require.Equal(t, 200, en.Status, tc.provider+" "+string(en.Body))
		token, secret := en.Data()["token"].(string), en.Data()["secret"].(string)
		path := "/public/cray/integrations/webhooks/" + tc.provider + "/" + token
		var resp *testkit.Resp
		switch tc.provider {
		case "jira":
			body := []byte(`{"webhookEvent":"user_deleted","user":{"accountId":"nobody"}}`)
			ts := nowUnix()
			resp = testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: map[string]string{"X-Webhook-Timestamp": ts, "X-Webhook-Signature": hmacSig(secret, body, ts), "X-Webhook-Id": "j-" + testkit.Unique()}})
			// a signature from five minutes ago is outside the replay window
			old := oldUnix()
			stale := testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: map[string]string{"X-Webhook-Timestamp": old, "X-Webhook-Signature": hmacSig(secret, body, old), "X-Webhook-Id": "j-" + testkit.Unique()}})
			require.Equal(t, 401, stale.Status, string(stale.Body))
		case "gitlab":
			body := []byte(`{"event_name":"user_block","user_id":999}`)
			resp = testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: map[string]string{"X-Gitlab-Token": secret, "X-Gitlab-Event-UUID": "g-" + testkit.Unique()}})
			require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: map[string]string{"X-Gitlab-Token": "wrong"}}).Status)
		case "slack":
			ts := nowUnix()
			ch := []byte(`{"type":"url_verification","challenge":"abc123"}`)
			resp = testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: ch, Headers: map[string]string{"X-Slack-Request-Timestamp": ts, "X-Slack-Signature": slackSig(secret, ts, ch)}})
			require.Equal(t, "abc123", resp.Str("challenge"))
			body := []byte(`{"event_id":"Ev` + testkit.Unique() + `","event":{"type":"user_change","user":{"id":"U-none","deleted":true}}}`)
			resp = testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: map[string]string{"X-Slack-Request-Timestamp": ts, "X-Slack-Signature": slackSig(secret, ts, body)}})
			require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: path, Raw: body, Headers: map[string]string{"X-Slack-Request-Timestamp": ts, "X-Slack-Signature": "v0=00"}}).Status)
		}
		require.Equal(t, 200, resp.Status, tc.provider+" "+string(resp.Body))
	}
}
