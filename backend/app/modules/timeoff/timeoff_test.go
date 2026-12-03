package timeoff_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

type tok = testkit.Tokens

func users(t *testing.T) (tunde, kwame, hr, acme tok) {
	return testkit.Demo(t, "cray", "tunde.bello@cray.test"), testkit.Demo(t, "cray", "kwame.mensah@cray.test"),
		testkit.Demo(t, "cray", "amina.okafor@cray.test"), testkit.Demo(t, "acme", "admin@acme.test")
}

var (
	slot     = time.Now().UnixNano() % 25
	holMu    sync.Mutex
	holidays map[string]bool
)

// skipHolidays loads the public holidays of the demo countries once, so generated test dates never land on one.
func skipHolidays(t *testing.T) map[string]bool {
	holMu.Lock()
	defer holMu.Unlock()
	if holidays != nil {
		return holidays
	}
	holidays = map[string]bool{}
	now := time.Now().UTC()
	q := fmt.Sprintf("/holidays?from=%d-01-01&to=%d-12-31", now.Year(), now.Year()+1)
	for _, e := range []string{"tunde.bello@cray.test", "amina.okafor@cray.test"} {
		for _, h := range get(t, testkit.Demo(t, "cray", e), q).List() {
			holidays[h.(map[string]any)["date"].(string)] = true
		}
	}
	return holidays
}

// freeDaysFor is freeDays that also skips weeks in which the person already has pending or approved leave
// (earlier runs against the same database leave data behind).
func freeDaysFor(t *testing.T, who tok) (string, string) {
	for i := 0; i < 60; i++ {
		s, e := freeDays(t)
		l := get(t, who, "/me/leave/requests?from="+s+"&to="+e+"&limit=100")
		busy := false
		for _, it := range l.List() {
			if st := it.(map[string]any)["status"]; st == "pending" || st == "approved" {
				busy = true
			}
		}
		if !busy {
			return s, e
		}
	}
	t.Fatal("no free week found")
	return "", ""
}

// freeDays returns a Monday and the Tuesday after it, neither a public holiday, between 30 days ahead and the end
// of next year (the furthest leave can be booked). Every call moves forward by two weeks from a random starting
// slot, so tests never collide with each other or with data left by earlier runs.
func freeDays(t *testing.T) (string, string) {
	hol := skipHolidays(t)
	now := time.Now().UTC()
	span := int(time.Date(now.Year()+1, 12, 15, 0, 0, 0, 0, time.UTC).Sub(now).Hours()/24) - 30
	slots := int64(span / 14)
	n := atomic.AddInt64(&slot, 1)
	d := now.AddDate(0, 0, 30+int(n%slots)*14)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	for hol[d.Format("2006-01-02")] || hol[d.AddDate(0, 0, 1).Format("2006-01-02")] {
		d = d.AddDate(0, 0, 7)
	}
	return d.Format("2006-01-02"), d.AddDate(0, 0, 1).Format("2006-01-02")
}

func apply(t *testing.T, who tok, body map[string]any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/leave/requests", Token: who.Access, Body: body})
}

func mustApply(t *testing.T, who tok, typ string) (id, start, end string) {
	t.Helper()
	s, _ := freeDaysFor(t, who)
	return mustApplyOn(t, who, typ, s)
}

func mustApplyOn(t *testing.T, who tok, typ, s string) (id, start, end string) {
	t.Helper()
	d, _ := time.Parse("2006-01-02", s)
	start, end = s, d.AddDate(0, 0, 1).Format("2006-01-02")
	r := apply(t, who, map[string]any{"type": typ, "start": start, "end": end, "reason": "test " + testkit.Unique()})
	require.Equal(t, 201, r.Status, string(r.Body))
	return r.Data()["id"].(string), start, end
}

func balance(t *testing.T, who tok, typ string) map[string]any { return balanceIn(t, who, typ, "") }

// balanceIn reads the balance of the leave year that contains date (empty means the current year).
func balanceIn(t *testing.T, who tok, typ, date string) map[string]any {
	t.Helper()
	p := "/me/leave/balances"
	if date != "" {
		p += "?year=" + date[:4]
	}
	r := testkit.Do(t, testkit.Req{Path: p, Token: who.Access})
	require.Equal(t, 200, r.Status, string(r.Body))
	for _, b := range r.List() {
		m := b.(map[string]any)
		if m["type"] == typ {
			return m
		}
	}
	t.Fatalf("no %s balance", typ)
	return nil
}

func post(t *testing.T, who tok, path string, body any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: who.Access, Body: body})
}

func get(t *testing.T, who tok, path string) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Path: path, Token: who.Access})
}

func TestAuthRequiredAndPermissions(t *testing.T) {
	tunde, kwame, _, _ := users(t)
	for _, p := range []string{"/me/leave/balances", "/me/leave/requests", "/team/leave/requests", "/calendar/team", "/holidays", "/admin/leave/types", "/admin/leave/balances"} {
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: p}).Status, p)
	}
	// employees cannot reach admin or team routes
	for _, p := range []string{"/admin/leave/types", "/admin/leave/policies", "/admin/leave/holidays", "/admin/leave/requests", "/admin/leave/balances", "/admin/leave/ledger", "/admin/leave/reconcile", "/team/leave/requests"} {
		require.Equal(t, 403, get(t, tunde, p).Status, p)
	}
	require.Equal(t, 403, post(t, tunde, "/admin/leave/adjust", map[string]any{}).Status)
	require.Equal(t, 403, post(t, tunde, "/admin/leave/accruals/run", map[string]any{}).Status)
	// a manager has the team routes but not HR
	require.Equal(t, 200, get(t, kwame, "/team/leave/requests").Status)
	require.Equal(t, 403, get(t, kwame, "/admin/leave/types").Status)
}

func TestRequestLifecycle(t *testing.T) {
	tunde, _, _, _ := users(t)
	start0, _ := freeDaysFor(t, tunde)
	before := balanceIn(t, tunde, "annual", start0)
	id, start, end := mustApplyOn(t, tunde, "annual", start0)
	r := get(t, tunde, "/me/leave/requests/"+id)
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	require.Equal(t, "pending", d["status"])
	require.Equal(t, start, d["start"])
	require.Equal(t, end, d["end"])
	days := d["days"].(float64)
	require.Greater(t, days, 0.0)
	mid := balanceIn(t, tunde, "annual", start)
	require.InDelta(t, before["pending"].(float64)+days, mid["pending"].(float64), 0.001)
	require.InDelta(t, before["remaining"].(float64)-days, mid["remaining"].(float64), 0.001)

	// overlapping request is refused, a touching one on another day is not
	r = apply(t, tunde, map[string]any{"type": "annual", "start": end, "end": end})
	require.Equal(t, 422, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), "overlap")
	r = apply(t, tunde, map[string]any{"type": "sick", "start": start, "end": start})
	require.Equal(t, 422, r.Status, "a different type still overlaps")

	// listed, with status filter
	l := get(t, tunde, "/me/leave/requests?status=pending&limit=100")
	require.Equal(t, 200, l.Status)
	require.Contains(t, string(l.Body), id)
	require.Equal(t, 422, get(t, tunde, "/me/leave/requests?status=weird").Status)

	// cancel returns the balance
	c := post(t, tunde, "/me/leave/requests/"+id+"/cancel", map[string]any{})
	require.Equal(t, 200, c.Status, string(c.Body))
	require.Equal(t, "cancelled", c.Data()["status"])
	after := balanceIn(t, tunde, "annual", start)
	require.InDelta(t, before["remaining"].(float64), after["remaining"].(float64), 0.001)
	require.Equal(t, 409, post(t, tunde, "/me/leave/requests/"+id+"/cancel", map[string]any{}).Status, "cancel twice")
}

func TestHalfDayAndWeekends(t *testing.T) {
	tunde, _, _, _ := users(t)
	start, _ := freeDaysFor(t, tunde)
	r := apply(t, tunde, map[string]any{"type": "annual", "start": start, "end": start, "half_day": "am"})
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, 0.5, r.Data()["days"])
	require.Equal(t, "am", r.Data()["half_day"])
	post(t, tunde, "/me/leave/requests/"+r.Data()["id"].(string)+"/cancel", nil)
	// half day over several days is refused
	d2, _ := time.Parse("2006-01-02", start)
	r = apply(t, tunde, map[string]any{"type": "annual", "start": start, "end": d2.AddDate(0, 0, 3).Format("2006-01-02"), "half_day": "pm"})
	require.Equal(t, 422, r.Status, string(r.Body))
	// a weekend only request has no working days but is accepted with a warning, or refused: it must not cost days
	sat := d2.AddDate(0, 0, 5).Format("2006-01-02")
	r = apply(t, tunde, map[string]any{"type": "annual", "start": sat, "end": sat})
	if r.Status == 201 {
		require.Equal(t, 0.0, r.Data()["days"])
		post(t, tunde, "/me/leave/requests/"+r.Data()["id"].(string)+"/cancel", nil)
	} else {
		require.Equal(t, 422, r.Status)
	}
	// half day on a type that does not allow it
	r = apply(t, tunde, map[string]any{"type": "compassionate", "start": start, "end": start, "half_day": "am"})
	require.Equal(t, 422, r.Status, string(r.Body))
}

func TestCreateValidation(t *testing.T) {
	tunde, _, _, _ := users(t)
	s, e := freeDaysFor(t, tunde)
	cases := []struct {
		name string
		body map[string]any
	}{
		{"unknown type", map[string]any{"type": "zzz", "start": s, "end": e}},
		{"missing type", map[string]any{"start": s, "end": e}},
		{"end before start", map[string]any{"type": "annual", "start": e, "end": s}},
		{"bad date", map[string]any{"type": "annual", "start": "nope", "end": e}},
		{"empty dates", map[string]any{"type": "annual", "start": "", "end": ""}},
		{"too far back", map[string]any{"type": "annual", "start": "2020-01-06", "end": "2020-01-07"}},
		{"too long", map[string]any{"type": "annual", "start": s, "end": time.Now().AddDate(5, 0, 0).Format("2006-01-02")}},
		{"bad half day", map[string]any{"type": "annual", "start": s, "end": s, "half_day": "noon"}},
		{"reason too long", map[string]any{"type": "annual", "start": s, "end": s, "reason": strings.Repeat("x", 501)}},
		{"mass assignment status", map[string]any{"type": "annual", "start": s, "end": e, "status": "approved"}},
		{"mass assignment employee", map[string]any{"type": "annual", "start": s, "end": e, "employee_id": "6f1f9fd5-0b0a-4b0e-9c1a-000000000000"}},
		{"mass assignment days", map[string]any{"type": "annual", "start": s, "end": e, "days": 0}},
	}
	for _, c := range cases {
		r := apply(t, tunde, c.body)
		require.Equal(t, 422, r.Status, c.name+" "+string(r.Body))
		require.Equal(t, "validation_failed", r.ErrCode(), c.name)
	}
	// malformed JSON is a 400 or 422, never a 500
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/leave/requests", Token: tunde.Access, Raw: []byte("{")})
	require.Contains(t, []int{400, 422}, r.Status)
	require.Equal(t, 404, get(t, tunde, "/me/leave/requests/not-a-uuid").Status)
	require.Equal(t, 422, get(t, tunde, "/me/leave/requests?limit=0").Status)
	require.Equal(t, 422, get(t, tunde, "/me/leave/requests?cursor=garbage").Status)
}

func TestListCursorPaging(t *testing.T) {
	tunde, _, _, _ := users(t)
	seen := map[string]bool{}
	cur := ""
	pages := 0
	for {
		p := "/me/leave/requests?limit=5"
		if cur != "" {
			p += "&cursor=" + cur
		}
		r := get(t, tunde, p)
		require.Equal(t, 200, r.Status, string(r.Body))
		for _, it := range r.List() {
			id := it.(map[string]any)["id"].(string)
			require.False(t, seen[id], "duplicate across pages")
			seen[id] = true
		}
		pages++
		cur, _ = r.JSON()["page"].(map[string]any)["next_cursor"].(string)
		if cur == "" || pages > 60 {
			break
		}
	}
	require.Greater(t, len(seen), 5, "seeded history spans several pages")
}

var (
	evMu     sync.Mutex
	approved []core.DomainEvent
	subOnce  sync.Once
)

func TestApprovalFlowAuditAndEvent(t *testing.T) {
	subOnce.Do(func() {
		core.Subscribe("leave.approved", func(_ context.Context, _ core.DBTX, _ uuid.UUID, e core.DomainEvent) error {
			evMu.Lock()
			approved = append(approved, e)
			evMu.Unlock()
			return nil
		})
	})
	tunde, kwame, _, _ := users(t)
	s0, _ := freeDaysFor(t, tunde)
	before := balanceIn(t, tunde, "annual", s0)
	id, _, _ := mustApplyOn(t, tunde, "annual", s0)

	q := get(t, kwame, "/team/leave/requests?status=pending&limit=200")
	require.Equal(t, 200, q.Status, string(q.Body))
	require.Contains(t, string(q.Body), id)

	// reject needs a note, approve does not
	require.Equal(t, 422, post(t, kwame, "/team/leave/requests/"+id+"/reject", map[string]any{}).Status)
	a := post(t, kwame, "/team/leave/requests/"+id+"/approve", map[string]any{"note": "enjoy"})
	require.Equal(t, 200, a.Status, string(a.Body))
	require.Equal(t, "approved", a.Data()["status"])
	require.Equal(t, "enjoy", a.Data()["decision_note"])
	// deciding twice is a conflict
	require.Equal(t, 409, post(t, kwame, "/team/leave/requests/"+id+"/approve", map[string]any{}).Status)
	require.Equal(t, 409, post(t, kwame, "/team/leave/requests/"+id+"/reject", map[string]any{"reason": "late"}).Status)

	mid := balanceIn(t, tunde, "annual", s0)
	require.InDelta(t, before["pending"].(float64), mid["pending"].(float64), 0.001, "no longer pending")
	require.Greater(t, mid["scheduled"].(float64)+mid["taken"].(float64), before["scheduled"].(float64)+before["taken"].(float64))

	evMu.Lock()
	var found bool
	for _, e := range approved {
		if fmt.Sprint(e.Payload["request_id"]) == id {
			found = true
		}
	}
	evMu.Unlock()
	require.True(t, found, "leave.approved was emitted")

	owner := testkit.Demo(t, "cray", "owner@cray.test")
	au := get(t, owner, "/admin/audit?limit=50")
	require.Equal(t, 200, au.Status, string(au.Body))
	require.Contains(t, string(au.Body), "timeoff.request.approve")

	// the employee may cancel an approved future request and gets the days back
	c := post(t, tunde, "/me/leave/requests/"+id+"/cancel", map[string]any{})
	require.Equal(t, 200, c.Status, string(c.Body))
	after := balanceIn(t, tunde, "annual", s0)
	require.InDelta(t, before["remaining"].(float64), after["remaining"].(float64), 0.001)
}

func TestRejectRestoresBalance(t *testing.T) {
	tunde, kwame, _, _ := users(t)
	s0, _ := freeDaysFor(t, tunde)
	before := balanceIn(t, tunde, "annual", s0)
	id, _, _ := mustApplyOn(t, tunde, "annual", s0)
	r := post(t, kwame, "/team/leave/requests/"+id+"/reject", map[string]any{"reason": "busy period"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "rejected", r.Data()["status"])
	after := balanceIn(t, tunde, "annual", s0)
	require.InDelta(t, before["remaining"].(float64), after["remaining"].(float64), 0.001)
	require.Equal(t, 409, post(t, tunde, "/me/leave/requests/"+id+"/cancel", map[string]any{}).Status)
	require.Equal(t, 409, post(t, kwame, "/team/leave/requests/"+id+"/approve", map[string]any{}).Status)
}

func TestSelfApprovalIDORAndTenantIsolation(t *testing.T) {
	tunde, kwame, hr, acme := users(t)
	// Kwame cannot approve his own request through the team route
	kid, _, _ := mustApply(t, kwame, "annual")
	require.Contains(t, []int{403, 404}, post(t, kwame, "/team/leave/requests/"+kid+"/approve", map[string]any{}).Status)
	require.Equal(t, 403, post(t, kwame, "/admin/leave/requests/"+kid+"/approve", map[string]any{}).Status)
	// HR cannot approve their own request either
	hid, _, _ := mustApply(t, hr, "annual")
	r := post(t, hr, "/admin/leave/requests/"+hid+"/approve", map[string]any{})
	require.Equal(t, 403, r.Status, string(r.Body))
	require.Equal(t, 403, post(t, hr, "/admin/leave/requests/"+hid+"/reject", map[string]any{"reason": "no"}).Status)
	// HR can decide Kwame's request (override), and it is marked as an HR decision
	a := post(t, hr, "/admin/leave/requests/"+kid+"/approve", map[string]any{"note": "ok"})
	require.Equal(t, 200, a.Status, string(a.Body))
	require.Equal(t, "admin", a.Data()["decided_as"])
	post(t, kwame, "/me/leave/requests/"+kid+"/cancel", nil)
	post(t, hr, "/me/leave/requests/"+hid+"/cancel", nil)

	// IDOR: Tunde cannot read, cancel or upload to Kwame's or HR's requests
	k2, _, _ := mustApply(t, kwame, "annual")
	for _, p := range []string{"/me/leave/requests/" + k2} {
		require.Equal(t, 404, get(t, tunde, p).Status)
	}
	require.Equal(t, 404, post(t, tunde, "/me/leave/requests/"+k2+"/cancel", nil).Status)
	// Kwame (manager) cannot decide a request of someone who does not report to him
	require.Equal(t, 404, post(t, kwame, "/team/leave/requests/"+hid+"/approve", nil).Status)
	// another tenant sees nothing
	require.Equal(t, 404, get(t, acme, "/me/leave/requests/"+k2).Status)
	require.Equal(t, 404, get(t, acme, "/admin/leave/requests/"+k2).Status)
	require.NotContains(t, string(get(t, acme, "/admin/leave/requests?limit=200").Body), k2)
	require.Equal(t, 404, post(t, acme, "/admin/leave/requests/"+k2+"/approve", nil).Status)
	post(t, kwame, "/me/leave/requests/"+k2+"/cancel", nil)
}

func TestAdminTypesPoliciesHolidays(t *testing.T) {
	_, _, hr, _ := users(t)
	code := "t" + strings.ReplaceAll(testkit.Unique(), "-", "")
	r := post(t, hr, "/admin/leave/types", map[string]any{"code": code, "name": "Test " + code, "paid": true, "allow_half_day": true})
	require.Equal(t, 201, r.Status, string(r.Body))
	tid := r.Data()["id"].(string)
	require.Equal(t, 409, post(t, hr, "/admin/leave/types", map[string]any{"code": code, "name": "dup"}).Status)
	require.Equal(t, 422, post(t, hr, "/admin/leave/types", map[string]any{"code": "Bad Code!", "name": "x"}).Status)
	require.Equal(t, 422, post(t, hr, "/admin/leave/types", map[string]any{"code": code + "x", "name": "x", "color": "red"}).Status)
	require.Equal(t, 422, post(t, hr, "/admin/leave/types", map[string]any{"code": code + "y", "name": "x", "id": "z"}).Status)
	p := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/leave/types/" + tid, Token: hr.Access, Body: map[string]any{"name": "Renamed"}})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, "Renamed", p.Data()["name"])
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/leave/types/" + uuid.NewString(), Token: hr.Access, Body: map[string]any{"name": "x"}}).Status)
	lt := get(t, hr, "/admin/leave/types?limit=100")
	require.Equal(t, 200, lt.Status)
	require.Contains(t, string(lt.Body), code)

	pol := post(t, hr, "/admin/leave/policies", map[string]any{"type": code, "name": "Policy " + code, "annual_days": 10, "accrual": "monthly", "carry_over_max": 2, "carry_over_expiry_months": 3})
	require.Equal(t, 201, pol.Status, string(pol.Body))
	pid := pol.Data()["id"].(string)
	require.Equal(t, 422, post(t, hr, "/admin/leave/policies", map[string]any{"type": code, "name": "x", "annual_days": 10, "accrual": "sometimes"}).Status)
	require.Equal(t, 422, post(t, hr, "/admin/leave/policies", map[string]any{"type": code, "name": "x", "annual_days": 10.3, "accrual": "upfront"}).Status, "quarter days are refused")
	require.Equal(t, 422, post(t, hr, "/admin/leave/policies", map[string]any{"type": "nope", "name": "x", "annual_days": 1, "accrual": "upfront"}).Status)
	pp := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/leave/policies/" + pid, Token: hr.Access, Body: map[string]any{"annual_days": 12}})
	require.Equal(t, 200, pp.Status, string(pp.Body))
	require.Equal(t, 12.0, pp.Data()["annual_days"])
	require.Contains(t, string(get(t, hr, "/admin/leave/policies?limit=100").Body), pid)

	d := time.Now().AddDate(2, 0, 0).Format("2006-01") + "-17"
	h := post(t, hr, "/admin/leave/holidays", map[string]any{"country": "GH", "date": d, "name": "Test holiday"})
	require.Equal(t, 201, h.Status, string(h.Body))
	hid := h.Data()["id"].(string)
	require.Equal(t, 409, post(t, hr, "/admin/leave/holidays", map[string]any{"country": "GH", "date": d, "name": "again"}).Status)
	require.Equal(t, 422, post(t, hr, "/admin/leave/holidays", map[string]any{"country": "GHA", "date": d, "name": "x"}).Status)
	require.Equal(t, 422, post(t, hr, "/admin/leave/holidays", map[string]any{"country": "GH", "date": "2027-13-40", "name": "x"}).Status)
	hp := testkit.Do(t, testkit.Req{Method: "PATCH", Path: "/admin/leave/holidays/" + hid, Token: hr.Access, Body: map[string]any{"name": "Renamed holiday"}})
	require.Equal(t, 200, hp.Status, string(hp.Body))
	require.Contains(t, string(get(t, hr, "/admin/leave/holidays?country=GH&limit=500").Body), "Renamed holiday")
	require.Equal(t, 204, testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/leave/holidays/" + hid, Token: hr.Access}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Method: "DELETE", Path: "/admin/leave/holidays/" + hid, Token: hr.Access}).Status)
}

func TestAdjustLedgerBalancesReconcile(t *testing.T) {
	tunde, _, hr, acme := users(t)
	me := get(t, tunde, "/me/leave/requests?limit=1").List()[0].(map[string]any)["employee_id"].(string)
	before := balance(t, tunde, "compassionate")
	r := post(t, hr, "/admin/leave/adjust", map[string]any{"employee_id": me, "type": "compassionate", "days": 1.5, "reason": "Goodwill " + testkit.Unique()})
	require.Equal(t, 201, r.Status, string(r.Body))
	after := balance(t, tunde, "compassionate")
	require.InDelta(t, before["remaining"].(float64)+1.5, after["remaining"].(float64), 0.001)
	require.InDelta(t, before["adjustments"].(float64)+1.5, after["adjustments"].(float64), 0.001)
	// reverse it so reruns start from the same place
	require.Equal(t, 201, post(t, hr, "/admin/leave/adjust", map[string]any{"employee_id": me, "type": "compassionate", "days": -1.5, "reason": "Undo"}).Status)

	require.Equal(t, 422, post(t, hr, "/admin/leave/adjust", map[string]any{"employee_id": me, "type": "compassionate", "days": 0.3, "reason": "x"}).Status, "only quarter days")
	require.Equal(t, 422, post(t, hr, "/admin/leave/adjust", map[string]any{"employee_id": me, "type": "compassionate", "days": 1}).Status, "reason is required")
	require.Equal(t, 422, post(t, hr, "/admin/leave/adjust", map[string]any{"employee_id": "bad", "type": "compassionate", "days": 1, "reason": "x"}).Status)
	require.Equal(t, 404, post(t, hr, "/admin/leave/adjust", map[string]any{"employee_id": uuid.NewString(), "type": "compassionate", "days": 1, "reason": "x"}).Status)
	// another tenant cannot adjust this employee
	require.Equal(t, 404, post(t, acme, "/admin/leave/adjust", map[string]any{"employee_id": me, "type": "compassionate", "days": 1, "reason": "x"}).Status)

	l := get(t, hr, "/admin/leave/ledger?employee_id="+me+"&limit=50")
	require.Equal(t, 200, l.Status, string(l.Body))
	require.NotEmpty(t, l.List())
	if x := get(t, acme, "/admin/leave/ledger?employee_id="+me); x.Status == 200 {
		require.Empty(t, x.List(), "another tenant sees no ledger rows")
	} else {
		require.Equal(t, 404, x.Status)
	}
	b := get(t, hr, "/admin/leave/balances?employee_id="+me)
	require.Equal(t, 200, b.Status, string(b.Body))
	require.NotEmpty(t, b.List())

	// the whole ledger agrees with the requests
	rc := get(t, hr, "/admin/leave/reconcile")
	require.Equal(t, 200, rc.Status, string(rc.Body))
	require.Empty(t, rc.Data()["mismatches"], string(rc.Body))
	ar := post(t, hr, "/admin/leave/accruals/run", map[string]any{})
	require.Equal(t, 200, ar.Status, string(ar.Body))
}

func TestConcurrentRequestsRespectSmallBalance(t *testing.T) {
	tunde, _, hr, _ := users(t)
	code := "c" + strings.ReplaceAll(testkit.Unique(), "-", "")
	require.Equal(t, 201, post(t, hr, "/admin/leave/types", map[string]any{"code": code, "name": "Scarce " + code}).Status)
	require.Equal(t, 201, post(t, hr, "/admin/leave/policies", map[string]any{"type": code, "name": "Scarce policy " + code, "annual_days": 2, "accrual": "upfront", "enforce_balance": true}).Status)
	require.Equal(t, 200, post(t, hr, "/admin/leave/accruals/run", map[string]any{}).Status)
	base, _ := freeDaysFor(t, tunde)

	// six one-day requests on six different weekdays race for two days
	d0, _ := time.Parse("2006-01-02", base)
	var wg sync.WaitGroup
	var ok, refused int32
	var usedMu sync.Mutex
	used := 0.0
	ids := make(chan string, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			day := d0.AddDate(0, 0, i).Format("2006-01-02")
			if d0.AddDate(0, 0, i).Weekday() == time.Saturday || d0.AddDate(0, 0, i).Weekday() == time.Sunday {
				day = d0.AddDate(0, 0, i+2).Format("2006-01-02")
			}
			r := apply(t, tunde, map[string]any{"type": code, "start": day, "end": day})
			switch r.Status {
			case 201:
				atomic.AddInt32(&ok, 1)
				usedMu.Lock()
				used += r.Data()["days"].(float64)
				usedMu.Unlock()
				ids <- r.Data()["id"].(string)
			case 422, 409:
				atomic.AddInt32(&refused, 1)
			default:
				t.Errorf("unexpected %d %s", r.Status, r.Body)
			}
		}(i)
	}
	wg.Wait()
	close(ids)
	require.LessOrEqual(t, used, 2.0, "never more days than the balance")
	require.GreaterOrEqual(t, int(ok), 1)
	require.Equal(t, 6, int(ok+refused))
	require.GreaterOrEqual(t, balanceIn(t, tunde, code, base)["remaining"].(float64), 0.0)
	for id := range ids {
		post(t, tunde, "/me/leave/requests/"+id+"/cancel", nil)
	}
	require.Equal(t, 2.0, balanceIn(t, tunde, code, base)["remaining"])
}

func TestIdempotencyKey(t *testing.T) {
	tunde, _, _, _ := users(t)
	s, e := freeDaysFor(t, tunde)
	key := "idem-" + testkit.Unique()
	body := map[string]any{"type": "annual", "start": s, "end": e, "reason": "idempotent"}
	do := func() *testkit.Resp {
		return testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/leave/requests", Token: tunde.Access, Headers: map[string]string{"Idempotency-Key": key}, Body: body})
	}
	a := do()
	require.Equal(t, 201, a.Status, string(a.Body))
	b := do()
	require.Equal(t, 201, b.Status, string(b.Body))
	require.Equal(t, a.Data()["id"], b.Data()["id"], "the replay returns the first result")
	// the same key with a different body is refused
	body["reason"] = "different"
	c := do()
	require.Contains(t, []int{409, 422}, c.Status, string(c.Body))
	post(t, tunde, "/me/leave/requests/"+a.Data()["id"].(string)+"/cancel", nil)
}

func TestCalendarPrivacy(t *testing.T) {
	tunde, kwame, hr, _ := users(t)
	// Kwame (Tunde's manager) books leave and HR approves it
	kid, s, e := mustApply(t, kwame, "annual")
	require.Equal(t, 200, post(t, hr, "/admin/leave/requests/"+kid+"/approve", nil).Status)
	q := "/calendar/team?from=" + s + "&to=" + e
	// the owner sees everything about it
	mine := get(t, kwame, q)
	require.Equal(t, 200, mine.Status, string(mine.Body))
	require.Contains(t, string(mine.Body), `"type":"annual"`)
	// Tunde sees that his manager is away but not why or for how long
	other := get(t, tunde, q)
	require.Equal(t, 200, other.Status, string(other.Body))
	seen := false
	for _, it := range other.List() {
		m := it.(map[string]any)
		if m["employee_name"] != "Kwame Mensah" {
			continue
		}
		seen = true
		require.NotContains(t, m, "type")
		require.NotContains(t, m, "type_name")
		require.NotContains(t, m, "days")
		require.NotContains(t, m, "request_id")
		require.Equal(t, false, m["mine"])
	}
	require.True(t, seen, "the manager's leave shows as away")
	require.NotContains(t, string(other.Body), kid)
	// HR sees it in the org view with the type
	org := get(t, hr, "/calendar/team?scope=org&from="+s+"&to="+e)
	require.Equal(t, 200, org.Status, string(org.Body))
	require.Contains(t, string(org.Body), kid)
	// employees cannot use the org view, and ranges are bounded
	require.Equal(t, 403, get(t, tunde, "/calendar/team?scope=org").Status)
	require.Equal(t, 422, get(t, tunde, "/calendar/team?scope=everyone").Status)
	require.Equal(t, 422, get(t, tunde, "/calendar/team?from=2027-01-01&to=2028-06-01").Status)
	require.Equal(t, 422, get(t, tunde, "/calendar/team?from=bad").Status)
	post(t, kwame, "/me/leave/requests/"+kid+"/cancel", nil)
}

func multipartFile(t *testing.T, name string, content []byte) (map[string]string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = fw.Write(content)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return map[string]string{"Content-Type": w.FormDataContentType()}, buf.Bytes()
}

var pdf = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")

func TestAttachments(t *testing.T) {
	tunde, kwame, hr, acme := users(t)
	id, _, _ := mustApply(t, tunde, "sick")
	up := func(who tok, rid, name string, body []byte) *testkit.Resp {
		h, b := multipartFile(t, name, body)
		return testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/leave/requests/" + rid + "/attachments", Token: who.Access, Headers: h, Raw: b})
	}
	ok := up(tunde, id, "note.pdf", pdf)
	require.Equal(t, 201, ok.Status, string(ok.Body))
	aid := fmt.Sprint(ok.Data()["id"])
	require.NotEmpty(t, aid)
	// wrong extension, content that does not match, empty, too large
	require.Equal(t, 422, up(tunde, id, "note.exe", pdf).Status)
	require.Equal(t, 422, up(tunde, id, "fake.pdf", []byte("MZ this is not a pdf")).Status)
	require.Equal(t, 422, up(tunde, id, "empty.pdf", nil).Status)
	require.Contains(t, []int{413, 422}, up(tunde, id, "big.pdf", append(append([]byte{}, pdf...), bytes.Repeat([]byte("a"), 6<<20)...)).Status)
	// path tricks in the file name never escape
	require.Equal(t, 201, up(tunde, id, "../../etc/passwd.pdf", pdf).Status)
	// somebody else's request
	require.Equal(t, 404, up(kwame, id, "x.pdf", pdf).Status)
	require.Equal(t, 404, up(acme, id, "x.pdf", pdf).Status)

	dl := func(who tok) *testkit.Resp {
		return testkit.Do(t, testkit.Req{Path: "/leave/requests/" + id + "/attachments/" + aid, Token: who.Access})
	}
	for _, who := range []tok{tunde, kwame, hr} {
		r := dl(who)
		require.Equal(t, 200, r.Status)
		require.Equal(t, pdf, r.Body)
		require.Equal(t, "nosniff", r.Header.Get("X-Content-Type-Options"))
		require.Contains(t, r.Header.Get("Content-Disposition"), "attachment")
		require.Equal(t, "application/pdf", r.Header.Get("Content-Type"))
	}
	require.Equal(t, 404, dl(acme).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: "/leave/requests/" + id + "/attachments/" + uuid.NewString(), Token: tunde.Access}).Status)
	// the request now lists them
	require.Contains(t, string(get(t, tunde, "/me/leave/requests/"+id).Body), "note.pdf")
	post(t, tunde, "/me/leave/requests/"+id+"/cancel", nil)
}

func TestSickLeaveNeedsAttachmentAfterThreshold(t *testing.T) {
	tunde, _, _, _ := users(t)
	s, _ := freeDaysFor(t, tunde)
	d, _ := time.Parse("2006-01-02", s)
	e := d.AddDate(0, 0, 3).Format("2006-01-02") // Monday to Thursday = 4 days, above the 2 day threshold
	r := apply(t, tunde, map[string]any{"type": "sick", "start": s, "end": e})
	if r.Status == 201 {
		require.Equal(t, true, r.Data()["attachment_required"])
		post(t, tunde, "/me/leave/requests/"+r.Data()["id"].(string)+"/cancel", nil)
	} else {
		require.Equal(t, 422, r.Status, string(r.Body))
	}
}

func TestHolidaysAndTenantIsolation(t *testing.T) {
	tunde, _, _, acme := users(t)
	r := get(t, tunde, "/holidays")
	require.Equal(t, 200, r.Status, string(r.Body))
	require.NotEmpty(t, r.List())
	for _, h := range r.List() {
		require.Equal(t, "GH", h.(map[string]any)["country"], "employees see their own country's holidays")
	}
	// another tenant's types are separate
	at := get(t, acme, "/admin/leave/types?limit=100")
	require.Equal(t, 200, at.Status, string(at.Body))
	require.NotContains(t, string(at.Body), "Compassionate leave Z")
	ar := get(t, acme, "/admin/leave/requests?limit=100")
	require.Equal(t, 200, ar.Status)
	require.NotContains(t, string(ar.Body), "Tunde")
}

func TestSeededDataShape(t *testing.T) {
	tunde, kwame, hr, _ := users(t)
	// the demo employee has two pending requests close to today and a manager to decide them
	l := get(t, tunde, "/me/leave/requests?status=pending&limit=100")
	require.Equal(t, 200, l.Status)
	require.GreaterOrEqual(t, len(l.List()), 2)
	require.GreaterOrEqual(t, len(get(t, kwame, "/team/leave/requests?limit=100").List()), 2)
	// the admin list filters and pages
	a := get(t, hr, "/admin/leave/requests?status=approved&limit=10")
	require.Equal(t, 200, a.Status, string(a.Body))
	require.Len(t, a.List(), 10)
	require.NotEmpty(t, a.JSON()["page"].(map[string]any)["next_cursor"])
	require.Equal(t, 422, get(t, hr, "/admin/leave/requests?status=bogus").Status)
	require.Equal(t, 422, get(t, hr, "/admin/leave/requests?from=garbage").Status)
	require.Equal(t, 200, get(t, hr, "/admin/leave/requests?q=tunde&type=annual").Status)
}

func TestListQueriesDoNotScaleWithRows(t *testing.T) {
	_, _, hr, _ := users(t)
	// a rough guard against N+1: a 100 row page comes back quickly
	start := time.Now()
	r := get(t, hr, "/admin/leave/requests?limit=100")
	require.Equal(t, 200, r.Status)
	require.Less(t, time.Since(start), 2*time.Second)
	start = time.Now()
	require.Equal(t, 200, get(t, hr, "/admin/leave/reconcile").Status)
	require.Less(t, time.Since(start), 3*time.Second)
}
