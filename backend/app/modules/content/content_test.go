package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestNewsCRUDVisibilityAndAudit(t *testing.T) {
	hr := testkit.Demo(t, "cray", "amina.okafor@cray.test")
	emp := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	acme := testkit.Demo(t, "acme", "admin@acme.test")

	c := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: hr.Access, Body: map[string]any{"title": "Draft " + testkit.Unique(), "body": "secret plans"}})
	require.Equal(t, 201, c.Status, string(c.Body))
	id := c.Data()["id"].(string)
	require.Equal(t, "draft", c.Data()["status"])

	// drafts are invisible to employees (feed and direct read), and to other tenants
	require.NotContains(t, string(testkit.Do(t, testkit.Req{Path: "/feed?limit=100", Token: emp.Access}).Body), id)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: "/news/" + id, Token: emp.Access}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: "/admin/news/" + id, Token: acme.Access}).Status)

	pub := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/news/" + id, Token: hr.Access, Body: map[string]any{"status": "published", "pinned": true}})
	require.Equal(t, 200, pub.Status, string(pub.Body))
	require.NotNil(t, pub.Data()["published_at"])
	feed := testkit.Do(t, testkit.Req{Path: "/feed?limit=100", Token: emp.Access})
	require.Equal(t, 200, feed.Status)
	require.Contains(t, string(feed.Body), id)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/news/" + id, Token: emp.Access}).Status)
	// pinned posts come first
	require.Equal(t, id, feed.List()[0].(map[string]any)["id"])

	// employees cannot manage content
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: emp.Access, Body: map[string]any{"title": "x"}}).Status)
	// validation
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: hr.Access, Body: map[string]any{"title": "   "}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: hr.Access, Body: map[string]any{"title": "ok", "status": "weird"}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: hr.Access, Body: map[string]any{"title": "ok", "tenant_id": "x"}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Path: "/admin/news?status=weird", Token: hr.Access}).Status)

	// admin list filters by status and pages with a cursor
	l := testkit.Do(t, testkit.Req{Path: "/admin/news?status=published&limit=1", Token: hr.Access})
	require.Equal(t, 200, l.Status, string(l.Body))
	pg := l.JSON()["page"].(map[string]any)
	next, _ := pg["next_cursor"].(string)
	require.NotEmpty(t, next, "more than one published post exists, expected a cursor")
	l2 := testkit.Do(t, testkit.Req{Path: "/admin/news?status=published&limit=1&cursor=" + next, Token: hr.Access})
	require.Equal(t, 200, l2.Status, string(l2.Body))
	require.NotEqual(t, l.List()[0].(map[string]any)["id"], l2.List()[0].(map[string]any)["id"])

	// the writes were audited
	au := testkit.Do(t, testkit.Req{Path: "/admin/audit?action=content.news.update&limit=5", Token: testkit.Demo(t, "cray", "owner@cray.test").Access})
	require.Contains(t, string(au.Body), id)

	d := testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/news/" + id, Token: hr.Access})
	require.Equal(t, 204, d.Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/news/" + id, Token: hr.Access}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: "/admin/news/not-a-uuid", Token: hr.Access}).Status)
}

func TestIdempotencyKey(t *testing.T) {
	hr := testkit.Demo(t, "cray", "amina.okafor@cray.test")
	key := "idem-" + testkit.Unique()
	title := "Once " + testkit.Unique()
	post := func(body map[string]any) *testkit.Resp {
		return testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: hr.Access, Headers: map[string]string{"Idempotency-Key": key}, Body: body})
	}
	a := post(map[string]any{"title": title})
	require.Equal(t, 201, a.Status, string(a.Body))
	b := post(map[string]any{"title": title})
	require.Equal(t, 201, b.Status, string(b.Body))
	require.Equal(t, a.Data()["id"], b.Data()["id"], "a retry with the same key must replay the first response")
	require.Equal(t, "true", b.Header.Get("Idempotent-Replayed"))
	// same key, different payload is a client error
	c := post(map[string]any{"title": title + " changed"})
	require.Equal(t, 422, c.Status, string(c.Body))
	// only one row was created
	l := testkit.Do(t, testkit.Req{Path: "/admin/news?limit=100", Token: hr.Access})
	n := 0
	for _, it := range l.List() {
		if it.(map[string]any)["title"] == title {
			n++
		}
	}
	require.Equal(t, 1, n)
	// malformed keys are rejected
	bad := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: hr.Access, Headers: map[string]string{"Idempotency-Key": "bad key with spaces"}, Body: map[string]any{"title": "x"}})
	require.Equal(t, 400, bad.Status, string(bad.Body))
}

func TestSeededFeedForBothTenants(t *testing.T) {
	for _, c := range []struct{ tenant, email string }{{"cray", "tunde.bello@cray.test"}, {"acme", "jane.doe@acme.test"}} {
		tk := testkit.Demo(t, c.tenant, c.email)
		r := testkit.Do(t, testkit.Req{Path: "/feed", Token: tk.Access})
		require.Equal(t, 200, r.Status, string(r.Body))
		require.NotEmpty(t, r.List())
	}
}
