package recruitment_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/recruitment"
	"crayhr/app/testkit"
)

func offerBody(over map[string]any) map[string]any {
	b := map[string]any{"salary_minor": 1500000000, "currency": "NGN", "start_date": startDate(), "expires_at": futureISO(7 * 24 * time.Hour)}
	for k, v := range over {
		b[k] = v
	}
	return b
}

// toOffer applies and moves a candidate to the offer stage.
func toOffer(t *testing.T, h string) (vacancy, id string) {
	t.Helper()
	vacancy = newVacancy(t, h, true, nil)
	id, _ = applyOK(t, h, vacancy)
	for _, s := range []string{"screening", "interview", "offer"} {
		require.Equal(t, 200, move(t, h, id, s).Status)
	}
	return vacancy, id
}

func TestOfferLifecycle(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	_, id := toOffer(t, h)

	r := call(t, "POST", appURL(id, "offer"), h, offerBody(nil))
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, "sent", r.Data()["status"])
	require.EqualValues(t, 1500000000, r.Data()["salary_minor"])
	// the salary is encrypted at rest
	require.Equal(t, 0, count(t, "cray", `SELECT count(*) FROM offers WHERE salary_enc ~ '^[0-9]+$' AND application_id=$1`, id))
	// shown on detail and as the next step
	d := call(t, "GET", appURL(id), h, nil).Data()
	require.EqualValues(t, 1500000000, d["offer"].(map[string]any)["salary_minor"])
	require.Equal(t, "Offer sent, awaiting reply", d["next_step"])

	// one live offer at a time
	require.Equal(t, 409, call(t, "POST", appURL(id, "offer"), h, offerBody(nil)).Status)
	// decline, then a new offer is allowed
	require.Equal(t, 200, call(t, "POST", appURL(id, "offer/decline"), h, nil).Status)
	require.Equal(t, 409, call(t, "POST", appURL(id, "offer/accept"), h, nil).Status, "nothing live to accept")
	again := call(t, "POST", appURL(id, "offer"), h, offerBody(map[string]any{"draft": true}))
	require.Equal(t, 201, again.Status, string(again.Body))
	require.Equal(t, "draft", again.Data()["status"])
	// draft cannot be accepted, must be sent first
	require.Equal(t, 409, call(t, "POST", appURL(id, "offer/accept"), h, nil).Status)
	require.Equal(t, 200, call(t, "POST", appURL(id, "offer/send"), h, nil).Status)
	acc := call(t, "POST", appURL(id, "offer/accept"), h, nil)
	require.Equal(t, 200, acc.Status, string(acc.Body))
	require.Equal(t, "accepted", acc.Data()["status"])
	// accepted is final
	require.Equal(t, 409, call(t, "POST", appURL(id, "offer/withdraw"), h, nil).Status)
}

func TestOfferValidationAndRules(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	// not in an offer stage yet
	require.Equal(t, 409, call(t, "POST", appURL(id, "offer"), h, offerBody(nil)).Status)
	for _, s := range []string{"screening", "interview", "offer"} {
		move(t, h, id, s)
	}
	cases := map[string]map[string]any{
		"zero salary":    offerBody(map[string]any{"salary_minor": 0}),
		"huge salary":    offerBody(map[string]any{"salary_minor": int64(1e15)}),
		"bad currency":   offerBody(map[string]any{"currency": "XXX"}),
		"past start":     offerBody(map[string]any{"start_date": "2020-01-01"}),
		"bad start":      offerBody(map[string]any{"start_date": "soon"}),
		"past expiry":    offerBody(map[string]any{"expires_at": futureISO(-time.Hour)}),
		"far expiry":     offerBody(map[string]any{"expires_at": futureISO(200 * 24 * time.Hour)}),
		"unknown field":  offerBody(map[string]any{"status": "accepted"}),
		"missing salary": {"currency": "NGN", "start_date": startDate(), "expires_at": futureISO(time.Hour)},
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) { require.Equal(t, 422, call(t, "POST", appURL(id, "offer"), h, b).Status) })
	}
	// withdraw
	require.Equal(t, 201, call(t, "POST", appURL(id, "offer"), h, offerBody(nil)).Status)
	w := call(t, "POST", appURL(id, "offer/withdraw"), h, nil)
	require.Equal(t, 200, w.Status)
	require.Equal(t, "withdrawn", w.Data()["status"])
	// date only expiry is accepted
	require.Equal(t, 201, call(t, "POST", appURL(id, "offer"), h, offerBody(map[string]any{"expires_at": time.Now().AddDate(0, 0, 5).Format("2006-01-02")})).Status)
}

func TestOfferExpiry(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	_, id := toOffer(t, h)
	require.Equal(t, 201, call(t, "POST", appURL(id, "offer"), h, offerBody(nil)).Status)
	// push the expiry into the past, as time passing would
	inTenant(t, "cray", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		_, err := db.ExecContext(c, `UPDATE offers SET expires_at = now() - interval '1 hour' WHERE application_id=$1`, id)
		require.NoError(t, err)
	})
	d := call(t, "GET", appURL(id), h, nil).Data()
	require.Equal(t, "expired", d["offer"].(map[string]any)["status"], "expiry shows before the job runs")
	acc := call(t, "POST", appURL(id, "offer/accept"), h, nil)
	require.Equal(t, 409, acc.Status, string(acc.Body))
	hire := call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"})
	require.Equal(t, 409, hire.Status, string(hire.Body))
	// the job persists the status
	var n int64
	inTenant(t, "cray", func(c context.Context, db core.DBTX, tenant uuid.UUID) {
		var err error
		n, err = recruitment.ExpireOffers(c, db, tenant)
		require.NoError(t, err)
	})
	require.GreaterOrEqual(t, n, int64(1))
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM offers WHERE application_id=$1 AND status='expired'`, id))
	// a fresh offer is possible afterwards
	require.Equal(t, 201, call(t, "POST", appURL(id, "offer"), h, offerBody(nil)).Status)
}

func TestOfferTransitionTable(t *testing.T) {
	cases := []struct {
		from, to string
		ok       bool
	}{
		{"draft", "sent", true}, {"draft", "withdrawn", true}, {"draft", "accepted", false}, {"sent", "accepted", true}, {"sent", "declined", true},
		{"sent", "expired", true}, {"sent", "withdrawn", true}, {"sent", "draft", false}, {"accepted", "declined", false}, {"declined", "sent", false},
		{"expired", "accepted", false}, {"withdrawn", "sent", false}, {"", "sent", false},
	}
	for _, c := range cases {
		require.Equal(t, c.ok, recruitment.CanOfferTransition(c.from, c.to), c.from+"->"+c.to)
	}
}

func TestHireEmitsOfferAcceptedAndIsIdempotent(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	_, id := toOffer(t, h)
	require.Equal(t, 201, call(t, "POST", appURL(id, "offer"), h, offerBody(nil)).Status)

	// validation
	for name, b := range map[string]map[string]any{
		"no date":      {"entity": "GPAY"},
		"no entity":    {"start_date": startDate()},
		"bad date":     {"start_date": "x", "entity": "GPAY"},
		"far date":     {"start_date": time.Now().AddDate(3, 0, 0).Format("2006-01-02"), "entity": "GPAY"},
		"bad entity":   {"start_date": startDate(), "entity": "NOPE"},
		"other tenant": {"start_date": startDate(), "entity": uuid.NewString()},
		"extra field":  {"start_date": startDate(), "entity": "GPAY", "employee_id": uuid.NewString()},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 422, call(t, "POST", appURL(id, "hire"), h, b).Status)
		})
	}

	r := call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "hired", r.Data()["stage"])
	require.Equal(t, "accepted", r.Data()["offer"].(map[string]any)["status"])
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM domain_events WHERE name='offer.accepted' AND object_id=$1`, id))
	var payload string
	inTenant(t, "cray", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		require.NoError(t, db.QueryRowContext(c, `SELECT payload::text FROM domain_events WHERE name='offer.accepted' AND object_id=$1`, id).Scan(&payload))
	})
	require.Contains(t, payload, `"application_id"`)
	require.Contains(t, payload, `"start_date"`)
	require.Contains(t, payload, `"employee_created": true`)
	require.Contains(t, payload, `"employee_id"`)
	require.NotContains(t, payload, "salary", "compensation is not published on the event")

	// repeating the call changes nothing, a hired candidate cannot be moved
	again := call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"})
	require.Equal(t, 200, again.Status)
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM domain_events WHERE name='offer.accepted' AND object_id=$1`, id))
	// hiring creates exactly one employee, and employee.hired carries the application id
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM employees e JOIN applications a ON a.employee_id=e.id WHERE a.id=$1`, id))
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM domain_events WHERE name='employee.hired' AND payload->>'application_id'=$1`, id))
	require.Equal(t, 409, move(t, h, id, "screening").Status)
	require.Equal(t, 409, move(t, h, id, "rejected").Status)
}

func TestHireNeedsOfferStage(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	id, _ := applyOK(t, h, v)
	r := call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"})
	require.Equal(t, 409, r.Status, string(r.Body))
	// a draft offer blocks the hire
	for _, s := range []string{"screening", "interview", "offer"} {
		move(t, h, id, s)
	}
	require.Equal(t, 201, call(t, "POST", appURL(id, "offer"), h, offerBody(map[string]any{"draft": true})).Status)
	require.Equal(t, 409, call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"}).Status)
	// a draft vacancy cannot be hired into
	call(t, "POST", appURL(id, "offer/withdraw"), h, nil)
	inTenant(t, "cray", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		_, err := db.ExecContext(c, `UPDATE vacancies SET status='draft' WHERE id=$1`, v)
		require.NoError(t, err)
	})
	require.Equal(t, 409, call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"}).Status)
}

func TestHireConcurrentCreatesOneEmployee(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	_, id := toOffer(t, h)
	var created int
	var mu sync.Mutex
	recruitment.SetEmployeeCreator(recruitment.EmployeeCreatorFunc(func(ctx context.Context, db core.DBTX, p *core.Principal, nh recruitment.NewHire) (uuid.UUID, error) {
		mu.Lock()
		created++
		mu.Unlock()
		var emp uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id FROM employees WHERE tenant_id=$1 ORDER BY employee_number LIMIT 1`, p.TenantID).Scan(&emp)
		require.Equal(t, id, nh.ApplicationID.String())
		require.Equal(t, "Ada", nh.FirstName)
		return emp, err
	}))
	t.Cleanup(func() { recruitment.SetEmployeeCreator(nil) })

	var wg sync.WaitGroup
	statuses := make([]int, 4)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"}).Status
		}()
	}
	wg.Wait()
	for _, s := range statuses {
		require.Equal(t, 200, s)
	}
	require.Equal(t, 1, created, "exactly one employee is created")
	d := call(t, "GET", appURL(id), h, nil).Data()
	require.NotNil(t, d["employee_id"])
	require.Equal(t, 1, count(t, "cray", `SELECT count(*) FROM domain_events WHERE name='offer.accepted' AND object_id=$1`, id))
	var payload string
	inTenant(t, "cray", func(c context.Context, db core.DBTX, _ uuid.UUID) {
		require.NoError(t, db.QueryRowContext(c, `SELECT payload::text FROM domain_events WHERE name='offer.accepted' AND object_id=$1`, id).Scan(&payload))
	})
	require.Contains(t, payload, `"employee_created": true`)
}

func TestEmployeeHiredEventLinksApplication(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	_, id := toOffer(t, h)
	require.Equal(t, 200, call(t, "POST", appURL(id, "hire"), h, map[string]any{"start_date": startDate(), "entity": "GPAY"}).Status)
	require.Nil(t, call(t, "GET", appURL(id), h, nil).Data()["employee_id"])
	// the people module reacts to offer.accepted and emits employee.hired carrying the application id
	var emp uuid.UUID
	inTenant(t, "cray", func(c context.Context, db core.DBTX, tenant uuid.UUID) {
		require.NoError(t, db.QueryRowContext(c, `SELECT id FROM employees WHERE tenant_id=$1 ORDER BY employee_number DESC LIMIT 1`, tenant).Scan(&emp))
		require.NoError(t, core.Emit(c, db, tenant, core.DomainEvent{Name: "employee.hired", ObjectType: "employee", ObjectID: emp,
			Payload: map[string]any{"employee_id": emp.String(), "application_id": id, "source": "recruitment"}, IdempotencyKey: "t-" + testkit.Unique()}))
		// unrelated and malformed payloads are ignored
		require.NoError(t, core.Emit(c, db, tenant, core.DomainEvent{Name: "employee.hired", ObjectType: "employee", ObjectID: emp,
			Payload: map[string]any{"employee_id": emp.String(), "application_id": "garbage"}, IdempotencyKey: "t-" + testkit.Unique()}))
	})
	require.Equal(t, emp.String(), call(t, "GET", appURL(id), h, nil).Data()["employee_id"])
}
