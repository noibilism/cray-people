// Package timeben holds the small storage helper shared by the timeoff and benefits modules for
// uploaded supporting documents (leave attachments, dependant documents).
package timeben

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// MaxUploadBytes is the size cap of one supporting document.
const MaxUploadBytes = 5 << 20

// Allowed maps a lower-case file extension to the content type its bytes must sniff as.
var Allowed = map[string][]string{
	".pdf":  {"application/pdf"},
	".png":  {"image/png"},
	".jpg":  {"image/jpeg"},
	".jpeg": {"image/jpeg"},
}

// Root is the storage directory (env STORAGE_DIR, default ./storage, never served by the web server).
func Root() string { return core.Env("STORAGE_DIR", "storage") }

// Stored describes a saved file.
type Stored struct {
	Key         string // relative key: tenants/{tenant}/{area}/{owner}/{random}{ext}
	ContentType string
	Size        int64
	OrigName    string
}

// SafeName reduces a client file name to a harmless display name.
func SafeName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	var b strings.Builder
	for _, r := range n {
		switch {
		case r == '.' || r == '-' || r == '_' || r == ' ' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == ".." {
		out = "document"
	}
	if len(out) > 120 {
		out = out[len(out)-120:]
	}
	return out
}

// ErrBadFile is returned for a rejected upload; the message is safe to show.
type ErrBadFile struct{ Msg string }

func (e ErrBadFile) Error() string { return e.Msg }

// Save validates (size cap, extension allowlist, content sniffing) and stores an uploaded file under
// tenants/{tenant}/{area}/{owner}/ with a random name.
func Save(tenant uuid.UUID, area string, owner uuid.UUID, f multipart.File, hdr *multipart.FileHeader) (*Stored, error) {
	if hdr.Size > MaxUploadBytes {
		return nil, ErrBadFile{"The file is larger than 5 MB"}
	}
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	want, ok := Allowed[ext]
	if !ok {
		return nil, ErrBadFile{"Only PDF, PNG and JPEG files are accepted"}
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > MaxUploadBytes {
		return nil, ErrBadFile{"The file is larger than 5 MB"}
	}
	if len(data) == 0 {
		return nil, ErrBadFile{"The file is empty"}
	}
	sniffed := http.DetectContentType(data[:min(512, len(data))])
	okType := false
	for _, w := range want {
		if sniffed == w {
			okType = true
		}
	}
	if !okType {
		return nil, ErrBadFile{"The file content does not match its type"}
	}
	rnd := make([]byte, 16)
	if _, err := rand.Read(rnd); err != nil {
		return nil, err
	}
	key := path.Join("tenants", tenant.String(), area, owner.String(), hex.EncodeToString(rnd)+ext)
	full := filepath.Join(Root(), filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return nil, err
	}
	if err := os.WriteFile(full, data, 0o600); err != nil {
		return nil, err
	}
	return &Stored{Key: key, ContentType: sniffed, Size: int64(len(data)), OrigName: SafeName(hdr.Filename)}, nil
}

// Read returns the bytes of a stored file. The key must belong to the tenant (path confinement).
func Read(tenant uuid.UUID, key string) ([]byte, error) {
	clean := path.Clean(key)
	prefix := "tenants/" + tenant.String() + "/"
	if !strings.HasPrefix(clean, prefix) || strings.Contains(clean, "..") {
		return nil, errors.New("storage key outside tenant")
	}
	return os.ReadFile(filepath.Join(Root(), filepath.FromSlash(clean)))
}

// Remove deletes a stored file (best effort).
func Remove(tenant uuid.UUID, key string) {
	clean := path.Clean(key)
	if strings.HasPrefix(clean, "tenants/"+tenant.String()+"/") && !strings.Contains(clean, "..") {
		_ = os.Remove(filepath.Join(Root(), filepath.FromSlash(clean)))
	}
}

// SeedFile writes demo content under a deterministic key so seeding twice rewrites the same file.
func SeedFile(tenant uuid.UUID, area, name string, data []byte) (string, error) {
	key := path.Join("tenants", tenant.String(), area, "seed", SafeName(name))
	full := filepath.Join(Root(), filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return "", err
	}
	return key, os.WriteFile(full, data, 0o600)
}
