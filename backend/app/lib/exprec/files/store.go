// Package files holds the upload validation and object storage used by the
// expenses and recruitment modules. Validation is by content (magic bytes),
// never by the client supplied name or content type; storage names are random.
package files

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// ErrNotFound is returned by Get when the object does not exist.
var ErrNotFound = errors.New("files: object not found")

// Store is the object storage seam. The default implementation is a directory on
// local disk (STORAGE_DIR); an S3 style store can be swapped in with SetStore.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

var (
	mu    sync.RWMutex
	store Store
)

// SetStore replaces the process store (tests, S3 adapters).
func SetStore(s Store) {
	mu.Lock()
	store = s
	mu.Unlock()
}

// Default returns the process store, creating the local one on first use.
func Default() Store {
	mu.RLock()
	s := store
	mu.RUnlock()
	if s != nil {
		return s
	}
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		root := os.Getenv("STORAGE_DIR")
		if root == "" {
			root = filepath.Join(os.TempDir(), "cray-people-storage")
		}
		store = &LocalStore{Root: root}
	}
	return store
}

var keyRe = regexp.MustCompile(`^tenants/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/(expenses|recruitment)/[A-Za-z0-9_-]{16,64}\.(pdf|png|jpg|webp|doc|docx)$`)

// ValidKey reports whether key is a well formed storage key.
func ValidKey(key string) bool { return keyRe.MatchString(key) }

// NewKey returns tenants/{tenant}/{area}/{random}.{ext}. area is "expenses" or "recruitment".
func NewKey(tenantID uuid.UUID, area, ext string) (string, error) {
	if area != "expenses" && area != "recruitment" {
		return "", fmt.Errorf("files: unknown area %q", area)
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := fmt.Sprintf("tenants/%s/%s/%s.%s", tenantID, area, base64.RawURLEncoding.EncodeToString(b), ext)
	if !ValidKey(key) {
		return "", fmt.Errorf("files: bad extension %q", ext)
	}
	return key, nil
}

// TenantOf extracts the tenant id from a storage key ("" when malformed).
func TenantOf(key string) string {
	if !ValidKey(key) {
		return ""
	}
	return strings.Split(key, "/")[1]
}

// LocalStore keeps objects under Root. Keys are validated so a key can never leave Root.
type LocalStore struct{ Root string }

func (l *LocalStore) path(key string) (string, error) {
	if !ValidKey(key) {
		return "", fmt.Errorf("files: invalid key")
	}
	return filepath.Join(l.Root, filepath.FromSlash(key)), nil
}

// Put writes atomically with owner-only permissions.
func (l *LocalStore) Put(_ context.Context, key string, data []byte) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, p); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// Get reads an object (objects are capped at upload time, so reading whole is fine).
func (l *LocalStore) Get(_ context.Context, key string) ([]byte, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p) // #nosec G304 -- path is built from a validated key under Root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 64<<20))
}

// Delete removes an object; a missing object is not an error.
func (l *LocalStore) Delete(_ context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// MemStore is an in-memory Store for tests.
type MemStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

// Put stores a copy.
func (s *MemStore) Put(_ context.Context, key string, data []byte) error {
	if !ValidKey(key) {
		return fmt.Errorf("files: invalid key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string][]byte{}
	}
	s.m[key] = append([]byte(nil), data...)
	return nil
}

// Get returns a copy.
func (s *MemStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.m[key]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), b...), nil
}

// Delete removes the object.
func (s *MemStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

// Keys lists stored keys (tests).
func (s *MemStore) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.m))
	for k := range s.m {
		out = append(out, k)
	}
	return out
}
