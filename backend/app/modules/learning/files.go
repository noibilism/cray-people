package learning

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

const tokenTTL = 15 * time.Minute

// storageRoot is where uploaded content lives: <root>/tenants/<tenant_id>/learning/<random>.
func storageRoot() string { return core.Env("LEARNING_STORAGE_DIR", "storage/learning") }

// storageKey builds a new key for a tenant. The name is random; the original file name is kept in the
// database only, so it can never influence a path.
func storageKey(tenant uuid.UUID) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("tenants/%s/learning/%s", tenant, hex.EncodeToString(b)), nil
}

// keyPath resolves a stored key to a path and refuses anything outside the tenant's own folder.
func keyPath(tenant uuid.UUID, key string) (string, error) {
	prefix := "tenants/" + tenant.String() + "/learning/"
	if !strings.HasPrefix(key, prefix) || strings.Contains(key, "..") || strings.ContainsAny(key[len(prefix):], "/\\") {
		return "", errors.New("storage key outside the tenant folder")
	}
	root, err := filepath.Abs(storageRoot())
	if err != nil {
		return "", err
	}
	p := filepath.Join(root, filepath.FromSlash(key))
	if !strings.HasPrefix(p, root+string(filepath.Separator)) {
		return "", errors.New("storage key outside the storage root")
	}
	return p, nil
}

// scanner is the active upload scanner. Tests may replace it.
var scanner Scanner = defaultScanner()

func defaultScanner() Scanner {
	if addr := core.Env("CLAMAV_ADDR", ""); addr != "" {
		return multiScanner{builtinScanner{}, clamScanner{addr: addr}}
	}
	return builtinScanner{}
}

type multiScanner []Scanner

func (m multiScanner) Name() string {
	n := make([]string, len(m))
	for i, s := range m {
		n[i] = s.Name()
	}
	return strings.Join(n, "+")
}

func (m multiScanner) Scan(name string, data []byte) error {
	for _, s := range m {
		if err := s.Scan(name, data); err != nil {
			return err
		}
	}
	return nil
}

// clamScanner streams the file to a clamd daemon (INSTREAM). Any error is a rejection (fail closed).
type clamScanner struct{ addr string }

func (clamScanner) Name() string { return "clamd" }

func (c clamScanner) Scan(_ string, data []byte) error {
	conn, err := net.DialTimeout("tcp", c.addr, 5*time.Second)
	if err != nil {
		return fmt.Errorf("%w: virus scanner unavailable", ErrUploadUnsafe)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return fmt.Errorf("%w: virus scanner unavailable", ErrUploadUnsafe)
	}
	for off := 0; off < len(data); off += 64 << 10 {
		end := off + 64<<10
		if end > len(data) {
			end = len(data)
		}
		var l [4]byte
		binary.BigEndian.PutUint32(l[:], uint32(end-off)) // #nosec G115 -- chunk length is below the 4 byte limit enforced by the caller
		if _, err := conn.Write(append(l[:], data[off:end]...)); err != nil {
			return fmt.Errorf("%w: virus scanner unavailable", ErrUploadUnsafe)
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return fmt.Errorf("%w: virus scanner unavailable", ErrUploadUnsafe)
	}
	resp, _ := io.ReadAll(io.LimitReader(conn, 1024))
	if !bytes.HasSuffix(bytes.TrimRight(resp, "\x00\n "), []byte("OK")) {
		return fmt.Errorf("%w: malware detected", ErrUploadUnsafe)
	}
	return nil
}

// signer builds signed content URLs for the caller's tenant.
type signer struct {
	slug   string
	tenant uuid.UUID
	user   uuid.UUID
	key    []byte
}

func newSigner(ctx contractshttp.Context) (*signer, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, core.ErrUnauthenticated("Sign in required")
	}
	ref, err := core.TenantByID(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	key, err := tenantKey(p.TenantID)
	if err != nil {
		return nil, err
	}
	return &signer{slug: ref.Slug, tenant: p.TenantID, user: p.UserID, key: key}, nil
}

// URL returns a short lived, same-origin URL for a stored file.
func (s *signer) URL(file uuid.UUID) string {
	tok := SignToken(s.key, Token{Tenant: s.tenant, File: file, User: s.user, Expiry: time.Now().Add(tokenTTL).Unix()})
	return "/api/v1/public/" + s.slug + "/learning/files/" + tok
}

func tenantKey(tenant uuid.UUID) ([]byte, error) {
	c := core.Svc().Crypto
	return c.DeriveTenantKey(c.ActiveKeyID(), tenant)
}

type fileRow struct {
	ID          uuid.UUID
	Key         string
	Name        string
	ContentType string
	Kind        string
	Size        int64
}

// ServeFile handles GET /public/{tenantSlug}/learning/files/{token}. The token is the credential: it is
// verified before any database access, bound to the tenant of the URL and short lived. The response
// carries the stored (sniffed at upload) content type, nosniff and a sandboxing CSP, and supports Range.
func ServeFile(ctx contractshttp.Context) contractshttp.Response {
	tid := core.TenantID(ctx)
	key, err := tenantKey(tid)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	t, err := ParseToken(key, ctx.Request().Route("token"), time.Now())
	if err != nil || t.Tenant != tid {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	var f fileRow
	err = core.DBFor(ctx).QueryRowContext(ctx, `SELECT id, storage_key, original_name, content_type, kind, size_bytes FROM learn_files WHERE tenant_id=$1 AND id=$2`, tid, t.File).
		Scan(&f.ID, &f.Key, &f.Name, &f.ContentType, &f.Kind, &f.Size)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	p, err := keyPath(tid, f.Key)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	fh, err := os.Open(p) // #nosec G304 -- path is the storage root joined with a server generated key and checked to stay under the root
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	defer fh.Close()
	start, end, partial, ok := parseRange(ctx.Request().Header("Range"), f.Size)
	if !ok {
		return core.Bytes(ctx, http.StatusRequestedRangeNotSatisfiable, "text/plain; charset=utf-8", nil).Header("Content-Range", "bytes */"+strconv.FormatInt(f.Size, 10))
	}
	if _, err := fh.Seek(start, io.SeekStart); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	body, err := io.ReadAll(io.LimitReader(fh, end-start+1))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	disp := "inline"
	if f.Kind == "scorm" {
		disp = "attachment"
	}
	status := http.StatusOK
	r := core.Bytes(ctx, status, f.ContentType, body)
	if partial {
		r = core.Bytes(ctx, http.StatusPartialContent, f.ContentType, body).Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, f.Size))
	}
	return r.Header("X-Content-Type-Options", "nosniff").
		Header("Content-Disposition", disp+`; filename="`+SafeFilename(f.Name)+`"`).
		Header("Content-Security-Policy", "default-src 'none'; sandbox").
		Header("Cache-Control", "private, max-age=300").
		Header("Accept-Ranges", "bytes").
		Header("Cross-Origin-Resource-Policy", "same-origin")
}

// parseRange understands a single "bytes=a-b", "bytes=a-" or "bytes=-n" range. ok is false for an
// unsatisfiable range; a missing or malformed header serves the whole file.
func parseRange(h string, size int64) (start, end int64, partial, ok bool) {
	if size <= 0 {
		return 0, -1, false, true
	}
	if !strings.HasPrefix(h, "bytes=") || strings.Contains(h, ",") {
		return 0, size - 1, false, true
	}
	spec := strings.TrimPrefix(h, "bytes=")
	a, b, found := strings.Cut(spec, "-")
	if !found {
		return 0, size - 1, false, true
	}
	switch {
	case a == "":
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true, true
	default:
		s, err := strconv.ParseInt(a, 10, 64)
		if err != nil || s < 0 || s >= size {
			return 0, 0, false, false
		}
		e := size - 1
		if b != "" {
			v, err := strconv.ParseInt(b, 10, 64)
			if err != nil || v < s {
				return 0, 0, false, false
			}
			if v < e {
				e = v
			}
		}
		return s, e, true, true
	}
}

// AdminUploadContent handles POST /admin/learning/courses/{id}/content (multipart: file, optional
// lesson_id and title). The file is checked by extension, magic bytes, size and a malware scan before
// anything is written; it is stored under tenants/{tenant_id}/learning/ with a random name.
func AdminUploadContent(ctx contractshttp.Context) contractshttp.Response {
	cid, err := talent.ParamUUID(ctx, "id", "Course")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	tid := core.TenantID(ctx)
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM learn_courses WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tid, cid).Scan(&status); err != nil {
		if talent.IsNoRows(err) {
			return core.Fail(ctx, core.ErrNotFound("Course"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if status == "archived" {
		return core.Fail(ctx, core.ErrConflict("An archived course cannot be changed"))
	}
	r := ctx.Request().Origin()
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return core.Fail(ctx, core.ErrPayloadTooLarge())
		}
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": "send the file as multipart form data"}))
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": "is required"}))
	}
	defer f.Close()
	limit := int64(core.EnvInt("UPLOAD_LIMIT_MB", 25)) << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if len(data) == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": "is empty"}))
	}
	head := data
	if len(head) > 64 {
		head = head[:64]
	}
	kind, ctype, verr := ValidateUpload(hdr.Filename, int64(len(data)), head, limit)
	if verr != nil {
		return core.Fail(ctx, uploadError(verr))
	}
	if serr := scanner.Scan(hdr.Filename, data); serr != nil {
		return core.Fail(ctx, uploadError(serr))
	}
	lessonID, lerr := optionalUUID(r.FormValue("lesson_id"))
	if lerr != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"lesson_id": "must be a valid id"}))
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if len(title) > 200 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"title": "must be at most 200 characters"}))
	}
	if lessonID != nil {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM learn_lessons WHERE tenant_id=$1 AND course_id=$2 AND id=$3`, tid, cid, *lessonID).Scan(&n); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if n == 0 {
			return core.Fail(ctx, core.ErrNotFound("Lesson"))
		}
	}
	skey, err := storageKey(tid)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	full, err := keyPath(tid, skey)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	tmp := full + ".part"
	if err := os.WriteFile(tmp, data, 0o640); err != nil { // #nosec G306 -- 0640: readable by the service group only; content files are not secrets (payroll files use 0600 and encryption)
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return core.Fail(ctx, core.ErrInternal(err))
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(full)
		}
	}()
	sum := sha256.Sum256(data)
	p := core.PrincipalFrom(ctx)
	var fid uuid.UUID
	name := SafeFilename(hdr.Filename)
	if err := db.QueryRowContext(ctx, `INSERT INTO learn_files (tenant_id, course_id, storage_key, original_name, content_type, kind, size_bytes, sha256, scanner, uploaded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, tid, cid, skey, name, ctype, kind, len(data), hex.EncodeToString(sum[:]), scanner.Name(), p.UserID).Scan(&fid); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var lid uuid.UUID
	if lessonID != nil {
		lid = *lessonID
		if _, err := db.ExecContext(ctx, `UPDATE learn_lessons SET file_id=$3, kind=$4, title=CASE WHEN $5<>'' THEN $5 ELSE title END WHERE tenant_id=$1 AND id=$2`, tid, lid, fid, kind, title); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	} else {
		if title == "" {
			title = strings.TrimSuffix(name, path.Ext(name))
		}
		if err := db.QueryRowContext(ctx, `INSERT INTO learn_lessons (tenant_id, course_id, position, title, kind, file_id)
			SELECT $1, $2, coalesce(max(position),0)+1, $3, $4, $5 FROM learn_lessons WHERE tenant_id=$1 AND course_id=$2 RETURNING id`, tid, cid, title, kind, fid).Scan(&lid); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	committed = true
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "learning.content.upload", ObjectType: "course", ObjectID: cid.String(),
		After: map[string]any{"file_id": fid.String(), "name": name, "kind": kind, "size": len(data), "scanner": scanner.Name()}})
	return core.Created(ctx, map[string]any{"file_id": fid, "lesson_id": lid, "kind": kind, "content_type": ctype, "size_bytes": len(data), "name": name})
}

func uploadError(err error) error {
	switch {
	case errors.Is(err, ErrUploadSize):
		return core.ErrPayloadTooLarge()
	case errors.Is(err, ErrUploadType), errors.Is(err, ErrUploadMismatch):
		return core.ErrUnsupportedMedia()
	default:
		return core.ErrValidation(map[string]string{"file": err.Error()})
	}
}

func optionalUUID(s string) (*uuid.UUID, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, err
	}
	return &id, nil
}
