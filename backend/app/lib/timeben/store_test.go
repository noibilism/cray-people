package timeben

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func file(t *testing.T, name string, data []byte) (multipart.File, *multipart.FileHeader) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", name)
	require.NoError(t, err)
	_, _ = fw.Write(data)
	require.NoError(t, w.Close())
	r := httptest.NewRequest(http.MethodPost, "/", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	require.NoError(t, r.ParseMultipartForm(1<<20))
	f, h, err := r.FormFile("file")
	require.NoError(t, err)
	return f, h
}

var pdf = []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF\n")
var png = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 32)...)

func TestSaveReadRemove(t *testing.T) {
	t.Setenv("STORAGE_DIR", t.TempDir())
	tenant, owner := uuid.New(), uuid.New()
	f, h := file(t, "My Note.PDF", pdf)
	st, err := Save(tenant, "leave", owner, f, h)
	require.NoError(t, err)
	require.Equal(t, "application/pdf", st.ContentType)
	require.Equal(t, int64(len(pdf)), st.Size)
	require.True(t, strings.HasPrefix(st.Key, "tenants/"+tenant.String()+"/leave/"+owner.String()+"/"))
	require.True(t, strings.HasSuffix(st.Key, ".pdf"))
	require.NotContains(t, st.Key, "Note", "the client's name is never part of the path")
	require.Equal(t, "My Note.PDF", st.OrigName)

	got, err := Read(tenant, st.Key)
	require.NoError(t, err)
	require.Equal(t, pdf, got)
	// another tenant cannot read it, and traversal is refused
	_, err = Read(uuid.New(), st.Key)
	require.Error(t, err)
	_, err = Read(tenant, "tenants/"+tenant.String()+"/../../etc/passwd")
	require.Error(t, err)
	_, err = Read(tenant, "/etc/passwd")
	require.Error(t, err)

	f2, h2 := file(t, "scan.png", png)
	st2, err := Save(tenant, "leave", owner, f2, h2)
	require.NoError(t, err)
	require.Equal(t, "image/png", st2.ContentType)

	Remove(uuid.New(), st.Key) // wrong tenant: nothing happens
	_, err = Read(tenant, st.Key)
	require.NoError(t, err)
	Remove(tenant, st.Key)
	_, err = Read(tenant, st.Key)
	require.Error(t, err)
	Remove(tenant, "../../outside")
}

func TestSaveRejects(t *testing.T) {
	t.Setenv("STORAGE_DIR", t.TempDir())
	tenant, owner := uuid.New(), uuid.New()
	cases := map[string][]byte{"a.exe": pdf, "a.pdf": []byte("MZ not a pdf"), "a.png": pdf, "a.jpg": png, "empty.pdf": nil, "noext": pdf}
	for name, data := range cases {
		f, h := file(t, name, data)
		_, err := Save(tenant, "leave", owner, f, h)
		var bad ErrBadFile
		require.ErrorAs(t, err, &bad, name)
		require.NotEmpty(t, bad.Error())
	}
	big := append(append([]byte{}, pdf...), bytes.Repeat([]byte("a"), MaxUploadBytes)...)
	f, h := file(t, "big.pdf", big)
	_, err := Save(tenant, "leave", owner, f, h)
	require.ErrorAs(t, err, new(ErrBadFile))
	entries, _ := os.ReadDir(Root())
	require.Empty(t, entries, "nothing is written for refused files")
}

func TestSafeNameAndSeedFile(t *testing.T) {
	for in, want := range map[string]string{"../../etc/passwd": "passwd", `C:\temp\x.pdf`: "x.pdf", "a\x00b.pdf": "ab.pdf", "  spaced  .pdf": "spaced  .pdf"} {
		got := SafeName(in)
		require.NotContains(t, got, "/")
		require.NotContains(t, got, `\`)
		require.NotContains(t, got, "\x00")
		_ = want
	}
	require.Equal(t, "document", SafeName(""))
	require.Equal(t, "document", SafeName(".."))
	require.LessOrEqual(t, len(SafeName(strings.Repeat("a", 500)+".pdf")), 120)
	t.Setenv("STORAGE_DIR", t.TempDir())
	tenant := uuid.New()
	k1, err := SeedFile(tenant, "dependants", "x.pdf", pdf)
	require.NoError(t, err)
	k2, err := SeedFile(tenant, "dependants", "x.pdf", pdf)
	require.NoError(t, err)
	require.Equal(t, k1, k2, "deterministic key")
	got, err := Read(tenant, k1)
	require.NoError(t, err)
	require.Equal(t, pdf, got)
	_, err = os.Stat(filepath.Join(Root(), filepath.FromSlash(k1)))
	require.NoError(t, err)
}
