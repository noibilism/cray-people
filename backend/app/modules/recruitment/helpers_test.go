package recruitment_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/files"
	"crayhr/app/testkit"
)

const (
	hr       = "amina.okafor@cray.test"
	employee = "tunde.bello@cray.test"
	acmeHR   = "admin@acme.test"
)

var tinyPDF = []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R/Size 4>>\n%%EOF\n")

func tok(t *testing.T, tenant, email string) string { return testkit.Demo(t, tenant, email).Access }

func call(t *testing.T, method, path, token string, body any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body})
}

func uniq(prefix string) string { return fmt.Sprintf("%s %s", prefix, testkit.Unique()) }

// newVacancy creates and optionally publishes a vacancy as HR.
func newVacancy(t *testing.T, token string, publish bool, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"title": uniq("T-Role"), "department": "Engineering", "location": "Lagos", "description": "Build things that matter.", "requirements": "Experience"}
	for k, v := range extra {
		body[k] = v
	}
	r := call(t, "POST", "/admin/recruitment/vacancies", token, body)
	require.Equal(t, 201, r.Status, string(r.Body))
	id := r.Data()["id"].(string)
	if publish {
		p := call(t, "POST", "/admin/recruitment/vacancies/"+id+"/publish", token, nil)
		require.Equal(t, 200, p.Status, string(p.Body))
	}
	return id
}

type part struct {
	name, filename, ctype string
	data                  []byte
}

// multipartBody builds a multipart body from text fields and file parts.
func multipartBody(fields map[string]string, parts ...part) ([]byte, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	for _, p := range parts {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, p.name, p.filename))
		ct := p.ctype
		if ct == "" {
			ct = "application/pdf"
		}
		h.Set("Content-Type", ct)
		pw, _ := w.CreatePart(h)
		_, _ = pw.Write(p.data)
	}
	_ = w.Close()
	return buf.Bytes(), w.FormDataContentType()
}

func applyFields(email string) map[string]string {
	return map[string]string{"first_name": "Ada", "last_name": "Lovelace", "email": email, "phone": "+234 801 234 5678", "location": "Lagos", "website": ""}
}

func apply(t *testing.T, tenant, vacancy string, fields map[string]string, ip string, parts ...part) *testkit.Resp {
	t.Helper()
	body, ct := multipartBody(fields, parts...)
	return testkit.Do(t, testkit.Req{Method: "POST", Path: "/public/" + tenant + "/vacancies/" + vacancy + "/apply", Raw: body, Headers: map[string]string{"Content-Type": ct}, IP: ip})
}

func cvPart() part { return part{name: "cv", filename: "ada-cv.pdf", data: tinyPDF} }

func newEmail() string { return fmt.Sprintf("cand-%s@example.test", testkit.Unique()) }

// applyOK submits a valid application and returns the new application id (found through the admin list).
func applyOK(t *testing.T, token, vacancy string) (appID, email string) {
	t.Helper()
	email = newEmail()
	r := apply(t, "cray", vacancy, applyFields(email), "", cvPart())
	require.Equal(t, 201, r.Status, string(r.Body))
	l := call(t, "GET", "/admin/recruitment/applications?vacancy="+vacancy+"&q="+email, token, nil)
	require.Equal(t, 200, l.Status, string(l.Body))
	items := l.List()
	require.Len(t, items, 1, string(l.Body))
	return items[0].(map[string]any)["id"].(string), email
}

func appURL(id string, rest ...string) string {
	p := "/admin/recruitment/applications/" + id
	for _, r := range rest {
		p += "/" + r
	}
	return p
}

func move(t *testing.T, token, id, stage string) *testkit.Resp {
	t.Helper()
	return call(t, "POST", appURL(id, "move"), token, map[string]any{"stage": stage})
}

func inTenant(t *testing.T, slug string, fn func(ctx context.Context, db core.DBTX, tenant uuid.UUID)) {
	t.Helper()
	testkit.Boot(t)
	ti, err := core.TenantBySlug(context.Background(), slug)
	require.NoError(t, err)
	require.NoError(t, core.WithTenantTx(context.Background(), ti.ID, func(c context.Context, db core.DBTX) error {
		fn(c, db, ti.ID)
		return nil
	}))
}

func count(t *testing.T, slug, q string, args ...any) int {
	t.Helper()
	var n int
	inTenant(t, slug, func(c context.Context, db core.DBTX, _ uuid.UUID) {
		require.NoError(t, db.QueryRowContext(c, q, args...).Scan(&n))
	})
	return n
}

func futureISO(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }

func memStore(t *testing.T) *files.MemStore {
	t.Helper()
	old := files.Default()
	m := &files.MemStore{}
	files.SetStore(m)
	t.Cleanup(func() { files.SetStore(old) })
	return m
}

type respT = testkit.Resp

func callRaw(t *testing.T, method, path string) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: method, Path: path})
}

func startDate() string { return time.Now().AddDate(0, 0, 30).Format("2006-01-02") }
