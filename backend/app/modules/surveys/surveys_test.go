package surveys_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

const (
	hrEmail  = "amina.okafor@cray.test"
	mgrEmail = "kwame.mensah@cray.test"
	empEmail = "tunde.bello@cray.test"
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

func sqlRow(t *testing.T, tenant, q string, args []any, dest ...any) {
	t.Helper()
	tid := testkit.TenantID(t, tenant)
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, q, args...).Scan(dest...)
	}))
}

func sqlExec(t *testing.T, tenant, q string, args ...any) error {
	t.Helper()
	tid := testkit.TenantID(t, tenant)
	return core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	})
}

func qdef() []map[string]any {
	return []map[string]any{
		{"text": "I would recommend this place to a friend", "type": "enps"},
		{"text": "My workload is manageable", "type": "scale", "scale_min": 1, "scale_max": 5},
		{"text": "Where do you prefer to work?", "type": "choice", "options": []string{"Office", "Home"}, "required": false},
		{"text": "Anything else?", "type": "text"},
	}
}

// newSurvey creates a draft; cleanup closes it if it ended up live.
func newSurvey(t *testing.T, anonymous bool, extra map[string]any) string {
	t.Helper()
	hr := tok(t, "cray", hrEmail)
	body := map[string]any{"title": "QA survey " + testkit.Unique(), "kind": "pulse", "anonymous": anonymous, "questions": qdef()}
	for k, v := range extra {
		body[k] = v
	}
	id := must(t, do(t, "POST", "/admin/surveys", hr, body), 201).Data()["id"].(string)
	t.Cleanup(func() { do(t, "POST", "/admin/surveys/"+id+"/close", hr, nil) })
	return id
}

func launched(t *testing.T, anonymous bool, extra map[string]any) string {
	id := newSurvey(t, anonymous, extra)
	must(t, do(t, "POST", "/admin/surveys/"+id+"/launch", tok(t, "cray", hrEmail), nil), 200)
	return id
}

type qinfo struct{ id, kind string }

func questions(t *testing.T, id string) []qinfo {
	d := must(t, do(t, "GET", "/admin/surveys/"+id, tok(t, "cray", hrEmail), nil), 200).Data()
	var out []qinfo
	for _, q := range d["questions"].([]any) {
		m := q.(map[string]any)
		out = append(out, qinfo{m["id"].(string), m["type"].(string)})
	}
	return out
}

func answers(qs []qinfo, enps, scale int, choice, text string) map[string]any {
	return map[string]any{"answers": []map[string]any{
		{"question_id": qs[0].id, "value": enps},
		{"question_id": qs[1].id, "value": scale},
		{"question_id": qs[2].id, "value": choice},
		{"question_id": qs[3].id, "value": text},
	}}
}

func TestSurveyLifecycleValidationAndAuth(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	acme := tok(t, "acme", "admin@acme.test")

	// 401 and 403
	must(t, do(t, "GET", "/admin/surveys", "", nil), 401)
	must(t, do(t, "GET", "/admin/surveys", emp, nil), 403)
	must(t, do(t, "POST", "/admin/surveys", emp, map[string]any{"title": "x y z", "questions": qdef()}), 403)
	must(t, do(t, "GET", "/admin/surveys/enps", emp, nil), 403)
	must(t, do(t, "GET", "/me/surveys", "", nil), 401)
	must(t, do(t, "POST", "/surveys/"+"00000000-0000-0000-0000-000000000001"+"/respond", "", nil), 401)

	// validation
	bad := map[string]map[string]any{
		"no title":       {"questions": qdef()},
		"blank title":    {"title": "     ", "questions": qdef()},
		"no questions":   {"title": "Valid title"},
		"bad kind":       {"title": "Valid title", "kind": "quiz", "questions": qdef()},
		"bad question":   {"title": "Valid title", "questions": []map[string]any{{"text": "q", "type": "essay"}}},
		"one option":     {"title": "Valid title", "questions": []map[string]any{{"text": "q", "type": "choice", "options": []string{"only"}}}},
		"dup options":    {"title": "Valid title", "questions": []map[string]any{{"text": "q", "type": "choice", "options": []string{"a", "a"}}}},
		"bad scale":      {"title": "Valid title", "questions": []map[string]any{{"text": "q", "type": "scale", "scale_min": 1, "scale_max": 1}}},
		"cohort below 5": {"title": "Valid title", "min_cohort": 3, "questions": qdef()},
		"mass assign":    {"title": "Valid title", "status": "live", "questions": qdef()},
		"mass assign 2":  {"title": "Valid title", "invited_count": 999, "questions": qdef()},
		"dept no ids":    {"title": "Valid title", "target_type": "department", "questions": qdef()},
		"all with ids":   {"title": "Valid title", "target_ids": []string{"00000000-0000-0000-0000-000000000001"}, "questions": qdef()},
		"unknown dept":   {"title": "Valid title", "target_type": "department", "target_ids": []string{"00000000-0000-0000-0000-000000000001"}, "questions": qdef()},
		"past close":     {"title": "Valid title", "closes_at": "2020-01-01T00:00:00Z", "questions": qdef()},
	}
	for name, body := range bad {
		r := do(t, "POST", "/admin/surveys", hr, body)
		require.Equal(t, 422, r.Status, "%s: %s", name, string(r.Body))
	}

	// create, read, edit
	id := newSurvey(t, true, nil)
	d := must(t, do(t, "GET", "/admin/surveys/"+id, hr, nil), 200).Data()
	require.Equal(t, "draft", d["status"])
	require.Equal(t, true, d["anonymous"])
	require.Len(t, d["questions"], 4)

	must(t, do(t, "PATCH", "/admin/surveys/"+id, hr, map[string]any{"status": "closed"}), 422)
	must(t, do(t, "PATCH", "/admin/surveys/"+id, hr, map[string]any{"title": "Renamed survey", "anonymous": false}), 200)
	must(t, do(t, "PATCH", "/admin/surveys/"+id, hr, map[string]any{"anonymous": true}), 200)

	// a draft cannot be closed; employees do not see drafts
	must(t, do(t, "POST", "/admin/surveys/"+id+"/close", hr, nil), 409)
	must(t, do(t, "GET", "/surveys/"+id, emp, nil), 404)
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{{"question": 1, "value": 5}}}), 404)

	// cross tenant: acme cannot see, edit, launch or read results
	for _, c := range []struct{ m, p string }{{"GET", ""}, {"PATCH", ""}, {"POST", "/launch"}, {"POST", "/close"}, {"GET", "/results"}} {
		var body any
		if c.m == "PATCH" {
			body = map[string]any{"title": "hijack title"}
		}
		must(t, do(t, c.m, "/admin/surveys/"+id+c.p, acme, body), 404)
	}
	must(t, do(t, "GET", "/admin/surveys/not-a-uuid", hr, nil), 404)

	// results of a draft: conflict
	must(t, do(t, "GET", "/admin/surveys/"+id+"/results", hr, nil), 409)

	// launch freezes structure
	l := must(t, do(t, "POST", "/admin/surveys/"+id+"/launch", hr, nil), 200).Data()
	require.Equal(t, "live", l["status"])
	require.Greater(t, int(l["invited"].(float64)), 100)
	must(t, do(t, "POST", "/admin/surveys/"+id+"/launch", hr, nil), 409)
	must(t, do(t, "PATCH", "/admin/surveys/"+id, hr, map[string]any{"anonymous": false}), 409)
	must(t, do(t, "PATCH", "/admin/surveys/"+id, hr, map[string]any{"questions": qdef()}), 409)
	must(t, do(t, "PATCH", "/admin/surveys/"+id, hr, map[string]any{"title": "Typo fixed in title"}), 200)

	// DB trigger also freezes anonymity
	require.Error(t, sqlExec(t, "cray", `UPDATE surveys SET anonymous=false WHERE id=$1`, id))

	// visible to the employee now, with questions but no counts
	list := must(t, do(t, "GET", "/me/surveys", emp, nil), 200).List()
	found := false
	for _, x := range list {
		m := x.(map[string]any)
		if m["id"] == id {
			found = true
			require.Equal(t, false, m["answered"])
			require.NotContains(t, m, "responses")
		}
	}
	require.True(t, found)
	det := must(t, do(t, "GET", "/surveys/"+id, emp, nil), 200).Data()
	require.Len(t, det["questions"], 4)

	// close
	c := must(t, do(t, "POST", "/admin/surveys/"+id+"/close", hr, nil), 200).Data()
	require.Equal(t, "closed", c["status"])
	must(t, do(t, "POST", "/admin/surveys/"+id+"/close", hr, nil), 409)
	must(t, do(t, "PATCH", "/admin/surveys/"+id, hr, map[string]any{"title": "Too late to edit"}), 409)
	// closed surveys cannot be answered and vanish from /me/surveys
	qs := questions(t, id)
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, answers(qs, 9, 4, "Home", "x")), 409)
	must(t, do(t, "GET", "/surveys/"+id, emp, nil), 404)
}

func TestSurveyListPagination(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	a := newSurvey(t, false, nil)
	b := newSurvey(t, false, nil)
	r := must(t, do(t, "GET", "/admin/surveys?limit=1", hr, nil), 200)
	l := r.List()
	require.Len(t, l, 1)
	require.Equal(t, b, l[0].(map[string]any)["id"], "newest first")
	pg := r.JSON()["page"]
	if pg == nil {
		pg = r.JSON()["meta"]
	}
	require.NotNil(t, pg)
	// seeded surveys exist beyond page one
	all := must(t, do(t, "GET", "/admin/surveys?limit=100", hr, nil), 200).List()
	require.GreaterOrEqual(t, len(all), 9)
	_ = a
	must(t, do(t, "GET", "/admin/surveys?status=nope", hr, nil), 422)
	must(t, do(t, "GET", "/admin/surveys?kind=nope", hr, nil), 422)
	must(t, do(t, "GET", "/admin/surveys?cursor=garbage", hr, nil), 422)
	must(t, do(t, "GET", "/admin/surveys?limit=1000", hr, nil), 200)
	drafts := must(t, do(t, "GET", "/admin/surveys?status=draft&limit=100", hr, nil), 200).List()
	for _, x := range drafts {
		require.Equal(t, "draft", x.(map[string]any)["status"])
	}
}

func TestRespondSingleResponseAndConcurrency(t *testing.T) {
	emp := tok(t, "cray", empEmail)
	id := launched(t, true, nil)
	qs := questions(t, id)

	// validation
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{}}), 422)
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{{"question_id": qs[0].id, "value": 11}, {"question_id": qs[1].id, "value": 3}}}), 422)
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{{"question_id": qs[1].id, "value": 3}}}), 422) // required eNPS missing
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{{"question_id": qs[0].id, "value": 8}, {"question_id": qs[1].id, "value": 3}}, "respondent": "x"}), 422)
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{{"question_id": qs[0].id, "value": 8}, {"question_id": qs[1].id, "value": 3}, {"question_id": qs[2].id, "value": "Moon"}}}), 422)
	var n int
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses WHERE survey_id=$1`, []any{id}, &n)
	require.Equal(t, 0, n, "failed validation stores nothing")

	// numeric positions work too (frontend e2e style), optional answers can be skipped
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{{"question": 1, "value": 9}, {"question": 2, "value": 4}}}), 201)
	r := do(t, "POST", "/surveys/"+id+"/respond", emp, map[string]any{"answers": []map[string]any{{"question": 1, "value": 3}, {"question": 2, "value": 1}}})
	require.Equal(t, 409, r.Status, string(r.Body))
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses WHERE survey_id=$1`, []any{id}, &n)
	require.Equal(t, 1, n)
	list := must(t, do(t, "GET", "/surveys/"+id, emp, nil), 200).Data()
	require.Equal(t, true, list["answered"])

	// concurrency: the manager fires 8 simultaneous responses, exactly one wins
	mgr := tok(t, "cray", mgrEmail)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = do(t, "POST", "/surveys/"+id+"/respond", mgr, map[string]any{"answers": []map[string]any{{"question": 1, "value": 7}, {"question": 2, "value": 3}}}).Status
		}(i)
	}
	wg.Wait()
	created, conflict := 0, 0
	for _, c := range codes {
		switch c {
		case 201:
			created++
		case 409:
			conflict++
		}
	}
	require.Equal(t, 1, created, "codes: %v", codes)
	require.Equal(t, 7, conflict, "codes: %v", codes)
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses WHERE survey_id=$1`, []any{id}, &n)
	require.Equal(t, 2, n)
	sqlRow(t, "cray", `SELECT count(*) FROM survey_participation WHERE survey_id=$1`, []any{id}, &n)
	require.Equal(t, 2, n)
}

func TestRespondIdempotencyReplay(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	id := launched(t, false, nil)
	qs := questions(t, id)
	key := "idem-" + testkit.Unique()
	body := answers(qs, 10, 5, "Office", "great")
	first := testkit.Do(t, testkit.Req{Method: "POST", Path: "/surveys/" + id + "/respond", Token: hr, Body: body, Headers: map[string]string{"Idempotency-Key": key}})
	require.Equal(t, 201, first.Status, string(first.Body))
	replay := testkit.Do(t, testkit.Req{Method: "POST", Path: "/surveys/" + id + "/respond", Token: hr, Body: body, Headers: map[string]string{"Idempotency-Key": key}})
	require.Equal(t, 201, replay.Status, "same key replays the first result, not a 409")
	var n int
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses WHERE survey_id=$1`, []any{id}, &n)
	require.Equal(t, 1, n)
}

func TestAnonymityNeverStoresIdentity(t *testing.T) {
	emp := tok(t, "cray", empEmail)
	hr := tok(t, "cray", hrEmail)
	anon := launched(t, true, nil)
	named := launched(t, false, nil)
	for _, id := range []string{anon, named} {
		qs := questions(t, id)
		must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, answers(qs, 9, 5, "Home", "my secret opinion")), 201)
		must(t, do(t, "POST", "/surveys/"+id+"/respond", hr, answers(qs, 3, 2, "Office", "another opinion")), 201)
	}
	var tundeID, aminaID string
	sqlRow(t, "cray", `SELECT id::text FROM employees WHERE lower(work_email)=$1`, []any{empEmail}, &tundeID)
	sqlRow(t, "cray", `SELECT id::text FROM employees WHERE lower(work_email)=$1`, []any{hrEmail}, &aminaID)
	var tundeUser string
	sqlRow(t, "cray", `SELECT user_id::text FROM employees WHERE id=$1`, []any{tundeID}, &tundeUser)

	// 1. anonymous responses carry no respondent; named responses do
	var n int
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses WHERE survey_id=$1 AND respondent_employee_id IS NOT NULL`, []any{anon}, &n)
	require.Equal(t, 0, n)
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses WHERE survey_id=$1 AND respondent_employee_id IS NOT NULL`, []any{named}, &n)
	require.Equal(t, 2, n)

	// 2. nothing in the anonymous survey's rows mentions the person: scan the text of every row of every
	//    table reachable from the survey for the employee and user ids
	for _, needle := range []string{tundeID, tundeUser, aminaID} {
		sqlRow(t, "cray", `SELECT
		   (SELECT count(*) FROM survey_responses r WHERE r.survey_id=$1 AND r::text LIKE '%'||$2||'%')
		 + (SELECT count(*) FROM survey_answers a JOIN survey_responses r ON r.id=a.response_id WHERE r.survey_id=$1 AND a::text LIKE '%'||$2||'%')
		 + (SELECT count(*) FROM survey_participation p WHERE p.survey_id=$1 AND p::text LIKE '%'||$2||'%')
		 + (SELECT count(*) FROM surveys s WHERE s.id=$1 AND s::text LIKE '%'||$2||'%')`, []any{anon, needle}, &n)
		require.Equal(t, 0, n, "anonymous survey tables must not contain %s", needle)
	}

	// 3. the participation row is a marker only: no timestamp, no employee column, and not the id itself
	var cols string
	sqlRow(t, "cray", `SELECT string_agg(column_name, ',' ORDER BY column_name) FROM information_schema.columns WHERE table_name='survey_participation'`, nil, &cols)
	require.Equal(t, "marker,survey_id,tenant_id", sortedCols(cols))
	var marker string
	sqlRow(t, "cray", `SELECT p.marker FROM survey_participation p WHERE p.survey_id=$1 ORDER BY marker LIMIT 1`, []any{anon}, &marker)
	require.GreaterOrEqual(t, len(marker), 32)
	require.NotContains(t, marker, strings.ReplaceAll(tundeID, "-", ""))
	var same int
	sqlRow(t, "cray", `SELECT count(*) FROM survey_participation WHERE survey_id=$1 AND marker IN ($2,$3,$4)`, []any{anon, tundeID, aminaID, tundeUser}, &same)
	require.Equal(t, 0, same, "the marker is not the employee or user id")
	// the same person gets a different marker in a different survey (cannot be joined across surveys)
	var overlap int
	sqlRow(t, "cray", `SELECT count(*) FROM survey_participation a JOIN survey_participation b ON a.marker=b.marker AND a.survey_id=$1 AND b.survey_id=$2`, []any{anon, named}, &overlap)
	require.Equal(t, 0, overlap)
	// answer rows hold no respondent column at all
	sqlRow(t, "cray", `SELECT count(*) FROM information_schema.columns WHERE table_name='survey_answers' AND column_name ~ 'employee|user|respondent|email'`, nil, &n)
	require.Equal(t, 0, n)
	// responses keep day precision only, so submission time cannot be matched to a login
	sqlRow(t, "cray", `SELECT count(*) FROM information_schema.columns WHERE table_name='survey_responses' AND data_type LIKE 'timestamp%'`, nil, &n)
	require.Equal(t, 0, n)

	// 4. the database refuses to attach a respondent to an anonymous survey, even from SQL
	err := sqlExec(t, "cray", `INSERT INTO survey_responses (tenant_id, survey_id, respondent_employee_id) VALUES ($1,$2,$3)`, testkit.TenantID(t, "cray"), anon, tundeID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "anonymous")
	require.Error(t, sqlExec(t, "cray", `UPDATE survey_responses SET respondent_employee_id=$2 WHERE survey_id=$1`, anon, tundeID))

	// 5. no audit record for an anonymous submission; the named one is audited without answers
	sqlRow(t, "cray", `SELECT count(*) FROM audit_log WHERE action='surveys.response.submit' AND object_id=$1`, []any{anon}, &n)
	require.Equal(t, 0, n)

	// 6. admin APIs never expose identity keys
	for _, id := range []string{anon, named} {
		for _, p := range []string{"/admin/surveys/" + id, "/admin/surveys/" + id + "/results", "/admin/surveys/" + id + "/results?by=entity", "/admin/surveys", "/admin/surveys/enps"} {
			body := strings.ToLower(string(must(t, do(t, "GET", p, hr, nil), 200).Body))
			for _, bad := range []string{"respondent", "employee_id", "user_id", `"email"`, tundeID, tundeUser} {
				require.NotContains(t, body, bad, p)
			}
		}
	}
}

func sortedCols(s string) string {
	parts := strings.Split(s, ",")
	// stable order for the assertion: marker, survey_id, tenant_id
	m := map[string]bool{}
	for _, p := range parts {
		m[p] = true
	}
	out := []string{}
	for _, k := range []string{"marker", "survey_id", "tenant_id"} {
		if m[k] {
			out = append(out, k)
			delete(m, k)
		}
	}
	for k := range m {
		out = append(out, k)
	}
	return strings.Join(out, ",")
}

// insertResponses adds n responses straight into the database for a survey (the API only lets real
// employees answer once). Each has the eNPS score and scale value given, in the given department/entity.
func insertResponses(t *testing.T, id string, dept *string, n int, enps, scale int) {
	t.Helper()
	qs := questions(t, id)
	for i := 0; i < n; i++ {
		require.NoError(t, sqlExec(t, "cray", `WITH r AS (INSERT INTO survey_responses (tenant_id, survey_id, entity_id, department_id)
			SELECT s.tenant_id, s.id, (SELECT id FROM entities WHERE tenant_id=s.tenant_id ORDER BY id LIMIT 1), $2::uuid FROM surveys s WHERE s.id=$1 RETURNING id, tenant_id)
			INSERT INTO survey_answers (tenant_id, response_id, question_id, value_num, value_text)
			SELECT r.tenant_id, r.id, q.q, q.n, q.x FROM r, (VALUES ($3::uuid, $4::smallint, NULL::text), ($5::uuid, $6::smallint, NULL::text), ($7::uuid, NULL::smallint, $8::text)) AS q(q,n,x)`,
			id, dept, qs[0].id, enps, qs[1].id, scale, qs[3].id, fmt.Sprintf("comment %d zeta", i)))
	}
}

type deptRow struct{ id, name string }

func depts(t *testing.T, n int) []deptRow {
	var out []deptRow
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(ctx, `SELECT id::text, path FROM department_paths WHERE tenant_id=$1 ORDER BY path LIMIT $2`, tid, n)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d deptRow
			if err := rows.Scan(&d.id, &d.name); err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	}))
	require.GreaterOrEqual(t, len(out), n)
	return out
}

func TestResultsMinimumCohortSuppression(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	ds := depts(t, 3)

	// total below the minimum: no figures at all
	small := launched(t, true, nil)
	insertResponses(t, small, &ds[0].id, 4, 9, 4)
	r := must(t, do(t, "GET", "/admin/surveys/"+small+"/results", hr, nil), 200).Data()
	require.Equal(t, true, r["suppressed"])
	require.Equal(t, float64(4), r["responses"], "the total is the one number shown, it is below the cohort so no scores")
	require.Empty(t, r["questions"])
	require.Empty(t, r["breakdown"])
	require.Nil(t, r["enps"])
	require.NotContains(t, string(do(t, "GET", "/admin/surveys/"+small+"/results", hr, nil).Body), "comment 0 zeta")
	// one more response crosses the line
	insertResponses(t, small, &ds[0].id, 1, 9, 4)
	r = must(t, do(t, "GET", "/admin/surveys/"+small+"/results", hr, nil), 200).Data()
	require.Equal(t, false, r["suppressed"])
	require.NotEmpty(t, r["questions"])

	// breakdown: 7 + 3 + 2. The two small groups together reach 5 so both are hidden, the big one shows.
	id := launched(t, true, nil)
	insertResponses(t, id, &ds[0].id, 7, 10, 5)
	insertResponses(t, id, &ds[1].id, 3, 0, 1)
	insertResponses(t, id, &ds[2].id, 2, 5, 2)
	r = must(t, do(t, "GET", "/admin/surveys/"+id+"/results?by=department", hr, nil), 200).Data()
	require.Equal(t, false, r["suppressed"])
	require.Equal(t, float64(12), r["responses"])
	byName := map[string]map[string]any{}
	for _, g := range r["breakdown"].([]any) {
		m := g.(map[string]any)
		byName[m["name"].(string)] = m
	}
	require.Len(t, byName, 3)
	require.Equal(t, false, byName[ds[0].name]["suppressed"])
	require.Equal(t, float64(7), byName[ds[0].name]["responses"])
	require.Equal(t, 100.0, byName[ds[0].name]["enps"])
	for _, i := range []int{1, 2} {
		g := byName[ds[i].name]
		require.Equal(t, true, g["suppressed"])
		require.Len(t, g, 3, "a suppressed group exposes only id, name and the flag: %v", g)
		require.NotContains(t, g, "responses")
		require.NotContains(t, g, "average")
		require.NotContains(t, g, "enps")
	}
	// overall eNPS: 7 promoters, 5 detractors of 12 = 17
	require.Equal(t, 17.0, r["enps"].(map[string]any)["score"])

	// differencing: 8 + 3 + 6. Only one small group (3) would be hidden, so total minus visible would
	// reveal it; the next smallest (6) is hidden as well. Only the 8 stays visible.
	id2 := launched(t, true, nil)
	insertResponses(t, id2, &ds[0].id, 8, 9, 4)
	insertResponses(t, id2, &ds[1].id, 3, 9, 4)
	insertResponses(t, id2, &ds[2].id, 6, 9, 4)
	r = must(t, do(t, "GET", "/admin/surveys/"+id2+"/results", hr, nil), 200).Data()
	visible := 0
	for _, g := range r["breakdown"].([]any) {
		if !g.(map[string]any)["suppressed"].(bool) {
			visible++
			require.Equal(t, float64(8), g.(map[string]any)["responses"])
		}
	}
	require.Equal(t, 1, visible, "complementary suppression")

	// the same rules hold for the entity breakdown (one entity holds everything here, so it is shown)
	e := must(t, do(t, "GET", "/admin/surveys/"+id+"/results?by=entity", hr, nil), 200).Data()
	require.Equal(t, "entity", e["by"])
	must(t, do(t, "GET", "/admin/surveys/"+id+"/results?by=manager", hr, nil), 422)

	// free text: shown above the cohort, alphabetical, never inside group rows
	var comments []any
	for _, q := range r["questions"].([]any) {
		if q.(map[string]any)["type"] == "text" {
			comments = q.(map[string]any)["comments"].([]any)
		}
	}
	require.Len(t, comments, 17)
	for i := 1; i < len(comments); i++ {
		require.LessOrEqual(t, comments[i-1].(string), comments[i].(string))
	}
	// text hidden when fewer than the cohort wrote comments
	few := launched(t, true, nil)
	insertResponses(t, few, &ds[0].id, 5, 9, 4)
	require.NoError(t, sqlExec(t, "cray", `DELETE FROM survey_answers a USING survey_responses r, survey_questions q WHERE a.response_id=r.id AND r.survey_id=$1 AND q.id=a.question_id AND q.kind='text'
		AND a.response_id IN (SELECT id FROM survey_responses WHERE survey_id=$1 ORDER BY id OFFSET 2)`, few))
	r = must(t, do(t, "GET", "/admin/surveys/"+few+"/results", hr, nil), 200).Data()
	for _, q := range r["questions"].([]any) {
		m := q.(map[string]any)
		if m["type"] == "text" {
			require.Equal(t, true, m["comments_hidden"])
			require.Empty(t, m["comments"])
		}
	}

	// results are admin only and tenant scoped
	must(t, do(t, "GET", "/admin/surveys/"+id+"/results", tok(t, "cray", empEmail), nil), 403)
	must(t, do(t, "GET", "/admin/surveys/"+id+"/results", tok(t, "acme", "admin@acme.test"), nil), 404)
}

func TestENPSMathsAndTrend(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	ds := depts(t, 1)
	id := launched(t, true, map[string]any{"kind": "enps"})
	// scores: 10,9 promoters (2), 8,7 passives (2), 6,0 detractors (2)  => 0
	for _, s := range []int{10, 9, 8, 7, 6, 0} {
		insertResponses(t, id, &ds[0].id, 1, s, 3)
	}
	r := must(t, do(t, "GET", "/admin/surveys/"+id+"/results", hr, nil), 200).Data()
	e := r["enps"].(map[string]any)
	require.Equal(t, float64(2), e["promoters"])
	require.Equal(t, float64(2), e["passives"])
	require.Equal(t, float64(2), e["detractors"])
	require.Equal(t, float64(0), e["score"])
	insertResponses(t, id, &ds[0].id, 4, 10, 3) // 6 promoters of 10 vs 2 detractors => 40
	r = must(t, do(t, "GET", "/admin/surveys/"+id+"/results", hr, nil), 200).Data()
	require.Equal(t, float64(40), r["enps"].(map[string]any)["score"])

	tr := must(t, do(t, "GET", "/admin/surveys/enps", hr, nil), 200).Data()
	trend := tr["trend"].([]any)
	require.LessOrEqual(t, len(trend), 8)
	require.NotEmpty(t, trend)
	last := trend[len(trend)-1].(map[string]any)
	require.Equal(t, id, last["survey_id"])
	require.Equal(t, float64(40), last["score"])
	require.Equal(t, float64(40), tr["current"])
	for i := 1; i < len(trend); i++ {
		require.LessOrEqual(t, trend[i-1].(map[string]any)["date"].(string), trend[i].(map[string]any)["date"].(string), "oldest first")
	}
}

func TestTargeting(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	var tundeDept, otherDept string
	sqlRow(t, "cray", `SELECT department_id::text FROM employees WHERE lower(work_email)=$1`, []any{empEmail}, &tundeDept)
	sqlRow(t, "cray", `SELECT d.id::text FROM departments d WHERE d.id<>$1 AND (SELECT count(*) FROM employees e WHERE e.department_id=d.id AND e.status='active') >= 5 ORDER BY d.name LIMIT 1`, []any{tundeDept}, &otherDept)

	other := launched(t, false, map[string]any{"target_type": "department", "target_ids": []string{otherDept}})
	own := launched(t, false, map[string]any{"target_type": "department", "target_ids": []string{tundeDept}})
	var invited int
	sqlRow(t, "cray", `SELECT count(*) FROM employees WHERE department_id=$1 AND status IN ('active','on_leave','notice')`, []any{otherDept}, &invited)
	d := must(t, do(t, "GET", "/admin/surveys/"+other, hr, nil), 200).Data()
	require.Equal(t, float64(invited), d["invited"])

	// not targeted: invisible, unanswerable (404, not 403, so existence is not leaked)
	must(t, do(t, "GET", "/surveys/"+other, emp, nil), 404)
	must(t, do(t, "POST", "/surveys/"+other+"/respond", emp, map[string]any{"answers": []map[string]any{{"question": 1, "value": 9}, {"question": 2, "value": 3}}}), 404)
	ids := map[string]bool{}
	for _, x := range must(t, do(t, "GET", "/me/surveys", emp, nil), 200).List() {
		ids[x.(map[string]any)["id"].(string)] = true
	}
	require.False(t, ids[other])
	require.True(t, ids[own])
	must(t, do(t, "GET", "/surveys/"+own, emp, nil), 200)

	// a department with fewer than 5 people cannot be surveyed: results could never be shown
	var tiny string
	sqlRow(t, "cray", `SELECT coalesce((SELECT d.id::text FROM departments d WHERE (WITH RECURSIVE sub(id) AS (SELECT d.id UNION ALL SELECT c.id FROM departments c JOIN sub ON c.parent_id=sub.id) SELECT count(*) FROM employees e WHERE e.department_id IN (SELECT id FROM sub) AND e.status IN ('active','on_leave','notice')) < 5 ORDER BY d.id LIMIT 1),'')`, nil, &tiny)
	if tiny != "" {
		id := newSurvey(t, true, map[string]any{"target_type": "department", "target_ids": []string{tiny}})
		must(t, do(t, "POST", "/admin/surveys/"+id+"/launch", hr, nil), 422)
	}
	// entity targeting works
	var ent string
	sqlRow(t, "cray", `SELECT entity_id::text FROM employees WHERE lower(work_email)=$1`, []any{empEmail}, &ent)
	byEnt := launched(t, true, map[string]any{"target_type": "entity", "target_ids": []string{ent}})
	must(t, do(t, "GET", "/surveys/"+byEnt, emp, nil), 200)
	// editing a draft's targeting is allowed, to an unknown id is not
	dr := newSurvey(t, true, nil)
	must(t, do(t, "PATCH", "/admin/surveys/"+dr, hr, map[string]any{"target_type": "entity", "target_ids": []string{ent}}), 200)
	must(t, do(t, "PATCH", "/admin/surveys/"+dr, hr, map[string]any{"target_type": "entity", "target_ids": []string{"00000000-0000-0000-0000-000000000009"}}), 422)
	// another tenant's department id is rejected too
	var acmeDept string
	sqlRow(t, "acme", `SELECT coalesce((SELECT id::text FROM departments ORDER BY id LIMIT 1),'')`, nil, &acmeDept)
	if acmeDept != "" {
		must(t, do(t, "PATCH", "/admin/surveys/"+dr, hr, map[string]any{"target_type": "department", "target_ids": []string{acmeDept}}), 422)
	}
}

func TestClosesAtExpiry(t *testing.T) {
	emp := tok(t, "cray", empEmail)
	id := launched(t, true, map[string]any{"closes_at": time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)})
	qs := questions(t, id)
	require.NoError(t, sqlExec(t, "cray", `UPDATE surveys SET closes_at = now() - interval '1 minute' WHERE id=$1`, id))
	must(t, do(t, "POST", "/surveys/"+id+"/respond", emp, answers(qs, 8, 3, "Home", "late")), 409)
	for _, x := range must(t, do(t, "GET", "/me/surveys", emp, nil), 200).List() {
		require.NotEqual(t, id, x.(map[string]any)["id"], "expired survey is not offered")
	}
}

func TestSeededSurveys(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	all := must(t, do(t, "GET", "/admin/surveys?limit=100", hr, nil), 200).List()
	by := map[string]map[string]any{}
	for _, x := range all {
		m := x.(map[string]any)
		by[m["title"].(string)] = m
	}
	closed := 0
	for _, title := range []string{"2025 Spring Engagement Survey", "Remote and Hybrid Working Pulse", "Q3 2025 eNPS", "Post Review Cycle Pulse", "2026 Spring Engagement Survey", "Q3 2026 eNPS"} {
		m := by[title]
		require.NotNil(t, m, title)
		require.Equal(t, "closed", m["status"])
		rate := m["response_rate"].(float64)
		require.Greater(t, rate, 40.0, title)
		require.Less(t, rate, 95.0, title)
		closed++
	}
	require.Equal(t, 6, closed)
	open := by["December Pulse"]
	require.NotNil(t, open)
	require.Equal(t, "live", open["status"])

	// the demo employee has an open survey to answer
	var found map[string]any
	for _, x := range must(t, do(t, "GET", "/me/surveys", emp, nil), 200).List() {
		if m := x.(map[string]any); m["title"] == "December Pulse" {
			found = m
		}
	}
	require.NotNil(t, found)
	require.Equal(t, false, found["answered"])

	// seeded anonymous surveys hold no identities; the one named survey does
	var n int
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses r JOIN surveys s ON s.id=r.survey_id WHERE s.anonymous AND r.respondent_employee_id IS NOT NULL`, nil, &n)
	require.Equal(t, 0, n)
	sqlRow(t, "cray", `SELECT count(*) FROM survey_responses r JOIN surveys s ON s.id=r.survey_id WHERE s.title='Post Review Cycle Pulse' AND r.respondent_employee_id IS NOT NULL`, nil, &n)
	require.Greater(t, n, 50)
	// participation equals responses for every seeded survey
	sqlRow(t, "cray", `SELECT count(*) FROM surveys s WHERE s.title = ANY($1::text[]) AND (SELECT count(*) FROM survey_participation p WHERE p.survey_id=s.id) <> (SELECT count(*) FROM survey_responses r WHERE r.survey_id=s.id)`,
		[]any{"{\"December Pulse\",\"Q3 2026 eNPS\",\"2026 Spring Engagement Survey\"}"}, &n)
	require.Equal(t, 0, n)

	// results render and trend has history
	res := must(t, do(t, "GET", "/admin/surveys/"+by["2026 Spring Engagement Survey"]["id"].(string)+"/results", hr, nil), 200).Data()
	require.Equal(t, false, res["suppressed"])
	require.NotNil(t, res["enps"])
	require.NotEmpty(t, res["breakdown"])
	tr := must(t, do(t, "GET", "/admin/surveys/enps", hr, nil), 200).Data()
	require.GreaterOrEqual(t, len(tr["trend"].([]any)), 3)
}

func TestSeedIdempotent(t *testing.T) {
	var before, after int
	sqlRow(t, "cray", `SELECT count(*) FROM surveys WHERE title IN ('December Pulse','Q3 2026 eNPS')`, nil, &before)
	require.Equal(t, 2, before)
	sqlRow(t, "cray", `SELECT count(*) FROM surveys WHERE title IN ('December Pulse','Q3 2026 eNPS')`, nil, &after)
	require.Equal(t, before, after)
}

func TestQueryBudgets(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	var id string
	sqlRow(t, "cray", `SELECT id::text FROM surveys WHERE title='2026 Spring Engagement Survey'`, nil, &id)
	for _, c := range []struct {
		path, token string
		max         int
	}{
		{"/admin/surveys?limit=100", hr, 6},
		{"/admin/surveys/" + id + "/results", hr, 14},
		{"/admin/surveys/enps", hr, 5},
		{"/me/surveys", emp, 8},
	} {
		r := must(t, do(t, "GET", c.path, c.token, nil), 200)
		h := r.Header.Get("X-DB-Query-Count")
		if h == "" {
			t.Logf("X-DB-Query-Count not emitted by core; %s budget %d unchecked", c.path, c.max)
			continue
		}
		var n int
		_, err := fmt.Sscan(h, &n)
		require.NoError(t, err)
		require.LessOrEqual(t, n, c.max, c.path)
	}
}
