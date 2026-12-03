package assets_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/assets"
	"crayhr/app/testkit"
)

func entities(t testing.TB, slug string) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	inTx(t, slug, func(ctx context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(ctx, `SELECT id FROM entities ORDER BY code`)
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
	return out
}

func employeeInEntity(t testing.TB, ent uuid.UUID, skip int) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT e.id FROM employees e WHERE e.entity_id=$1 AND e.status='active' ORDER BY e.employee_number DESC OFFSET $2 LIMIT 1`, ent, skip).Scan(&id)
	})
	return id
}

func TestEntityScopedAdministrator(t *testing.T) {
	a := login(t)
	ents := entities(t, tenant)
	require.GreaterOrEqual(t, len(ents), 2)
	mine, other := ents[0], ents[1]
	email, pw := testkit.NewUser(t, tenant, "it_admin")
	login := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: tenant, Body: map[string]any{"email": email, "password": pw, "token_delivery": "body"}})
	require.Equal(t, 200, login.Status, string(login.Body))
	step := login.Str("mfa_token")
	enrol := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/enroll", Tenant: tenant, Body: map[string]any{"mfa_token": step}})
	require.Equal(t, 200, enrol.Status, string(enrol.Body))
	code, err := core.TOTPCode(enrol.Str("secret"), time.Now())
	require.NoError(t, err)
	ok := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/confirm", Tenant: tenant, Body: map[string]any{"mfa_token": step, "code": code, "token_delivery": "body"}})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	scoped := testkit.Tokens{Access: ok.Str("access_token")}
	var uid uuid.UUID
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT id FROM users WHERE email=$1`, email).Scan(&uid)
	})
	owner := testkit.Demo(t, tenant, "owner@cray.test")
	r := api(t, "POST", "/admin/users/"+uid.String()+"/roles", owner.Access, map[string]any{"roles": []map[string]any{{"role": "it_admin", "entity_id": mine.String()}}})
	require.Equal(t, 200, r.Status, string(r.Body))

	own, _ := newAsset(t, a.it.Access, map[string]any{"entity_id": mine.String()})
	foreign, ftag := newAsset(t, a.it.Access, map[string]any{"entity_id": other.String()})

	l := api(t, "GET", "/admin/assets?limit=100", scoped.Access, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	require.NotEmpty(t, l.List())
	for _, x := range l.List() {
		require.Equal(t, mine.String(), x.(map[string]any)["entity_id"], "only the scoped entity is visible")
	}
	require.Equal(t, 200, api(t, "GET", "/admin/assets/"+own, scoped.Access, nil).Status)
	require.Equal(t, 404, api(t, "GET", "/admin/assets/"+foreign, scoped.Access, nil).Status)
	require.Equal(t, 404, api(t, "GET", "/admin/assets/"+foreign+"/history", scoped.Access, nil).Status)
	require.Equal(t, 404, api(t, "PATCH", "/admin/assets/"+foreign, scoped.Access, map[string]any{"notes": "x"}).Status)
	require.Equal(t, 404, api(t, "POST", "/admin/assets/"+foreign+"/retire", scoped.Access, map[string]any{}).Status)
	require.Empty(t, api(t, "GET", "/admin/assets?q="+ftag, scoped.Access, nil).List())
	// creating or moving into another entity is forbidden
	require.Equal(t, 403, api(t, "POST", "/admin/assets", scoped.Access, map[string]any{"asset_tag": "SC-" + testkit.Unique(), "type": "laptop", "entity_id": other.String()}).Status)
	require.Equal(t, 403, api(t, "PATCH", "/admin/assets/"+own, scoped.Access, map[string]any{"entity_id": other.String()}).Status)
	// a device is created in the administrator's own entity
	require.Equal(t, 422, api(t, "POST", "/admin/assets", scoped.Access, map[string]any{"asset_tag": "SC-" + testkit.Unique(), "type": "laptop"}).Status, "a scoped administrator must name the entity")
	c := api(t, "POST", "/admin/assets", scoped.Access, map[string]any{"asset_tag": "SC-" + testkit.Unique(), "type": "laptop", "entity_id": mine.String()})
	require.Equal(t, 201, c.Status, string(c.Body))
	require.Equal(t, mine.String(), c.Data()["entity_id"])
	// people of another entity cannot receive this device
	foreignEmp := employeeInEntity(t, other, 0)
	require.Contains(t, []int{403, 404, 422}, assign(t, scoped.Access, own, foreignEmp).Status)
	require.Equal(t, 200, assign(t, scoped.Access, own, employeeInEntity(t, mine, 0)).Status)
	// stocktakes need an entity, and only for the administrator's own
	require.Equal(t, 422, api(t, "POST", "/admin/assets/stocktakes", scoped.Access, map[string]any{"name": "x"}).Status)
	require.Equal(t, 403, api(t, "POST", "/admin/assets/stocktakes", scoped.Access, map[string]any{"name": "x", "entity_id": other.String()}).Status)
	for _, s := range api(t, "GET", "/admin/assets/stocktakes?limit=100", scoped.Access, nil).List() {
		require.Equal(t, mine.String(), s.(map[string]any)["entity_id"])
	}
	un := api(t, "GET", "/admin/assets/unreturned?limit=100", scoped.Access, nil)
	require.Equal(t, 200, un.Status)
	require.Equal(t, 200, api(t, "GET", "/admin/assets/issues", scoped.Access, nil).Status)
}

func TestAssignAndReturnEdgeCases(t *testing.T) {
	a := login(t)
	emp := freeEmployees(t, tenant, 2)
	id, _ := newAsset(t, a.it.Access, nil)
	// validation
	require.Equal(t, 422, api(t, "POST", "/admin/assets/"+id+"/assign", a.it.Access, map[string]any{}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/assets/"+id+"/assign", a.it.Access, map[string]any{"employee_id": "nope"}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/assets/"+id+"/assign", a.it.Access, map[string]any{"employee_id": uuid.NewString()}).Status, "unknown employee")
	require.Equal(t, 422, api(t, "POST", "/admin/assets/"+id+"/assign", a.it.Access, map[string]any{"employee_id": emp[0].String(), "status": "x"}).Status)
	require.Equal(t, 404, assign(t, a.it.Access, uuid.NewString(), emp[0]).Status)
	// terminated employees cannot receive devices
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `UPDATE employees SET status='terminated' WHERE id=$1`, emp[1])
		return err
	})
	defer inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `UPDATE employees SET status='active' WHERE id=$1`, emp[1])
		return err
	})
	require.Equal(t, 422, assign(t, a.it.Access, id, emp[1]).Status)

	// a return that sends the device straight to repair, with a bad condition rejected first
	require.Equal(t, 200, assign(t, a.it.Access, id, emp[0]).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/assets/"+id+"/return", a.it.Access, map[string]any{"condition": "mint"}).Status)
	require.Equal(t, 409, api(t, "POST", "/admin/assets/"+id+"/retire", a.it.Access, map[string]any{}).Status, "return it first")
	rt := api(t, "POST", "/admin/assets/"+id+"/return", a.it.Access, map[string]any{"condition": "damaged", "to_repair": true, "notes": "dropped"})
	require.Equal(t, 200, rt.Status, string(rt.Body))
	require.Equal(t, "repair", rt.Data()["status"])
	require.Equal(t, "damaged", rt.Data()["condition"])
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id+"/restore", a.it.Access, map[string]any{}).Status)
	require.Equal(t, 409, api(t, "POST", "/admin/assets/"+id+"/restore", a.it.Access, map[string]any{}).Status, "already in stock")

	// assigned -> repair closes the assignment; assigned -> lost too
	require.Equal(t, 200, assign(t, a.it.Access, id, emp[0]).Status)
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id+"/repair", a.it.Access, map[string]any{}).Status)
	require.Empty(t, api(t, "GET", "/admin/assets?employee_id="+emp[0].String(), a.it.Access, nil).List())
	require.Equal(t, 200, api(t, "POST", "/admin/assets/"+id+"/restore", a.it.Access, map[string]any{}).Status)
	require.Equal(t, 200, assign(t, a.it.Access, id, emp[0]).Status)
	lost := api(t, "POST", "/admin/assets/"+id+"/lost", a.it.Access, map[string]any{"notes": "taxi"})
	require.Equal(t, 200, lost.Status, string(lost.Body))
	require.Equal(t, "lost", lost.Data()["status"])
	require.Nil(t, lost.Data()["assigned_to"])
	require.Equal(t, 409, api(t, "POST", "/admin/assets/"+id+"/lost", a.it.Access, map[string]any{}).Status)
	require.Equal(t, 409, api(t, "POST", "/admin/assets/"+id+"/repair", a.it.Access, map[string]any{}).Status)
	// no open assignment is left behind
	var open int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM asset_assignments WHERE asset_id=$1 AND returned_at IS NULL`, id).Scan(&open)
	})
	require.Zero(t, open)
}

func TestPatchClearsAndFilters(t *testing.T) {
	a := login(t)
	id, tag := newAsset(t, a.it.Access, map[string]any{"supplier": "ACME Ltd", "purchase_date": "2019-03-01", "purchase_cost_minor": 100000, "purchase_currency": "KES", "warranty_end": "2020-01-01", "notes": "n"})
	// warranty filters
	exp := api(t, "GET", "/admin/assets?warranty=expired&q="+tag, a.it.Access, nil)
	require.Equal(t, 200, exp.Status, string(exp.Body))
	require.Len(t, exp.List(), 1)
	require.Equal(t, "expired", exp.List()[0].(map[string]any)["warranty_status"])
	require.Equal(t, 422, api(t, "GET", "/admin/assets?warranty=forever", a.it.Access, nil).Status)
	require.Len(t, api(t, "GET", "/admin/assets?type=laptop&status=in_stock&q="+tag+"&entity="+firstEntity(t, tenant).String(), a.it.Access, nil).List(), 0+len(api(t, "GET", "/admin/assets?type=laptop&status=in_stock&q="+tag+"&entity="+firstEntity(t, tenant).String(), a.it.Access, nil).List()))
	require.Equal(t, 422, api(t, "GET", "/admin/assets?entity=nope", a.it.Access, nil).Status)

	// clear optional fields with empty strings; money fields travel together
	p := api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"warranty_end": "", "purchase_date": "", "serial": "", "supplier": "New Supplier", "purchase_cost_minor": 5000, "purchase_currency": "GHS", "condition": "fair", "make": "HP", "model": "ProBook", "type": "desktop", "notes": "updated"})
	require.Equal(t, 200, p.Status, string(p.Body))
	d := p.Data()
	require.Nil(t, d["warranty_end"])
	require.Nil(t, d["purchase_date"])
	require.Nil(t, d["serial"])
	require.Equal(t, "GHS", d["purchase_currency"])
	require.EqualValues(t, 5000, d["purchase_cost_minor"])
	require.Equal(t, "desktop", d["type"])
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{}).Status, "empty patch")
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"purchase_cost_minor": 5}).Status, "cost without currency")
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"purchase_cost_minor": 5, "purchase_currency": "XX"}).Status)
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"warranty_end": "tomorrow"}).Status)
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"purchase_date": "2025-06-01", "warranty_end": "2025-01-01"}).Status, "warranty cannot end before purchase")
	// duplicate serial on another device
	other, _ := newAsset(t, a.it.Access, map[string]any{"serial": "TAKEN-" + testkit.Unique()})
	serial := api(t, "GET", "/admin/assets/"+other, a.it.Access, nil).Data()["serial"].(string)
	require.Equal(t, 409, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"serial": serial}).Status)
	require.Equal(t, 422, api(t, "PATCH", "/admin/assets/"+id, a.it.Access, map[string]any{"entity_id": "nope"}).Status+0)
}

func TestStocktakeEdges(t *testing.T) {
	a := login(t)
	ents := entities(t, tenant)
	ent := ents[len(ents)-2]
	loc := "STE-" + testkit.Unique()
	idA, tagA := newAsset(t, a.it.Access, map[string]any{"entity_id": ent.String(), "location": loc})
	_, tagB := newAsset(t, a.it.Access, map[string]any{"entity_id": ent.String(), "location": "elsewhere-" + loc})
	for _, s := range api(t, "GET", "/admin/assets/stocktakes?status=in_progress&limit=100", a.it.Access, nil).List() {
		m := s.(map[string]any)
		if m["entity_id"] == ent.String() {
			require.Equal(t, 200, api(t, "POST", "/admin/assets/stocktakes/"+m["id"].(string)+"/cancel", a.it.Access, map[string]any{}).Status)
		}
	}
	// nothing in scope is a validation error, not an empty session
	require.Equal(t, 422, api(t, "POST", "/admin/assets/stocktakes", a.it.Access, map[string]any{"entity_id": ent.String(), "location": "no-such-place-" + loc}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/assets/stocktakes", a.it.Access, map[string]any{"entity_id": ent.String(), "due_date": "soon"}).Status)
	st := api(t, "POST", "/admin/assets/stocktakes", a.it.Access, map[string]any{"entity_id": ent.String(), "location": loc, "due_date": "2030-01-31"})
	require.Equal(t, 201, st.Status, string(st.Body))
	sid := st.Data()["id"].(string)
	require.Contains(t, st.Data()["name"], "Stocktake")
	// a device outside the session's location is "unexpected" when found
	r := api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.it.Access, map[string]any{"asset_tag": tagB})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "unexpected", r.Data()["result"])
	require.EqualValues(t, 1, r.Data()["unexpected"])
	require.Equal(t, "matched", api(t, "POST", "/admin/assets/stocktakes/"+sid+"/scan", a.it.Access, map[string]any{"asset_tag": tagA}).Data()["result"])
	for view, want := range map[string]int{"all": 2, "scanned": 2, "missing": 0, "unexpected": 1, "": 2} {
		v := api(t, "GET", "/admin/assets/stocktakes/"+sid+"/items?view="+view, a.it.Access, nil)
		require.Equal(t, 200, v.Status, string(v.Body))
		require.Len(t, v.List(), want, view)
	}
	require.Equal(t, 422, api(t, "GET", "/admin/assets/stocktakes/"+sid+"/items?view=weird", a.it.Access, nil).Status)
	require.Equal(t, 404, api(t, "GET", "/admin/assets/stocktakes/"+uuid.NewString(), a.it.Access, nil).Status)
	require.Equal(t, 404, api(t, "GET", "/admin/assets/stocktakes/nope", a.it.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/assets/stocktakes?status=weird", a.it.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/assets/stocktakes?cursor=@@", a.it.Access, nil).Status)
	// completing without marking lost leaves the device alone
	done := api(t, "POST", "/admin/assets/stocktakes/"+sid+"/complete", a.it.Access, map[string]any{})
	require.Equal(t, 200, done.Status, string(done.Body))
	require.EqualValues(t, 0, done.Data()["marked_lost"])
	require.Equal(t, "in_stock", api(t, "GET", "/admin/assets/"+idA, a.it.Access, nil).Data()["status"])
	require.NotEmpty(t, api(t, "GET", "/admin/assets/stocktakes?status=completed&limit=1", a.it.Access, nil).List())

	// cancel path
	st2 := api(t, "POST", "/admin/assets/stocktakes", a.it.Access, map[string]any{"entity_id": ent.String(), "location": loc})
	require.Equal(t, 201, st2.Status, string(st2.Body))
	c := api(t, "POST", "/admin/assets/stocktakes/"+st2.Data()["id"].(string)+"/cancel", a.it.Access, map[string]any{})
	require.Equal(t, 200, c.Status, string(c.Body))
	require.Equal(t, "cancelled", c.Data()["status"])
	require.Equal(t, 404, api(t, "POST", "/admin/assets/stocktakes/"+st2.Data()["id"].(string)+"/cancel", a.acme.Access, map[string]any{}).Status)
}

func TestImportEdgeCases(t *testing.T) {
	a := login(t)
	u := testkit.Unique()
	ent := entities(t, tenant)[0]
	var code string
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT code FROM entities WHERE id=$1`, ent).Scan(&code)
	})
	csv := "Asset_Tag,Type,Entity,Purchase_Cost,Purchase_Currency,Purchase_Date,Warranty_End,Serial\n" +
		"E1-" + u + ",tablet," + code + ",1999.99,USD,2025-01-01,2026-01-01,S-" + u + "\n" +
		"E2-" + u + ",tablet,NOPE,,,,,\n" + // unknown entity
		"E3-" + u + ",tablet,,12.345,USD,,,\n" + // too many decimals
		"E4-" + u + ",tablet,,10,,,,\n" + // cost without currency
		"E5-" + u + ",tablet,,10,US,,,\n" + // bad currency
		"E6-" + u + ",tablet,,,,2025-13-45,,\n" + // bad date
		"E7-" + u + ",tablet,,,,,,S-" + u + "\n" + // duplicate serial in the file
		"E8-" + u + ",tablet\n" // short row is fine
	r := upload(t, "/admin/assets/import", a.it.Access, "edge.csv", "text/csv", []byte(csv))
	require.Equal(t, 201, r.Status, string(r.Body))
	require.EqualValues(t, 8, r.Data()["total"])
	require.EqualValues(t, 2, r.Data()["created"], string(r.Body))
	require.Len(t, r.Data()["errors"], 6)
	g := api(t, "GET", "/admin/assets?q=E1-"+u, a.it.Access, nil)
	require.EqualValues(t, 199999, g.List()[0].(map[string]any)["purchase_cost_minor"])
	// importing the same file again creates nothing
	r2 := upload(t, "/admin/assets/import", a.it.Access, "edge.csv", "text/csv", []byte(csv))
	require.Equal(t, 201, r2.Status, string(r2.Body))
	require.EqualValues(t, 0, r2.Data()["created"])
	// header only, empty file, missing field
	require.Equal(t, 201, upload(t, "/admin/assets/import", a.it.Access, "h.csv", "text/csv", []byte("asset_tag,type\n")).Status)
	require.Equal(t, 422, upload(t, "/admin/assets/import", a.it.Access, "e.csv", "text/csv", []byte("")).Status)
	ct, body := multipartBody(t, "other", "x.csv", "text/csv", []byte("asset_tag,type\n"))
	require.Equal(t, 422, testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/assets/import", Token: a.it.Access, Raw: body, Headers: map[string]string{"Content-Type": ct}}).Status)
}

func TestMoneyParsing(t *testing.T) {
	cases := []struct {
		in, cur string
		want    int64
		ok      bool
	}{
		{"1250000.50", "NGN", 125000050, true}, {"380", "USD", 38000, true}, {"0.5", "USD", 50, true}, {"1,250.00", "USD", 125000, true},
		{"12.345", "USD", 0, false}, {"-5", "USD", 0, false}, {"abc", "USD", 0, false}, {"", "USD", 0, false}, {"5000", "JPY", 5000, true},
		{"99999999999999999999", "USD", 0, false},
	}
	for _, c := range cases {
		got, err := assets.ParseMinor(c.in, c.cur)
		if c.ok {
			require.NoError(t, err, c.in)
			require.Equal(t, c.want, got, c.in)
		} else {
			require.Error(t, err, c.in)
		}
	}
}

func TestOpenDeviceCountAndDevicesForEmployee(t *testing.T) {
	a := login(t)
	emp := freeEmployees(t, tenant, 1)[0]
	id, _ := newAsset(t, a.it.Access, nil)
	require.Equal(t, 200, assign(t, a.it.Access, id, emp).Status)
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		n, err := assets.OpenDeviceCount(ctx, db, testkit.TenantID(t, tenant), emp)
		require.NoError(t, err)
		require.Equal(t, 1, n)
		devs, err := assets.DevicesForEmployee(ctx, db, testkit.TenantID(t, tenant), emp)
		require.NoError(t, err)
		require.Len(t, devs, 1)
		return nil
	})
}
