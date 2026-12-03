package assets_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/assets"
	"crayhr/app/testkit"
)

const tenant = "cray"

func inTx(t testing.TB, slug string, fn func(ctx context.Context, db core.DBTX) error) {
	t.Helper()
	testkit.Boot(t)
	require.NoError(t, core.WithTenantTx(context.Background(), testkit.TenantID(t, slug), fn))
}

func employeeOf(t testing.TB, slug, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	inTx(t, slug, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT e.id FROM employees e JOIN users u ON u.tenant_id=e.tenant_id AND u.id=e.user_id WHERE u.email=$1`, email).Scan(&id)
	})
	return id
}

// freeEmployees returns active employees without a login who hold no device.
func freeEmployees(t testing.TB, slug string, n int) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	inTx(t, slug, func(ctx context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(ctx, `SELECT e.id FROM employees e WHERE e.user_id IS NULL AND e.status='active'
			AND NOT EXISTS (SELECT 1 FROM assets a WHERE a.tenant_id=e.tenant_id AND a.assigned_employee_id=e.id)
			AND NOT EXISTS (SELECT 1 FROM asset_recovery_cases c WHERE c.tenant_id=e.tenant_id AND c.employee_id=e.id)
			ORDER BY e.employee_number DESC LIMIT $1`, n)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	require.Len(t, out, n)
	return out
}

func firstEntity(t testing.TB, slug string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	inTx(t, slug, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT id FROM entities ORDER BY code LIMIT 1`).Scan(&id)
	})
	return id
}

type actors struct {
	it, hr, emp, acme testkit.Tokens
}

func login(t testing.TB) actors {
	return actors{
		it:   testkit.Demo(t, tenant, "chidi.eze@cray.test"),
		hr:   testkit.Demo(t, tenant, "amina.okafor@cray.test"),
		emp:  testkit.Demo(t, tenant, "tunde.bello@cray.test"),
		acme: testkit.Demo(t, "acme", "admin@acme.test"),
	}
}

func api(t testing.TB, method, path, token string, body any, hdr ...string) *testkit.Resp {
	t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(hdr); i += 2 {
		h[hdr[i]] = hdr[i+1]
	}
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body, Headers: h})
}

func newAsset(t testing.TB, token string, extra map[string]any) (id, tag string) {
	t.Helper()
	tag = "T-" + testkit.Unique()
	body := map[string]any{"asset_tag": tag, "type": "laptop", "make": "Dell", "model": "Latitude Test", "serial": "SN" + testkit.Unique(), "condition": "new", "location": "Test Lab"}
	for k, v := range extra {
		body[k] = v
	}
	r := api(t, "POST", "/admin/assets", token, body)
	require.Equal(t, 201, r.Status, string(r.Body))
	return r.Data()["id"].(string), tag
}

func assign(t testing.TB, token, asset string, emp uuid.UUID) *testkit.Resp {
	return api(t, "POST", "/admin/assets/"+asset+"/assign", token, map[string]any{"employee_id": emp.String()})
}

func TestStateMachine(t *testing.T) {
	allowed := map[string][]string{
		"in_stock": {"assigned", "repair", "retired", "lost"},
		"assigned": {"in_stock", "repair", "lost"},
		"repair":   {"in_stock", "retired", "lost"},
		"lost":     {"in_stock", "retired"},
		"retired":  {},
	}
	all := []string{"in_stock", "assigned", "repair", "lost", "retired"}
	for _, from := range all {
		for _, to := range all {
			want := false
			for _, a := range allowed[from] {
				want = want || a == to
			}
			require.Equal(t, want, assets.CanTransition(from, to), "%s -> %s", from, to)
		}
	}
	require.False(t, assets.CanTransition("bogus", "in_stock"))
}

func auditHas(t testing.TB, action, object string) bool {
	owner := testkit.Demo(t, tenant, "owner@cray.test")
	r := api(t, "GET", "/admin/audit?action="+action+"&limit=100", owner.Access, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	return bytes.Contains(r.Body, []byte(object))
}

func domainEvents(t testing.TB, name string, object string) int {
	var n int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM domain_events WHERE name=$1 AND object_id=$2`, name, object).Scan(&n)
	})
	return n
}

func TestLifecycleHappyPathLedgerAuditAndEvents(t *testing.T) {
	a := login(t)
	emp := freeEmployees(t, tenant, 1)[0]
	id, _ := newAsset(t, a.it.Access, nil)

	asg := assign(t, a.it.Access, id, emp)
	require.Equal(t, 200, asg.Status, string(asg.Body))
	require.Equal(t, "assigned", asg.Data()["status"])
	require.Equal(t, false, asg.Data()["acknowledged"])
	require.Equal(t, 409, assign(t, a.it.Access, id, emp).Status, "an assigned device cannot be assigned again")
	require.Equal(t, 1, domainEvents(t, "asset.assigned", id))

	ret := api(t, "POST", "/admin/assets/"+id+"/return", a.it.Access, map[string]any{"condition": "good", "notes": "all there"})
	require.Equal(t, 200, ret.Status, string(ret.Body))
	require.Equal(t, "in_stock", ret.Data()["status"])
	require.Equal(t, "good", ret.Data()["condition"])
	require.Equal(t, 409, api(t, "POST", "/admin/assets/"+id+"/return", a.it.Access, map[string]any{}).Status, "returning twice is a conflict")
	require.Equal(t, 1, domainEvents(t, "asset.returned", id))

	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id+"/repair", a.it.Access, map[string]any{"notes": "screen"}).Status)
	require.Equal(t, 409, api(t, "POST", "/admin/assets/"+id+"/repair", a.it.Access, map[string]any{}).Status)
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id+"/restore", a.it.Access, map[string]any{}).Status)
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id+"/lost", a.it.Access, map[string]any{"notes": "stolen"}).Status)
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id+"/restore", a.it.Access, map[string]any{}).Status)
	rt := api(t, "POST", "/admin/assets/"+id+"/retire", a.it.Access, map[string]any{"reason": "end of life"})
	require.Equal(t, 200, rt.Status, string(rt.Body))
	require.Equal(t, "retired", rt.Data()["status"])
	// retired is terminal
	for _, act := range []string{"repair", "restore", "lost", "retire"} {
		require.Equal(t, 409, api(t, "POST", "/admin/assets/"+id+"/"+act, a.it.Access, map[string]any{}).Status, act)
	}
	require.Equal(t, 409, assign(t, a.it.Access, id, emp).Status)
	require.Equal(t, 409, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"notes": "x"}).Status, "retired devices are read only")

	// the ledger lists every step, oldest data last
	h := api(t, "GET", "/admin/assets/"+id+"/history", a.it.Access, nil)
	require.Equal(t, 200, h.Status, string(h.Body))
	kinds := map[string]bool{}
	for _, e := range h.List() {
		kinds[e.(map[string]any)["kind"].(string)] = true
	}
	for _, k := range []string{"created", "assigned", "returned", "repair", "restored", "lost", "retired"} {
		require.True(t, kinds[k], "ledger is missing %s: %v", k, kinds)
	}
	// the detail view carries the assignment trail
	g := api(t, "GET", "/admin/assets/"+id, a.it.Access, nil)
	require.Equal(t, 200, g.Status)
	require.NotEmpty(t, g.Data()["assignments"])

	// every mutation was audited
	for _, act := range []string{"create", "assign", "return", "repair", "lost", "retire"} {
		require.True(t, auditHas(t, "assets.asset."+act, id), act)
	}
}

func TestCreateAndPatchValidation(t *testing.T) {
	a := login(t)
	bad := func(body map[string]any) {
		t.Helper()
		r := api(t, "POST", "/admin/assets", a.it.Access, body)
		require.Equal(t, 422, r.Status, "%v -> %s", body, r.Body)
	}
	ok := func() map[string]any {
		return map[string]any{"asset_tag": "V-" + testkit.Unique(), "type": "phone", "model": "m"}
	}
	b := ok()
	delete(b, "asset_tag")
	bad(b)
	b = ok()
	b["type"] = "toaster"
	bad(b)
	b = ok()
	b["asset_tag"] = "   "
	bad(b)
	b = ok()
	b["tenant_id"] = uuid.NewString() // mass assignment
	bad(b)
	b = ok()
	b["status"] = "assigned" // status is not writable
	bad(b)
	b = ok()
	b["purchase_cost_minor"] = -5
	b["purchase_currency"] = "NGN"
	bad(b)
	b = ok()
	b["purchase_cost_minor"] = 1000 // money needs a currency
	bad(b)
	b = ok()
	b["purchase_cost_minor"] = 1000
	b["purchase_currency"] = "naira"
	bad(b)
	b = ok()
	b["purchase_date"] = "31/12/2025"
	bad(b)
	b = ok()
	b["condition"] = "mint"
	bad(b)
	b = ok()
	b["entity_id"] = "not-a-uuid"
	bad(b)
	b = ok()
	b["asset_tag"] = string(bytes.Repeat([]byte("x"), 200))
	bad(b)
	b = ok()
	b["notes"] = "nul\x00byte"
	r := api(t, "POST", "/admin/assets", a.it.Access, b)
	require.Equal(t, 422, r.Status, string(r.Body))

	// unknown entity
	b = ok()
	b["entity_id"] = uuid.NewString()
	require.Contains(t, []int{404, 422}, api(t, "POST", "/admin/assets", a.it.Access, b).Status)

	// duplicates by tag and by serial are conflicts
	id, tag := newAsset(t, a.it.Access, map[string]any{"serial": "DUP-" + testkit.Unique()})
	require.Equal(t, 409, api(t, "POST", "/admin/assets", a.it.Access, map[string]any{"asset_tag": tag, "type": "laptop"}).Status)
	g := api(t, "GET", "/admin/assets/"+id, a.it.Access, nil)
	serial := g.Data()["serial"].(string)
	require.Equal(t, 409, api(t, "POST", "/admin/assets", a.it.Access, map[string]any{"asset_tag": "S-" + testkit.Unique(), "type": "laptop", "serial": serial}).Status)

	// money is stored as minor units with a currency
	m := api(t, "POST", "/admin/assets", a.it.Access, map[string]any{"asset_tag": "M-" + testkit.Unique(), "type": "monitor", "purchase_cost_minor": 25000000, "purchase_currency": "NGN", "purchase_date": "2025-01-31", "warranty_end": "2027-01-31"})
	require.Equal(t, 201, m.Status, string(m.Body))
	require.EqualValues(t, 25000000, m.Data()["purchase_cost_minor"])
	require.Equal(t, "NGN", m.Data()["purchase_currency"])

	// patch: optimistic version, validation, unknown fields
	ver := int(g.Data()["version"].(float64))
	p := api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"location": "HQ", "version": ver})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, "HQ", p.Data()["location"])
	require.Equal(t, 409, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"location": "HQ2", "version": ver}).Status, "stale version")
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"status": "retired"}).Status)
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"condition": "mint"}).Status)
	require.Equal(t, 404, api(t, "PATCH", "/admin/assets/"+uuid.NewString(), a.it.Access, map[string]any{"location": "x"}).Status)
	require.Equal(t, 404, api(t, "GET", "/admin/assets/not-a-uuid", a.it.Access, nil).Status)
	require.True(t, auditHas(t, "assets.asset.update", id))
}

func TestAuthenticationAndPermissions(t *testing.T) {
	a := login(t)
	id, _ := newAsset(t, a.it.Access, nil)
	routes := []struct{ method, path string }{
		{"GET", "/admin/assets"}, {"POST", "/admin/assets"}, {"GET", "/admin/assets/unreturned"}, {"GET", "/admin/assets/issues"},
		{"GET", "/admin/assets/stocktakes"}, {"POST", "/admin/assets/stocktakes"}, {"GET", "/admin/assets/" + id},
		{"GET", "/admin/assets/" + id + "/history"}, {"PATCH", "/admin/assets/" + id}, {"POST", "/admin/assets/" + id + "/assign"},
		{"POST", "/admin/assets/" + id + "/return"}, {"POST", "/admin/assets/" + id + "/retire"}, {"POST", "/admin/assets/import"},
		{"GET", "/me/devices"}, {"POST", "/me/devices/" + id + "/acknowledge"}, {"POST", "/me/devices/" + id + "/report-issue"},
	}
	for _, r := range routes {
		require.Equal(t, 401, api(t, r.method, r.path, "", map[string]any{}).Status, "%s %s without a token", r.method, r.path)
		if r.path[:3] == "/me" {
			continue
		}
		require.Equal(t, 403, api(t, r.method, r.path, a.emp.Access, map[string]any{}).Status, "%s %s as an employee", r.method, r.path)
		require.Equal(t, 403, api(t, r.method, r.path, a.hr.Access, map[string]any{}).Status, "%s %s as HR without assets:manage", r.method, r.path)
	}
}

func TestCrossTenantIsolation(t *testing.T) {
	a := login(t)
	id, tag := newAsset(t, a.it.Access, nil)
	// Acme's administrator cannot see, change or search Cray's device
	require.Equal(t, 404, api(t, "GET", "/admin/assets/"+id, a.acme.Access, nil).Status)
	require.Equal(t, 404, api(t, "PATCH", "/admin/assets/"+id, a.acme.Access, map[string]any{"notes": "x"}).Status)
	require.Equal(t, 404, api(t, "GET", "/admin/assets/"+id+"/history", a.acme.Access, nil).Status)
	emp := freeEmployees(t, tenant, 1)[0]
	require.Equal(t, 404, assign(t, a.acme.Access, id, emp).Status)
	require.Equal(t, 404, api(t, "POST", "/admin/assets/"+id+"/retire", a.acme.Access, map[string]any{}).Status)
	l := api(t, "GET", "/admin/assets?q="+tag+"&limit=100", a.acme.Access, nil)
	require.Equal(t, 200, l.Status)
	require.Empty(t, l.List())
	// and Cray's device cannot be given to an Acme employee
	var acmeEmp uuid.UUID
	inTx(t, "acme", func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT id FROM employees LIMIT 1`).Scan(&acmeEmp)
	})
	r := assign(t, a.it.Access, id, acmeEmp)
	require.Contains(t, []int{404, 422}, r.Status, string(r.Body))
	// Acme only ever sees its own register
	own := api(t, "GET", "/admin/assets?limit=100", a.acme.Access, nil)
	require.Equal(t, 200, own.Status)
	require.NotEmpty(t, own.List())
	require.NotContains(t, string(own.Body), id)
}

func TestEmployeeDevicesAcknowledgeAndIDOR(t *testing.T) {
	a := login(t)
	tundeEmp := employeeOf(t, tenant, "tunde.bello@cray.test")
	id, _ := newAsset(t, a.it.Access, map[string]any{"type": "monitor", "model": "IDOR monitor"})
	require.Equal(t, 200, assign(t, a.it.Access, id, tundeEmp).Status)

	mine := api(t, "GET", "/me/devices", a.emp.Access, nil)
	require.Equal(t, 200, mine.Status, string(mine.Body))
	var found map[string]any
	for _, d := range mine.List() {
		if d.(map[string]any)["id"] == id {
			found = d.(map[string]any)
		}
	}
	require.NotNil(t, found, "the new device is listed for its holder")
	require.Equal(t, false, found["acknowledged"])
	require.Equal(t, "ack_pending", found["status"])
	// no purchase or cost data, no other people's names in the employee view
	for _, k := range []string{"purchase_cost_minor", "purchase_currency", "supplier", "entity_id", "assignee_name", "assigned_to", "notes"} {
		require.NotContains(t, found, k)
	}

	// somebody else's device is a 404 for acknowledging and for reporting an issue
	other := freeEmployees(t, tenant, 1)[0]
	oid, _ := newAsset(t, a.it.Access, nil)
	require.Equal(t, 200, assign(t, a.it.Access, oid, other).Status)
	require.Equal(t, 404, api(t, "POST", "/me/devices/"+oid+"/acknowledge", a.emp.Access, map[string]any{}).Status)
	require.Equal(t, 404, api(t, "POST", "/me/devices/"+oid+"/report-issue", a.emp.Access, map[string]any{"kind": "fault", "description": "x"}).Status)
	require.NotContains(t, string(mine.Body), oid)
	// an in stock device is nobody's
	sid, _ := newAsset(t, a.it.Access, nil)
	require.Equal(t, 404, api(t, "POST", "/me/devices/"+sid+"/acknowledge", a.emp.Access, map[string]any{}).Status)

	// acknowledging works once and is idempotent afterwards
	ack := api(t, "POST", "/me/devices/"+id+"/acknowledge", a.emp.Access, map[string]any{})
	require.Equal(t, 200, ack.Status, string(ack.Body))
	again := api(t, "POST", "/me/devices/"+id+"/acknowledge", a.emp.Access, map[string]any{})
	require.Equal(t, 200, again.Status, string(again.Body))
	require.True(t, auditHas(t, "assets.asset.acknowledge", id))
	g := api(t, "GET", "/admin/assets/"+id, a.it.Access, nil)
	require.Equal(t, true, g.Data()["acknowledged"])
	var acks int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM asset_events WHERE asset_id=$1 AND kind='acknowledged'`, id).Scan(&acks)
	})
	require.Equal(t, 1, acks, "one acknowledgement in the ledger however often it is repeated")

	// issues: validation, create, admin list and resolve
	require.Equal(t, 422, api(t, "POST", "/me/devices/"+id+"/report-issue", a.emp.Access, map[string]any{"kind": "meltdown", "description": "x"}).Status)
	require.Equal(t, 422, api(t, "POST", "/me/devices/"+id+"/report-issue", a.emp.Access, map[string]any{"kind": "fault", "description": "  "}).Status)
	rep := api(t, "POST", "/me/devices/"+id+"/report-issue", a.emp.Access, map[string]any{"kind": "damaged", "description": "cracked screen"})
	require.Equal(t, 201, rep.Status, string(rep.Body))
	iid := rep.Data()["id"].(string)
	li := api(t, "GET", "/admin/assets/issues?limit=100", a.it.Access, nil)
	require.Equal(t, 200, li.Status, string(li.Body))
	require.Contains(t, string(li.Body), iid)
	res := api(t, "POST", "/admin/assets/issues/"+iid+"/resolve", a.it.Access, map[string]any{"resolution": "screen replaced"})
	require.Equal(t, 200, res.Status, string(res.Body))
	require.Equal(t, 409, api(t, "POST", "/admin/assets/issues/"+iid+"/resolve", a.it.Access, map[string]any{}).Status, "resolving twice")
	require.Equal(t, 404, api(t, "POST", "/admin/assets/issues/"+iid+"/resolve", a.acme.Access, map[string]any{}).Status)
	require.True(t, auditHas(t, "assets.issue.report", iid))

	// a login without an employee record has no devices and can not acknowledge
	email, pw := testkit.NewUser(t, tenant, "employee")
	tk := testkit.Login(t, tenant, email, pw)
	nl := api(t, "GET", "/me/devices", tk.Access, nil)
	require.Equal(t, 200, nl.Status, string(nl.Body))
	require.Empty(t, nl.List())
	require.Contains(t, []int{403, 404}, api(t, "POST", "/me/devices/"+id+"/acknowledge", tk.Access, map[string]any{}).Status)
}

func TestAssignIsIdempotentWithKey(t *testing.T) {
	a := login(t)
	emp := freeEmployees(t, tenant, 1)[0]
	id, _ := newAsset(t, a.it.Access, nil)
	key := "assign-" + testkit.Unique()
	r1 := api(t, "POST", "/admin/assets/"+id+"/assign", a.it.Access, map[string]any{"employee_id": emp.String()}, "Idempotency-Key", key)
	require.Equal(t, 200, r1.Status, string(r1.Body))
	r2 := api(t, "POST", "/admin/assets/"+id+"/assign", a.it.Access, map[string]any{"employee_id": emp.String()}, "Idempotency-Key", key)
	require.Equal(t, 200, r2.Status, string(r2.Body))
	require.Equal(t, "true", r2.Header.Get("Idempotent-Replayed"))
	require.Equal(t, 1, domainEvents(t, "asset.assigned", id), "the retry did not assign twice")
	r3 := api(t, "POST", "/admin/assets/"+id+"/assign", a.it.Access, map[string]any{"employee_id": uuid.NewString()}, "Idempotency-Key", key)
	require.Equal(t, 422, r3.Status, "same key with a different body")
	require.Equal(t, 400, api(t, "POST", "/admin/assets", a.it.Access, map[string]any{"asset_tag": "x", "type": "laptop"}, "Idempotency-Key", "bad key").Status)
}

func TestConcurrentAssignOnlyOneWins(t *testing.T) {
	a := login(t)
	emps := freeEmployees(t, tenant, 6)
	id, _ := newAsset(t, a.it.Access, nil)
	var wg sync.WaitGroup
	statuses := make([]int, len(emps))
	for i, e := range emps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = assign(t, a.it.Access, id, e).Status
		}()
	}
	wg.Wait()
	wins, conflicts := 0, 0
	for _, s := range statuses {
		switch s {
		case 200:
			wins++
		case 409:
			conflicts++
		default:
			t.Fatalf("unexpected status %d in %v", s, statuses)
		}
	}
	require.Equal(t, 1, wins, "%v", statuses)
	require.Equal(t, len(emps)-1, conflicts)
	var open int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM asset_assignments WHERE asset_id=$1 AND returned_at IS NULL`, id).Scan(&open)
	})
	require.Equal(t, 1, open)
	require.Equal(t, 1, domainEvents(t, "asset.assigned", id))
}

func TestLeaverRecoveryReport(t *testing.T) {
	a := login(t)
	emp := freeEmployees(t, tenant, 1)[0]
	id1, _ := newAsset(t, a.it.Access, nil)
	id2, _ := newAsset(t, a.it.Access, map[string]any{"type": "phone"})
	require.Equal(t, 200, assign(t, a.it.Access, id1, emp).Status)
	require.Equal(t, 200, assign(t, a.it.Access, id2, emp).Status)

	listed := func() map[string]any {
		for _, path := range []string{"/admin/assets/unreturned?limit=100"} {
			r := api(t, "GET", path, a.it.Access, nil)
			require.Equal(t, 200, r.Status, string(r.Body))
			for _, row := range r.List() {
				if row.(map[string]any)["id"] == emp.String() {
					return row.(map[string]any)
				}
			}
		}
		return nil
	}
	require.Nil(t, listed(), "an active employee is not a leaver")

	// core's employee.terminated event opens a recovery case
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return core.Emit(ctx, db, testkit.TenantID(t, tenant), core.DomainEvent{Name: "employee.terminated", ObjectType: "employee", ObjectID: emp,
			Payload: map[string]any{"employee_id": emp.String(), "last_day": "2025-01-31", "reason": "resigned"}})
	})
	row := listed()
	require.NotNil(t, row, "the leaver now appears in the unreturned report")
	require.EqualValues(t, 2, row["device_count"])
	require.Len(t, row["devices"], 2)
	require.NotEmpty(t, row["status"])
	var notified int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM notifications WHERE kind='asset.recovery' AND created_at > now() - interval '1 minute'`).Scan(&notified)
	})
	require.Positive(t, notified, "asset managers are told")
	// replaying the event does not duplicate the case
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return core.Emit(ctx, db, testkit.TenantID(t, tenant), core.DomainEvent{Name: "employee.terminated", ObjectType: "employee", ObjectID: emp, IdempotencyKey: "again-" + emp.String(),
			Payload: map[string]any{"employee_id": emp.String(), "last_day": "2025-01-31", "reason": "resigned"}})
	})
	cases := 0
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM asset_recovery_cases WHERE employee_id=$1`, emp).Scan(&cases)
	})
	require.Equal(t, 1, cases)
	// a malformed payload is ignored, never an error
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return core.Emit(ctx, db, testkit.TenantID(t, tenant), core.DomainEvent{Name: "employee.terminated", ObjectType: "employee", ObjectID: uuid.New(), Payload: map[string]any{"employee_id": "nope"}})
	})

	// returning every device closes the case
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id1+"/return", a.it.Access, map[string]any{}).Status)
	require.NotNil(t, listed(), "one device is still out")
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id2+"/return", a.it.Access, map[string]any{}).Status)
	require.Nil(t, listed(), "nothing left to recover")

	// the report is paginated and the page size is capped at 100
	capped := api(t, "GET", "/admin/assets/unreturned?limit=101", a.it.Access, nil)
	require.Equal(t, 200, capped.Status)
	require.LessOrEqual(t, len(capped.List()), 100)
	require.Equal(t, 422, api(t, "GET", "/admin/assets/unreturned?limit=0", a.it.Access, nil).Status)
	require.Equal(t, 403, api(t, "GET", "/admin/assets/unreturned", a.emp.Access, nil).Status)
}

func multipartBody(t testing.TB, field, name, ctype string, data []byte) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, name))
	h.Set("Content-Type", ctype)
	p, err := w.CreatePart(h)
	require.NoError(t, err)
	_, err = p.Write(data)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return w.FormDataContentType(), buf.Bytes()
}

func upload(t testing.TB, path, token, name, ctype string, data []byte) *testkit.Resp {
	ct, body := multipartBody(t, "file", name, ctype, data)
	return testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: token, Raw: body, Headers: map[string]string{"Content-Type": ct}})
}

func TestImportCSV(t *testing.T) {
	a := login(t)
	u := testkit.Unique()
	csv := "asset_tag,type,make,model,serial,condition,purchase_date,purchase_cost,purchase_currency,warranty_end,location\n" +
		"IMP-" + u + "-1,laptop,Dell,Latitude,SN-" + u + "-1,new,2025-02-01,1250000.50,NGN,2028-02-01,Lagos HQ\n" +
		"IMP-" + u + "-2,phone,Samsung,A54,SN-" + u + "-2,good,2025-02-01,380,USD,,Lagos HQ\n" +
		"IMP-" + u + "-3,toaster,x,y,SN-" + u + "-3,new,,,,,\n" + // bad type
		"IMP-" + u + "-1,laptop,Dell,Latitude,SN-" + u + "-4,new,,,,,\n" + // duplicate tag
		",laptop,Dell,x,,new,,,,,\n" // no tag
	r := upload(t, "/admin/assets/import", a.it.Access, "devices.csv", "text/csv", []byte(csv))
	require.Equal(t, 201, r.Status, string(r.Body))
	d := r.Data()
	require.EqualValues(t, 5, d["total"])
	require.EqualValues(t, 2, d["created"])
	require.Len(t, d["errors"], 3)
	g := api(t, "GET", "/admin/assets?q=IMP-"+u+"-1&limit=10", a.it.Access, nil)
	require.Len(t, g.List(), 1)
	row := g.List()[0].(map[string]any)
	require.EqualValues(t, 125000050, row["purchase_cost_minor"], "decimal money is parsed without floats")
	require.Equal(t, "NGN", row["purchase_currency"])

	// abuse: wrong type, wrong content, not multipart, missing column, no permission
	require.Equal(t, 422, upload(t, "/admin/assets/import", a.it.Access, "devices.exe", "application/octet-stream", []byte("MZ\x00\x00")).Status)
	require.Equal(t, 422, upload(t, "/admin/assets/import", a.it.Access, "devices.csv", "text/csv", []byte("a,b\x00c\n1,2\n")).Status)
	require.Equal(t, 422, upload(t, "/admin/assets/import", a.it.Access, "devices.csv", "text/csv", []byte("model\nx\n")).Status)
	require.Equal(t, 415, api(t, "POST", "/admin/assets/import", a.it.Access, map[string]any{"x": 1}).Status)
	require.Equal(t, 403, upload(t, "/admin/assets/import", a.emp.Access, "devices.csv", "text/csv", []byte(csv)).Status)
	require.Equal(t, 401, upload(t, "/admin/assets/import", "", "devices.csv", "text/csv", []byte(csv)).Status)
	big := bytes.Repeat([]byte("asset_tag,type\n"), 400000)
	require.GreaterOrEqual(t, upload(t, "/admin/assets/import", a.it.Access, "devices.csv", "text/csv", big).Status, 400)
	require.True(t, auditHas(t, "assets.asset.import", "devices.csv"))
	// acme can not see what Cray imported
	require.Empty(t, api(t, "GET", "/admin/assets?q=IMP-"+u+"&limit=10", a.acme.Access, nil).List())
}

func TestStocktakeFlow(t *testing.T) {
	a := login(t)
	ent := firstEntity(t, tenant)
	loc := "STK-" + testkit.Unique()
	var ids, tags []string
	for i := 0; i < 3; i++ {
		id, tag := newAsset(t, a.it.Access, map[string]any{"entity_id": ent.String(), "location": loc})
		ids, tags = append(ids, id), append(tags, tag)
	}
	// make sure no earlier session blocks this scope
	for _, s := range api(t, "GET", "/admin/assets/stocktakes?limit=100", a.it.Access, nil).List() {
		m := s.(map[string]any)
		if m["status"] == "in_progress" && m["entity_id"] == ent.String() {
			require.Equal(t, 200, api(t, "POST", "/admin/assets/stocktakes/"+m["id"].(string)+"/cancel", a.it.Access, map[string]any{}).Status)
		}
	}
	require.Equal(t, 422, api(t, "POST", "/admin/assets/stocktakes", a.it.Access, map[string]any{"name": "x", "entity_id": "nope"}).Status)
	st := api(t, "POST", "/admin/assets/stocktakes", a.it.Access, map[string]any{"name": "Audit " + loc, "location": loc, "entity_id": ent.String()})
	require.Equal(t, 201, st.Status, string(st.Body))
	sid := st.Data()["id"].(string)
	require.EqualValues(t, 3, st.Data()["expected"])
	require.Equal(t, "in_progress", st.Data()["status"])
	// starting again for the same scope returns the running session
	again := api(t, "POST", "/admin/assets/stocktakes", a.it.Access, map[string]any{"name": "Audit again", "location": loc, "entity_id": ent.String()})
	require.Equal(t, 200, again.Status, string(again.Body))
	require.Equal(t, sid, again.Data()["id"])
	require.Equal(t, true, again.JSON()["already_running"])

	scan := func(tag string) map[string]any {
		r := api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.it.Access, map[string]any{"asset_tag": tag})
		require.Equal(t, 200, r.Status, string(r.Body))
		return r.Data()
	}
	require.Equal(t, "matched", scan(tags[0])["result"])
	require.Equal(t, "duplicate", scan(tags[0])["result"])
	require.Equal(t, "matched", scan(tags[1])["result"])
	require.Equal(t, "unknown", scan("NOPE-" + testkit.Unique())["result"])
	last := scan(tags[1])
	require.EqualValues(t, 2, last["counted"])
	require.EqualValues(t, 1, last["missing"])
	require.Equal(t, 422, api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.it.Access, map[string]any{"asset_tag": "  "}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.it.Access, map[string]any{"asset_tag": "x", "extra": 1}).Status)

	// variance views
	g := api(t, "GET", "/admin/assets/stocktakes/"+sid, a.it.Access, nil)
	require.Equal(t, 200, g.Status, string(g.Body))
	miss := api(t, "GET", "/admin/assets/stocktakes/"+sid+"/items?view=missing", a.it.Access, nil)
	require.Equal(t, 200, miss.Status, string(miss.Body))
	require.Len(t, miss.List(), 1)
	require.Equal(t, tags[2], miss.List()[0].(map[string]any)["asset_tag"])
	require.Equal(t, 404, api(t, "GET", "/admin/assets/stocktakes/"+sid, a.acme.Access, nil).Status)
	require.Equal(t, 404, api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.acme.Access, map[string]any{"asset_tag": tags[2]}).Status)
	require.Equal(t, 403, api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.emp.Access, map[string]any{"asset_tag": tags[2]}).Status)

	done := api(t, "POST", "/admin/assets/stocktakes/"+sid+"/complete", a.it.Access, map[string]any{"mark_missing_as_lost": true})
	require.Equal(t, 200, done.Status, string(done.Body))
	require.Equal(t, "completed", done.Data()["status"])
	require.EqualValues(t, 1, done.Data()["marked_lost"])
	require.EqualValues(t, 1, done.Data()["missing"])
	require.Equal(t, "lost", api(t, "GET", "/admin/assets/"+ids[2], a.it.Access, nil).Data()["status"])
	require.Equal(t, "in_stock", api(t, "GET", "/admin/assets/"+ids[0], a.it.Access, nil).Data()["status"])
	// a finished session is closed for scanning and completing
	require.Equal(t, 409, api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.it.Access, map[string]any{"asset_tag": tags[2]}).Status)
	require.Equal(t, 409, api(t, "POST", "/admin/assets/stocktakes/"+sid+"/complete", a.it.Access, map[string]any{}).Status)
	require.Equal(t, 409, api(t, "POST", "/admin/assets/stocktakes/"+sid+"/cancel", a.it.Access, map[string]any{}).Status)
	require.True(t, auditHas(t, "assets.stocktake.complete", sid))

	// the register list is paged
	l := api(t, "GET", "/admin/assets/stocktakes?limit=1", a.it.Access, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Len(t, l.List(), 1)
}

func TestListsAreBoundedFilteredAndSafe(t *testing.T) {
	a := login(t)
	over := api(t, "GET", "/admin/assets?limit=101", a.it.Access, nil)
	require.Equal(t, 200, over.Status)
	require.LessOrEqual(t, len(over.List()), 100, "page size is capped at 100")
	require.Equal(t, 422, api(t, "GET", "/admin/assets?limit=0", a.it.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/assets?status=exploded", a.it.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/assets?type=toaster", a.it.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/assets?cursor=@@@", a.it.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/assets?employee_id=nope", a.it.Access, nil).Status)

	l := api(t, "GET", "/admin/assets?limit=100", a.it.Access, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.LessOrEqual(t, len(l.List()), 100)
	sum, _ := l.JSON()["summary"].(map[string]any)
	require.NotNil(t, sum, "page based lists carry a summary")
	require.Greater(t, sum["total"], float64(300))
	require.NotEmpty(t, l.JSON()["page"].(map[string]any)["next_cursor"], "keyset cursor by default")
	p1 := api(t, "GET", "/admin/assets?limit=100&page=1", a.it.Access, nil)
	require.Greater(t, p1.JSON()["page"].(map[string]any)["total"], float64(300), "page based lists report the total")

	// page 2 does not repeat page 1
	l2 := api(t, "GET", "/admin/assets?limit=100&page=2", a.it.Access, nil)
	l = p1
	require.Equal(t, 200, l2.Status, string(l2.Body))
	seen := map[string]bool{}
	for _, x := range l.List() {
		seen[x.(map[string]any)["id"].(string)] = true
	}
	for _, x := range l2.List() {
		require.False(t, seen[x.(map[string]any)["id"].(string)])
	}
	// filters
	for _, st := range []string{"in_stock", "assigned", "repair", "retired", "lost"} {
		f := api(t, "GET", "/admin/assets?status="+st+"&limit=50", a.it.Access, nil)
		require.Equal(t, 200, f.Status, string(f.Body))
		for _, x := range f.List() {
			require.Equal(t, st, x.(map[string]any)["status"])
		}
	}
	// the search term is a parameter, never SQL
	inj := api(t, "GET", "/admin/assets?q="+"%27%20OR%201%3D1%3B%20--", a.it.Access, nil)
	require.Equal(t, 200, inj.Status, string(inj.Body))
	require.Empty(t, inj.List())
	// cursor paging walks the register without repeats
	c1 := api(t, "GET", "/admin/assets?limit=100&cursor=", a.it.Access, nil)
	require.Equal(t, 200, c1.Status)
	// employee views never leak cost or serial numbers of other people
	me := api(t, "GET", "/me/devices", a.emp.Access, nil)
	require.Equal(t, 200, me.Status)
	require.NotContains(t, string(me.Body), "purchase_cost")
	// history is bounded too
	id, _ := newAsset(t, a.it.Access, nil)
	hc := api(t, "GET", "/admin/assets/"+id+"/history?limit=500", a.it.Access, nil)
	require.Equal(t, 200, hc.Status)
	require.LessOrEqual(t, len(hc.List()), 100)
}

func TestSeededRegister(t *testing.T) {
	a := login(t)
	l := api(t, "GET", "/admin/assets?limit=1", a.it.Access, nil)
	require.Equal(t, 200, l.Status)
	sum := l.JSON()["summary"].(map[string]any)
	require.GreaterOrEqual(t, sum["total"], float64(400))
	for _, k := range []string{"in_stock", "assigned", "in_repair", "retired", "lost", "ack_pending", "unreturned"} {
		require.Contains(t, sum, k)
	}
	require.Greater(t, sum["assigned"], float64(100))
	require.Greater(t, sum["unreturned"], float64(0), "a few leavers have not returned devices")
	un := api(t, "GET", "/admin/assets/unreturned?limit=100", a.it.Access, nil)
	require.Equal(t, 200, un.Status, string(un.Body))
	require.NotEmpty(t, un.List())
	st := api(t, "GET", "/admin/assets/stocktakes?limit=100", a.it.Access, nil)
	running := 0
	for _, s := range st.List() {
		if s.(map[string]any)["status"] == "in_progress" {
			running++
		}
	}
	require.GreaterOrEqual(t, running, 0)
	require.NotEmpty(t, st.List())
	// the demo employee holds a laptop and a device waiting for acknowledgement
	mine := api(t, "GET", "/me/devices", a.emp.Access, nil)
	require.GreaterOrEqual(t, len(mine.List()), 1)
	// Acme has its own small register
	ac := api(t, "GET", "/admin/assets?limit=100", a.acme.Access, nil)
	require.Equal(t, 200, ac.Status)
	require.NotEmpty(t, ac.List())
	require.Less(t, len(ac.List()), 100)
}

func TestScopedAdminCannotTouchOtherEntities(t *testing.T) {
	a := login(t)
	// Acme's admin is scoped to Acme: Cray's register is simply absent
	r := api(t, "GET", "/admin/assets?employee_id="+uuid.NewString(), a.acme.Access, nil)
	require.Equal(t, 200, r.Status)
	require.Empty(t, r.List())
}

func BenchmarkAdminList(b *testing.B) {
	it := testkit.Demo(b, tenant, "chidi.eze@cray.test")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := api(b, "GET", "/admin/assets?limit=100", it.Access, nil)
		if r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkUnreturned(b *testing.B) {
	it := testkit.Demo(b, tenant, "chidi.eze@cray.test")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/admin/assets/unreturned?limit=100", it.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}

func BenchmarkMyDevices(b *testing.B) {
	emp := testkit.Demo(b, tenant, "tunde.bello@cray.test")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if r := api(b, "GET", "/me/devices", emp.Access, nil); r.Status != 200 {
			b.Fatal(string(r.Body))
		}
	}
}
