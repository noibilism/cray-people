package content_test

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/content"
	"crayhr/app/testkit"
)

func TestPolicyTransitionStateMachine(t *testing.T) {
	ok := map[[2]string]bool{
		{"draft", "published"}: true, {"draft", "archived"}: true, {"published", "archived"}: true, {"published", "published"}: true, {"archived", "published"}: true,
	}
	for _, from := range []string{"draft", "published", "archived", "bogus"} {
		for _, to := range []string{"draft", "published", "archived"} {
			require.Equal(t, ok[[2]string{from, to}], content.PolicyTransition(from, to), "%s -> %s", from, to)
		}
	}
}

func TestPolicyVersioningAcknowledgementAndAudit(t *testing.T) {
	a := login(t)
	title := "Versioned " + testkit.Unique()
	r := api(t, "POST", "/admin/policies", a.hr.Access, map[string]any{"title": title, "body": "v1 text", "owner": "Legal", "category": "Testing", "requires_acknowledgement": true, "publish": true, "change_note": "first"})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := idOf(r)
	require.Equal(t, "published", r.Data()["status"])
	require.EqualValues(t, 1, r.Data()["version"])

	// employees see it, with the body and a pending acknowledgement
	d := api(t, "GET", "/policies/"+id, a.emp.Access, nil)
	require.Equal(t, 200, d.Status, string(d.Body))
	require.Equal(t, "v1 text", d.Data()["body"])
	require.Nil(t, d.Data()["acknowledged_at"])
	require.NotNil(t, d.Data()["due_date"])
	require.Equal(t, true, d.Data()["requires_acknowledgement"])
	require.Contains(t, ids(api(t, "GET", "/policies?pending=true&limit=100", a.emp.Access, nil).List()), id)

	// acknowledge once; a repeat changes nothing; the admin list has exactly one entry
	a1 := api(t, "POST", "/policies/"+id+"/acknowledge", a.emp.Access, map[string]any{})
	require.Equal(t, 200, a1.Status, string(a1.Body))
	require.Equal(t, false, a1.Data()["already_acknowledged"])
	a2 := api(t, "POST", "/policies/"+id+"/acknowledge", a.emp.Access, map[string]any{})
	require.Equal(t, 200, a2.Status)
	require.Equal(t, true, a2.Data()["already_acknowledged"])
	require.Equal(t, a1.Data()["acknowledged_at"], a2.Data()["acknowledged_at"])
	acks := api(t, "GET", "/admin/policies/"+id+"/acknowledgements", a.hr.Access, nil)
	require.Equal(t, 200, acks.Status, string(acks.Body))
	require.Len(t, acks.List(), 1)
	require.Equal(t, "Tunde Bello", acks.List()[0].(map[string]any)["employee_name"])
	require.NotContains(t, ids(api(t, "GET", "/policies?pending=true&limit=100", a.emp.Access, nil).List()), id)
	require.True(t, auditHas(t, "content.policy.acknowledge", id))
	require.True(t, auditHas(t, "content.policy.create", id))
	require.True(t, auditHas(t, "content.policy.publish", id))

	// editing writes a draft: employees keep seeing v1 until it is published
	p := api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"body": "v2 text", "change_note": "tightened"})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, true, p.Data()["has_draft"])
	require.Equal(t, "v2 text", p.Data()["body"])
	require.Equal(t, "v1 text", p.Data()["published_body"])
	require.EqualValues(t, 1, p.Data()["version"])
	require.Equal(t, "v1 text", api(t, "GET", "/policies/"+id, a.emp.Access, nil).Data()["body"])
	// a second edit reuses the same draft
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"body": "v2 text, final"}).Status)
	pub := api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"publish": true})
	require.Equal(t, 200, pub.Status, string(pub.Body))
	require.EqualValues(t, 2, pub.Data()["version"])
	require.Equal(t, false, pub.Data()["has_draft"])
	require.Equal(t, "v2 text, final", api(t, "GET", "/policies/"+id, a.emp.Access, nil).Data()["body"])
	vs := api(t, "GET", "/policies/"+id, a.emp.Access, nil).Data()["versions"].([]any)
	require.Len(t, vs, 2)
	require.Equal(t, "superseded", vs[1].(map[string]any)["status"])
	// a new version needs a new acknowledgement and the previous one is not lost
	require.Nil(t, api(t, "GET", "/policies/"+id, a.emp.Access, nil).Data()["acknowledged_at"])
	require.Equal(t, 0, len(api(t, "GET", "/admin/policies/"+id+"/acknowledgements", a.hr.Access, nil).List()))
	old := api(t, "GET", "/admin/policies/"+id+"/acknowledgements?version=1", a.hr.Access, nil)
	require.Len(t, old.List(), 1, "the acknowledgement of v1 is kept")
	require.Equal(t, 409, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"publish": true}).Status, "nothing left to publish")
	require.Equal(t, 200, api(t, "POST", "/policies/"+id+"/acknowledge", a.emp.Access, map[string]any{}).Status)
	require.EqualValues(t, 1, api(t, "GET", "/admin/policies/"+id+"/acknowledgements?status=all&limit=1", a.hr.Access, nil).JSON()["page"].(map[string]any)["limit"])

	// pending list and percentage
	pend := api(t, "GET", "/admin/policies/"+id+"/acknowledgements?status=pending&limit=100", a.hr.Access, nil)
	require.Equal(t, 200, pend.Status, string(pend.Body))
	require.Greater(t, len(pend.List()), 50)
	for _, x := range pend.List() {
		require.Nil(t, x.(map[string]any)["acknowledged_at"])
	}
	next := pend.JSON()["page"].(map[string]any)["next_cursor"]
	require.NotNil(t, next)
	pg2 := api(t, "GET", "/admin/policies/"+id+"/acknowledgements?status=pending&limit=100&cursor="+next.(string), a.hr.Access, nil)
	require.Equal(t, 200, pg2.Status, string(pg2.Body))
	require.NotContains(t, ids2(pend.List(), "employee_id"), ids2(pg2.List(), "employee_id")[0])
	g := api(t, "GET", "/admin/policies/"+id, a.hr.Access, nil)
	require.EqualValues(t, 1, g.Data()["acknowledged_count"])
	require.Greater(t, g.Data()["audience_count"], float64(200))
	require.Equal(t, 422, api(t, "GET", "/admin/policies/"+id+"/acknowledgements?status=weird", a.hr.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/policies/"+id+"/acknowledgements?version=0", a.hr.Access, nil).Status)

	// archive hides it from employees; restore brings it back; archived policies are read only
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"status": "archived"}).Status)
	require.Equal(t, 404, api(t, "GET", "/policies/"+id, a.emp.Access, nil).Status)
	require.Equal(t, 404, api(t, "POST", "/policies/"+id+"/acknowledge", a.emp.Access, map[string]any{}).Status)
	require.Equal(t, 409, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"body": "nope"}).Status)
	require.Equal(t, 409, api(t, "POST", "/admin/policies/"+id+"/remind", a.hr.Access, nil).Status)
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"status": "published"}).Status)
	require.Equal(t, 200, api(t, "GET", "/policies/"+id, a.emp.Access, nil).Status)
	// a published policy can not be deleted
	require.Equal(t, 409, api(t, "DELETE", "/admin/policies/"+id, a.hr.Access, nil).Status)
}

func ids2(items []any, key string) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.(map[string]any)[key].(string))
	}
	return out
}

func TestPolicyDraftsDeletionAndValidation(t *testing.T) {
	a := login(t)
	r := api(t, "POST", "/admin/policies", a.hr.Access, map[string]any{"title": "Draft " + testkit.Unique(), "body": "x"})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := idOf(r)
	require.Equal(t, "draft", r.Data()["status"])
	require.EqualValues(t, 0, r.Data()["version"])
	// drafts are invisible to employees
	require.Equal(t, 404, api(t, "GET", "/policies/"+id, a.emp.Access, nil).Status)
	require.NotContains(t, ids(api(t, "GET", "/policies?limit=100", a.emp.Access, nil).List()), id)
	require.Equal(t, 409, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"status": "published"}).Status, "needs publish:true the first time")
	require.Equal(t, 200, api(t, "GET", "/admin/policies?status=draft&limit=100", a.hr.Access, nil).Status)
	require.Equal(t, 204, api(t, "DELETE", "/admin/policies/"+id, a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "DELETE", "/admin/policies/"+id, a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "GET", "/admin/policies/"+id, a.hr.Access, nil).Status)
	require.True(t, auditHas(t, "content.policy.delete", id))

	bad := func(m map[string]any) {
		t.Helper()
		x := api(t, "POST", "/admin/policies", a.hr.Access, m)
		require.Equal(t, 422, x.Status, "%v -> %s", m, x.Body)
	}
	bad(map[string]any{})
	bad(map[string]any{"title": "  "})
	bad(map[string]any{"title": "x", "kind": "memo"})
	bad(map[string]any{"title": "x", "ack_due_days": 0 + 400})
	bad(map[string]any{"title": "x", "review_date": "next week"})
	bad(map[string]any{"title": "x", "tenant_id": uuid.NewString()})
	bad(map[string]any{"title": "x", "status": "published"})
	bad(map[string]any{"title": "nul\x00"})
	bad(map[string]any{"title": "x", "audience": map[string]any{"department_ids": []string{uuid.NewString()}}})
	bad(map[string]any{"title": strings.Repeat("t", 201)})
	// a 12 MB body is refused before it reaches the database
	big := api(t, "POST", "/admin/policies", a.hr.Access, map[string]any{"title": "big", "body": strings.Repeat("a", 12<<20)})
	require.GreaterOrEqual(t, big.Status, 400)
	require.Less(t, big.Status, 500)
	// 200 KB limit on the text itself
	require.Equal(t, 422, api(t, "POST", "/admin/policies", a.hr.Access, map[string]any{"title": "big", "body": strings.Repeat("a", 200001)}).Status)
	// patch validation
	pid := newPolicy(t, a.hr.Access, nil)
	for _, m := range []map[string]any{{"title": " "}, {"status": "draft"}, {"ack_due_days": 500}, {"review_date": "soon"}, {"nope": 1}, {"category": " "}} {
		x := api(t, "PATCH", "/admin/policies/"+pid, a.hr.Access, m)
		require.Equal(t, 422, x.Status, "%v -> %s", m, x.Body)
	}
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+pid, a.hr.Access, map[string]any{"review_date": "2030-01-01", "owner": "Ops", "ack_due_days": 30, "requires_acknowledgement": false}).Status)
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+pid, a.hr.Access, map[string]any{"review_date": ""}).Status)
	require.Equal(t, 404, api(t, "PATCH", "/admin/policies/"+uuid.NewString(), a.hr.Access, map[string]any{"title": "x"}).Status)
	require.Equal(t, 404, api(t, "PATCH", "/admin/policies/nope", a.hr.Access, map[string]any{"title": "x"}).Status)
	// documents are listed apart from policies
	doc := newPolicy(t, a.hr.Access, map[string]any{"kind": "document", "requires_acknowledgement": false})
	require.Contains(t, ids(api(t, "GET", "/policies?kind=document&limit=100", a.emp.Access, nil).List()), doc)
	require.NotContains(t, ids(api(t, "GET", "/policies?kind=policy&limit=100", a.emp.Access, nil).List()), doc)
	require.Equal(t, 422, api(t, "GET", "/policies?kind=memo", a.emp.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/policies?status=weird", a.hr.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/policies?kind=weird", a.hr.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/policies?cursor=!!", a.emp.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/policies?cursor=!!", a.hr.Access, nil).Status)
	// acknowledging a document that needs no acknowledgement is allowed and harmless
	require.Equal(t, 200, api(t, "POST", "/policies/"+doc+"/acknowledge", a.emp.Access, map[string]any{}).Status)
}

func TestPolicyAccessControlAudienceAndTenantIsolation(t *testing.T) {
	a := login(t)
	tundeEmp := employeeOf(t, tenant, "tunde.bello@cray.test")
	ent, _ := entityOf(t, tenant, tundeEmp)
	other := otherEntity(t, ent)
	id := newPolicy(t, a.hr.Access, map[string]any{"audience": map[string]any{"entity_ids": []string{other.String()}}})
	// not addressed to Tunde: invisible everywhere
	require.Equal(t, 404, api(t, "GET", "/policies/"+id, a.emp.Access, nil).Status)
	require.Equal(t, 404, api(t, "POST", "/policies/"+id+"/acknowledge", a.emp.Access, map[string]any{}).Status)
	require.NotContains(t, ids(api(t, "GET", "/policies?limit=100", a.emp.Access, nil).List()), id)
	require.NotContains(t, string(api(t, "GET", "/search?q=Policy", a.emp.Access, nil).Body), id)
	g := api(t, "GET", "/admin/policies/"+id, a.hr.Access, nil)
	require.Equal(t, []any{other.String()}, g.Data()["audience"].(map[string]any)["entity_ids"])
	// the audience count only covers the targeted entity
	var inOther int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM employees WHERE entity_id=$1 AND status<>'terminated'`, other).Scan(&inOther)
	})
	require.EqualValues(t, inOther, g.Data()["audience_count"])
	// Acme can neither read nor administer Cray's policy
	for _, c := range []struct{ m, p string }{{"GET", "/policies/" + id}, {"POST", "/policies/" + id + "/acknowledge"}} {
		require.Equal(t, 404, api(t, c.m, c.p, a.acmeEmp.Access, map[string]any{}).Status, c.m+" "+c.p)
	}
	for _, c := range []struct{ m, p string }{{"GET", "/admin/policies/" + id}, {"PATCH", "/admin/policies/" + id}, {"DELETE", "/admin/policies/" + id},
		{"GET", "/admin/policies/" + id + "/acknowledgements"}, {"POST", "/admin/policies/" + id + "/remind"}} {
		require.Equal(t, 404, api(t, c.m, c.p, a.acme.Access, map[string]any{"title": "x"}).Status, c.m+" "+c.p)
	}
	require.Equal(t, 404, upload(t, "/admin/policies/"+id+"/file", a.acme.Access, "a.pdf", "application/pdf", pdf(10)).Status)
	require.NotContains(t, string(api(t, "GET", "/admin/policies?limit=100", a.acme.Access, nil).Body), id)
	// permissions and authentication on every admin route
	for _, c := range []struct{ m, p string }{{"GET", "/admin/policies"}, {"POST", "/admin/policies"}, {"GET", "/admin/policies/" + id}, {"PATCH", "/admin/policies/" + id},
		{"DELETE", "/admin/policies/" + id}, {"GET", "/admin/policies/" + id + "/acknowledgements"}, {"POST", "/admin/policies/" + id + "/remind"}, {"POST", "/admin/policies/" + id + "/file"}} {
		require.Equal(t, 401, api(t, c.m, c.p, "", map[string]any{}).Status, c.m+" "+c.p)
		require.Equal(t, 403, api(t, c.m, c.p, a.emp.Access, map[string]any{}).Status, c.m+" "+c.p)
		require.Equal(t, 403, api(t, c.m, c.p, a.it.Access, map[string]any{}).Status, c.m+" "+c.p+" as IT without content:manage")
	}
	for _, p := range []string{"/policies", "/policies/" + id, "/search?q=a", "/feed/widgets"} {
		require.Equal(t, 401, api(t, "GET", p, "", nil).Status, p)
	}
	require.Equal(t, 401, api(t, "POST", "/policies/"+id+"/acknowledge", "", map[string]any{}).Status)
	// a login without an employee record cannot acknowledge
	email, pw := testkit.NewUser(t, tenant, "employee")
	tk := testkit.Login(t, tenant, email, pw)
	pub := newPolicy(t, a.hr.Access, nil)
	require.Equal(t, 403, api(t, "POST", "/policies/"+pub+"/acknowledge", tk.Access, map[string]any{}).Status)
	require.Equal(t, 200, api(t, "GET", "/policies/"+pub, tk.Access, nil).Status)
}

func TestConcurrentAcknowledgementsCountOnce(t *testing.T) {
	a := login(t)
	id := newPolicy(t, a.hr.Access, nil)
	done := make(chan int, 8)
	for i := 0; i < 8; i++ {
		go func() { done <- api(t, "POST", "/policies/"+id+"/acknowledge", a.emp.Access, map[string]any{}).Status }()
	}
	for i := 0; i < 8; i++ {
		require.Equal(t, 200, <-done)
	}
	require.Len(t, api(t, "GET", "/admin/policies/"+id+"/acknowledgements", a.hr.Access, nil).List(), 1)
}

func TestPolicyFilesUploadAndSignedDownload(t *testing.T) {
	a := login(t)
	mem := newMemStore()
	content.SetStorage(mem)
	id := newPolicy(t, a.hr.Access, map[string]any{"body": "see attachment"})
	tundeTenant := testkit.TenantID(t, tenant)

	up := upload(t, "/admin/policies/"+id+"/file", a.hr.Access, "../../etc/Handbook v1.pdf", "application/pdf", pdf(100))
	require.Equal(t, 201, up.Status, string(up.Body))
	require.Equal(t, "application/pdf", up.Data()["content_type"])
	name := up.Data()["file_name"].(string)
	require.NotContains(t, name, "/")
	require.NotContains(t, name, "..")
	keys := mem.keys()
	require.Len(t, keys, 1)
	require.True(t, strings.HasPrefix(keys[0], "tenants/"+tundeTenant.String()+"/policies/"), keys[0])
	require.True(t, strings.HasSuffix(keys[0], ".pdf"))
	require.NotContains(t, keys[0], "Handbook", "the storage name is random, never the client's")
	// the file belongs to the draft until published
	require.Nil(t, api(t, "GET", "/policies/"+id, a.emp.Access, nil).Data()["file_url"])
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"publish": true}).Status)
	d := api(t, "GET", "/policies/"+id, a.emp.Access, nil)
	require.Equal(t, 200, d.Status, string(d.Body))
	fileURL := d.Data()["file_url"].(string)
	require.NotEmpty(t, fileURL)
	require.Equal(t, name, d.Data()["file_name"])
	path := strings.TrimPrefix(fileURL, "/api/v1")

	dl := testkit.Do(t, testkit.Req{Path: path, Token: a.emp.Access})
	require.Equal(t, 200, dl.Status, string(dl.Body))
	require.True(t, bytes.HasPrefix(dl.Body, []byte("%PDF-")))
	require.Equal(t, "application/pdf", dl.Header.Get("Content-Type"))
	require.Equal(t, "nosniff", dl.Header.Get("X-Content-Type-Options"))
	require.Contains(t, dl.Header.Get("Content-Disposition"), "attachment")
	require.Contains(t, dl.Header.Get("Cache-Control"), "no-store")
	require.True(t, auditHas(t, "content.policy.file_download", id))

	// the link only works for the person it was issued to, signed, and unexpired
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: path, Token: a.hr.Access}).Status+0, "somebody else's link")
	u, _ := url.Parse(path)
	q := u.Query()
	q.Set("sig", strings.Repeat("0", 64))
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: u.Path + "?" + q.Encode(), Token: a.emp.Access}).Status, "tampered signature")
	q = u.Query()
	q.Set("exp", "1")
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: u.Path + "?" + q.Encode(), Token: a.emp.Access}).Status, "expired")
	q = u.Query()
	q.Set("exp", "99999999999")
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: u.Path + "?" + q.Encode(), Token: a.emp.Access}).Status, "a far future expiry is not honoured")
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: u.Path, Token: a.emp.Access}).Status, "unsigned")
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: path}).Status)
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: path, Token: a.acmeEmp.Access}).Status, "another tenant")
	// content managers get their own signed link from the admin view
	ad := api(t, "GET", "/admin/policies/"+id, a.hr.Access, nil)
	adminPath := strings.TrimPrefix(ad.Data()["file_url"].(string), "/api/v1")
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: adminPath, Token: a.hr.Access}).Status)

	// once archived the file is no longer served to employees
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"status": "archived"}).Status)
	d2 := testkit.Do(t, testkit.Req{Path: path, Token: a.emp.Access})
	require.Equal(t, 404, d2.Status)

	// upload abuse
	fresh := newPolicy(t, a.hr.Access, map[string]any{"publish": false})
	for _, c := range []struct {
		name, ctype string
		data        []byte
	}{
		{"evil.exe", "application/octet-stream", []byte("MZ\x90\x00")},
		{"evil.pdf", "application/pdf", []byte("MZ\x90\x00 not a pdf")},                                     // extension lies about content
		{"evil.html", "text/html", []byte("<script>alert(1)</script>")},                                     // not allowed
		{"report.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", pdf(10)}, // wrong container
		{"empty.pdf", "application/pdf", nil},
		{"noext", "application/pdf", pdf(10)},
	} {
		r := upload(t, "/admin/policies/"+fresh+"/file", a.hr.Access, c.name, c.ctype, c.data)
		require.Contains(t, []int{415, 422}, r.Status, "%s -> %d %s", c.name, r.Status, r.Body)
	}
	huge := upload(t, "/admin/policies/"+fresh+"/file", a.hr.Access, "huge.pdf", "application/pdf", pdf(11<<20))
	require.Contains(t, []int{413, 422}, huge.Status, string(huge.Body))
	require.Equal(t, 415, api(t, "POST", "/admin/policies/"+fresh+"/file", a.hr.Access, map[string]any{"file": "x"}).Status)
	require.Equal(t, 403, upload(t, "/admin/policies/"+fresh+"/file", a.emp.Access, "a.pdf", "application/pdf", pdf(10)).Status)
	require.Equal(t, 404, upload(t, "/admin/policies/"+uuid.NewString()+"/file", a.hr.Access, "a.pdf", "application/pdf", pdf(10)).Status)
	require.Len(t, mem.keys(), 1, "rejected uploads leave nothing behind")
	// deleting a never published policy removes its files
	ok := upload(t, "/admin/policies/"+fresh+"/file", a.hr.Access, "a.pdf", "application/pdf", pdf(10))
	require.Equal(t, 201, ok.Status, string(ok.Body))
	require.Len(t, mem.keys(), 2)
	require.Equal(t, 204, api(t, "DELETE", "/admin/policies/"+fresh, a.hr.Access, nil).Status)
	require.Len(t, mem.keys(), 1)
	// clean up for later tests
	content.SetStorage(nil)
}

func TestPolicyRemindersManualAndSweep(t *testing.T) {
	a := login(t)
	title := "Remind " + testkit.Unique()
	id := newPolicy(t, a.hr.Access, map[string]any{"title": title})
	before := notificationCount(t, "policy.reminder", "%"+title)
	r := api(t, "POST", "/admin/policies/"+id+"/remind", a.hr.Access, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Greater(t, r.Data()["reminded"], float64(200), "everybody who has not signed is counted")
	require.Greater(t, notificationCount(t, "policy.reminder", "%"+title), before, "employees with a login received it")
	require.Equal(t, 409, api(t, "POST", "/admin/policies/"+id+"/remind", a.hr.Access, nil).Status, "not twice within an hour")
	// a policy that needs no acknowledgement is not chased
	plain := newPolicy(t, a.hr.Access, map[string]any{"requires_acknowledgement": false})
	require.Equal(t, 409, api(t, "POST", "/admin/policies/"+plain+"/remind", a.hr.Access, nil).Status)
	require.True(t, auditHas(t, "content.policy.remind", id))

	// the sweep chases overdue policies once per week
	od := newPolicy(t, a.hr.Access, map[string]any{"title": "Overdue " + testkit.Unique()})
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `UPDATE policies SET published_at = now() - interval '40 days', last_reminded_at = NULL WHERE id=$1`, od)
		return err
	})
	n, err := content.RunReminderSweep(context.Background())
	require.NoError(t, err)
	require.Positive(t, n)
	var stamped *time.Time
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT last_reminded_at FROM policies WHERE id=$1`, od).Scan(&stamped)
	})
	require.NotNil(t, stamped)
	n2, err := content.RunReminderSweep(context.Background())
	require.NoError(t, err)
	var again *time.Time
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT last_reminded_at FROM policies WHERE id=$1`, od).Scan(&again)
	})
	require.Equal(t, stamped.UnixMicro(), again.UnixMicro(), "the second sweep leaves it alone")
	_ = n2
}

func TestSeededPoliciesHaveAcknowledgementSpread(t *testing.T) {
	a := login(t)
	l := api(t, "GET", "/admin/policies?status=published&limit=100", a.hr.Access, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	seeded := map[string]bool{"Code of Conduct": true, "Anti-Bribery and Corruption": true, "Data Protection and Privacy": true, "Information Security": true,
		"Acceptable Use of Devices": true, "Remote and Hybrid Working": true, "Leave and Time Off": true, "Expense and Travel": true, "Whistleblowing": true,
		"Gifts and Hospitality": true, "Health and Safety": true, "Social Media": true, "Conflict of Interest": true, "Anti-Harassment and Dignity at Work": true}
	seen := 0
	for _, x := range l.List() {
		m := x.(map[string]any)
		if !seeded[m["title"].(string)] {
			continue
		}
		seen++
		pct := m["acknowledged_pct"].(float64)
		require.GreaterOrEqual(t, pct, 70.0, "%v", m["title"])
		require.LessOrEqual(t, pct, 100.0, "%v", m["title"])
	}
	require.Equal(t, len(seeded), seen)
	all := api(t, "GET", "/admin/policies?limit=100", a.hr.Access, nil)
	require.GreaterOrEqual(t, len(all.List()), 25)
	statuses := map[string]bool{}
	for _, x := range all.List() {
		statuses[x.(map[string]any)["status"].(string)] = true
	}
	for _, s := range []string{"published", "draft", "archived"} {
		require.True(t, statuses[s], s)
	}
	// Tunde has something waiting to be signed
	require.NotEmpty(t, api(t, "GET", "/policies?pending=true", a.emp.Access, nil).List())
	// and Acme has its own small library
	ac := api(t, "GET", "/admin/policies?limit=100", a.acme.Access, nil)
	require.Equal(t, 200, ac.Status)
	require.NotEmpty(t, ac.List())
	require.Less(t, len(ac.List()), 25)
}

func TestLocalStorageKeepsFilesUnderTheTenantPath(t *testing.T) {
	a := login(t)
	dir := t.TempDir()
	t.Setenv("STORAGE_DIR", dir)
	content.SetStorage(nil) // forget any earlier backend so STORAGE_DIR is read again
	defer content.SetStorage(nil)
	id := newPolicy(t, a.hr.Access, map[string]any{"publish": false})
	up := upload(t, "/admin/policies/"+id+"/file", a.hr.Access, "Plan.pdf", "application/pdf", pdf(50))
	require.Equal(t, 201, up.Status, string(up.Body))
	tid := testkit.TenantID(t, tenant)
	matches, err := filepath.Glob(filepath.Join(dir, "tenants", tid.String(), "policies", "*.pdf"))
	require.NoError(t, err)
	require.Len(t, matches, 1)
	require.NotContains(t, matches[0], "Plan")
	st, err := os.Stat(matches[0])
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), st.Mode().Perm())
	// publish and download through the signed link
	require.Equal(t, 200, api(t, "PATCH", "/admin/policies/"+id, a.hr.Access, map[string]any{"publish": true}).Status)
	link := api(t, "GET", "/policies/"+id, a.emp.Access, nil).Data()["file_url"].(string)
	dl := testkit.Do(t, testkit.Req{Path: strings.TrimPrefix(link, "/api/v1"), Token: a.emp.Access})
	require.Equal(t, 200, dl.Status)
	require.True(t, bytes.HasPrefix(dl.Body, []byte("%PDF-")))
	// the file row exists but the bytes were removed behind our back: a clean 404, not a 500
	require.NoError(t, os.Remove(matches[0]))
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: strings.TrimPrefix(link, "/api/v1"), Token: a.emp.Access}).Status)
	// deleting the policy is refused once published; a draft with a file removes the bytes
	d := newPolicy(t, a.hr.Access, map[string]any{"publish": false})
	require.Equal(t, 201, upload(t, "/admin/policies/"+d+"/file", a.hr.Access, "x.pdf", "application/pdf", pdf(5)).Status)
	m2, _ := filepath.Glob(filepath.Join(dir, "tenants", tid.String(), "policies", "*.pdf"))
	require.Len(t, m2, 1)
	require.Equal(t, 204, api(t, "DELETE", "/admin/policies/"+d, a.hr.Access, nil).Status)
	m3, _ := filepath.Glob(filepath.Join(dir, "tenants", tid.String(), "policies", "*.pdf"))
	require.Empty(t, m3)
}

func TestPendingAcknowledgementsAPI(t *testing.T) {
	a := login(t)
	tunde := employeeOf(t, tenant, "tunde.bello@cray.test")
	var before, after int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		var err error
		before, err = content.PendingAcknowledgements(ctx, db, testkit.TenantID(t, tenant), tunde)
		return err
	})
	require.Positive(t, before)
	newPolicy(t, a.hr.Access, nil)
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		var err error
		after, err = content.PendingAcknowledgements(ctx, db, testkit.TenantID(t, tenant), tunde)
		return err
	})
	require.Equal(t, before+1, after)
}
