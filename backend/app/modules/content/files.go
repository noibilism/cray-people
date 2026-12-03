package content

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/upload"
)

const (
	policyFileMax = 10 << 20
	fileLinkTTL   = 5 * time.Minute
)

// Storage keeps file bytes. The local implementation is the default; a bucket can replace it with SetStorage.
type Storage interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

var (
	storeMu sync.RWMutex
	store   Storage
)

// SetStorage swaps the file backend (tests, object storage).
func SetStorage(s Storage) { storeMu.Lock(); store = s; storeMu.Unlock() }

func storage() Storage {
	storeMu.RLock()
	s := store
	storeMu.RUnlock()
	if s != nil {
		return s
	}
	storeMu.Lock()
	defer storeMu.Unlock()
	if store == nil {
		root := os.Getenv("STORAGE_DIR")
		if root == "" {
			root = "./storage"
		}
		store = &localStorage{root: root}
	}
	return store
}

type localStorage struct{ root string }

func (l *localStorage) path(key string) (string, error) {
	if !strings.HasPrefix(key, "tenants/") || strings.Contains(key, "..") || strings.ContainsAny(key, "\\\x00") {
		return "", errors.New("invalid storage key")
	}
	root, err := filepath.Abs(l.root)
	if err != nil {
		return "", err
	}
	p := filepath.Join(root, filepath.FromSlash(key))
	if !strings.HasPrefix(p, root+string(filepath.Separator)) {
		return "", errors.New("invalid storage key")
	}
	return p, nil
}

func (l *localStorage) Put(_ context.Context, key string, data []byte) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o640) // #nosec G306 -- 0640: readable by the service group only; content files are not secrets (payroll files use 0600 and encryption)
}

func (l *localStorage) Get(_ context.Context, key string) ([]byte, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p) // #nosec G304 -- path is the storage root joined with a server generated key and checked to stay under the root
}

func (l *localStorage) Delete(_ context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func fileSig(tenant, user, file uuid.UUID, exp int64) string {
	payload := "policyfile:" + file.String() + ":" + user.String() + ":" + strconv.FormatInt(exp, 10)
	return core.Svc().Crypto.BlindIndex(tenant, "content.filesig", payload)
}

// signedFileURL returns a short-lived download link bound to the signed-in user.
func signedFileURL(tenant, user, file uuid.UUID, now time.Time) string {
	exp := now.Add(fileLinkTTL).Unix()
	q := url.Values{"exp": {strconv.FormatInt(exp, 10)}, "sig": {fileSig(tenant, user, file, exp)}}
	return "/api/v1/files/policies/" + file.String() + "?" + q.Encode()
}

func validSig(tenant, user, file uuid.UUID, expRaw, sig string, now time.Time) bool {
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil || now.Unix() > exp || exp > now.Add(fileLinkTTL+time.Minute).Unix() {
		return false
	}
	want := fileSig(tenant, user, file, exp)
	return subtle.ConstantTimeCompare([]byte(want), []byte(sig)) == 1
}

// DownloadFile handles GET /files/policies/{id}?exp&sig. The link must be signed for this user, and the
// policy must still be visible to them (or they manage content).
func DownloadFile(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "File")
	if err != nil {
		return core.Fail(ctx, err)
	}
	req := ctx.Request()
	if !validSig(p.TenantID, p.UserID, id, req.Query("exp"), req.Query("sig"), time.Now()) {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	db := core.DBFor(ctx)
	var key, name, ctype string
	var pid uuid.UUID
	var status string
	err = db.QueryRowContext(ctx, `SELECT f.storage_key, f.original_name, f.content_type, f.policy_id, p.status FROM policy_files f
		JOIN policies p ON p.tenant_id=f.tenant_id AND p.id=f.policy_id WHERE f.tenant_id=$1 AND f.id=$2`, p.TenantID, id).Scan(&key, &name, &ctype, &pid, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !p.Has("content:manage") {
		v, err := loadViewer(ctx, db, p)
		if err != nil {
			return core.Fail(ctx, err)
		}
		var one int
		err = db.QueryRowContext(ctx, `SELECT 1 FROM policies po WHERE po.tenant_id=$1 AND po.id=$2 AND po.status='published' AND `+audienceSQL("policy_audience", "policy_id", "po", "$3", "$4")+`
			AND EXISTS (SELECT 1 FROM policy_versions pv WHERE pv.tenant_id=po.tenant_id AND pv.policy_id=po.id AND pv.status='published' AND pv.file_id=$5)`,
			p.TenantID, pid, v.EntityID, v.DepartmentID, id).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return core.Fail(ctx, core.ErrNotFound("File"))
		}
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	data, err := storage().Get(ctx, key)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("File"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.file_download", ObjectType: "policy", ObjectID: pid.String()})
	return core.Bytes(ctx, 200, ctype, data).
		Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", upload.SafeName(name))).
		Header("X-Content-Type-Options", "nosniff").
		Header("Cache-Control", "private, no-store")
}

// AdminPolicyFile handles POST /admin/policies/{id}/file (multipart "file"). The file is attached to the draft
// version (a draft is created from the published text when none exists).
func AdminPolicyFile(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	up, err := upload.Read(ctx.Request().Origin(), "file", policyFileMax, []upload.Kind{upload.PDF, upload.DOCX, upload.XLSX})
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	pol, err := lockPolicy(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pol.Status == "archived" {
		return core.Fail(ctx, core.ErrConflict("Archived policies cannot be changed"))
	}
	sum := sha256.Sum256(up.Data)
	key := "tenants/" + p.TenantID.String() + "/policies/" + upload.RandomName(up.Ext)
	if err := storage().Put(ctx, key, up.Data); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	fid := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO policy_files (id, tenant_id, policy_id, storage_key, original_name, content_type, size_bytes, sha256, uploaded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, fid, p.TenantID, id, key, upload.SafeName(up.OriginalName), up.ContentType, len(up.Data), hex.EncodeToString(sum[:]), p.UserID); err != nil {
		_ = storage().Delete(ctx, key)
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := ensureDraft(ctx, db, p, pol); err != nil {
		_ = storage().Delete(ctx, key)
		return core.Fail(ctx, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE policy_versions SET file_id=$3 WHERE tenant_id=$1 AND policy_id=$2 AND status='draft'`, p.TenantID, id, fid); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE policies SET updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.file_upload", ObjectType: "policy", ObjectID: id.String(),
		After: map[string]any{"file_id": fid.String(), "size": len(up.Data), "type": up.ContentType}})
	return core.Created(ctx, map[string]any{"file_id": fid, "file_name": upload.SafeName(up.OriginalName), "size_bytes": len(up.Data), "content_type": up.ContentType})
}
