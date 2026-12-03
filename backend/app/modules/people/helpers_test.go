package people_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

var ipCounter int64

const pdfBytes = "%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n"

type tokens = testkit.Tokens

func hrTok(t *testing.T) string  { return testkit.Demo(t, "cray", "amina.okafor@cray.test").Access }
func empTok(t *testing.T) string { return testkit.Demo(t, "cray", "tunde.bello@cray.test").Access }
func mgrTok(t *testing.T) string { return testkit.Demo(t, "cray", "kwame.mensah@cray.test").Access }
func acmeTok(t *testing.T) string {
	return testkit.Demo(t, "acme", "admin@acme.test").Access
}

func get(t *testing.T, tok, path string) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Path: path, Token: tok})
}

func send(t *testing.T, method, tok, path string, body any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: tok, Body: body})
}

// multipartReq posts a multipart form with one file part and extra fields.
func multipartReq(t *testing.T, path, tok, filename, ctype string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	h := testkit.Boot(t)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		require.NoError(t, w.WriteField(k, v))
	}
	if filename != "\x00skip" {
		hd := make(textproto.MIMEHeader)
		hd.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
		if ctype != "" {
			hd.Set("Content-Type", ctype)
		}
		part, err := w.CreatePart(hd)
		require.NoError(t, err)
		_, err = part.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	req := httptest.NewRequest("POST", "/api/v1"+path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	n := atomic.AddInt64(&ipCounter, 1)
	req.RemoteAddr = fmt.Sprintf("10.%d.%d.%d:1234", 40+(n>>16)&0x0f, (n>>8)&0xff, n&0xff)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func rawGet(t *testing.T, tok, path string) *httptest.ResponseRecorder {
	t.Helper()
	h := testkit.Boot(t)
	req := httptest.NewRequest("GET", "/api/v1"+path, nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	n := atomic.AddInt64(&ipCounter, 1)
	req.RemoteAddr = fmt.Sprintf("10.%d.%d.%d:1234", 60+(n>>16)&0x0f, (n>>8)&0xff, n&0xff)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// meID returns the employee id of the signed-in demo user.
func meID(t *testing.T, tok string) string {
	r := get(t, tok, "/me/profile")
	require.Equal(t, 200, r.Status, string(r.Body))
	return str(r.Data(), "id")
}

// findPerson returns the first admin list row matching q.
func findPerson(t *testing.T, q string) map[string]any {
	r := get(t, hrTok(t), "/admin/people?limit=100&q="+q)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.NotEmpty(t, r.List(), q)
	return r.List()[0].(map[string]any)
}

var _ = http.StatusOK

func benchGet(b *testing.B, path string, admin bool) {
	email := "tunde.bello@cray.test"
	switch {
	case admin:
		email = "amina.okafor@cray.test"
	case strings.HasPrefix(path, "/team"):
		email = "kwame.mensah@cray.test"
	}
	tok := testkit.Demo(b, "cray", email).Access
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := testkit.Do(b, testkit.Req{Path: path, Token: tok})
		if r.Status != 200 {
			b.Fatalf("%s: %d %s", path, r.Status, r.Body)
		}
	}
}
