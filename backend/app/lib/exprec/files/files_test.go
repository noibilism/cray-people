package files_test

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/lib/exprec/files"
)

var png = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89}

func TestExtensionOf(t *testing.T) {
	cases := []struct {
		name string
		want string
		ok   bool
	}{
		{"a.PNG", "png", true}, {"dir/../x.pdf", "pdf", true}, {`C:\tmp\cv.docx`, "docx", true}, {"", "", false}, {"noext", "", false},
		{"a.php.png", "", false}, {"a.exe", "exe", true}, {"bad\x00.png", "", false}, {strings.Repeat("a", 300) + ".png", "", false}, {"a\xff.png", "", false},
	}
	for _, c := range cases {
		got, err := files.ExtensionOf(c.name)
		if c.ok {
			require.NoError(t, err, c.name)
			require.Equal(t, c.want, got)
		} else {
			require.Error(t, err, c.name)
			require.True(t, files.IsRejection(err))
		}
	}
}

func TestKindCheck(t *testing.T) {
	up, err := files.Receipt.Check("r.png", png)
	require.NoError(t, err)
	require.Equal(t, "image/png", up.ContentType)
	require.Len(t, up.SHA256, 64)
	for name, c := range map[string]struct {
		file string
		data []byte
	}{
		"empty": {"a.png", nil}, "wrong ext": {"a.pdf", png}, "exe": {"a.png", []byte("MZ\x90\x00\x03")}, "disallowed": {"a.gif", png},
		"too big": {"a.png", append(append([]byte{}, png...), make([]byte, files.Receipt.MaxBytes)...)}, "text": {"a.png", []byte("hello world")},
	} {
		_, err := files.Receipt.Check(c.file, c.data)
		require.Error(t, err, name)
	}
	_, err = files.CV.Check("cv.pdf", []byte("%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\n%%EOF"))
	require.NoError(t, err)
	_, err = files.CV.Check("cv.pdf", []byte("%PDF-1.4\n1 0 obj<</JavaScript(app.alert(1))>>endobj\n%%EOF"))
	require.Error(t, err)
	files.SetScanner(scannerFunc(func([]byte) error { return errors.New("virus") }))
	_, err = files.Receipt.Check("r.png", png)
	require.Error(t, err)
	files.SetScanner(nil)
}

type scannerFunc func([]byte) error

func (f scannerFunc) Scan(b []byte) error { return f(b) }

func TestKeysAndStores(t *testing.T) {
	tid := uuid.New()
	k, err := files.NewKey(tid, "expenses", "png")
	require.NoError(t, err)
	require.Equal(t, tid.String(), files.TenantOf(k))
	k2, _ := files.NewKey(tid, "expenses", "png")
	require.NotEqual(t, k, k2)
	_, err = files.NewKey(tid, "other", "png")
	require.Error(t, err)
	_, err = files.NewKey(tid, "recruitment", "exe")
	require.Error(t, err)
	require.Equal(t, "", files.TenantOf("../../etc/passwd"))
	require.False(t, files.ValidKey("tenants/"+tid.String()+"/expenses/../x.png"))

	ctx := context.Background()
	for name, s := range map[string]files.Store{"mem": &files.MemStore{}, "local": &files.LocalStore{Root: t.TempDir()}} {
		require.NoError(t, s.Put(ctx, k, png), name)
		got, err := s.Get(ctx, k)
		require.NoError(t, err)
		require.Equal(t, png, got)
		require.NoError(t, s.Delete(ctx, k))
		_, err = s.Get(ctx, k)
		require.ErrorIs(t, err, files.ErrNotFound, name)
		require.NoError(t, s.Delete(ctx, k), name+" delete is idempotent")
		require.Error(t, s.Put(ctx, "../evil.png", png), name)
		_, err = s.Get(ctx, "../../etc/passwd")
		require.Error(t, err)
	}
	old := files.Default()
	files.SetStore(&files.MemStore{})
	require.NotNil(t, files.Default())
	files.SetStore(old)
}

func build(fields map[string]string, fileField, filename string, data []byte, extraFile bool) (*bytes.Buffer, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if fileField != "" {
		fw, _ := w.CreateFormFile(fileField, filename)
		_, _ = fw.Write(data)
		if extraFile {
			fw2, _ := w.CreateFormFile(fileField, "two.png")
			_, _ = fw2.Write(data)
		}
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func TestParseForm(t *testing.T) {
	spec := files.FormSpec{FileField: "file", MaxFile: 1024, MaxField: 20, Allowed: map[string]bool{"a": true}, MaxParts: 5}
	do := func(fields map[string]string, ff, fn string, data []byte, extra bool) (*files.Form, []string, error) {
		body, ct := build(fields, ff, fn, data, extra)
		r := httptest.NewRequest("POST", "/", body)
		r.Header.Set("Content-Type", ct)
		return files.ParseForm(r, spec)
	}
	f, unk, err := do(map[string]string{"a": "1", "zzz": "2"}, "file", "x.png", png, false)
	require.NoError(t, err)
	require.Equal(t, "1", f.Fields["a"])
	require.Equal(t, []string{"zzz"}, unk)
	require.Equal(t, "x.png", f.FileName)
	require.Equal(t, png, f.File)

	_, _, err = do(nil, "file", "x.png", make([]byte, 2000), false)
	require.ErrorIs(t, err, files.ErrTooLarge)
	_, _, err = do(map[string]string{"a": strings.Repeat("x", 50)}, "file", "x.png", png, false)
	require.Error(t, err)
	_, _, err = do(nil, "file", "x.png", png, true)
	require.Error(t, err)
	_, _, err = do(nil, "other", "x.png", png, false)
	require.Error(t, err)
	_, _, err = do(nil, "file", "bad\x00.png", png, false)
	require.Error(t, err)

	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"a":1}`))
	r.Header.Set("Content-Type", "application/json")
	_, _, err = files.ParseForm(r, spec)
	require.ErrorIs(t, err, files.ErrNotMultipart)

	// a form the framework already parsed is honoured with the same limits
	body, ct := build(map[string]string{"a": "1", "q": "2"}, "file", "p.png", png, false)
	r = httptest.NewRequest("POST", "/", body)
	r.Header.Set("Content-Type", ct)
	require.NoError(t, r.ParseMultipartForm(1<<20))
	f, unk, err = files.ParseForm(r, spec)
	require.NoError(t, err)
	require.Equal(t, "p.png", f.FileName)
	require.Equal(t, []string{"q"}, unk)
}
