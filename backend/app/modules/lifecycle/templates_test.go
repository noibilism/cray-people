package lifecycle_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func tpl(name string, tasks ...map[string]any) map[string]any {
	return map[string]any{"kind": "onboarding", "name": name, "description": "x", "tasks": tasks}
}

func task(key string, extra map[string]any) map[string]any {
	m := map[string]any{"key": key, "title": "Task " + key, "owner_role": "hr"}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestTemplatesCRUD(t *testing.T) {
	u := login(t)
	l := call(t, "GET", "/admin/lifecycle/templates", u.hr, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.GreaterOrEqual(t, len(l.List()), 2)
	require.Equal(t, 422, call(t, "GET", "/admin/lifecycle/templates?kind=weird", u.hr, nil).Status)
	require.NotEmpty(t, call(t, "GET", "/admin/lifecycle/templates?kind=offboarding", u.hr, nil).List())

	name := "Sales onboarding " + testkit.Unique()
	c := call(t, "POST", "/admin/lifecycle/templates", u.hr, tpl(name,
		task("sign", map[string]any{"owner_role": "employee", "task_type": "document", "due_offset_days": -3}),
		task("acct", map[string]any{"owner_role": "it", "task_type": "provisioning", "provider": "slack", "depends_on": []string{"sign"}}),
		task("kit", map[string]any{"owner_role": "it", "task_type": "asset", "depends_on": []string{"sign", "acct"}})))
	require.Equal(t, 201, c.Status, string(c.Body))
	id := c.Data()["id"].(string)
	require.Len(t, c.Data()["tasks"], 3)
	require.Equal(t, 409, call(t, "POST", "/admin/lifecycle/templates", u.hr, tpl(name, task("a", nil))).Status)

	g := call(t, "GET", "/admin/lifecycle/templates/"+id, u.hr, nil)
	require.Equal(t, 200, g.Status, string(g.Body))
	require.Equal(t, float64(3), g.Data()["task_count"])

	p := call(t, "PATCH", "/admin/lifecycle/templates/"+id, u.hr, map[string]any{"description": "changed", "tasks": []map[string]any{task("only", nil)}})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Len(t, p.Data()["tasks"], 1)
	require.Equal(t, "changed", p.Data()["description"])

	// the default can be swapped but never switched off
	def := call(t, "GET", "/admin/lifecycle/templates?kind=onboarding", u.hr, nil).List()[0].(map[string]any)
	require.Equal(t, true, def["is_default"])
	defID := def["id"].(string)
	require.Equal(t, 422, call(t, "PATCH", "/admin/lifecycle/templates/"+defID, u.hr, map[string]any{"active": false}).Status)
	require.Equal(t, 422, call(t, "PATCH", "/admin/lifecycle/templates/"+defID, u.hr, map[string]any{"is_default": false}).Status)
	sw := call(t, "PATCH", "/admin/lifecycle/templates/"+id, u.hr, map[string]any{"is_default": true})
	require.Equal(t, 200, sw.Status, string(sw.Body))
	require.Equal(t, false, call(t, "GET", "/admin/lifecycle/templates/"+defID, u.hr, nil).Data()["is_default"])
	// hand it back so the rest of the suite and the demo keep the standard checklist
	require.Equal(t, 200, call(t, "PATCH", "/admin/lifecycle/templates/"+defID, u.hr, map[string]any{"is_default": true}).Status)
	require.Equal(t, 200, call(t, "PATCH", "/admin/lifecycle/templates/"+id, u.hr, map[string]any{"active": false}).Status)
	require.Equal(t, 409, call(t, "PATCH", "/admin/lifecycle/templates/"+id, u.hr, map[string]any{"name": def["name"]}).Status, "name already used")
}

func TestTemplateValidation(t *testing.T) {
	u := login(t)
	bad := []map[string]any{
		tpl("a"), // no tasks
		tpl("b", task("x", map[string]any{"depends_on": []string{"nope"}})),
		tpl("c", task("x", map[string]any{"depends_on": []string{"x"}})),
		tpl("d", task("x", map[string]any{"depends_on": []string{"y"}}), task("y", map[string]any{"depends_on": []string{"x"}})), // cycle
		tpl("e", task("x", nil), task("x", nil)),                                                                                 // duplicate key
		tpl("f", task("Bad Key", nil)),                                                                                           // key shape
		tpl("g", task("x", map[string]any{"owner_role": "boss"})),                                                                // role
		tpl("h", task("x", map[string]any{"task_type": "magic"})),                                                                // type
		tpl("i", task("x", map[string]any{"provider": "slack"})),                                                                 // provider on a manual task
		tpl("j", task("x", map[string]any{"task_type": "provisioning", "provider": "nope"})),
		tpl("k", task("x", map[string]any{"due_offset_days": 9999})),
		{"kind": "weird", "name": "x", "tasks": []map[string]any{task("x", nil)}},
		{"kind": "onboarding", "name": " ", "tasks": []map[string]any{task("x", nil)}},
		{"kind": "onboarding", "name": "z", "tasks": []map[string]any{task("x", nil)}, "tenant_id": "x"},
	}
	for i, b := range bad {
		r := call(t, "POST", "/admin/lifecycle/templates", u.hr, b)
		require.Equal(t, 422, r.Status, "case %d: %s", i, string(r.Body))
	}
	require.Equal(t, 400, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/lifecycle/templates", Token: u.hr.Access, Raw: []byte("{")}).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/lifecycle/templates/nope", u.hr, nil).Status)
	require.Equal(t, 404, call(t, "PATCH", "/admin/lifecycle/templates/00000000-0000-0000-0000-000000000009", u.hr, map[string]any{"name": "q"}).Status)
	// another tenant cannot see cray templates
	id := call(t, "GET", "/admin/lifecycle/templates", u.hr, nil).List()[0].(map[string]any)["id"].(string)
	require.Equal(t, 404, call(t, "GET", "/admin/lifecycle/templates/"+id, u.acme, nil).Status)
	require.Equal(t, 404, call(t, "PATCH", "/admin/lifecycle/templates/"+id, u.acme, map[string]any{"name": "pwn"}).Status)
}

func TestLifecycleAuthorisationMatrix(t *testing.T) {
	u := login(t)
	e := env(t, "cray")
	cid := e.scalar(t, `SELECT id::text FROM lifecycle_cases WHERE tenant_id=$1 AND kind='onboarding' LIMIT 1`, e.id)
	tid := taskID(t, e, cid, "contract")
	routes := []struct{ method, path string }{
		{"GET", "/admin/lifecycle/templates"},
		{"POST", "/admin/lifecycle/templates"},
		{"GET", "/admin/lifecycle/templates/" + cid},
		{"PATCH", "/admin/lifecycle/templates/" + cid},
		{"GET", "/admin/onboarding"},
		{"GET", "/admin/onboarding/" + cid},
		{"POST", "/admin/onboarding/" + cid + "/tasks/" + tid + "/complete"},
		{"GET", "/admin/offboarding"},
		{"POST", "/admin/offboarding"},
		{"GET", "/admin/offboarding/" + cid},
		{"POST", "/admin/offboarding/" + cid + "/tasks/" + tid + "/complete"},
		{"POST", "/admin/offboarding/" + cid + "/revoke-access"},
		{"POST", "/admin/offboarding/" + cid + "/final-pay"},
		{"POST", "/admin/offboarding/" + cid + "/exit-interview"},
		{"POST", "/admin/offboarding/" + cid + "/handover"},
	}
	for _, r := range routes {
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: r.method, Path: r.path}).Status, r.method+" "+r.path)
		for name, tok := range map[string]testkit.Tokens{"employee": u.emp, "manager": u.mgr, "finance": u.finance} {
			resp := call(t, r.method, r.path, tok, nil)
			require.Equal(t, 403, resp.Status, name+" "+r.method+" "+r.path+" "+string(resp.Body))
		}
		// nothing returns 5xx on an empty body for an authorised caller
		require.Less(t, call(t, r.method, r.path, u.hr, nil).Status, 500, r.method+" "+r.path)
	}
	// /me routes reach every tenant principal, with or without an employee record
	for _, tok := range []testkit.Tokens{u.owner, u.hr, u.emp, u.acme} {
		r := call(t, "GET", "/me/onboarding", tok, nil)
		require.Equal(t, 200, r.Status, string(r.Body))
	}
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/me/onboarding"}).Status)
	require.Equal(t, 403, call(t, "GET", "/team/onboarding", u.emp, nil).Status)
	require.Equal(t, 200, call(t, "GET", "/team/onboarding", u.mgr, nil).Status)
}
