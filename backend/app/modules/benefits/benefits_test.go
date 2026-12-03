package benefits_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/benefits"
	"crayhr/app/testkit"
)

type tok = testkit.Tokens

func users(t *testing.T) (tunde, kwame, hr, acme tok) {
	return testkit.Demo(t, "cray", "tunde.bello@cray.test"), testkit.Demo(t, "cray", "kwame.mensah@cray.test"),
		testkit.Demo(t, "cray", "amina.okafor@cray.test"), testkit.Demo(t, "acme", "admin@acme.test")
}

func get(t *testing.T, who tok, path string) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Path: path, Token: who.Access})
}

func post(t *testing.T, who tok, path string, body any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: who.Access, Body: body})
}

func patch(t *testing.T, who tok, path string, body any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: "PATCH", Path: path, Token: who.Access, Body: body})
}

func del(t *testing.T, who tok, path string) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: "DELETE", Path: path, Token: who.Access})
}

func m(v any) map[string]any { return v.(map[string]any) }

// plans returns the HMO plans the person can pick, by name.
func plans(t *testing.T, who tok) map[string]map[string]any {
	t.Helper()
	r := get(t, who, "/me/benefits")
	require.Equal(t, 200, r.Status, string(r.Body))
	out := map[string]map[string]any{}
	for _, p := range r.Data()["plans"].([]any) {
		out[m(p)["name"].(string)] = m(p)
	}
	return out
}

// reset removes every live enrolment of the person so a test starts from the demo state (nothing chosen).
func reset(t *testing.T, who tok) {
	t.Helper()
	r := get(t, who, "/me/benefits")
	for _, e := range r.Data()["enrolments"].([]any) {
		c := post(t, who, "/me/benefits/enrolments/"+m(e)["id"].(string)+"/cancel", map[string]any{"reason": "test cleanup"})
		require.Contains(t, []int{200, 409}, c.Status, string(c.Body))
	}
}

func newDependant(t *testing.T, who tok, rel string, age int) map[string]any {
	t.Helper()
	dob := time.Now().AddDate(-age, -1, 0).Format("2006-01-02")
	r := post(t, who, "/me/dependants", map[string]any{"name": "Dep " + strings.ToUpper(testkit.Unique()), "relationship": rel, "dob": dob})
	require.Equal(t, 201, r.Status, string(r.Body))
	return r.Data()
}

func dropDependants(t *testing.T, who tok) {
	t.Helper()
	for _, d := range get(t, who, "/me/dependants").List() {
		if strings.HasPrefix(m(d)["name"].(string), "Dep ") {
			del(t, who, "/me/dependants/"+m(d)["id"].(string))
		}
	}
}

func TestAuthAndPermissions(t *testing.T) {
	tunde, kwame, hr, _ := users(t)
	for _, p := range []string{"/me/benefits", "/me/dependants", "/admin/benefits/plans", "/admin/benefits/providers", "/admin/benefits/enrolments", "/admin/benefits/premiums", "/admin/benefits/open-enrolment", "/admin/benefits/dependants"} {
		require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: p}).Status, p)
	}
	for _, p := range []string{"/admin/benefits/plans", "/admin/benefits/providers", "/admin/benefits/enrolments", "/admin/benefits/premiums", "/admin/benefits/open-enrolment", "/admin/benefits/dependants"} {
		require.Equal(t, 403, get(t, tunde, p).Status, p+" employee")
		require.Equal(t, 403, get(t, kwame, p).Status, p+" manager")
		require.Equal(t, 200, get(t, hr, p).Status, p+" hr")
	}
	require.Equal(t, 403, post(t, tunde, "/admin/benefits/plans", map[string]any{}).Status)
	require.Equal(t, 403, post(t, tunde, "/admin/benefits/providers", map[string]any{}).Status)
	require.Equal(t, 403, post(t, tunde, "/admin/benefits/open-enrolment", map[string]any{}).Status)
	require.Equal(t, 403, post(t, tunde, "/admin/benefits/enrolments/"+uuid.NewString()+"/cancel", map[string]any{}).Status)
	require.Equal(t, 403, post(t, tunde, "/admin/benefits/dependants/"+uuid.NewString()+"/review", map[string]any{}).Status)
}

func TestMyBenefitsAndEnrolFlow(t *testing.T) {
	tunde, _, _, _ := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	r := get(t, tunde, "/me/benefits")
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	require.Equal(t, true, d["can_enrol"])
	require.Nil(t, d["enrolment"])
	oe := m(d["open_enrolment"])
	require.Equal(t, true, oe["open"])
	require.NotEmpty(t, oe["closes_on"])
	ps := plans(t, tunde)
	require.Contains(t, ps, "Basic HMO")
	require.Contains(t, ps, "Gold HMO")
	basic, gold := ps["Basic HMO"], ps["Gold HMO"]
	require.Equal(t, "GHS", basic["currency"], "Tunde is paid in cedis, so only cedi plans are offered")
	for _, p := range ps {
		require.Equal(t, "GHS", p["currency"])
	}

	// enrol with a spouse and a child: premium = base + per dependant x 2, snapshot at enrolment
	sp := newDependant(t, tunde, "spouse", 30)
	ch := newDependant(t, tunde, "child", 5)
	defer dropDependants(t, tunde)
	e := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"], "dependant_ids": []string{sp["id"].(string), ch["id"].(string)}})
	require.Equal(t, 201, e.Status, string(e.Body))
	en := e.Data()
	require.Equal(t, "pending", en["status"], "enrolment in the open window starts next period")
	require.Equal(t, 2.0, en["dependants_count"])
	want := basic["employee_premium_minor"].(float64) + 2*basic["per_dependant_minor"].(float64)
	require.Equal(t, want, en["employee_premium_minor"])
	require.Equal(t, basic["employer_premium_minor"], en["employer_premium_minor"])
	require.ElementsMatch(t, []any{sp["id"], ch["id"]}, en["dependant_ids"].([]any))
	require.Equal(t, 2.0, en["documents_missing"], "both dependants still need documents")

	// the page shows it
	after := get(t, tunde, "/me/benefits").Data()
	require.Equal(t, en["id"], m(after["enrolment"])["id"])

	// same plan again updates the covered people rather than creating a second enrolment
	e2 := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"], "dependant_ids": []string{sp["id"].(string)}})
	require.Equal(t, 201, e2.Status, string(e2.Body))
	require.Equal(t, en["id"], e2.Data()["id"])
	require.Equal(t, 1.0, e2.Data()["dependants_count"])
	require.Equal(t, basic["employee_premium_minor"].(float64)+basic["per_dependant_minor"].(float64), e2.Data()["employee_premium_minor"])

	// switching plan ends the old one and starts the new one
	e3 := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": gold["id"]})
	require.Equal(t, 201, e3.Status, string(e3.Body))
	require.NotEqual(t, en["id"], e3.Data()["id"])
	require.Equal(t, gold["employee_premium_minor"], e3.Data()["employee_premium_minor"])
	live := get(t, tunde, "/me/benefits").Data()["enrolments"].([]any)
	hmo := 0
	for _, x := range live {
		if m(x)["category"] == "hmo" {
			hmo++
			require.Equal(t, e3.Data()["id"], m(x)["id"])
		}
	}
	require.Equal(t, 1, hmo, "one live HMO enrolment")

	// cancel, then cancelling again is a conflict
	c := post(t, tunde, "/me/benefits/enrolments/"+e3.Data()["id"].(string)+"/cancel", map[string]any{"reason": "changed my mind"})
	require.Equal(t, 200, c.Status, string(c.Body))
	require.Equal(t, "cancelled", c.Data()["status"])
	require.Equal(t, 409, post(t, tunde, "/me/benefits/enrolments/"+e3.Data()["id"].(string)+"/cancel", map[string]any{}).Status)
}

func TestEnrolValidation(t *testing.T) {
	tunde, kwame, hr, _ := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	ps := plans(t, tunde)
	basic := ps["Basic HMO"]
	// a cedi person cannot take a naira plan, whatever id they send
	var ngn string
	for _, p := range get(t, hr, "/admin/benefits/plans?limit=100").List() {
		if m(p)["currency"] == "NGN" {
			ngn = m(p)["id"].(string)
		}
	}
	require.NotEmpty(t, ngn)
	cases := []struct {
		name string
		body map[string]any
	}{
		{"missing plan", map[string]any{}},
		{"bad plan id", map[string]any{"plan_id": "x"}},
		{"unknown plan", map[string]any{"plan_id": uuid.NewString()}},
		{"other currency plan", map[string]any{"plan_id": ngn}},
		{"unknown dependant", map[string]any{"plan_id": basic["id"], "dependant_ids": []string{uuid.NewString()}}},
		{"bad dependant id", map[string]any{"plan_id": basic["id"], "dependant_ids": []string{"x"}}},
		{"mass assignment", map[string]any{"plan_id": basic["id"], "employee_premium_minor": 1}},
		{"mass assignment employee", map[string]any{"plan_id": basic["id"], "employee_id": uuid.NewString()}},
	}
	for _, c := range cases {
		r := post(t, tunde, "/me/benefits/enrol", c.body)
		require.Equal(t, 422, r.Status, c.name+" "+string(r.Body))
	}
	// somebody else's dependant is just "not found"
	kd := get(t, kwame, "/me/dependants").List()
	require.NotEmpty(t, kd)
	r := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"], "dependant_ids": []string{m(kd[0])["id"].(string)}})
	require.Equal(t, 422, r.Status, string(r.Body))
	require.NotContains(t, string(r.Body), m(kd[0])["name"].(string))
	// too many dependants for a plan
	var ids []string
	for i := 0; i < 5; i++ {
		ids = append(ids, newDependant(t, tunde, "child", 2+i)["id"].(string))
	}
	defer dropDependants(t, tunde)
	require.Equal(t, 422, post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"], "dependant_ids": ids}).Status)
	// repeated ids count once
	two := []string{ids[0], ids[0], ids[0]}
	ok := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"], "dependant_ids": two})
	require.Equal(t, 201, ok.Status, string(ok.Body))
	require.Equal(t, 1.0, ok.Data()["dependants_count"])
}

func TestEnrolmentIDOR(t *testing.T) {
	tunde, kwame, hr, acme := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	e := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": plans(t, tunde)["Basic HMO"]["id"]})
	require.Equal(t, 201, e.Status, string(e.Body))
	id := e.Data()["id"].(string)
	require.Equal(t, 404, post(t, kwame, "/me/benefits/enrolments/"+id+"/cancel", map[string]any{}).Status)
	require.Equal(t, 404, post(t, acme, "/me/benefits/enrolments/"+id+"/cancel", map[string]any{}).Status)
	require.Equal(t, 404, post(t, acme, "/admin/benefits/enrolments/"+id+"/cancel", map[string]any{"reason": "x"}).Status)
	require.Equal(t, 404, post(t, kwame, "/me/benefits/enrolments/not-a-uuid/cancel", map[string]any{}).Status)
	// HR can see it and cancel it, with a reason
	require.Contains(t, string(get(t, hr, "/admin/benefits/enrolments?q=Tunde&limit=50").Body), id)
	require.Equal(t, 422, post(t, hr, "/admin/benefits/enrolments/"+id+"/cancel", map[string]any{}).Status)
	c := post(t, hr, "/admin/benefits/enrolments/"+id+"/cancel", map[string]any{"reason": "Eligibility check failed"})
	require.Equal(t, 200, c.Status, string(c.Body))
	require.Equal(t, "cancelled", c.Data()["status"])
	require.Equal(t, 409, post(t, hr, "/admin/benefits/enrolments/"+id+"/cancel", map[string]any{"reason": "again"}).Status)
	// another tenant sees none of this
	require.NotContains(t, string(get(t, acme, "/admin/benefits/enrolments?limit=100").Body), id)
}

func TestEnrolmentWindowRules(t *testing.T) {
	tunde, _, hr, _ := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	basic := plans(t, tunde)["Basic HMO"]
	cur := get(t, hr, "/admin/benefits/open-enrolment")
	require.Equal(t, 200, cur.Status, string(cur.Body))
	require.NotNil(t, cur.Data(), "a window is open in the demo data")
	winID := cur.Data()["id"].(string)
	// the metrics are percentages and the not-chosen count
	require.GreaterOrEqual(t, cur.Data()["enrolled_pct"], 80.0)
	require.LessOrEqual(t, cur.Data()["enrolled_pct"], 100.0)
	require.Greater(t, cur.Data()["not_chosen_count"], 0.0)

	// two windows may not overlap
	start := time.Now().Format("2006-01-02")
	end := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	require.Equal(t, 409, post(t, hr, "/admin/benefits/open-enrolment", map[string]any{"name": "Clash", "opens_on": start, "closes_on": end}).Status)

	// close it: Tunde can no longer change plans
	cl := post(t, hr, "/admin/benefits/open-enrolment/"+winID+"/close", map[string]any{})
	require.Equal(t, 200, cl.Status, string(cl.Body))
	require.Equal(t, "closed", cl.Data()["status"])
	require.Equal(t, 409, post(t, hr, "/admin/benefits/open-enrolment/"+winID+"/close", map[string]any{}).Status)
	reopen := func() {
		r := post(t, hr, "/admin/benefits/open-enrolment", map[string]any{"name": "Open enrolment " + testkit.Unique(), "opens_on": start, "closes_on": time.Now().AddDate(0, 0, 25).Format("2006-01-02")})
		require.Equal(t, 201, r.Status, string(r.Body))
	}
	defer reopen()
	r := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"]})
	require.Equal(t, 409, r.Status, string(r.Body))
	require.Equal(t, false, get(t, tunde, "/me/benefits").Data()["can_enrol"])
	require.Equal(t, 200, get(t, hr, "/admin/benefits/open-enrolment").Status)

	// validation of new windows
	for name, body := range map[string]map[string]any{
		"missing name":    {"opens_on": start, "closes_on": end},
		"bad date":        {"name": "x", "opens_on": "nope", "closes_on": end},
		"closes first":    {"name": "x", "opens_on": end, "closes_on": start},
		"in the past":     {"name": "x", "opens_on": "2020-01-01", "closes_on": "2020-02-01"},
		"too long":        {"name": "x", "opens_on": start, "closes_on": time.Now().AddDate(1, 0, 0).Format("2006-01-02")},
		"effective early": {"name": "x", "opens_on": start, "closes_on": end, "effective_date": start},
		"unknown entity":  {"name": "x", "opens_on": start, "closes_on": end, "entity_id": uuid.NewString()},
		"mass assignment": {"name": "x", "opens_on": start, "closes_on": end, "status": "closed"},
	} {
		require.Equal(t, 422, post(t, hr, "/admin/benefits/open-enrolment", body).Status, name)
	}
}

func upload(t *testing.T, who tok, path, name string, body []byte) *testkit.Resp {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", name)
	require.NoError(t, err)
	_, _ = fw.Write(body)
	require.NoError(t, w.Close())
	return testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: who.Access, Headers: map[string]string{"Content-Type": w.FormDataContentType()}, Raw: buf.Bytes()})
}

var pdf = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")

func TestDependantsAndDocuments(t *testing.T) {
	tunde, kwame, hr, acme := users(t)
	defer dropDependants(t, tunde)
	// validation
	bad := []map[string]any{
		{"name": "x", "relationship": "child", "dob": "2020-01-01"},
		{"name": "Valid Name", "relationship": "cousin", "dob": "2020-01-01"},
		{"name": "Valid Name", "relationship": "child", "dob": "nope"},
		{"name": "Valid Name", "relationship": "child", "dob": time.Now().AddDate(0, 0, 3).Format("2006-01-02")},
		{"name": "Valid Name", "relationship": "child", "dob": "1990-01-01"},
		{"name": "Valid Name", "relationship": "spouse", "dob": time.Now().AddDate(-10, 0, 0).Format("2006-01-02")},
		{"name": "Valid Name", "relationship": "parent", "dob": "1800-01-01"},
		{"name": "Valid Name", "relationship": "child", "dob": "2020-01-01", "document_status": "verified"},
		{"name": "   ", "relationship": "child", "dob": "2020-01-01"},
	}
	for i, b := range bad {
		require.Equal(t, 422, post(t, tunde, "/me/dependants", b).Status, fmt.Sprint(i))
	}
	dep := newDependant(t, tunde, "child", 6)
	id := dep["id"].(string)
	require.Equal(t, "missing", dep["document_status"])
	require.Equal(t, 409, post(t, tunde, "/me/dependants", map[string]any{"name": dep["name"], "relationship": "child", "dob": dep["dob"]}).Status, "duplicate")
	require.Contains(t, string(get(t, tunde, "/me/dependants").Body), id)
	require.NotContains(t, string(get(t, kwame, "/me/dependants").Body), id, "other people's dependants are not listed")
	require.NotContains(t, string(get(t, acme, "/me/dependants").Body), id)

	// documents: type, content and size are checked
	path := "/me/dependants/" + id + "/documents"
	require.Equal(t, 422, upload(t, tunde, path, "birth.exe", pdf).Status)
	require.Equal(t, 422, upload(t, tunde, path, "birth.pdf", []byte("not really a pdf")).Status)
	require.Contains(t, []int{413, 422}, upload(t, tunde, path, "big.pdf", append(append([]byte{}, pdf...), bytes.Repeat([]byte("a"), 6<<20)...)).Status)
	require.Equal(t, 404, upload(t, kwame, path, "birth.pdf", pdf).Status, "not their dependant")
	require.Equal(t, 404, upload(t, tunde, "/me/dependants/"+uuid.NewString()+"/documents", "birth.pdf", pdf).Status)
	up := upload(t, tunde, path, "../../birth.pdf", pdf)
	require.Equal(t, 200, up.Status, string(up.Body))
	require.Equal(t, "submitted", up.Data()["document_status"])
	require.Equal(t, "birth.pdf", up.Data()["document_name"], "the client's path is dropped")

	// download: the owner and HR only, never in the browser, never sniffed
	dl := get(t, tunde, "/me/dependants/"+id+"/document")
	require.Equal(t, 200, dl.Status)
	require.Equal(t, pdf, dl.Body)
	require.Equal(t, "nosniff", dl.Header.Get("X-Content-Type-Options"))
	require.Contains(t, dl.Header.Get("Content-Disposition"), "attachment")
	require.Contains(t, dl.Header.Get("Cache-Control"), "no-store")
	require.Equal(t, 404, get(t, kwame, "/me/dependants/"+id+"/document").Status)
	require.Equal(t, 404, get(t, acme, "/admin/benefits/dependants/"+id+"/document").Status)
	require.Equal(t, 200, get(t, hr, "/admin/benefits/dependants/"+id+"/document").Status)

	// HR review queue
	q := get(t, hr, "/admin/benefits/dependants?status=submitted&limit=100")
	require.Equal(t, 200, q.Status, string(q.Body))
	require.Contains(t, string(q.Body), id)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/dependants?status=nope").Status)
	rv := func(body map[string]any) *testkit.Resp {
		return post(t, hr, "/admin/benefits/dependants/"+id+"/review", body)
	}
	require.Equal(t, 422, rv(map[string]any{"decision": "maybe"}).Status)
	require.Equal(t, 422, rv(map[string]any{"decision": "rejected"}).Status, "a rejection needs a reason")
	require.Equal(t, 404, post(t, acme, "/admin/benefits/dependants/"+id+"/review", map[string]any{"decision": "verified"}).Status)
	require.Equal(t, 403, post(t, tunde, "/admin/benefits/dependants/"+id+"/review", map[string]any{"decision": "verified"}).Status)
	rej := rv(map[string]any{"decision": "rejected", "note": "Scan is cut off"})
	require.Equal(t, 200, rej.Status, string(rej.Body))
	require.Equal(t, "rejected", rej.Data()["document_status"])
	require.Equal(t, "Scan is cut off", rej.Data()["review_note"])
	require.Equal(t, 409, rv(map[string]any{"decision": "verified"}).Status, "nothing submitted to review")
	// the employee uploads a better one and it goes back to the queue
	require.Equal(t, 200, upload(t, tunde, path, "birth2.pdf", pdf).Status)
	ver := rv(map[string]any{"decision": "verified"})
	require.Equal(t, 200, ver.Status, string(ver.Body))
	require.Equal(t, "verified", ver.Data()["document_status"])
	require.Equal(t, 409, upload(t, tunde, path, "again.pdf", pdf).Status, "a verified document is final")

	// removing a dependant takes them out of the enrolment and recalculates the premium
	reset(t, tunde)
	defer reset(t, tunde)
	basic := plans(t, tunde)["Basic HMO"]
	e := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"], "dependant_ids": []string{id}})
	require.Equal(t, 201, e.Status, string(e.Body))
	require.Equal(t, basic["employee_premium_minor"].(float64)+basic["per_dependant_minor"].(float64), e.Data()["employee_premium_minor"])
	require.Equal(t, 204, del(t, tunde, "/me/dependants/"+id).Status)
	now := get(t, tunde, "/me/benefits").Data()
	require.Equal(t, basic["employee_premium_minor"], m(now["enrolment"])["employee_premium_minor"])
	require.Equal(t, 0.0, m(now["enrolment"])["dependants_count"])
	require.NotContains(t, string(get(t, tunde, "/me/dependants").Body), id)
	require.Equal(t, 404, del(t, tunde, "/me/dependants/"+id).Status)
	require.Equal(t, 404, del(t, kwame, "/me/dependants/"+id).Status)
}

func TestDependantLimits(t *testing.T) {
	_, _, hr, _ := users(t)
	// a fresh employee user has no employee record, so use the HR admin who does
	defer dropDependants(t, hr)
	require.Equal(t, 201, post(t, hr, "/me/dependants", map[string]any{"name": "Dep Spouse One", "relationship": "spouse", "dob": "1990-02-02"}).Status)
	require.Equal(t, 422, post(t, hr, "/me/dependants", map[string]any{"name": "Dep Spouse Two", "relationship": "spouse", "dob": "1991-02-02"}).Status, "one spouse")
	var made int
	for i := 0; i < 14; i++ {
		r := post(t, hr, "/me/dependants", map[string]any{"name": fmt.Sprintf("Dep Child %02d", i), "relationship": "child", "dob": time.Now().AddDate(-3-i%10, 0, 0).Format("2006-01-02")})
		if r.Status == 201 {
			made++
		} else {
			require.Equal(t, 409, r.Status, string(r.Body))
		}
	}
	require.LessOrEqual(t, len(get(t, hr, "/me/dependants").List()), 12)
	require.Greater(t, made, 0)
}

func TestAdminProviders(t *testing.T) {
	_, _, hr, acme := users(t)
	name := "Prov " + strings.ToUpper(testkit.Unique())
	r := post(t, hr, "/admin/benefits/providers", map[string]any{"name": name, "type": "hmo", "contact_email": "claims@example.test", "phone": "+2348000000000"})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := r.Data()["id"].(string)
	require.Equal(t, "hmo", r.Data()["type"])
	require.Equal(t, 409, post(t, hr, "/admin/benefits/providers", map[string]any{"name": strings.ToLower(name)}).Status, "names are unique ignoring case")
	for _, b := range []map[string]any{{}, {"name": "  "}, {"name": name + "x", "type": "spaceship"}, {"name": name + "y", "contact_email": "not-an-email"}, {"name": name + "z", "id": "x"}, {"name": strings.Repeat("a", 121)}} {
		require.Equal(t, 422, post(t, hr, "/admin/benefits/providers", b).Status, fmt.Sprint(b))
	}
	p := patch(t, hr, "/admin/benefits/providers/"+id, map[string]any{"phone": "+2348111111111", "active": false})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, false, p.Data()["active"])
	require.Equal(t, "+2348111111111", p.Data()["phone"])
	require.Equal(t, 404, patch(t, hr, "/admin/benefits/providers/"+uuid.NewString(), map[string]any{"phone": "x"}).Status)
	require.Equal(t, 404, patch(t, acme, "/admin/benefits/providers/"+id, map[string]any{"phone": "x"}).Status)
	require.Equal(t, 422, patch(t, hr, "/admin/benefits/providers/"+id, map[string]any{"name": ""}).Status)
	l := get(t, hr, "/admin/benefits/providers?q="+url.QueryEscape(strings.ToLower(name[:9]))+"&limit=100")
	require.Equal(t, 200, l.Status)
	require.Contains(t, string(l.Body), id)
	require.NotContains(t, string(get(t, acme, "/admin/benefits/providers?limit=100").Body), id)
	require.Equal(t, 200, get(t, hr, "/admin/benefits/providers?kind=hmo&page=1&limit=3").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/providers?limit=0").Status)
}

func TestAdminPlans(t *testing.T) {
	tunde, _, hr, acme := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	prov := post(t, hr, "/admin/benefits/providers", map[string]any{"name": "Plan prov " + strings.ToUpper(testkit.Unique())}).Data()["id"].(string)
	name := "Plan " + strings.ToUpper(testkit.Unique())
	r := post(t, hr, "/admin/benefits/plans", map[string]any{"name": name, "provider_id": prov, "currency": "ghs", "premium_minor": 7000, "employer_premium_minor": 21000, "per_dependant_minor": 1000, "max_dependants": 3, "description": "Test cover"})
	require.Equal(t, 201, r.Status, string(r.Body))
	pl := r.Data()
	id := pl["id"].(string)
	require.Equal(t, "GHS", pl["currency"], "currency is normalised")
	require.Equal(t, 7000.0, pl["premium_minor"], "premium_minor is the employee premium")
	require.Equal(t, 7000.0, pl["employee_premium_minor"])
	require.Equal(t, 21000.0, pl["employer_premium_minor"])
	require.Equal(t, 0.0, pl["enrolled_count"])
	require.Equal(t, prov, pl["provider_id"])
	require.Equal(t, 409, post(t, hr, "/admin/benefits/plans", map[string]any{"name": name, "currency": "GHS", "premium_minor": 1}).Status)
	bad := []map[string]any{
		{"currency": "GHS"}, {"name": "x"}, {"name": "x", "currency": "GH"}, {"name": "x", "currency": "G$S"}, {"name": "x", "currency": "GHS", "premium_minor": -1},
		{"name": "x", "currency": "GHS", "category": "yacht"}, {"name": "x", "currency": "GHS", "provider_id": uuid.NewString()}, {"name": "x", "currency": "GHS", "max_dependants": 99},
		{"name": "x", "currency": "GHS", "entity_ids": []string{uuid.NewString()}}, {"name": "x", "currency": "GHS", "enrolled_count": 5}, {"name": "x", "currency": "GHS", "premium_minor": 9999999999999},
	}
	for i, b := range bad {
		require.Equal(t, 422, post(t, hr, "/admin/benefits/plans", b).Status, fmt.Sprint(i, b))
	}
	// entity restricted: a naira entity cannot be attached to a cedi plan
	ents := get(t, hr, "/admin/entities?limit=100")
	if ents.Status == 200 {
		for _, e := range ents.List() {
			if m(e)["currency"] == "NGN" {
				require.Equal(t, 422, post(t, hr, "/admin/benefits/plans", map[string]any{"name": name + " e", "currency": "GHS", "entity_ids": []string{m(e)["id"].(string)}}).Status)
				break
			}
		}
	}

	// the new plan is offered to Tunde; enrol, then change the price: his snapshot does not move
	require.Contains(t, plans(t, tunde), name)
	e := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": id})
	require.Equal(t, 201, e.Status, string(e.Body))
	require.Equal(t, 7000.0, e.Data()["employee_premium_minor"])
	p := patch(t, hr, "/admin/benefits/plans/"+id, map[string]any{"premium_minor": 9000, "description": "Updated"})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, 9000.0, p.Data()["premium_minor"])
	require.Equal(t, 1.0, p.Data()["enrolled_count"])
	en := get(t, tunde, "/me/benefits").Data()
	require.Equal(t, 7000.0, m(en["enrolment"])["employee_premium_minor"], "existing enrolments keep their price")
	require.Equal(t, 409, patch(t, hr, "/admin/benefits/plans/"+id, map[string]any{"currency": "KES"}).Status, "currency of a used plan is fixed")
	require.Equal(t, 422, patch(t, hr, "/admin/benefits/plans/"+id, map[string]any{"premium_minor": -5}).Status)
	require.Equal(t, 404, patch(t, hr, "/admin/benefits/plans/"+uuid.NewString(), map[string]any{"name": "x"}).Status)
	require.Equal(t, 404, patch(t, acme, "/admin/benefits/plans/"+id, map[string]any{"name": "x"}).Status)
	require.Equal(t, 403, patch(t, tunde, "/admin/benefits/plans/"+id, map[string]any{"name": "x"}).Status)

	// deactivated plans disappear from the employee page, but running enrolments continue
	require.Equal(t, 200, patch(t, hr, "/admin/benefits/plans/"+id, map[string]any{"active": false}).Status)
	require.NotContains(t, plans(t, tunde), name)
	require.Equal(t, 422, post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": id}).Status)

	// filters and paging
	f := get(t, hr, "/admin/benefits/plans?active=false&q="+url.QueryEscape(strings.ToLower(name[:8]))+"&limit=100")
	require.Equal(t, 200, f.Status)
	require.Contains(t, string(f.Body), id)
	require.NotContains(t, string(get(t, hr, "/admin/benefits/plans?active=true&limit=100").Body), id)
	require.Equal(t, 200, get(t, hr, "/admin/benefits/plans?category=hmo&provider_id="+prov).Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/plans?provider_id=bad").Status)
	require.NotContains(t, string(get(t, acme, "/admin/benefits/plans?limit=100").Body), id)
	pg := get(t, hr, "/admin/benefits/plans?limit=2&page=2")
	require.Equal(t, 200, pg.Status)
	require.Len(t, pg.List(), 2)
}

func TestMinGradeAndEntityEligibility(t *testing.T) {
	tunde, _, hr, _ := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	name := "Exec " + strings.ToUpper(testkit.Unique())
	r := post(t, hr, "/admin/benefits/plans", map[string]any{"name": name, "currency": "GHS", "premium_minor": 100, "min_grade_level": 20})
	require.Equal(t, 201, r.Status, string(r.Body))
	require.NotContains(t, plans(t, tunde), name, "grade too low")
	require.Equal(t, 422, post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": r.Data()["id"]}).Status)
	require.Equal(t, 200, patch(t, hr, "/admin/benefits/plans/"+r.Data()["id"].(string), map[string]any{"min_grade_level": 2}).Status)
	require.Contains(t, plans(t, tunde), name)
}

func TestAdminEnrolmentsListFiltersAndPaging(t *testing.T) {
	_, _, hr, acme := users(t)
	l := get(t, hr, "/admin/benefits/enrolments?limit=20")
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Len(t, l.List(), 20)
	first := m(l.List()[0])
	for _, k := range []string{"employee_name", "department", "plan_name", "provider_name", "dependants_count", "documents_missing", "status", "effective_date", "employee_premium_minor", "currency"} {
		require.Contains(t, first, k)
	}
	next := m(l.JSON()["page"])["next_cursor"].(string)
	require.NotEmpty(t, next)
	l2 := get(t, hr, "/admin/benefits/enrolments?limit=20&cursor="+next)
	require.Equal(t, 200, l2.Status)
	seen := map[string]bool{}
	for _, e := range append(l.List(), l2.List()...) {
		require.False(t, seen[m(e)["id"].(string)], "no repeats across pages")
		seen[m(e)["id"].(string)] = true
	}
	for _, s := range []string{"active", "pending", "cancelled", "needs_documents"} {
		r := get(t, hr, "/admin/benefits/enrolments?status="+s+"&limit=50")
		require.Equal(t, 200, r.Status, s)
		for _, e := range r.List() {
			if s == "needs_documents" {
				require.Greater(t, m(e)["documents_missing"], 0.0)
			} else {
				require.Equal(t, s, m(e)["status"])
			}
		}
	}
	require.Equal(t, 422, get(t, hr, "/admin/benefits/enrolments?status=bogus").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/enrolments?plan_id=bad").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/enrolments?cursor=bad").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/enrolments?q="+strings.Repeat("a", 200)).Status)
	q := get(t, hr, "/admin/benefits/enrolments?q=kwame&category=hmo")
	require.Equal(t, 200, q.Status)
	require.NotEmpty(t, q.List())
	var mensah bool
	for _, e := range q.List() {
		require.Contains(t, m(e)["employee_name"], "Kwame")
		mensah = mensah || m(e)["employee_name"] == "Kwame Mensah"
	}
	require.True(t, mensah)
	// LIKE wildcards in the search are literal
	require.Empty(t, get(t, hr, "/admin/benefits/enrolments?q=%25").List())
	require.Empty(t, get(t, hr, "/admin/benefits/enrolments?q=a_b%27%20OR%201=1--").List())
	for _, e := range get(t, acme, "/admin/benefits/enrolments?limit=100").List() {
		require.NotContains(t, []any{"GHS", "KES", "CAD"}, m(e)["currency"], "another tenant has none of ours")
	}
}

func TestPremiumsReport(t *testing.T) {
	_, _, hr, acme := users(t)
	r := get(t, hr, "/admin/benefits/premiums")
	require.Equal(t, 200, r.Status, string(r.Body))
	j := r.JSON()
	require.NotEmpty(t, j["data"])
	sum := m(j["summary"])
	require.Equal(t, time.Now().Format("2006-01"), sum["period"])
	by := sum["by_currency"].([]any)
	require.GreaterOrEqual(t, len(by), 4, "naira, shilling, cedi and dollar entities")
	// the rows add up to the summary, per currency
	totals := map[string]float64{}
	for _, row := range j["data"].([]any) {
		x := m(row)
		require.Equal(t, x["employee_total_minor"].(float64)+x["employer_total_minor"].(float64), x["total_minor"])
		totals[x["currency"].(string)] += x["total_minor"].(float64)
	}
	for _, c := range by {
		require.Equal(t, totals[m(c)["currency"].(string)], m(c)["total_minor"])
	}
	require.Nil(t, sum["currency"], "no single currency when several are in use")
	// one entity gives a single currency summary
	ents := get(t, hr, "/admin/entities?limit=100")
	require.Equal(t, 200, ents.Status)
	for _, e := range ents.List() {
		if m(e)["code"] == "GACCEL" {
			one := get(t, hr, "/admin/benefits/premiums?entity_id="+m(e)["id"].(string))
			require.Equal(t, 200, one.Status, string(one.Body))
			require.Equal(t, "GHS", m(one.JSON()["summary"])["currency"])
		}
	}
	// an old month before anything started, and a future one
	require.Empty(t, get(t, hr, "/admin/benefits/premiums?month=2001-01").JSON()["data"])
	require.Equal(t, 200, get(t, hr, "/admin/benefits/premiums?month=2030-12").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/premiums?month=2026-13").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/premiums?month=junk").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/premiums?plan_id=junk").Status)
	require.Equal(t, 422, get(t, hr, "/admin/benefits/premiums?entity_id=junk").Status)
	for _, row := range get(t, acme, "/admin/benefits/premiums").JSON()["data"].([]any) {
		require.Contains(t, []any{"GBP", "NGN"}, m(row)["currency"], "another tenant only sees its own money")
	}
}

func TestIdempotentEnrol(t *testing.T) {
	tunde, _, _, _ := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	basic := plans(t, tunde)["Basic HMO"]
	key := "idem-" + testkit.Unique()
	do := func() *testkit.Resp {
		return testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/benefits/enrol", Token: tunde.Access, Headers: map[string]string{"Idempotency-Key": key}, Body: map[string]any{"plan_id": basic["id"]}})
	}
	a, b := do(), do()
	require.Equal(t, 201, a.Status, string(a.Body))
	require.Equal(t, 201, b.Status, string(b.Body))
	require.Equal(t, a.Data()["id"], b.Data()["id"])
}

func TestConcurrentEnrolIsSerialised(t *testing.T) {
	tunde, _, _, _ := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	ps := plans(t, tunde)
	ids := []string{ps["Basic HMO"]["id"].(string), ps["Gold HMO"]["id"].(string)}
	var wg sync.WaitGroup
	var bad int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": ids[i%2]})
			if r.Status != 201 {
				atomic.AddInt32(&bad, 1)
				t.Errorf("status %d %s", r.Status, r.Body)
			}
		}(i)
	}
	wg.Wait()
	require.Zero(t, bad)
	hmo := 0
	for _, e := range get(t, tunde, "/me/benefits").Data()["enrolments"].([]any) {
		if m(e)["category"] == "hmo" {
			hmo++
		}
	}
	require.Equal(t, 1, hmo, "exactly one live HMO enrolment after a race")
}

func TestSeedShape(t *testing.T) {
	tunde, kwame, hr, _ := users(t)
	// Kwame: Gold HMO with a spouse and two children, all verified, plus life cover
	b := get(t, kwame, "/me/benefits").Data()
	k := m(b["enrolment"])
	require.Equal(t, "Gold HMO", k["plan_name"])
	require.Equal(t, 3.0, k["dependants_count"])
	require.Equal(t, 0.0, k["documents_missing"])
	deps := get(t, kwame, "/me/dependants").List()
	rel := map[string]int{}
	for _, d := range deps {
		rel[m(d)["relationship"].(string)]++
		require.Equal(t, "verified", m(d)["document_status"])
	}
	require.Equal(t, map[string]int{"spouse": 1, "child": 2}, rel)
	// Tunde has chosen nothing and can enrol now
	reset(t, tunde)
	td := get(t, tunde, "/me/benefits").Data()
	require.Nil(t, td["enrolment"])
	require.Equal(t, true, td["can_enrol"])
	// about 93% of people are enrolled in HMO
	oe := get(t, hr, "/admin/benefits/open-enrolment").Data()
	require.NotNil(t, oe)
	pct := oe["enrolled_pct"].(float64)
	require.GreaterOrEqual(t, pct, 88.0)
	require.LessOrEqual(t, pct, 98.0)
	require.Greater(t, oe["dependants_verified_pct"], 50.0)
	// there is a mix of statuses for the admin page
	for _, s := range []string{"active", "pending", "cancelled"} {
		require.NotEmpty(t, get(t, hr, "/admin/benefits/enrolments?status="+s+"&limit=1").List(), s)
	}
	require.NotEmpty(t, get(t, hr, "/admin/benefits/dependants?status=submitted&limit=1").List())
	require.NotEmpty(t, get(t, hr, "/admin/benefits/dependants?status=missing&limit=1").List())
}

func TestSeedIsIdempotent(t *testing.T) {
	testkit.Boot(t)
	id := testkit.TenantID(t, "cray")
	count := func() (n [4]int) {
		require.NoError(t, core.WithTenantTx(context.Background(), id, func(c context.Context, db core.DBTX) error {
			return db.QueryRowContext(c, `SELECT (SELECT count(*) FROM benefit_plans), (SELECT count(*) FROM benefit_providers), (SELECT count(*) FROM benefit_enrolments WHERE source='seed'), (SELECT count(*) FROM benefit_dependants)`).Scan(&n[0], &n[1], &n[2], &n[3])
		}))
		return
	}
	before := count()
	require.Greater(t, before[2], 200)
	require.NoError(t, core.RunSeed(context.Background()))
	require.Equal(t, before, count())
}

func TestPayrollDeductionsAPI(t *testing.T) {
	tunde, kwame, hr, _ := users(t)
	reset(t, tunde)
	defer reset(t, tunde)
	testkit.Boot(t)
	tenant := testkit.TenantID(t, "cray")
	var gaccel, kwameEmp, tundeEmp uuid.UUID
	run := func(fn func(ctx context.Context, db core.DBTX)) {
		require.NoError(t, core.WithTenantTx(context.Background(), tenant, func(c context.Context, db core.DBTX) error { fn(c, db); return nil }))
	}
	run(func(ctx context.Context, db core.DBTX) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT e.entity_id, e.id FROM employees e WHERE e.work_email='kwame.mensah@cray.test'`).Scan(&gaccel, &kwameEmp))
		require.NoError(t, db.QueryRowContext(ctx, `SELECT e.id FROM employees e WHERE e.work_email='tunde.bello@cray.test'`).Scan(&tundeEmp))
	})
	thisMonth := time.Now().UTC().Format("2006-01")
	run(func(ctx context.Context, db core.DBTX) {
		ds, err := benefits.BenefitDeductions(ctx, db, gaccel, thisMonth)
		require.NoError(t, err)
		var codes []string
		var hmo *benefits.Deduction
		for i, d := range ds {
			require.Equal(t, "GHS", d.Currency)
			require.Equal(t, "BEN-"+strings.ToUpper(d.Category), d.Code)
			if d.EmployeeID == kwameEmp {
				codes = append(codes, d.Code)
				if d.Category == "hmo" {
					hmo = &ds[i]
				}
			}
			if i > 0 {
				require.LessOrEqual(t, ds[i-1].EmployeeID.String(), d.EmployeeID.String(), "ordered by employee")
			}
		}
		require.ElementsMatch(t, []string{"BEN-HMO", "BEN-LIFE"}, codes)
		require.NotNil(t, hmo)
		require.Equal(t, "Gold HMO", hmo.PlanName)
		require.Equal(t, int64(11000+3*8000), hmo.EmployeeAmountMinor, "base plus three dependants")
		require.Equal(t, int64(52000), hmo.EmployerAmountMinor)
		require.Nil(t, hmo.EndDate)
		for _, d := range ds {
			require.NotEqual(t, tundeEmp, d.EmployeeID, "nothing chosen, nothing deducted")
		}
		_, err = benefits.BenefitDeductions(ctx, db, gaccel, "2026-13")
		require.Error(t, err)
		_, err = benefits.BenefitDeductions(ctx, db, gaccel, "")
		require.Error(t, err)
		one, err := benefits.EmployeeDeductions(ctx, db, kwameEmp, thisMonth)
		require.NoError(t, err)
		require.Len(t, one, 2)
		// another entity's payroll never sees these rows
		other, err := benefits.BenefitDeductions(ctx, db, uuid.New(), thisMonth)
		require.NoError(t, err)
		require.Empty(t, other)
		// before the enrolment started nothing is due
		old, err := benefits.EmployeeDeductions(ctx, db, kwameEmp, "2001-01")
		require.NoError(t, err)
		require.Empty(t, old)
	})

	// a period is charged when the enrolment is in force on its last day
	basic := plans(t, tunde)["Basic HMO"]
	e := post(t, tunde, "/me/benefits/enrol", map[string]any{"plan_id": basic["id"]})
	require.Equal(t, 201, e.Status, string(e.Body))
	eff, err := time.Parse("2006-01-02", e.Data()["effective_date"].(string))
	require.NoError(t, err)
	prev := eff.AddDate(0, 0, -1).Format("2006-01")
	cur := eff.Format("2006-01")
	run(func(ctx context.Context, db core.DBTX) {
		a, err := benefits.EmployeeDeductions(ctx, db, tundeEmp, prev)
		require.NoError(t, err)
		require.Empty(t, a, "month before the start date")
		b, err := benefits.EmployeeDeductions(ctx, db, tundeEmp, cur)
		require.NoError(t, err)
		require.Len(t, b, 1)
		require.Equal(t, int64(basic["employee_premium_minor"].(float64)), b[0].EmployeeAmountMinor)
	})
	// cancelled before it starts: it never costs anything
	require.Equal(t, 200, post(t, tunde, "/me/benefits/enrolments/"+e.Data()["id"].(string)+"/cancel", map[string]any{}).Status)
	run(func(ctx context.Context, db core.DBTX) {
		b, err := benefits.EmployeeDeductions(ctx, db, tundeEmp, cur)
		require.NoError(t, err)
		require.Empty(t, b)
	})

	// termination ends live enrolments on the last day
	run(func(ctx context.Context, db core.DBTX) {
		var victim uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT en.employee_id FROM benefit_enrolments en JOIN employees e ON e.tenant_id=en.tenant_id AND e.id=en.employee_id
			WHERE en.status='active' AND en.effective_date < current_date - 30 AND e.work_email NOT IN ('kwame.mensah@cray.test','tunde.bello@cray.test') ORDER BY en.employee_id LIMIT 1`).Scan(&victim)
		require.NoError(t, err)
		last := time.Now().UTC().AddDate(0, 0, -3)
		require.NoError(t, core.Emit(ctx, db, tenant, core.DomainEvent{Name: "employee.terminated", ObjectType: "employee", ObjectID: victim,
			Payload: map[string]any{"employee_id": victim.String(), "last_day": last.Format("2006-01-02")}}))
		var live int
		var maxEnd time.Time
		require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status='active'), coalesce(max(end_date), 'epoch') FROM benefit_enrolments WHERE employee_id=$1 AND effective_date <= current_date - 30`, victim).Scan(&live, &maxEnd))
		require.Zero(t, live)
		require.Equal(t, last.Format("2006-01-02"), maxEnd.Format("2006-01-02"))
		// ignored payloads do no harm
		require.NoError(t, core.Emit(ctx, db, tenant, core.DomainEvent{Name: "employee.terminated", ObjectType: "employee", ObjectID: uuid.New(), Payload: map[string]any{"employee_id": "nope"}}))
	})
	_, _, _ = kwame, hr, kwame
}

var errRollback = fmt.Errorf("rollback")

// TestReseedFromScratch wipes the seeded benefit data inside a transaction, seeds again, checks the result is the
// same (the seed is deterministic and fast) and rolls back so the shared database is untouched.
func TestReseedFromScratch(t *testing.T) {
	testkit.Boot(t)
	id := testkit.TenantID(t, "cray")
	counts := func(ctx context.Context, db core.DBTX) (n [4]int) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM benefit_enrolments WHERE source='seed'), (SELECT count(*) FROM benefit_dependants), (SELECT count(*) FROM benefit_plans), (SELECT count(*) FROM benefit_open_enrolments)`).Scan(&n[0], &n[1], &n[2], &n[3]))
		return
	}
	err := core.WithTenantTx(context.Background(), id, func(ctx context.Context, db core.DBTX) error {
		before := counts(ctx, db)
		for _, q := range []string{`DELETE FROM benefit_enrolment_dependants`, `DELETE FROM benefit_enrolments WHERE source='seed'`, `DELETE FROM benefit_dependants WHERE name NOT LIKE 'Dep %'`} {
			if _, err := db.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		start := time.Now()
		require.NoError(t, benefits.New().Seed(ctx, db, core.SeedCtx{TenantID: id}))
		require.Less(t, time.Since(start), 20*time.Second)
		after := counts(ctx, db)
		require.Equal(t, before[0], after[0], "same enrolments")
		require.Equal(t, before[2], after[2], "plans are not duplicated")
		require.Equal(t, before[3], after[3], "windows are not duplicated")
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
}
