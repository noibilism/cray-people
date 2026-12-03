package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestAccessPackCRUDAndPreview(t *testing.T) {
	u := login(t)
	name := "QA pack " + testkit.Unique()
	body := map[string]any{"name": name, "description": "d", "department": "Operations", "apps": []map[string]any{
		{"provider": "slack", "items": []map[string]any{{"kind": "channel", "ref": "ops", "name": "#ops"}}},
		{"provider": "jira", "grants": "Jira Software users, project OPS", "approval_required": true},
	}}
	c := call(t, "POST", "/admin/integrations/access-packs", u.it, body)
	require.Equal(t, 201, c.Status, string(c.Body))
	id := c.Data()["id"].(string)
	require.Len(t, c.Data()["apps"], 2)
	require.Equal(t, 409, call(t, "POST", "/admin/integrations/access-packs", u.it, body).Status, "duplicate name")

	g := call(t, "GET", "/admin/integrations/access-packs/"+id, u.it, nil)
	require.Equal(t, 200, g.Status, string(g.Body))
	require.Equal(t, name, g.Data()["name"])

	// 3 column editor semantics: PATCH replaces the app grants wholesale
	p := call(t, "PATCH", "/admin/integrations/access-packs/"+id, u.it, map[string]any{"description": "new", "apps": []map[string]any{{"provider": "github", "grants": "engineering"}}})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Len(t, p.Data()["apps"], 1)
	require.Equal(t, "new", p.Data()["description"])

	l := call(t, "GET", "/admin/integrations/access-packs?limit=2&page=1", u.it, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.NotEmpty(t, l.List())
	require.NotNil(t, l.JSON()["page"])

	pv := call(t, "POST", "/admin/integrations/access-packs/preview", u.it, map[string]any{"department": "Operations"})
	require.Equal(t, 200, pv.Status, string(pv.Body))
	require.Contains(t, string(pv.Body), "Everyone")

	// validation
	for _, b := range []map[string]any{
		{"name": "  "},
		{"name": "x", "apps": []map[string]any{{"provider": "nope"}}},
		{"name": "x", "unknown": 1},
		{"name": "x", "baseline": true, "department": "Finance"}, // baseline cannot have rules
		{"name": "x", "apps": []map[string]any{{"provider": "slack", "items": []map[string]any{{"kind": "weird", "ref": "x"}}}}},
	} {
		require.Equal(t, 422, call(t, "POST", "/admin/integrations/access-packs", u.it, b).Status, "%v", b)
	}
	require.Equal(t, 404, call(t, "GET", "/admin/integrations/access-packs/not-a-uuid", u.it, nil).Status)
	require.Equal(t, 404, call(t, "PATCH", "/admin/integrations/access-packs/00000000-0000-0000-0000-000000000001", u.it, map[string]any{"name": "z"}).Status)
	// another tenant cannot read or change it (IDOR)
	require.Equal(t, 404, call(t, "GET", "/admin/integrations/access-packs/"+id, u.acme, nil).Status)
	require.Equal(t, 404, call(t, "PATCH", "/admin/integrations/access-packs/"+id, u.acme, map[string]any{"name": "pwn"}).Status)
	// deactivate: no longer matches a joiner
	off := call(t, "PATCH", "/admin/integrations/access-packs/"+id, u.it, map[string]any{"active": false})
	require.Equal(t, 200, off.Status, string(off.Body))
	require.Equal(t, false, off.Data()["active"])
}

func TestBaselinePackIsSingleton(t *testing.T) {
	u := login(t)
	before := call(t, "GET", "/admin/integrations/access-packs?limit=100", u.acme, nil)
	require.Equal(t, 200, before.Status, string(before.Body))
	var old string
	for _, p := range before.List() {
		m := p.(map[string]any)
		if m["baseline"] == true {
			old = m["id"].(string)
		}
	}
	require.NotEmpty(t, old, "acme is seeded with a baseline pack")
	n := call(t, "POST", "/admin/integrations/access-packs", u.acme, map[string]any{"name": "New baseline " + testkit.Unique(), "baseline": true, "apps": []map[string]any{{"provider": "slack", "grants": "general"}}})
	require.Equal(t, 201, n.Status, string(n.Body))
	require.Equal(t, false, call(t, "GET", "/admin/integrations/access-packs/"+old, u.acme, nil).Data()["baseline"])
	// restore the original baseline for other tests
	require.Equal(t, 200, call(t, "PATCH", "/admin/integrations/access-packs/"+old, u.acme, map[string]any{"baseline": true}).Status)
}
