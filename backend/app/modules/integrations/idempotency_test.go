package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

// SEC-003: the Idempotency-Key middleware is active on integrations mutations and rejects malformed keys,
// secret-rotating routes require a key, and a replay returns the stored response.
func TestIdempotencyActiveOnIntegrations(t *testing.T) {
	u := login(t)
	do := func(method, path, key string, body any) *testkit.Resp {
		h := map[string]string{}
		if key != "" {
			h["Idempotency-Key"] = key
		}
		return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: u.it.Access, Body: body, Headers: h})
	}
	for _, p := range []string{
		"/admin/integrations/apps/slack/test", "/admin/integrations/apps/slack/disconnect", "/admin/integrations/apps/slack/webhook",
		"/admin/integrations/access-packs", "/admin/integrations/manual-tasks",
	} {
		r := do("POST", p, "bad key!", map[string]any{})
		require.Equal(t, 400, r.Status, "%s: %s", p, r.Body)
	}
	// secret rotation / webhook enable need a key
	r := do("POST", "/admin/integrations/apps/slack/webhook", "", map[string]any{})
	require.Equal(t, 400, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), "Idempotency-Key")
	r = do("POST", "/admin/integrations/apps/slack/connect", "", map[string]any{"token": "xoxb-x"})
	require.Equal(t, 400, r.Status, string(r.Body))
	// replay
	key := "it-" + testkit.Unique() + "-key"
	body := map[string]any{"title": "Replay " + testkit.Unique(), "provider": "slack", "instructions": "x"}
	a := do("POST", "/admin/integrations/manual-tasks", key, body)
	b := do("POST", "/admin/integrations/manual-tasks", key, body)
	require.Equal(t, a.Status, b.Status, string(b.Body))
	require.Equal(t, "true", b.Header.Get("Idempotent-Replayed"), string(b.Body))
}
