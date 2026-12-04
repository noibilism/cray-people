package core_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// deptKit creates throwaway departments through the API and removes them (leaf first) when the test ends.
type deptKit struct {
	t     *testing.T
	token string
	made  []string
}

func newDeptKit(t *testing.T, token string) *deptKit {
	k := &deptKit{t: t, token: token}
	t.Cleanup(func() {
		for i := len(k.made) - 1; i >= 0; i-- {
			testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/departments/" + k.made[i], Token: k.token})
		}
	})
	return k
}

func (k *deptKit) mk(name string, parent any) string {
	k.t.Helper()
	body := map[string]any{"code": "T" + strings.ToUpper(testkit.Unique()), "name": name}
	if parent != nil {
		body["parent_id"] = parent
	}
	r := testkit.Do(k.t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: k.token, Body: body})
	require.Equal(k.t, 201, r.Status, string(r.Body))
	id := r.Data()["id"].(string)
	k.made = append(k.made, id)
	return id
}

func (k *deptKit) get(id string) map[string]any {
	k.t.Helper()
	r := testkit.Do(k.t, testkit.Req{Path: "/admin/departments/" + id, Token: k.token})
	require.Equal(k.t, 200, r.Status, string(r.Body))
	return r.Data()
}

func (k *deptKit) move(id string, parent any) *testkit.Resp {
	return testkit.Do(k.t, testkit.Req{Method: "PATCH", Path: "/admin/departments/" + id, Token: k.token, Body: map[string]any{"parent_id": parent}})
}

func reasonOf(r *testkit.Resp) string {
	var out struct {
		Error struct {
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(r.Body, &out)
	s, _ := out.Error.Details["reason"].(string)
	return s
}

func TestDepartmentHierarchyShape(t *testing.T) {
	o := owner(t)
	k := newDeptKit(t, o.Access)
	a := k.mk("Hier A "+testkit.Unique(), nil)
	b := k.mk("Hier B", a)
	c := k.mk("Hier C", b)

	ga, gc := k.get(a), k.get(c)
	require.Nil(t, ga["parent_id"])
	require.EqualValues(t, 1, ga["depth"])
	require.EqualValues(t, 1, ga["child_count"])
	require.Equal(t, b, gc["parent_id"])
	require.EqualValues(t, 3, gc["depth"])
	require.True(t, strings.HasSuffix(gc["path"].(string), " / Hier B / Hier C"), gc["path"])
	require.True(t, strings.HasPrefix(gc["path"].(string), ga["name"].(string)+" / "))
	for _, f := range []string{"employee_count", "employee_count_total", "child_count", "path", "depth", "parent_id"} {
		require.Contains(t, gc, f)
	}

	// flat list carries the same fields and can be narrowed to a subtree or to direct children
	l := testkit.Do(t, testkit.Req{Path: "/admin/departments?root_id=" + a + "&sort=path", Token: o.Access})
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Len(t, l.List(), 3)
	require.Equal(t, a, l.List()[0].(map[string]any)["id"])
	l = testkit.Do(t, testkit.Req{Path: "/admin/departments?parent_id=" + a, Token: o.Access})
	require.Len(t, l.List(), 1)
	l = testkit.Do(t, testkit.Req{Path: "/admin/departments?parent_id=nope", Token: o.Access})
	require.Equal(t, 422, l.Status)

	// the tree endpoint nests, and search keeps ancestors of a hit
	tr := testkit.Do(t, testkit.Req{Path: "/admin/departments/tree?root_id=" + a, Token: o.Access})
	require.Equal(t, 200, tr.Status, string(tr.Body))
	root := tr.List()[0].(map[string]any)
	require.Equal(t, a, root["id"])
	kids := root["children"].([]any)
	require.Len(t, kids, 1)
	require.Equal(t, b, kids[0].(map[string]any)["id"])
	require.Equal(t, c, kids[0].(map[string]any)["children"].([]any)[0].(map[string]any)["id"])
	tr = testkit.Do(t, testkit.Req{Path: "/admin/departments/tree?q=Hier%20C", Token: o.Access})
	require.Equal(t, 200, tr.Status, string(tr.Body))
	var hit map[string]any
	for _, n := range tr.List() {
		if n.(map[string]any)["id"] == a {
			hit = n.(map[string]any)
		}
	}
	require.NotNil(t, hit, "the hit's root is kept")
	require.NotEqual(t, true, hit["match"])
	leaf := hit["children"].([]any)[0].(map[string]any)["children"].([]any)[0].(map[string]any)
	require.Equal(t, true, leaf["match"])
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: "/admin/departments/tree?root_id=" + uuid.NewString(), Token: o.Access}).Status)
}

func TestDepartmentCycleRejection(t *testing.T) {
	o := owner(t)
	k := newDeptKit(t, o.Access)
	a := k.mk("Cyc A "+testkit.Unique(), nil)
	b := k.mk("Cyc B", a)
	c := k.mk("Cyc C", b)

	r := k.move(a, a)
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "self_parent", reasonOf(r))
	r = k.move(a, b) // direct: a becomes a child of its own child
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "cycle", reasonOf(r))
	r = k.move(a, c) // indirect: a becomes a child of its own grandchild
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "cycle", reasonOf(r))
	require.Nil(t, k.get(a)["parent_id"], "a rejected move changes nothing")

	// parent that does not exist, and a parent id of the wrong type
	r = k.move(b, uuid.NewString())
	require.Equal(t, 422, r.Status)
	require.Equal(t, "parent_not_found", reasonOf(r))
	r = k.move(b, "not-a-uuid")
	require.Equal(t, 422, r.Status)

	// the database guard refuses the same things even for direct SQL (seeds, imports, psql)
	ctx := context.Background()
	err := core.WithTenantTx(ctx, testkit.TenantID(t, "cray"), func(c2 context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c2, `UPDATE departments SET parent_id = $2 WHERE id = $1`, a, c)
		return e
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "department_cycle")
	err = core.WithTenantTx(ctx, testkit.TenantID(t, "cray"), func(c2 context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c2, `UPDATE departments SET parent_id = id WHERE id = $1`, a)
		return e
	})
	require.Error(t, err)
}

func TestDepartmentConcurrentMovesCannotMakeALoop(t *testing.T) {
	o := owner(t)
	k := newDeptKit(t, o.Access)
	for round := 0; round < 6; round++ {
		x := k.mk(fmt.Sprintf("Race X%d", round), nil)
		y := k.mk(fmt.Sprintf("Race Y%d", round), nil)
		var wg sync.WaitGroup
		res := make([]int, 2)
		wg.Add(2)
		go func() { defer wg.Done(); res[0] = k.move(x, y).Status }()
		go func() { defer wg.Done(); res[1] = k.move(y, x).Status }()
		wg.Wait()
		ok := 0
		for _, s := range res {
			require.Contains(t, []int{200, 422}, s, "round %d: %v", round, res)
			if s == 200 {
				ok++
			}
		}
		require.Equal(t, 1, ok, "round %d: exactly one of two opposing moves may win: %v", round, res)
		px, py := k.get(x)["parent_id"], k.get(y)["parent_id"]
		require.False(t, px != nil && py != nil, "round %d: both have parents: a loop", round)
	}
}

func TestDepartmentMoveSubtreeAndAudit(t *testing.T) {
	o := owner(t)
	k := newDeptKit(t, o.Access)
	tag := testkit.Unique()
	fin := k.mk("Mv Fin "+tag, nil)
	acc := k.mk("Mv Accounts", fin)
	ap := k.mk("Mv AP", acc)
	ops := k.mk("Mv Ops "+tag, nil)

	finName := k.get(fin)["name"].(string)
	opsName := k.get(ops)["name"].(string)
	require.Equal(t, finName+" / Mv Accounts / Mv AP", k.get(ap)["path"])

	// move Accounts (with AP) under Ops
	r := k.move(acc, ops)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, opsName+" / Mv Accounts", r.Data()["path"])
	require.Equal(t, opsName+" / Mv Accounts / Mv AP", k.get(ap)["path"], "descendants follow the move")
	require.EqualValues(t, 3, k.get(ap)["depth"])
	require.EqualValues(t, 0, k.get(fin)["child_count"])
	require.EqualValues(t, 1, k.get(ops)["child_count"])

	// move to the top level with null, and a no-op move succeeds without a second audit row
	r = k.move(acc, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Nil(t, r.Data()["parent_id"])
	require.Equal(t, 200, k.move(acc, nil).Status)

	// both real moves are audited with old and new parent
	a := testkit.Do(t, testkit.Req{Path: "/admin/audit?action=admin.department.move&object=" + acc, Token: o.Access})
	require.Equal(t, 200, a.Status, string(a.Body))
	rows := a.List()
	require.Len(t, rows, 2, string(a.Body))
	newest := rows[0].(map[string]any)["detail"].(map[string]any)
	before, after := newest["before"].(map[string]any), newest["after"].(map[string]any)
	require.Equal(t, ops, before["parent_id"])
	require.Nil(t, after["parent_id"])
	require.Equal(t, opsName, before["parent_path"])
	oldest := rows[1].(map[string]any)["detail"].(map[string]any)
	require.Equal(t, fin, oldest["before"].(map[string]any)["parent_id"])
	require.Equal(t, ops, oldest["after"].(map[string]any)["parent_id"])
	require.EqualValues(t, 1, oldest["meta"].(map[string]any)["descendants"])

	// create is audited too, and a rename is an update not a move
	cr := testkit.Do(t, testkit.Req{Path: "/admin/audit?action=admin.department.create&object=" + ap, Token: o.Access})
	require.Len(t, cr.List(), 1)
	rn := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/departments/" + ap, Token: o.Access, Body: map[string]any{"name": "Mv AP renamed"}})
	require.Equal(t, 200, rn.Status, string(rn.Body))
	require.Len(t, testkit.Do(t, testkit.Req{Path: "/admin/audit?action=admin.department.update&object=" + ap, Token: o.Access}).List(), 1)
	require.Len(t, testkit.Do(t, testkit.Req{Path: "/admin/audit?action=admin.department.move&object=" + ap, Token: o.Access}).List(), 0)

	// an inactive department cannot receive children
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/departments/" + ops, Token: o.Access, Body: map[string]any{"active": false}}).Status)
	r = k.move(fin, ops)
	require.Equal(t, 422, r.Status)
	require.Equal(t, "parent_inactive", reasonOf(r))
}

func TestDepartmentDepthLimit(t *testing.T) {
	o := owner(t)
	k := newDeptKit(t, o.Access)
	var parent any
	var ids []string
	for i := 1; i <= core.MaxDepartmentDepth; i++ {
		id := k.mk(fmt.Sprintf("Deep %d %s", i, testkit.Unique()), parent)
		ids = append(ids, id)
		parent = id
	}
	require.EqualValues(t, core.MaxDepartmentDepth, k.get(ids[len(ids)-1])["depth"])
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: o.Access, Body: map[string]any{"code": "TX" + testkit.Unique(), "name": "too deep", "parent_id": parent}})
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "max_depth", reasonOf(r))

	// moving a two level subtree under the deepest node would pass the limit, and so would one level under depth 8's parent
	top := k.mk("Deep top "+testkit.Unique(), nil)
	mid := k.mk("Deep mid", top)
	_ = k.mk("Deep leaf", mid)
	r = k.move(top, ids[len(ids)-2]) // depth 7 parent + height 3 = 10
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "max_depth", reasonOf(r))
	// a single node still fits under the depth 7 parent (7 + 1 = 8)
	single := k.mk("Deep single "+testkit.Unique(), nil)
	require.Equal(t, 200, k.move(single, ids[len(ids)-2]).Status)

	// the guard trigger enforces it for raw SQL as well
	err := core.WithTenantTx(context.Background(), testkit.TenantID(t, "cray"), func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `INSERT INTO departments (tenant_id, code, name, parent_id) VALUES ($1, $2, 'raw too deep', $3)`, testkit.TenantID(t, "cray"), "RAW"+testkit.Unique(), parent)
		return e
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "department_depth")
}

// setEmployeeDept points one seeded employee at a department and restores the old one when the test ends.
func setEmployeeDept(t *testing.T, dept string) (empID string) {
	t.Helper()
	ctx := context.Background()
	tenant := testkit.TenantID(t, "cray")
	var old *string
	require.NoError(t, core.WithTenantTx(ctx, tenant, func(c context.Context, db core.DBTX) error {
		if err := db.QueryRowContext(c, `SELECT id::text, department_id::text FROM employees WHERE tenant_id=$1 AND status='active' AND user_id IS NULL ORDER BY employee_number LIMIT 1`, tenant).Scan(&empID, &old); err != nil {
			return err
		}
		_, err := db.ExecContext(c, `UPDATE employees SET department_id=$2 WHERE id=$1`, empID, dept)
		return err
	}))
	t.Cleanup(func() {
		_ = core.WithTenantTx(ctx, tenant, func(c context.Context, db core.DBTX) error {
			_, err := db.ExecContext(c, `UPDATE employees SET department_id=$2::uuid WHERE id=$1`, empID, old)
			return err
		})
	})
	return empID
}

func TestDepartmentDeleteRulesAndReassign(t *testing.T) {
	o := owner(t)
	k := newDeptKit(t, o.Access)
	tag := testkit.Unique()
	parent := k.mk("Del Parent "+tag, nil)
	child := k.mk("Del Child", parent)
	grand := k.mk("Del Grand", child)
	target := k.mk("Del Target "+tag, nil)
	del := func(id, q string) *testkit.Resp {
		return testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/departments/" + id + q, Token: o.Access})
	}

	// children block the delete with a 409 that says how to continue
	r := del(parent, "")
	require.Equal(t, 409, r.Status, string(r.Body))
	require.Equal(t, "has_children", reasonOf(r))
	require.Contains(t, string(r.Body), "reassign_to")

	// so do employees, with their count
	emp := setEmployeeDept(t, grand)
	r = del(grand, "")
	require.Equal(t, 409, r.Status, string(r.Body))
	require.Equal(t, "has_employees", reasonOf(r))
	require.Contains(t, string(r.Body), `"employees":1`)

	// headcount: direct on the leaf, rolled up on every ancestor
	require.EqualValues(t, 1, k.get(grand)["employee_count"])
	require.EqualValues(t, 0, k.get(parent)["employee_count"])
	require.EqualValues(t, 1, k.get(parent)["employee_count_total"])
	require.EqualValues(t, 1, k.get(child)["employee_count_total"])

	// reassign validation
	require.Equal(t, 422, del(grand, "?reassign_to="+grand).Status)
	require.Equal(t, 422, del(parent, "?reassign_to="+grand).Status, "target inside the deleted subtree")
	require.Equal(t, 422, del(grand, "?reassign_to="+uuid.NewString()).Status)
	require.Equal(t, 422, del(grand, "?reassign_to=nope").Status)

	// delete the leaf, moving its people
	require.Equal(t, 204, del(grand, "?reassign_to="+target).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: "/admin/departments/" + grand, Token: o.Access}).Status)
	require.EqualValues(t, 1, k.get(target)["employee_count"])
	_ = emp
	// delete the middle node moving its (now empty) subtree under the target
	h := k.mk("Del Grand 2", child)
	require.Equal(t, 204, del(child, "?reassign_to="+target).Status)
	require.Equal(t, target, k.get(h)["parent_id"])
	require.EqualValues(t, 2, k.get(h)["depth"])
	// the delete is audited with where things went
	a := testkit.Do(t, testkit.Req{Path: "/admin/audit?action=admin.department.delete&object=" + child, Token: o.Access})
	require.Len(t, a.List(), 1, string(a.Body))
	meta := a.List()[0].(map[string]any)["detail"].(map[string]any)["meta"].(map[string]any)
	require.EqualValues(t, 1, meta["children_moved"])
	require.Equal(t, target, meta["reassign_to"])

	// a plain empty leaf deletes without any parameter, and a second delete is a 404
	leaf := k.mk("Del Leaf", parent)
	require.Equal(t, 204, del(leaf, "").Status)
	require.Equal(t, 404, del(leaf, "").Status)
	require.Equal(t, 404, del(uuid.NewString(), "").Status)
}

func TestDepartmentHierarchyIsTenantIsolated(t *testing.T) {
	o := owner(t)
	acme := testkit.Demo(t, "acme", "admin@acme.test")
	k := newDeptKit(t, o.Access)
	mine := k.mk("Iso Cray "+testkit.Unique(), nil)
	kid := k.mk("Iso Cray Kid", mine)

	// another tenant cannot read, edit, delete or hang anything under it
	for _, req := range []testkit.Req{
		{Path: "/admin/departments/" + mine},
		{Method: "PATCH", Path: "/admin/departments/" + mine, Body: map[string]any{"name": "pwned"}},
		{Method: "DELETE", Path: "/admin/departments/" + kid},
		{Path: "/admin/departments/tree?root_id=" + mine},
	} {
		req.Token = acme.Access
		r := testkit.Do(t, req)
		require.Equal(t, 404, r.Status, "%s %s: %s", req.Method, req.Path, string(r.Body))
	}
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: acme.Access, Body: map[string]any{"code": "X" + testkit.Unique(), "name": "x", "parent_id": mine}})
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Equal(t, "parent_not_found", reasonOf(r))
	own := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: acme.Access, Body: map[string]any{"code": "X" + testkit.Unique(), "name": "acme own"}})
	require.Equal(t, 201, own.Status, string(own.Body))
	ownID := own.Data()["id"].(string)
	t.Cleanup(func() {
		testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/departments/" + ownID, Token: acme.Access})
	})
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/departments/" + ownID, Token: acme.Access, Body: map[string]any{"parent_id": mine}}).Status)

	// neither list nor tree leaks a foreign row
	for _, p := range []string{"/admin/departments?limit=100", "/admin/departments/tree"} {
		body := string(testkit.Do(t, testkit.Req{Path: p, Token: acme.Access}).Body)
		require.NotContains(t, body, mine)
		require.NotContains(t, body, kid)
	}

	// the database itself: RLS pins the helper functions and the paths view to the caller's tenant
	ctx := context.Background()
	crayT, acmeT := testkit.TenantID(t, "cray"), testkit.TenantID(t, "acme")
	require.NoError(t, core.WithTenantTx(ctx, acmeT, func(c context.Context, db core.DBTX) error {
		var n int
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM department_subtree($1::uuid)`, mine).Scan(&n))
		require.Zero(t, n, "subtree of a foreign department is empty")
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM department_ancestors($1::uuid)`, kid).Scan(&n))
		require.Zero(t, n)
		require.NoError(t, db.QueryRowContext(c, `SELECT count(*) FROM department_paths WHERE tenant_id = $1`, crayT).Scan(&n))
		require.Zero(t, n)
		return nil
	}))
	// a cross tenant parent cannot be written even in SQL (composite foreign key plus RLS)
	err := core.WithTenantTx(ctx, acmeT, func(c context.Context, db core.DBTX) error {
		_, e := db.ExecContext(c, `INSERT INTO departments (tenant_id, code, name, parent_id) VALUES ($1, $2, 'sneaky', $3)`, acmeT, "SN"+testkit.Unique(), mine)
		return e
	})
	require.Error(t, err)
}

func TestDepartmentPermissions(t *testing.T) {
	o := owner(t)
	k := newDeptKit(t, o.Access)
	d := k.mk("Perm "+testkit.Unique(), nil)
	// an ordinary employee has no admin access at all
	emp := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	for _, req := range []testkit.Req{
		{Path: "/admin/departments"}, {Path: "/admin/departments/tree"}, {Path: "/admin/departments/" + d},
		{Method: "POST", Path: "/admin/departments", Body: map[string]any{"code": "Z1", "name": "z"}},
		{Method: "PATCH", Path: "/admin/departments/" + d, Body: map[string]any{"parent_id": nil}},
		{Method: "DELETE", Path: "/admin/departments/" + d},
	} {
		req.Token = emp.Access
		r := testkit.Do(t, req)
		require.Contains(t, []int{401, 403}, r.Status, "%s %s", req.Method, req.Path)
	}
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/admin/departments/tree"}).Status)
	// validation of the body
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: o.Access, Body: map[string]any{"code": "Q" + testkit.Unique(), "name": "x", "parent_id": 5}}).Status)
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "GET", Path: "/admin/departments?sort=bogus", Token: o.Access}).Status)
	require.Equal(t, 409, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/departments", Token: o.Access, Body: map[string]any{"code": k.get(d)["code"], "name": "dup"}}).Status)
}
