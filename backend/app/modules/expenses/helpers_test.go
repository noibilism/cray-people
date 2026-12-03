package expenses_test

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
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
	tunde  = "tunde.bello@cray.test" // employee, reports to Kwame
	kwame  = "kwame.mensah@cray.test"
	ngozi  = "ngozi.amadi@cray.test" // finance
	amina  = "amina.okafor@cray.test"
	owner  = "owner@cray.test"
	chidi  = "chidi.eze@cray.test"
	janeAc = "jane.doe@acme.test"
	adminA = "admin@acme.test"
)

var pngBytes = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0xda, 0x63, 0x64, 0x60, 0xf8, 0x5f, 0x0f, 0x00, 0x02, 0x87, 0x01, 0x80, 0xeb, 0x47, 0xba, 0x92, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}

var rnd = rand.New(rand.NewSource(time.Now().UnixNano()))

func tok(t testing.TB, tenant, email string) string { return testkit.Demo(t, tenant, email).Access }

func call(t testing.TB, method, path, token string, body any) *testkit.Resp {
	t.Helper()
	h := map[string]string{}
	if method != "GET" {
		h["Idempotency-Key"] = "t-" + testkit.Unique() + "-key" // mandatory on batch-pay (SEC-003)
	}
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body, Headers: h})
}

// weekday returns a past working day, daysAgo or earlier, as YYYY-MM-DD.
func weekday(daysAgo int) string {
	d := time.Now().UTC().AddDate(0, 0, -daysAgo)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d.Format("2006-01-02")
}

func saturday() string {
	d := time.Now().UTC().AddDate(0, 0, -3)
	for d.Weekday() != time.Saturday {
		d = d.AddDate(0, 0, -1)
	}
	return d.Format("2006-01-02")
}

// small is a unique amount under the receipt threshold and the meals limit (minor units, NGN).
func small() int64 { return 100000 + int64(rnd.Intn(300000))/100*100 + int64(rnd.Intn(97)+1)*100 }

func claimBody(over map[string]any) map[string]any {
	b := map[string]any{"category": "meals", "amount_minor": small(), "currency": "NGN", "date": weekday(5), "description": "Team lunch " + testkit.Unique(), "merchant": "Chicken Republic"}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func mkClaim(t testing.TB, token string, over map[string]any) string {
	t.Helper()
	r := call(t, "POST", "/me/expenses", token, claimBody(over))
	require.Equal(t, 201, r.Status, string(r.Body))
	return r.Data()["id"].(string)
}

func submit(t testing.TB, token, id string) *testkit.Resp {
	t.Helper()
	return call(t, "POST", "/me/expenses/"+id+"/submit", token, nil)
}

func mkSubmitted(t testing.TB, token string, over map[string]any) string {
	t.Helper()
	id := mkClaim(t, token, over)
	r := submit(t, token, id)
	require.Equal(t, 200, r.Status, string(r.Body))
	return id
}

func statusOf(t testing.TB, token, id string) string {
	t.Helper()
	r := call(t, "GET", "/me/expenses/"+id, token, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	return r.Data()["status"].(string)
}

// toFinanceApproved takes a fresh claim of Tunde's through manager and finance approval.
func toFinanceApproved(t testing.TB, over map[string]any) string {
	t.Helper()
	id := mkSubmitted(t, tok(t, "cray", tunde), over)
	require.Equal(t, 200, call(t, "POST", "/team/expenses/"+id+"/approve", tok(t, "cray", kwame), nil).Status)
	r := call(t, "POST", "/admin/expenses/"+id+"/approve", tok(t, "cray", ngozi), nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "finance_approved", r.Data()["status"])
	return id
}

type part struct {
	name, filename, ctype string
	data                  []byte
}

func upload(t testing.TB, token, claimID string, fields map[string]string, p part) *testkit.Resp {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	h := textproto.MIMEHeader{}
	name := p.name
	if name == "" {
		name = "file"
	}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, name, p.filename))
	ct := p.ctype
	if ct == "" {
		ct = "image/png"
	}
	h.Set("Content-Type", ct)
	pw, _ := w.CreatePart(h)
	_, _ = pw.Write(p.data)
	_ = w.Close()
	return testkit.Do(t, testkit.Req{Method: "POST", Path: "/me/expenses/" + claimID + "/receipts", Token: token, Raw: buf.Bytes(), Headers: map[string]string{"Content-Type": w.FormDataContentType()}})
}

func png() part { return part{filename: "receipt.png", data: pngBytes} }

func inTenant(t testing.TB, slug string, fn func(ctx context.Context, db core.DBTX, tenant uuid.UUID)) {
	t.Helper()
	testkit.Boot(t)
	ti, err := core.TenantBySlug(context.Background(), slug)
	require.NoError(t, err)
	require.NoError(t, core.WithTenantTx(context.Background(), ti.ID, func(c context.Context, db core.DBTX) error {
		fn(c, db, ti.ID)
		return nil
	}))
}

func count(t testing.TB, slug, q string, args ...any) int {
	t.Helper()
	var n int
	inTenant(t, slug, func(c context.Context, db core.DBTX, _ uuid.UUID) {
		require.NoError(t, db.QueryRowContext(c, q, args...).Scan(&n))
	})
	return n
}

func memStore(t testing.TB) *files.MemStore {
	t.Helper()
	old := files.Default()
	m := &files.MemStore{}
	files.SetStore(m)
	t.Cleanup(func() { files.SetStore(old) })
	return m
}

func hasFlag(flags any, f string) bool {
	arr, _ := flags.([]any)
	for _, x := range arr {
		if x == f {
			return true
		}
	}
	return false
}

func ids(list []any) []string {
	var out []string
	for _, it := range list {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func contains(list []any, id string) bool {
	for _, s := range ids(list) {
		if s == id {
			return true
		}
	}
	return false
}
