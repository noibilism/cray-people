package recruitment_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/lib/exprec/files"
	"crayhr/app/modules/recruitment"
	"crayhr/app/testkit"
)

func TestApplyHappyPathAndStorage(t *testing.T) {
	h := tok(t, "cray", hr) // first: boots the app and runs the seeds, which write their own files to the default store
	store := memStore(t)
	v := newVacancy(t, h, true, nil)
	email := newEmail()
	r := apply(t, "cray", v, applyFields(email), "", cvPart())
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, "received", r.Data()["status"])
	keys := store.Keys()
	require.Len(t, keys, 1)
	tid := testkit.TenantID(t, "cray").String()
	require.True(t, strings.HasPrefix(keys[0], "tenants/"+tid+"/recruitment/"), keys[0])
	require.NotContains(t, keys[0], "ada-cv", "original file name is never used")

	// shows up as an application at the first stage with a history row and an API relative CV link
	l := call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil)
	require.Equal(t, 200, l.Status)
	require.Len(t, l.List(), 1)
	a := l.List()[0].(map[string]any)
	require.Equal(t, "applied", a["stage"])
	require.Equal(t, "Ada Lovelace", a["candidate_name"])
	require.Equal(t, "/admin/recruitment/applications/"+a["id"].(string)+"/cv", a["cv_url"])
	d := call(t, "GET", appURL(a["id"].(string)), h, nil)
	require.Len(t, d.Data()["history"], 1)
	require.NotContains(t, string(d.Body), keys[0], "storage keys never leave the server")

	// the CV downloads as an attachment, sniffing disabled
	cv := testkit.Do(t, testkit.Req{Path: appURL(a["id"].(string), "cv"), Token: h})
	require.Equal(t, 200, cv.Status)
	require.Equal(t, tinyPDF, cv.Body)
	require.Contains(t, cv.Header.Get("Content-Disposition"), "attachment")
	require.Equal(t, "nosniff", cv.Header.Get("X-Content-Type-Options"))
	require.Equal(t, "application/pdf", cv.Header.Get("Content-Type"))
	// another tenant cannot fetch it
	ac := tok(t, "acme", acmeHR)
	require.Equal(t, 404, call(t, "GET", appURL(a["id"].(string), "cv"), ac, nil).Status)
	require.Equal(t, 404, call(t, "GET", appURL(a["id"].(string)), ac, nil).Status)
}

func TestApplyDuplicateDoesNotRevealHistory(t *testing.T) {
	store := memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	other := newVacancy(t, h, true, nil)
	email := newEmail()
	first := apply(t, "cray", v, applyFields(email), "", cvPart())
	require.Equal(t, 201, first.Status)
	require.Len(t, store.Keys(), 1)
	// same person, same vacancy: identical response, no second application, no second file
	dup := apply(t, "cray", v, applyFields(email), "", cvPart())
	require.Equal(t, first.Status, dup.Status)
	require.Equal(t, string(first.Body), string(dup.Body))
	require.Len(t, store.Keys(), 1)
	require.Len(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil).List(), 1)
	// same person on a different vacancy is a second application and looks the same to them
	second := apply(t, "cray", other, applyFields(email), "", cvPart())
	require.Equal(t, first.Status, second.Status)
	require.Equal(t, string(first.Body), string(second.Body))
	require.Len(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+other, h, nil).List(), 1)
	// case and padding of the email do not create a second candidate
	f := applyFields("  " + strings.ToUpper(email) + " ")
	again := apply(t, "cray", v, f, "", cvPart())
	require.Equal(t, 201, again.Status)
	require.Len(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil).List(), 1)
	// the stored candidate details are not overwritten by a later submission
	f2 := applyFields(email)
	f2["first_name"] = "Mallory"
	apply(t, "cray", v, f2, "", cvPart())
	l := call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil)
	require.Equal(t, "Ada", l.List()[0].(map[string]any)["first_name"])
}

func TestApplyHoneypot(t *testing.T) {
	store := memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	for _, field := range []string{"website", "company_url", "url", "homepage"} {
		f := applyFields(newEmail())
		f[field] = "http://spam.example"
		r := apply(t, "cray", v, f, "", cvPart())
		require.Equal(t, 201, r.Status, field)
		require.Equal(t, "received", r.Data()["status"])
	}
	require.Empty(t, store.Keys(), "honeypot hits store nothing")
	require.Empty(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil).List())
	// the QA probe posts JSON: it is refused, never a 5xx
	j := testkit.Do(t, testkit.Req{Method: "POST", Path: "/public/cray/vacancies/" + v + "/apply", Body: map[string]any{"first_name": "Bot", "website": "http://spam.example"}})
	require.Equal(t, 415, j.Status, string(j.Body))
}

func TestApplyValidation(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	closed := newVacancy(t, h, true, nil)
	call(t, "POST", "/admin/recruitment/vacancies/"+closed+"/close", h, nil)
	draft := newVacancy(t, h, false, nil)
	bigDoc := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("A"), 6<<20)...)
	zip := append([]byte("PK\x03\x04"), bytes.Repeat([]byte{0}, 64)...)
	cases := []struct {
		name   string
		vac    string
		fields map[string]string
		parts  []part
		want   int
	}{
		{"missing cv", v, applyFields(newEmail()), nil, 422},
		{"missing names", v, map[string]string{"email": newEmail()}, []part{cvPart()}, 422},
		{"bad email", v, applyFields("not-an-email"), []part{cvPart()}, 422},
		{"email with display name", v, applyFields("Bob <bob@example.test>"), []part{cvPart()}, 422},
		{"bad phone", v, func() map[string]string { f := applyFields(newEmail()); f["phone"] = "call me!"; return f }(), []part{cvPart()}, 422},
		{"unknown field", v, func() map[string]string { f := applyFields(newEmail()); f["stage"] = "hired"; return f }(), []part{cvPart()}, 422},
		{"exe as pdf", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv.exe", data: []byte("MZ\x90\x00")}}, 422},
		{"double extension", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv.php.pdf", data: tinyPDF}}, 422},
		{"pdf with wrong content", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv.pdf", data: []byte("<html><script>alert(1)</script></html>")}}, 422},
		{"zip named pdf", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv.pdf", data: zip}}, 422},
		{"svg", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv.svg", data: []byte(`<svg onload="alert(1)"/>`)}}, 422},
		{"empty file", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv.pdf", data: nil}}, 422},
		{"nul in name", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv\x00.pdf", data: tinyPDF}}, 400},
		{"too large", v, applyFields(newEmail()), []part{{name: "cv", filename: "cv.pdf", data: bigDoc}}, 413},
		{"closed vacancy", closed, applyFields(newEmail()), []part{cvPart()}, 404},
		{"draft vacancy", draft, applyFields(newEmail()), []part{cvPart()}, 404},
		{"unknown vacancy", "00000000-0000-0000-0000-000000000009", applyFields(newEmail()), []part{cvPart()}, 404},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := apply(t, "cray", c.vac, c.fields, "", c.parts...)
			require.Equal(t, c.want, r.Status, string(r.Body))
			require.NotContains(t, string(r.Body), "/tmp")
		})
	}
	require.Empty(t, call(t, "GET", "/admin/recruitment/applications?vacancy="+v, h, nil).List())
	// wrong tenant slug and a vacancy of another tenant
	require.Equal(t, 404, apply(t, "acme", v, applyFields(newEmail()), "", cvPart()).Status)
	require.Equal(t, 404, apply(t, "no-such-tenant-xyz", v, applyFields(newEmail()), "", cvPart()).Status)
	// no CV field name but a different file field
	r := apply(t, "cray", v, applyFields(newEmail()), "", part{name: "resume", filename: "cv.pdf", data: tinyPDF})
	require.Equal(t, 400, r.Status, string(r.Body))
}

func TestApplyRateLimits(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	// per email: the sixth attempt within the hour is refused, from any address
	email := newEmail()
	var last int
	for i := 0; i < 6; i++ {
		last = apply(t, "cray", v, applyFields(email), "", cvPart()).Status
	}
	require.Equal(t, 429, last)
	// per IP: one client address cannot spray applications
	ip := "198.51.100.77"
	limited := false
	for i := 0; i < 40; i++ {
		r := apply(t, "cray", v, applyFields(newEmail()), ip, cvPart())
		if r.Status == 429 {
			limited = true
			require.NotEmpty(t, r.Header.Get("Retry-After"))
			break
		}
	}
	require.True(t, limited, "per IP limit reached")
}

func TestPublicListShape(t *testing.T) {
	h := tok(t, "cray", hr)
	id := newVacancy(t, h, true, map[string]any{"employment_type": "contract", "work_mode": "remote"})
	l := callRaw(t, "GET", "/public/cray/vacancies?limit=100")
	require.Equal(t, 200, l.Status)
	tenant := l.JSON()["tenant"].(map[string]any)
	require.NotEmpty(t, tenant["name"])
	var item map[string]any
	for _, it := range l.List() {
		if it.(map[string]any)["id"] == id {
			item = it.(map[string]any)
		}
	}
	require.NotNil(t, item)
	for _, k := range []string{"title", "department", "location", "entity_name", "employment_type", "work_mode", "description", "requirements", "posted_at", "closes_at", "tenant_name"} {
		require.Contains(t, item, k)
	}
	// internal fields never leak
	for _, k := range []string{"applicants_count", "created_by", "version", "entity_id", "status"} {
		require.NotContains(t, item, k)
	}
	// anonymous callers cannot reach the admin surface
	require.Equal(t, 401, callRaw(t, "GET", "/admin/recruitment/vacancies").Status)
	_ = files.CV
}

// SEC-011: one address, one vacancy and one tenant are each bounded, so rotating emails does not store without limit.
func TestApplyAbuseLimits(t *testing.T) {
	memStore(t)
	h := tok(t, "cray", hr)
	v := newVacancy(t, h, true, nil)
	// per IP: 30 an hour (honeypot hits count, they cost the server a form parse)
	for i := 0; i < 30; i++ {
		f := applyFields(newEmail())
		f["website"] = "http://spam.example"
		require.Equal(t, 201, apply(t, "cray", v, f, "10.77.0.1", cvPart()).Status, "request %d", i)
	}
	over := apply(t, "cray", v, applyFields(newEmail()), "10.77.0.1", cvPart())
	require.Equal(t, 429, over.Status, string(over.Body))
	require.NotEmpty(t, over.Header.Get("Retry-After"))

	// per tenant per day: the other tenant has its own bucket; the first fresh application passes, the next is refused
	restore := recruitment.SetApplyCaps(1000, 1)
	ha := tok(t, "acme", acmeHR)
	v3 := newVacancy(t, ha, true, nil)
	require.Equal(t, 201, apply(t, "acme", v3, applyFields(newEmail()), "", cvPart()).Status)
	require.Equal(t, 429, apply(t, "acme", v3, applyFields(newEmail()), "", cvPart()).Status)
	restore()

	// per vacancy: fresh emails from fresh addresses still hit the vacancy cap
	restore = recruitment.SetApplyCaps(2, 100000)
	defer restore()
	v2 := newVacancy(t, h, true, nil)
	require.Equal(t, 201, apply(t, "cray", v2, applyFields(newEmail()), "", cvPart()).Status)
	require.Equal(t, 201, apply(t, "cray", v2, applyFields(newEmail()), "", cvPart()).Status)
	r := apply(t, "cray", v2, applyFields(newEmail()), "", cvPart())
	require.Equal(t, 429, r.Status, string(r.Body))
}
