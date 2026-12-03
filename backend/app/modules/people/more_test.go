package people_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/people"
	"crayhr/app/testkit"
)

func TestEveryChangeRequestFieldAppliesOnApproval(t *testing.T) {
	emp, hr := empTok(t), hrTok(t)
	fields := map[string]string{
		"legal_name": "Olatunde Bello", "address": "88 Approved Avenue, Lagos", "emergency_contact_name": "Approved Contact",
		"emergency_contact_phone": "+2348077770000", "emergency_contact_relationship": "Uncle", "date_of_birth": "1990-04-05", "phone": "+2348066660000",
	}
	for f, v := range fields {
		r := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": f, "value": v})
		require.Equal(t, 201, r.Status, f+" "+string(r.Body))
		ap := send(t, "POST", hr, "/admin/change-requests/"+str(r.Data(), "id")+"/approve", nil)
		require.Equal(t, 200, ap.Status, f+" "+string(ap.Body))
	}
	p := get(t, emp, "/me/profile").Data()
	require.Equal(t, "88 Approved Avenue, Lagos", p["address"])
	require.Equal(t, "Approved Contact", p["emergency_contact_name"])
	require.Equal(t, "+2348077770000", p["emergency_contact_phone"])
	require.Equal(t, "Uncle", p["emergency_contact_relationship"])
	require.Equal(t, "+2348066660000", p["phone"])
	require.Equal(t, "1990-04-05", p["date_of_birth"])
	// invalid values are refused at request time
	require.Equal(t, 422, send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "date_of_birth", "value": "2030-01-01"}).Status)
	require.Equal(t, 422, send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "date_of_birth", "value": "yesterday"}).Status)
	require.Equal(t, 422, send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "phone", "value": "abc"}).Status)
	// restore the DOB so other tests that read it are stable
	r := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "date_of_birth", "value": "1980-07-04"})
	send(t, "POST", hr, "/admin/change-requests/"+str(r.Data(), "id")+"/approve", nil)
}

func TestTransferPromotePatchVariants(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	mgr := findPerson(t, "kwame.mensah")
	// transfer with entity, location, cost centre, manager at once
	ents := get(t, hr, "/admin/people?limit=100").List()
	var otherEntity string
	for _, x := range ents {
		m := x.(map[string]any)
		if m["entity_id"] != e["entity_id"] {
			otherEntity = str(m, "entity_id")
			break
		}
	}
	require.NotEmpty(t, otherEntity)
	r := send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"entity_id": otherEntity, "location": "Nairobi Office", "manager_id": str(mgr, "id"), "department": "Sales", "effective": "2026-08-01", "reason": "Regional move"})
	require.Equal(t, 200, r.Status, string(r.Body))
	d := get(t, hr, "/admin/people/"+id).Data()
	require.Equal(t, otherEntity, d["entity_id"])
	require.Equal(t, "Nairobi Office", d["location"])
	require.Equal(t, str(mgr, "id"), d["manager_id"])
	// nothing to change is refused
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"effective": "2026-09-01"}).Status)
	// unknown references
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"department": "Nowhere", "effective": "2026-09-01"}).Status)
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"location_id": zeroID, "effective": "2026-09-01"}).Status)
	// effective dates far in the past or future are refused
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "X", "effective": "1999-01-01"}).Status)
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "X", "effective": "2090-01-01"}).Status)
	// promote with grade
	pr := send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "Grade Holder", "grade": "Grade 6", "effective": "2026-10-01"})
	require.Equal(t, 200, pr.Status, string(pr.Body))
	require.Equal(t, "Grade 6", get(t, hr, "/admin/people/"+id).Data()["grade"])
	// patch many fields, then clear optional ones with null
	pt := send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"first_name": "Zedd", "last_name": "Patched", "preferred_name": "ZP", "personal_email": "zp@example.test", "grade": "Grade 5", "cost_centre": nil, "location": "Lagos HQ", "employment_type": "contract", "probation_end": "2027-01-01", "status": "on_leave", "pay_currency": "KES"})
	require.Equal(t, 200, pt.Status, string(pt.Body))
	d = get(t, hr, "/admin/people/"+id).Data()
	require.Equal(t, "on_leave", d["status"])
	require.Equal(t, "contract", d["employment_type"])
	clr := send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"personal_email": nil, "probation_end": nil, "manager_id": nil})
	require.Equal(t, 200, clr.Status, string(clr.Body))
	require.Nil(t, get(t, hr, "/admin/people/"+id).Data()["manager_id"])
	// terminated people cannot be changed or moved
	require.Equal(t, 200, send(t, "POST", hr, "/admin/people/"+id+"/terminate", map[string]any{"last_day": recent, "reason": "end_of_contract", "notes": "bye"}).Status)
	require.Equal(t, 409, send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"department": "Finance", "effective": "2026-09-01"}).Status)
	require.Equal(t, 409, send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "Z", "effective": "2026-09-01"}).Status)
	require.Equal(t, 409, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"job_title": "Zombie"}).Status)
	// an empty patch changes nothing and succeeds
	require.Equal(t, 200, send(t, "PATCH", hr, "/admin/people/"+str(findPerson(t, "ibrahim.bello"), "id"), map[string]any{}).Status)
}

func TestTerminateWithDirectReportsReportsCount(t *testing.T) {
	hr := hrTok(t)
	boss := newPerson(t, nil)
	rep := newPerson(t, map[string]any{"manager_id": str(boss, "id")})
	r := send(t, "POST", hr, "/admin/people/"+str(boss, "id")+"/terminate", map[string]any{"last_day": recent, "reason": "resignation"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.EqualValues(t, 1, r.Data()["direct_reports"], string(r.Body))
	// a terminated person cannot be chosen as a manager
	other := newPerson(t, nil)
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+str(other, "id"), map[string]any{"manager_id": str(boss, "id")}).Status)
	_ = rep
}

func TestEmployeeLimitIsEnforced(t *testing.T) {
	inTenantPrincipal(t, func(ctx context.Context, db core.DBTX, p *core.Principal) {
		p.Tenant = &core.TenantInfo{Limits: map[string]any{"max_employees": float64(1)}}
		u := strings.ToLower(testkit.Unique())
		_, err := people.CreateEmployee(ctx, db, p, people.NewEmployee{FirstName: "Over", LastName: "Limit", Email: "over." + u + "@cray.test", EntityID: "GPAY"})
		require.Error(t, err)
		var ae *core.AppError
		require.ErrorAs(t, err, &ae)
		require.Equal(t, 409, ae.Status)
		// an ample limit lets the same hire through
		p.Tenant = &core.TenantInfo{Limits: map[string]any{"max_employees": float64(100000)}}
		_, err = people.CreateEmployee(ctx, db, p, people.NewEmployee{FirstName: "Under", LastName: "Limit", Email: "under." + u + "@cray.test", EntityID: "GPAY"})
		require.NoError(t, err)
	})
}

func TestCreateEmployeeAPIAndExtensionPoints(t *testing.T) {
	inTenantPrincipal(t, func(ctx context.Context, db core.DBTX, p *core.Principal) {
		u := strings.ToLower(testkit.Unique())
		b, err := people.CreateEmployee(ctx, db, p, people.NewEmployee{FirstName: "Api", LastName: "Made", Email: "api." + u + "@cray.test", EntityID: "GPAY", JobTitle: "Recruit", Source: "recruitment"})
		require.NoError(t, err)
		require.Equal(t, "Api Made", b.Name)
		_, err = people.CreateEmployee(ctx, db, p, people.NewEmployee{FirstName: "Api", LastName: "Made", Email: "api." + u + "@cray.test", EntityID: "GPAY"})
		require.Error(t, err, "duplicate email")
		_, err = people.CreateEmployee(ctx, db, p, people.NewEmployee{FirstName: "", LastName: "x", Email: "bad"})
		require.Error(t, err)
	})
	require.Panics(t, func() { people.RegisterDetailTab("not_a_tab", nil) })
	people.RegisterDetailTab("devices", func(ctx context.Context, db core.DBTX, p *core.Principal, tenant, emp uuid.UUID) (any, error) {
		return []map[string]any{{"name": "Laptop"}}, nil
	})
	people.SetPaySummaryProvider(func(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (map[string]any, error) {
		return map[string]any{"last_pay_date": "2026-11-28", "base_salary": 123456, "net_pay_minor": 1}, nil
	})
	t.Cleanup(func() {
		people.RegisterDetailTab("devices", func(context.Context, core.DBTX, *core.Principal, uuid.UUID, uuid.UUID) (any, error) {
			return []any{}, nil
		})
		people.SetPaySummaryProvider(nil)
	})
	tunde := meID(t, empTok(t))
	owner := testkit.Demo(t, "cray", "owner@cray.test").Access
	d := get(t, owner, "/admin/people/"+tunde)
	require.Equal(t, 200, d.Status, string(d.Body))
	require.Contains(t, string(d.Body), "Laptop")
	require.Contains(t, string(d.Body), "last_pay_date")
	// provider output can never smuggle salary figures into the people payload
	require.NotContains(t, strings.ToLower(string(d.Body)), "salary")
	require.NotContains(t, string(d.Body), "123456")
	require.NotContains(t, string(d.Body), "net_pay")
	// HR without payroll:read gets no pay block even with a provider installed
	require.Nil(t, get(t, hrTok(t), "/admin/people/"+tunde).Data()["pay"])
}

type memStore struct{ m map[uuid.UUID][]byte }

func (s *memStore) Put(_ context.Context, _ core.DBTX, _, id uuid.UUID, key string, data []byte) error {
	s.m[id] = data
	return nil
}
func (s *memStore) Get(_ context.Context, _ core.DBTX, _, id uuid.UUID, _ string) ([]byte, error) {
	return s.m[id], nil
}

func TestPluggableBlobStore(t *testing.T) {
	st := &memStore{m: map[uuid.UUID][]byte{}}
	people.SetBlobStore(st)
	t.Cleanup(func() { people.SetBlobStore(nil) })
	people.SetBlobStore(nil) // nil keeps the current store
	emp := empTok(t)
	rec := multipartReq(t, "/me/documents", emp, "swap.pdf", "application/pdf", []byte(pdfBytes), nil)
	require.Equal(t, 201, rec.Code, rec.Body.String())
	id := str(jsonOf(t, rec.Body.Bytes())["data"].(map[string]any), "id")
	require.Len(t, st.m, 1)
	require.Equal(t, pdfBytes, rawGet(t, emp, "/me/documents/"+id+"/download").Body.String())
	send(t, "DELETE", emp, "/me/documents/"+id, nil)
}

func inTenantPrincipal(t *testing.T, fn func(ctx context.Context, db core.DBTX, p *core.Principal)) {
	t.Helper()
	testkit.Boot(t)
	tid := testkit.TenantID(t, "cray")
	ctx := context.Background()
	require.NoError(t, core.WithTenantTx(ctx, tid, func(c context.Context, db core.DBTX) error {
		var uid uuid.UUID
		require.NoError(t, db.QueryRowContext(c, `SELECT id FROM users WHERE tenant_id = $1 AND email = 'amina.okafor@cray.test'`, tid).Scan(&uid))
		fn(c, db, &core.Principal{TenantID: tid, UserID: uid, Name: "Test", Email: "amina.okafor@cray.test"})
		return nil
	}))
	_ = time.Now
}
