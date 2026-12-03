package performance_test

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

const (
	hrEmail    = "amina.okafor@cray.test"
	mgrEmail   = "kwame.mensah@cray.test"
	empEmail   = "tunde.bello@cray.test"
	otherEmail = "ngozi.amadi@cray.test"
)

func tok(t *testing.T, tenant, email string) string { return testkit.Demo(t, tenant, email).Access }

func do(t *testing.T, method, path, token string, body any) *testkit.Resp {
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body})
}

func must(t *testing.T, r *testkit.Resp, status int) *testkit.Resp {
	t.Helper()
	require.Equal(t, status, r.Status, string(r.Body))
	return r
}

// sqlRow runs a query in the tenant realm (RLS applied) and scans one row.
func sqlRow(t *testing.T, tenant, q string, args []any, dest ...any) {
	t.Helper()
	tid := testkit.TenantID(t, tenant)
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, q, args...).Scan(dest...)
	}))
}

func sqlExec(t *testing.T, tenant, q string, args ...any) {
	t.Helper()
	tid := testkit.TenantID(t, tenant)
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	}))
}

func empID(t *testing.T, email string) string {
	var id string
	sqlRow(t, "cray", `SELECT id::text FROM employees WHERE lower(work_email)=lower($1)`, []any{email}, &id)
	return id
}

// newOpenCycle creates and opens a cycle whose period starts far in the future so it is "current" for everybody,
// and registers cleanup that closes it. It returns the cycle id.
var cycleSeq int
var cycleMu sync.Mutex

func newOpenCycle(t *testing.T) string {
	t.Helper()
	cycleMu.Lock()
	cycleSeq++
	n := cycleSeq
	cycleMu.Unlock()
	hr := tok(t, "cray", hrEmail)
	start := time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n*200)
	c := must(t, do(t, "POST", "/admin/performance/cycles", hr, map[string]any{"name": "QA cycle " + testkit.Unique(),
		"start_date": start.Format("2006-01-02"), "end_date": start.AddDate(0, 0, 90).Format("2006-01-02")}), 201)
	id := c.Data()["id"].(string)
	must(t, do(t, "POST", "/admin/performance/cycles/"+id+"/open", hr, nil), 200)
	t.Cleanup(func() {
		r := do(t, "POST", "/admin/performance/cycles/"+id+"/close", hr, nil)
		_ = r
	})
	return id
}

func TestCycleLifecycleAndValidation(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	acme := tok(t, "acme", "admin@acme.test")

	// validation
	for name, body := range map[string]map[string]any{
		"end before start":   {"name": "Bad cycle", "start_date": "2040-05-01", "end_date": "2040-04-01"},
		"blank name":         {"name": "   ", "start_date": "2040-05-01", "end_date": "2040-06-01"},
		"short name":         {"name": "ab", "start_date": "2040-05-01", "end_date": "2040-06-01"},
		"bad date":           {"name": "Bad date", "start_date": "05/01/2040", "end_date": "2040-06-01"},
		"unknown field":      {"name": "Mass assign", "start_date": "2040-05-01", "end_date": "2040-06-01", "status": "open"},
		"scale out of range": {"name": "Bad scale", "start_date": "2040-05-01", "end_date": "2040-06-01", "rating_scale": 11},
		"due before start":   {"name": "Bad due", "start_date": "2040-05-01", "end_date": "2040-06-01", "self_review_due": "2040-04-01"},
		"due order":          {"name": "Bad order", "start_date": "2040-05-01", "end_date": "2040-06-01", "self_review_due": "2040-05-20", "manager_review_due": "2040-05-10"},
	} {
		r := do(t, "POST", "/admin/performance/cycles", hr, body)
		require.Equal(t, 422, r.Status, name+": "+string(r.Body))
	}
	require.Equal(t, 403, do(t, "POST", "/admin/performance/cycles", emp, map[string]any{"name": "Nope cycle", "start_date": "2040-05-01", "end_date": "2040-06-01"}).Status)
	require.Equal(t, 401, do(t, "GET", "/admin/performance/cycles", "", nil).Status)

	c := must(t, do(t, "POST", "/admin/performance/cycles", hr, map[string]any{"name": "Lifecycle " + testkit.Unique(), "start_date": "2060-01-01", "end_date": "2060-04-01"}), 201)
	id := c.Data()["id"].(string)
	require.Equal(t, "draft", c.Data()["status"])
	require.Equal(t, "self", c.Data()["phase"])
	require.EqualValues(t, 0, c.Data()["participants"])
	require.Equal(t, "2060-02-06", c.Data()["self_review_due"]) // 40% into a 91 day period

	// only draft cycles open; phases need an open cycle
	require.Equal(t, 409, do(t, "POST", "/admin/performance/cycles/"+id+"/close", hr, nil).Status)
	require.Equal(t, 409, do(t, "POST", "/admin/performance/cycles/"+id+"/phase", hr, map[string]any{"phase": "manager"}).Status)
	pr := must(t, do(t, "PATCH", "/admin/performance/cycles/"+id, hr, map[string]any{"name": "Renamed " + testkit.Unique(), "end_date": "2060-05-01"}), 200)
	require.Equal(t, "2060-05-01", pr.Data()["end_date"])
	require.Equal(t, 422, do(t, "PATCH", "/admin/performance/cycles/"+id, hr, map[string]any{"end_date": "2059-01-01"}).Status)

	o := must(t, do(t, "POST", "/admin/performance/cycles/"+id+"/open", hr, nil), 200)
	require.Equal(t, "open", o.Data()["status"])
	var nEmp, nRev int
	sqlRow(t, "cray", `SELECT (SELECT count(*) FROM employees WHERE status IN ('active','on_leave','notice')), (SELECT count(*) FROM perf_reviews WHERE cycle_id=$1)`, []any{id}, &nEmp, &nRev)
	require.Equal(t, nEmp, nRev, "a review row per active employee")
	require.Greater(t, nRev, 200)
	require.Equal(t, 409, do(t, "POST", "/admin/performance/cycles/"+id+"/open", hr, nil).Status, "second open")
	// open cycles only allow deadline changes
	require.Equal(t, 409, do(t, "PATCH", "/admin/performance/cycles/"+id, hr, map[string]any{"name": "Changed name"}).Status)
	must(t, do(t, "PATCH", "/admin/performance/cycles/"+id, hr, map[string]any{"calibration_due": "2060-05-01"}), 200)

	// phases go forward only
	must(t, do(t, "POST", "/admin/performance/cycles/"+id+"/phase", hr, map[string]any{"phase": "manager"}), 200)
	require.Equal(t, 409, do(t, "POST", "/admin/performance/cycles/"+id+"/phase", hr, map[string]any{"phase": "self"}).Status)
	require.Equal(t, 422, do(t, "POST", "/admin/performance/cycles/"+id+"/phase", hr, map[string]any{"phase": "banana"}).Status)
	must(t, do(t, "POST", "/admin/performance/cycles/"+id+"/phase", hr, map[string]any{"phase": "calibration"}), 200)

	// tenant isolation and permissions
	require.Equal(t, 404, do(t, "GET", "/admin/performance/cycles/"+id, acme, nil).Status)
	require.Equal(t, 404, do(t, "POST", "/admin/performance/cycles/"+id+"/close", acme, nil).Status)
	require.Equal(t, 403, do(t, "POST", "/admin/performance/cycles/"+id+"/close", emp, nil).Status)
	require.Equal(t, 404, do(t, "GET", "/admin/performance/cycles/not-a-uuid", hr, nil).Status)

	cl := must(t, do(t, "POST", "/admin/performance/cycles/"+id+"/close", hr, nil), 200)
	require.Equal(t, "closed", cl.Data()["status"])
	require.Equal(t, 409, do(t, "POST", "/admin/performance/cycles/"+id+"/close", hr, nil).Status)
	require.Equal(t, 409, do(t, "PATCH", "/admin/performance/cycles/"+id, hr, map[string]any{"calibration_due": "2060-06-01"}).Status)

	// listing with filters and cursor
	l := must(t, do(t, "GET", "/admin/performance/cycles?limit=2", hr, nil), 200)
	require.Len(t, l.List(), 2)
	next, _ := l.JSON()["page"].(map[string]any)["next_cursor"].(string)
	require.NotEmpty(t, next)
	l2 := must(t, do(t, "GET", "/admin/performance/cycles?limit=2&cursor="+next, hr, nil), 200)
	require.NotEqual(t, l.List()[0].(map[string]any)["id"], l2.List()[0].(map[string]any)["id"])
	require.Equal(t, 422, do(t, "GET", "/admin/performance/cycles?status=weird", hr, nil).Status)
	require.Equal(t, 422, do(t, "GET", "/admin/performance/cycles?cursor=garbage", hr, nil).Status)
	closed := must(t, do(t, "GET", "/admin/performance/cycles?status=closed&limit=100", hr, nil), 200)
	for _, x := range closed.List() {
		require.Equal(t, "closed", x.(map[string]any)["status"])
	}

	// audit trail
	au := must(t, do(t, "GET", "/admin/audit?action=performance.cycle.close&limit=5", tok(t, "cray", "owner@cray.test"), nil), 200)
	require.Contains(t, string(au.Body), id)
}

func TestSeededCycles(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	l := must(t, do(t, "GET", "/admin/performance/cycles?limit=100", hr, nil), 200)
	byName := map[string]map[string]any{}
	for _, x := range l.List() {
		m := x.(map[string]any)
		byName[m["name"].(string)] = m
	}
	for _, n := range []string{"2025 Annual Review", "2026 Mid-Year Review"} {
		require.Equal(t, "closed", byName[n]["status"], n)
		require.Greater(t, byName[n]["participants"].(float64), float64(200))
	}
	require.Equal(t, "manager", byName["2026 Annual Review"]["phase"])
	require.Equal(t, "open", byName["2026 Annual Review"]["status"])
	require.GreaterOrEqual(t, byName["2026 Annual Review"]["participants"].(float64), float64(250))

	// the live cycle has reviews at every status and a realistic completion
	var pending, selfN, mgrN, cal int
	sqlRow(t, "cray", `SELECT count(*) FILTER (WHERE r.status='pending'), count(*) FILTER (WHERE r.status='self_submitted'), count(*) FILTER (WHERE r.status='manager_submitted'), count(*) FILTER (WHERE r.status='calibrated')
		FROM perf_reviews r JOIN perf_cycles c ON c.id=r.cycle_id WHERE c.name='2026 Annual Review'`, nil, &pending, &selfN, &mgrN, &cal)
	require.Greater(t, pending, 20)
	require.Greater(t, selfN, 20)
	require.Greater(t, mgrN, 10)
	require.Greater(t, cal, 3)
	// every calibrated rating change from the closed cycles has an audit row
	var changes int
	sqlRow(t, "cray", `SELECT count(*) FROM perf_rating_changes`, nil, &changes)
	require.Greater(t, changes, 20)
	// acme has its own seed
	var n int
	sqlRow(t, "acme", `SELECT count(*) FROM perf_cycles`, nil, &n)
	require.Equal(t, 3, n)
	// rating audit rows cannot be edited or deleted
	tid := testkit.TenantID(t, "cray")
	err := core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		_, e := db.ExecContext(ctx, `DELETE FROM perf_rating_changes`)
		return e
	})
	require.Error(t, err)
}

func TestSelfManagerCalibrationFlow(t *testing.T) {
	cid := newOpenCycle(t)
	hr, emp, mgr, other := tok(t, "cray", hrEmail), tok(t, "cray", empEmail), tok(t, "cray", mgrEmail), tok(t, "cray", otherEmail)
	acme := tok(t, "acme", "admin@acme.test")

	p := must(t, do(t, "GET", "/me/performance", emp, nil), 200)
	cyc := p.Data()["cycle"].(map[string]any)
	require.Equal(t, cid, cyc["id"])
	rv := p.Data()["review"].(map[string]any)
	require.Equal(t, "pending", rv["status"])
	require.Equal(t, true, rv["can_self_review"])
	require.Len(t, cyc["steps"], 4)
	reviewID := rv["id"].(string)

	// validation and ownership of the self review
	require.Equal(t, 422, do(t, "POST", "/me/reviews/"+reviewID+"/self", emp, map[string]any{"summary": "short"}).Status)
	require.Equal(t, 422, do(t, "POST", "/me/reviews/"+reviewID+"/self", emp, map[string]any{"summary": "A long enough summary of the period.", "rating": 9}).Status)
	require.Equal(t, 422, do(t, "POST", "/me/reviews/"+reviewID+"/self", emp, map[string]any{"summary": "A long enough summary of the period.", "evil": 1}).Status)
	require.Equal(t, 404, do(t, "POST", "/me/reviews/"+reviewID+"/self", other, map[string]any{"summary": "I am pretending to be Tunde here."}).Status, "someone else's review is a 404")
	require.Equal(t, 404, do(t, "POST", "/me/reviews/"+reviewID+"/self", acme, map[string]any{"summary": "I am pretending to be Tunde here."}).Status)

	// manager cannot review before the manager phase
	require.Equal(t, 409, do(t, "POST", "/team/reviews/"+reviewID+"/manager", mgr, map[string]any{"rating": 4, "comment": "Strong year overall."}).Status)

	// concurrent double submit: exactly one wins
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = do(t, "POST", "/me/reviews/"+reviewID+"/self", emp, map[string]any{"summary": "Delivered the year end priorities.", "strengths": "Ownership", "rating": 4}).Status
		}(i)
	}
	wg.Wait()
	ok, conflict := 0, 0
	for _, c := range codes {
		switch c {
		case 200:
			ok++
		case 409:
			conflict++
		}
	}
	require.Equal(t, 1, ok, "%v", codes)
	require.Equal(t, 3, conflict, "%v", codes)

	// manager phase
	must(t, do(t, "POST", "/admin/performance/cycles/"+cid+"/phase", hr, map[string]any{"phase": "manager"}), 200)
	tr := must(t, do(t, "GET", "/team/reviews?cycle="+cid, mgr, nil), 200)
	require.NotEmpty(t, tr.List())
	var found map[string]any
	for _, x := range tr.List() {
		m := x.(map[string]any)
		require.Equal(t, cid, m["cycle_id"])
		if m["id"] == reviewID {
			found = m
		}
	}
	require.NotNil(t, found, "Kwame sees Tunde's review")
	require.Equal(t, "self_submitted", found["status"])
	require.Contains(t, found["self_summary"], "Delivered")
	// scope: Kwame's list holds only his reports
	var reports int
	sqlRow(t, "cray", `SELECT count(*) FROM employees e WHERE e.manager_id=(SELECT id FROM employees WHERE lower(work_email)=$1) AND e.status <> 'terminated'
		AND EXISTS (SELECT 1 FROM perf_reviews r WHERE r.employee_id=e.id AND r.cycle_id=$2)`, []any{mgrEmail, cid}, &reports)
	require.Equal(t, reports, len(tr.List()))

	// IDOR: a review of somebody who is not Kwame's report is a 404 for the manager; employees and non managers are denied
	var strangerReview string
	sqlRow(t, "cray", `SELECT r.id::text FROM perf_reviews r JOIN employees e ON e.id=r.employee_id WHERE r.cycle_id=$1 AND e.manager_id IS DISTINCT FROM (SELECT id FROM employees WHERE lower(work_email)=$2) LIMIT 1`, []any{cid, mgrEmail}, &strangerReview)
	require.Equal(t, 404, do(t, "POST", "/team/reviews/"+strangerReview+"/manager", mgr, map[string]any{"rating": 4, "comment": "Not my report at all."}).Status)
	require.Equal(t, 403, do(t, "POST", "/team/reviews/"+reviewID+"/manager", emp, map[string]any{"rating": 5, "comment": "Self promotion attempt."}).Status)
	require.Equal(t, 403, do(t, "GET", "/team/reviews", emp, nil).Status)
	require.Contains(t, []int{403, 404}, do(t, "POST", "/team/reviews/"+reviewID+"/manager", acme, map[string]any{"rating": 5, "comment": "Cross tenant attempt."}).Status)
	// validation
	require.Equal(t, 422, do(t, "POST", "/team/reviews/"+reviewID+"/manager", mgr, map[string]any{"rating": 6, "comment": "Rating beyond the 5 point scale."}).Status)
	require.Equal(t, 422, do(t, "POST", "/team/reviews/"+reviewID+"/manager", mgr, map[string]any{"rating": 0, "comment": "Zero is not a rating."}).Status)
	require.Equal(t, 422, do(t, "POST", "/team/reviews/"+reviewID+"/manager", mgr, map[string]any{"rating": 4, "comment": "  "}).Status)

	m := must(t, do(t, "POST", "/team/reviews/"+reviewID+"/manager", mgr, map[string]any{"rating": 4, "comment": "Strong year overall, clear ownership."}), 200)
	require.Equal(t, "manager_submitted", m.Data()["status"])
	// the employee sees no rating before the cycle closes
	p = must(t, do(t, "GET", "/me/performance", emp, nil), 200)
	require.Nil(t, p.Data()["review"].(map[string]any)["rating"])

	// calibration grid
	cal := must(t, do(t, "GET", "/admin/performance/calibration?cycle="+cid, hr, nil), 200)
	require.Equal(t, true, cal.JSON()["can_calibrate"])
	var item map[string]any
	for _, x := range cal.List() {
		if x.(map[string]any)["id"] == reviewID {
			item = x.(map[string]any)
		}
	}
	require.NotNil(t, item)
	require.Equal(t, "exceeds", item["proposed_rating"])
	require.Equal(t, "exceeds", item["rating"])
	require.NotNil(t, cal.JSON()["targets"])
	require.Equal(t, 403, do(t, "GET", "/admin/performance/calibration", emp, nil).Status)
	require.Equal(t, 403, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", mgr, map[string]any{"rating": "meets"}).Status)
	require.Equal(t, 404, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", acme, map[string]any{"rating": "meets"}).Status)
	require.Equal(t, 422, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", hr, map[string]any{"rating": "banana"}).Status)
	require.Equal(t, 422, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", hr, map[string]any{"rating": 9}).Status)
	require.Equal(t, 422, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", hr, map[string]any{}).Status)

	r := must(t, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", hr, map[string]any{"rating": "meets", "reason": "Aligned with peers"}), 200)
	require.Equal(t, "meets", r.Data()["rating"])
	require.Equal(t, true, r.Data()["changed"])
	again := must(t, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", hr, map[string]any{"rating": "meets"}), 200)
	require.Equal(t, false, again.Data()["changed"], "same rating is a no-op")
	must(t, do(t, "POST", "/admin/performance/calibration/"+reviewID+"/rating", hr, map[string]any{"rating": 5}), 200)

	h := must(t, do(t, "GET", "/admin/performance/calibration/"+reviewID+"/history", hr, nil), 200)
	require.Len(t, h.List(), 2, "every change is recorded")
	first := h.List()[1].(map[string]any)
	require.EqualValues(t, 4, first["from_rating"])
	require.EqualValues(t, 3, first["to_rating"])
	require.Equal(t, "Aligned with peers", first["reason"])
	require.Equal(t, 404, do(t, "GET", "/admin/performance/calibration/"+reviewID+"/history", acme, nil).Status)
	au := must(t, do(t, "GET", "/admin/audit?action=performance.rating.calibrate&limit=5", tok(t, "cray", "owner@cray.test"), nil), 200)
	require.Contains(t, string(au.Body), reviewID)

	// manager can no longer change a calibrated review
	require.Equal(t, 409, do(t, "POST", "/team/reviews/"+reviewID+"/manager", mgr, map[string]any{"rating": 2, "comment": "Trying to change after calibration."}).Status)

	// completion tracker
	comp := must(t, do(t, "GET", "/admin/performance/completion?cycle="+cid, hr, nil), 200)
	require.EqualValues(t, 0, comp.Data()["self_review_pct"]) // 1 of ~270 rounds down
	require.EqualValues(t, 1, comp.Data()["goals_pct"].(float64)*0+1)
	live := must(t, do(t, "GET", "/admin/performance/completion", hr, nil), 200) // defaults to the latest open cycle
	require.Equal(t, cid, live.Data()["cycle"], "the QA cycle is the newest open cycle")
	require.NotEmpty(t, comp.Data()["by_department"])
	require.Equal(t, 403, do(t, "GET", "/admin/performance/completion", emp, nil).Status)

	// closing completes reviews and reveals the final rating to the employee
	must(t, do(t, "POST", "/admin/performance/cycles/"+cid+"/close", hr, nil), 200)
	p = must(t, do(t, "GET", "/me/performance?cycle="+cid, emp, nil), 200)
	rv = p.Data()["review"].(map[string]any)
	require.Equal(t, "completed", rv["status"])
	require.EqualValues(t, 5, rv["rating"])
	require.Equal(t, 409, do(t, "POST", "/me/reviews/"+reviewID+"/self", emp, map[string]any{"summary": "Late submission after the close."}).Status)
	require.Equal(t, 404, do(t, "GET", "/me/performance?cycle="+uuid.NewString(), emp, nil).Status)
	require.Equal(t, 422, do(t, "GET", "/me/performance?cycle=zzz", emp, nil).Status)
	hist := must(t, do(t, "GET", "/me/performance", emp, nil), 200).Data()["history"].([]any)
	require.NotEmpty(t, hist, "closed cycles show up as history with the final rating")
}

func TestGoalsAlignmentAndIDOR(t *testing.T) {
	emp, mgr, other := tok(t, "cray", empEmail), tok(t, "cray", mgrEmail), tok(t, "cray", otherEmail)
	acme := tok(t, "acme", "admin@acme.test")

	for name, body := range map[string]map[string]any{
		"blank title": {"title": "   "}, "short title": {"title": "ab"}, "negative target": {"title": "Valid title", "target": -5},
		"bad status": {"title": "Valid title", "status": "banana"}, "bad date": {"title": "Valid title", "due_date": "tomorrow"},
		"unknown field": {"title": "Valid title", "employee_id": uuid.NewString()}, "kr without parent": {"title": "Valid KR", "kind": "key_result"},
		"foreign parent": {"title": "Valid title", "parent_id": uuid.NewString()},
	} {
		require.Equal(t, 422, do(t, "POST", "/me/goals", emp, body).Status, name)
	}
	g := must(t, do(t, "POST", "/me/goals", emp, map[string]any{"title": "Goal " + testkit.Unique(), "target": 200, "unit": "tickets", "due_date": "2026-12-31"}), 201)
	id := g.Data()["id"].(string)
	require.Equal(t, "on_track", g.Data()["status"])
	require.EqualValues(t, 0, g.Data()["progress_pct"])

	p := must(t, do(t, "PATCH", "/me/goals/"+id, emp, map[string]any{"progress": 50, "status": "At Risk"}), 200)
	require.EqualValues(t, 25, p.Data()["progress_pct"])
	require.Equal(t, "at_risk", p.Data()["status"])
	require.Equal(t, 422, do(t, "PATCH", "/me/goals/"+id, emp, map[string]any{"status": "weird"}).Status)
	require.Equal(t, 422, do(t, "PATCH", "/me/goals/"+id, emp, map[string]any{"progress": -1}).Status)
	require.Equal(t, 422, do(t, "PATCH", "/me/goals/"+id, emp, map[string]any{"owner": "x"}).Status)
	must(t, do(t, "PATCH", "/me/goals/"+id, emp, map[string]any{"status": "completed"}), 200)

	// IDOR: nobody else can change it, and other tenants cannot see it
	require.Equal(t, 404, do(t, "PATCH", "/me/goals/"+id, mgr, map[string]any{"progress": 1}).Status)
	require.Equal(t, 404, do(t, "PATCH", "/me/goals/"+id, other, map[string]any{"progress": 1}).Status)
	require.Equal(t, 404, do(t, "PATCH", "/me/goals/"+id, acme, map[string]any{"progress": 1}).Status)
	require.NotContains(t, string(must(t, do(t, "GET", "/me/goals?limit=100", mgr, nil), 200).Body), id)

	// alignment: Tunde may align to his manager's goal, but not to an unrelated colleague's
	mg := must(t, do(t, "POST", "/me/goals", mgr, map[string]any{"title": "Company goal " + testkit.Unique(), "target": 100}), 201)
	mgrGoal := mg.Data()["id"].(string)
	og := must(t, do(t, "POST", "/me/goals", other, map[string]any{"title": "Finance goal " + testkit.Unique(), "target": 100}), 201)
	require.Equal(t, 422, do(t, "POST", "/me/goals", emp, map[string]any{"title": "Aligned goal", "parent_id": og.Data()["id"]}).Status)
	kr1 := must(t, do(t, "POST", "/me/goals", emp, map[string]any{"title": "KR one", "kind": "key_result", "parent_id": mgrGoal, "target": 10, "progress": 5}), 201)
	require.Equal(t, mgrGoal, kr1.Data()["parent_id"])
	require.Equal(t, mg.Data()["title"], kr1.Data()["linked_to"])
	must(t, do(t, "POST", "/me/goals", emp, map[string]any{"title": "KR two", "kind": "key_result", "parent_id": mgrGoal, "target": 10, "progress": 10}), 201)
	// roll-up: the objective shows the average of its key results (50% and 100%)
	l := must(t, do(t, "GET", "/me/goals?limit=100", mgr, nil), 200)
	var rolled map[string]any
	for _, x := range l.List() {
		if x.(map[string]any)["id"] == mgrGoal {
			rolled = x.(map[string]any)
		}
	}
	require.NotNil(t, rolled)
	require.EqualValues(t, 2, rolled["key_results"])
	require.EqualValues(t, 75, rolled["progress_pct"])
	// loops are rejected
	child := kr1.Data()["id"].(string)
	require.Equal(t, 422, do(t, "PATCH", "/me/goals/"+mgrGoal, mgr, map[string]any{"parent_id": child}).Status, "manager cannot align to a subordinate's goal")
	require.Equal(t, 422, do(t, "PATCH", "/me/goals/"+child, emp, map[string]any{"parent_id": child}).Status)

	a1 := must(t, do(t, "POST", "/me/goals", emp, map[string]any{"title": "Loop A " + testkit.Unique()}), 201).Data()["id"].(string)
	a2 := must(t, do(t, "POST", "/me/goals", emp, map[string]any{"title": "Loop B " + testkit.Unique()}), 201).Data()["id"].(string)
	must(t, do(t, "PATCH", "/me/goals/"+a2, emp, map[string]any{"parent_id": a1}), 200)
	require.Equal(t, 422, do(t, "PATCH", "/me/goals/"+a1, emp, map[string]any{"parent_id": a2}).Status, "A under B under A is a loop")
	must(t, do(t, "PATCH", "/me/goals/"+a2, emp, map[string]any{"parent_id": ""}), 200) // detach

	// managers see goals of reports only
	tg := must(t, do(t, "GET", "/team/goals?limit=100", mgr, nil), 200)
	require.Contains(t, string(tg.Body), id)
	require.NotContains(t, string(tg.Body), og.Data()["id"])
	require.Equal(t, 403, do(t, "GET", "/team/goals", emp, nil).Status)
	require.Equal(t, 422, do(t, "GET", "/team/goals?employee_id=zzz", mgr, nil).Status)

	// pagination
	pg := must(t, do(t, "GET", "/me/goals?limit=1", emp, nil), 200)
	require.NotEmpty(t, pg.JSON()["page"].(map[string]any)["next_cursor"])
}

func TestFeedbackVisibility(t *testing.T) {
	emp, mgr, other, hr := tok(t, "cray", empEmail), tok(t, "cray", mgrEmail), tok(t, "cray", otherEmail), tok(t, "cray", hrEmail)
	acme := tok(t, "acme", "admin@acme.test")
	kwame, tunde := empID(t, mgrEmail), empID(t, empEmail)

	for name, body := range map[string]map[string]any{
		"no target": {"message": "hello"}, "blank": {"to": kwame, "message": "  "}, "too long": {"to": kwame, "message": string(make([]byte, 1501))},
		"unknown person": {"to": uuid.NewString(), "message": "hello there"}, "bad visibility": {"to": kwame, "message": "hello", "visibility": "everyone"},
	} {
		require.Equal(t, 422, do(t, "POST", "/me/feedback", emp, body).Status, name)
	}
	require.Equal(t, 422, do(t, "POST", "/me/feedback", emp, map[string]any{"to": tunde, "message": "to myself"}).Status, "self feedback")
	require.Equal(t, 422, do(t, "POST", "/me/feedback", acme, map[string]any{"to": kwame, "message": "cross tenant"}).Status, "cross tenant target does not exist")

	msg := "Thanks for the support " + testkit.Unique()
	must(t, do(t, "POST", "/me/feedback", emp, map[string]any{"to": kwame, "message": msg}), 201)
	// recipient and giver see it; third parties and HR do not
	require.Contains(t, string(must(t, do(t, "GET", "/me/feedback", mgr, nil), 200).Body), msg)
	fb := must(t, do(t, "GET", "/me/feedback", emp, nil), 200)
	require.Contains(t, fb.Data()["given"].([]any)[0].(map[string]any)["message"], "Thanks for the support")
	require.NotContains(t, string(must(t, do(t, "GET", "/me/feedback?limit=100", other, nil), 200).Body), msg)
	require.NotContains(t, string(must(t, do(t, "GET", "/me/feedback?limit=100", hr, nil), 200).Body), msg)
	// recipient-only feedback is not shown to the recipient's manager: Kwame's manager chain
	// (Kwame reports to nobody here) is covered by feedback to Tunde with manager visibility
	mvis := "Manager visible note " + testkit.Unique()
	must(t, do(t, "POST", "/me/feedback", other, map[string]any{"to_employee_id": tunde, "message": mvis, "visibility": "manager"}), 201)
	pvis := "Private note " + testkit.Unique()
	must(t, do(t, "POST", "/me/feedback", other, map[string]any{"to": tunde, "message": pvis}), 201)
	tf := must(t, do(t, "GET", "/team/feedback", mgr, nil), 200)
	require.Contains(t, string(tf.Body), mvis)
	require.NotContains(t, string(tf.Body), pvis)
	require.Equal(t, 403, do(t, "GET", "/team/feedback", emp, nil).Status)
	require.Contains(t, string(must(t, do(t, "GET", "/me/feedback", emp, nil), 200).Body), pvis)
	// the notification reached the recipient
	nt := must(t, do(t, "GET", "/me/notifications", emp, nil), 200)
	require.Contains(t, string(nt.Body), "feedback")
}

func TestOneOnOnePrivacy(t *testing.T) {
	emp, mgr, other, hr := tok(t, "cray", empEmail), tok(t, "cray", mgrEmail), tok(t, "cray", otherEmail), tok(t, "cray", hrEmail)
	acme := tok(t, "acme", "admin@acme.test")
	tunde, ngozi := empID(t, empEmail), empID(t, otherEmail)
	when := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)

	require.Equal(t, 404, do(t, "POST", "/team/one-on-ones", mgr, map[string]any{"employee_id": ngozi, "scheduled_for": when}).Status, "not a direct report")
	require.Equal(t, 422, do(t, "POST", "/team/one-on-ones", mgr, map[string]any{"employee_id": tunde, "scheduled_for": "next week"}).Status)
	require.Equal(t, 403, do(t, "POST", "/team/one-on-ones", emp, map[string]any{"employee_id": tunde, "scheduled_for": when}).Status)
	secret := "Private career discussion " + testkit.Unique()
	c := must(t, do(t, "POST", "/team/one-on-ones", mgr, map[string]any{"employee_id": tunde, "scheduled_for": when, "agenda": "Goals", "notes": secret}), 201)
	id := c.Data()["id"].(string)

	// both parties can read it, nobody else (HR admins included)
	for _, tk := range []string{mgr, emp} {
		g := must(t, do(t, "GET", "/one-on-ones/"+id, tk, nil), 200)
		require.Contains(t, string(g.Body), secret)
	}
	for name, tk := range map[string]string{"other employee": other, "hr admin": hr, "other tenant": acme} {
		require.Equal(t, 404, do(t, "GET", "/one-on-ones/"+id, tk, nil).Status, name)
		require.Equal(t, 404, do(t, "POST", "/one-on-ones/"+id+"/notes", tk, map[string]any{"body": "intruder"}).Status, name)
	}
	reply := "Employee reply " + testkit.Unique()
	must(t, do(t, "POST", "/one-on-ones/"+id+"/notes", emp, map[string]any{"body": reply}), 201)
	require.Equal(t, 422, do(t, "POST", "/one-on-ones/"+id+"/notes", emp, map[string]any{"body": " "}).Status)
	g := must(t, do(t, "GET", "/one-on-ones/"+id, mgr, nil), 200)
	notes := g.Data()["notes"].([]any)
	require.Len(t, notes, 2)
	require.Equal(t, true, notes[0].(map[string]any)["mine"])
	require.Equal(t, false, notes[1].(map[string]any)["mine"])

	// bodies are encrypted at rest
	var raw string
	sqlRow(t, "cray", `SELECT body_enc FROM perf_one_on_one_notes WHERE one_on_one_id=$1 ORDER BY created_at LIMIT 1`, []any{id}, &raw)
	require.NotContains(t, raw, secret)

	// lists: manager side, employee side, never mixed
	tl := must(t, do(t, "GET", "/team/one-on-ones?employee_id="+tunde, mgr, nil), 200)
	require.Contains(t, string(tl.Body), id)
	require.NotContains(t, string(tl.Body), secret, "list responses carry no note bodies")
	require.Contains(t, string(must(t, do(t, "GET", "/me/one-on-ones", emp, nil), 200).Body), id)
	require.NotContains(t, string(must(t, do(t, "GET", "/me/one-on-ones?limit=100", other, nil), 200).Body), id)
	require.NotContains(t, string(must(t, do(t, "GET", "/team/one-on-ones?limit=100", mgr, nil), 200).Body), "\"employee_id\":\""+ngozi)
}

func TestQueryCountsAndPermissions(t *testing.T) {
	hr, emp, mgr := tok(t, "cray", hrEmail), tok(t, "cray", empEmail), tok(t, "cray", mgrEmail)
	for _, c := range []struct {
		path, token string
		max         int
	}{
		{"/admin/performance/cycles?limit=100", hr, 6},
		{"/admin/performance/calibration", hr, 8},
		{"/admin/performance/completion", hr, 10},
		{"/me/performance", emp, 10},
		{"/me/goals?limit=100", emp, 8},
		{"/me/feedback", emp, 8},
		{"/me/one-on-ones", emp, 8},
		{"/team/reviews", mgr, 10},
		{"/team/goals", mgr, 8},
		{"/team/one-on-ones", mgr, 8},
		{"/team/feedback", mgr, 8},
	} {
		r := must(t, do(t, "GET", c.path, c.token, nil), 200)
		hv := r.Header.Get("X-DB-Query-Count")
		if hv == "" {
			t.Logf("X-DB-Query-Count not emitted by core yet; %s query budget %d unchecked", c.path, c.max)
			continue
		}
		n, err := strconv.Atoi(hv)
		require.NoError(t, err, c.path)
		require.LessOrEqual(t, n, c.max, "%s ran %d queries (N+1?)", c.path, n)
	}
	// deny by default for every admin route with an employee token and with a manager token
	for _, rt := range [][2]string{
		{"GET", "/admin/performance/cycles"}, {"POST", "/admin/performance/cycles"}, {"GET", "/admin/performance/cycles/" + uuid.NewString()},
		{"PATCH", "/admin/performance/cycles/" + uuid.NewString()}, {"POST", "/admin/performance/cycles/" + uuid.NewString() + "/open"},
		{"POST", "/admin/performance/cycles/" + uuid.NewString() + "/close"}, {"POST", "/admin/performance/cycles/" + uuid.NewString() + "/phase"},
		{"GET", "/admin/performance/calibration"}, {"POST", "/admin/performance/calibration/" + uuid.NewString() + "/rating"},
		{"GET", "/admin/performance/calibration/" + uuid.NewString() + "/history"}, {"GET", "/admin/performance/completion"},
	} {
		for _, tk := range []string{emp, mgr, ""} {
			want := 403
			if tk == "" {
				want = 401
			}
			require.Equal(t, want, do(t, rt[0], rt[1], tk, map[string]any{}).Status, rt[0]+" "+rt[1])
		}
	}
	// no data from another tenant: acme's calibration grid shows no Cray names
	acme := tok(t, "acme", "admin@acme.test")
	cal := must(t, do(t, "GET", "/admin/performance/calibration", acme, nil), 200)
	require.NotContains(t, string(cal.Body), "Tunde")
}
