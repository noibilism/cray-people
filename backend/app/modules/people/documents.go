package people

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// MaxDocumentBytes is the size cap for one uploaded document.
const MaxDocumentBytes = 10 << 20

const maxDocsPerEmployee = 60

// BlobStore keeps document bytes. The default stores them in Postgres (durable and transactional with the
// metadata); a deployment can swap in an object store with SetBlobStore. Keys are generated here, never taken
// from the client, and always live under tenants/{tenant_id}/.
type BlobStore interface {
	Put(ctx context.Context, db core.DBTX, tenant, docID uuid.UUID, key string, data []byte) error
	Get(ctx context.Context, db core.DBTX, tenant, docID uuid.UUID, key string) ([]byte, error)
}

type dbBlobStore struct{}

func (dbBlobStore) Put(ctx context.Context, db core.DBTX, tenant, docID uuid.UUID, _ string, data []byte) error {
	_, err := db.ExecContext(ctx, `INSERT INTO employee_document_blobs (tenant_id, document_id, data) VALUES ($1,$2,$3)`, tenant, docID, data)
	return err
}

func (dbBlobStore) Get(ctx context.Context, db core.DBTX, tenant, docID uuid.UUID, _ string) ([]byte, error) {
	var b []byte
	err := db.QueryRowContext(ctx, `SELECT data FROM employee_document_blobs WHERE tenant_id = $1 AND document_id = $2`, tenant, docID).Scan(&b)
	if isNoRows(err) {
		return nil, core.ErrNotFound("Document")
	}
	return b, err
}

var blobStore BlobStore = dbBlobStore{}

// SetBlobStore swaps the document storage backend (call once at start-up).
func SetBlobStore(s BlobStore) {
	if s != nil {
		blobStore = s
	}
}

var docTypes = map[string]string{
	"government_id": "government_id", "id": "government_id", "certificate": "certificate", "contract": "contract", "tax": "tax",
	"bank_letter": "bank_letter", "visa": "visa", "medical": "medical", "other": "other",
}

var docExt = map[string]string{
	"pdf": "application/pdf", "png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg",
	"doc":  "application/msword",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
}

type upload struct {
	Filename string
	Ext      string
	Data     []byte
	CType    string
	Fields   map[string]string
}

func uploadErr(field, msg string) error { return core.ErrValidation(map[string]string{field: msg}) }

// safeFilename keeps only the last path segment and harmless characters. NUL bytes are rejected outright.
func safeFilename(name string) (string, error) {
	if strings.ContainsRune(name, 0) {
		return "", uploadErr("file", "has an invalid file name")
	}
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	name = cleanText(name, 1000)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_', r == ' ', r == '(', r == ')':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), " .")
	if out == "" || out == "_" {
		return "", uploadErr("file", "has an invalid file name")
	}
	if len(out) > 120 {
		ext := path.Ext(out)
		out = out[:120-len(ext)] + ext
	}
	return out, nil
}

// sniffDocument checks that the content really is the type the extension claims. The client content type is ignored.
func sniffDocument(data []byte, ext string) (string, error) {
	if len(data) == 0 {
		return "", uploadErr("file", "is empty")
	}
	ctype, ok := docExt[ext]
	if !ok {
		return "", uploadErr("file", "type is not allowed; use PDF, PNG, JPG, DOC or DOCX")
	}
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	switch ext {
	case "pdf":
		if !bytes.Contains(head, []byte("%PDF-")) {
			return "", uploadErr("file", "is not a valid PDF")
		}
	case "png":
		if !bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
			return "", uploadErr("file", "is not a valid PNG image")
		}
	case "jpg", "jpeg":
		if !bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
			return "", uploadErr("file", "is not a valid JPEG image")
		}
	case "doc":
		if !bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
			return "", uploadErr("file", "is not a valid Word document")
		}
	case "docx":
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(zr.File) > 2000 {
			return "", uploadErr("file", "is not a valid Word document")
		}
		var hasDoc, hasTypes bool
		for _, f := range zr.File {
			switch f.Name {
			case "word/document.xml":
				hasDoc = true
			case "[Content_Types].xml":
				hasTypes = true
			}
		}
		if !hasDoc || !hasTypes {
			return "", uploadErr("file", "is not a valid Word document")
		}
	}
	// whatever the extension says, never accept content that is plainly a script or markup page
	lower := bytes.ToLower(head)
	for _, bad := range [][]byte{[]byte("<?php"), []byte("<script"), []byte("<html"), []byte("<svg")} {
		if ext != "docx" && ext != "doc" && bytes.Contains(lower, bad) {
			return "", uploadErr("file", "contains content that is not allowed")
		}
	}
	return ctype, nil
}

// readUpload parses a multipart request with one file part named "file" and returns the validated upload.
func readUpload(ctx contractshttp.Context) (*upload, error) {
	r := ctx.Request().Origin()
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return nil, core.ErrUnsupportedMedia()
	}
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, core.ErrPayloadTooLarge()
		}
		return nil, core.ErrBadRequest("Invalid multipart form")
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		return nil, uploadErr("file", "exactly one file is required")
	}
	fh := files[0]
	if fh.Size > MaxDocumentBytes {
		return nil, core.ErrPayloadTooLarge()
	}
	name, err := safeFilename(fh.Filename)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if _, ok := docExt[ext]; !ok {
		return nil, uploadErr("file", "type is not allowed; use PDF, PNG, JPG, DOC or DOCX")
	}
	data, err := readPart(fh)
	if err != nil {
		return nil, err
	}
	ctype, err := sniffDocument(data, ext)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	for k, v := range r.MultipartForm.Value {
		if len(v) > 0 {
			fields[k] = v[0]
		}
	}
	return &upload{Filename: name, Ext: ext, Data: data, CType: ctype, Fields: fields}, nil
}

func readPart(fh *multipart.FileHeader) ([]byte, error) {
	f, err := fh.Open()
	if err != nil {
		return nil, core.ErrBadRequest("Could not read the uploaded file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxDocumentBytes+1))
	if err != nil {
		return nil, core.ErrBadRequest("Could not read the uploaded file")
	}
	if len(data) > MaxDocumentBytes {
		return nil, core.ErrPayloadTooLarge()
	}
	return data, nil
}

func randomKey(tenant uuid.UUID) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "tenants/" + tenant.String() + "/people/documents/" + hex.EncodeToString(b)
}

type docInput struct {
	Type      string
	Name      string
	ExpiresAt *time.Time
	Verified  bool
}

func parseDocInput(u *upload) (docInput, error) {
	t := strings.ToLower(strings.TrimSpace(u.Fields["type"]))
	if t == "" {
		t = "other"
	}
	canon, ok := docTypes[t]
	if !ok {
		return docInput{}, uploadErr("type", "must be one of government_id, certificate, contract, tax, bank_letter, visa, medical, other")
	}
	in := docInput{Type: canon, Name: cleanText(u.Fields["name"], 200)}
	if in.Name == "" {
		in.Name = u.Filename
	}
	if s := strings.TrimSpace(u.Fields["expires_at"]); s != "" {
		d, err := parseDate("expires_at", s)
		if err != nil {
			return in, err
		}
		if d.Year() < 1990 || d.After(today().AddDate(30, 0, 0)) {
			return in, uploadErr("expires_at", "is out of range")
		}
		in.ExpiresAt = &d
	}
	return in, nil
}

// storeDocument saves metadata and bytes in the caller's transaction and returns the new id.
func storeDocument(ctx context.Context, db core.DBTX, p *core.Principal, emp uuid.UUID, u *upload, in docInput) (uuid.UUID, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employee_documents WHERE tenant_id = $1 AND employee_id = $2 AND deleted_at IS NULL`, p.TenantID, emp).Scan(&n); err != nil {
		return uuid.Nil, err
	}
	if n >= maxDocsPerEmployee {
		return uuid.Nil, core.ErrConflict("The document limit for this employee has been reached")
	}
	sum := sha256.Sum256(u.Data)
	key := randomKey(p.TenantID)
	status := "pending"
	var verifiedBy, verifiedAt any
	if in.Verified {
		status = "verified"
		verifiedBy, verifiedAt = p.UserID, time.Now().UTC()
	}
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO employee_documents (tenant_id, employee_id, doc_type, name, original_filename, content_type, size_bytes, storage_key, sha256, status, expires_at, uploaded_by, verified_by, verified_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
		p.TenantID, emp, in.Type, in.Name, u.Filename, u.CType, len(u.Data), key, hex.EncodeToString(sum[:]), status, nullTime(in.ExpiresAt), p.UserID, verifiedBy, verifiedAt).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}
	if err := blobStore.Put(ctx, db, p.TenantID, id, key, u.Data); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

type docRec struct {
	ID         uuid.UUID
	EmpID      uuid.UUID
	Type       string
	Name       string
	Filename   string
	CType      string
	Size       int64
	Key        string
	Status     string
	Expires    *time.Time
	Reason     string
	VerifiedAt *time.Time
	Created    time.Time
}

const docCols = `d.id, d.employee_id, d.doc_type, d.name, d.original_filename, d.content_type, d.size_bytes, d.storage_key, d.status, d.expires_at, coalesce(d.rejection_reason,''), d.verified_at, d.created_at`

func scanDoc(r rowScanner) (*docRec, error) {
	var d docRec
	if err := r.Scan(&d.ID, &d.EmpID, &d.Type, &d.Name, &d.Filename, &d.CType, &d.Size, &d.Key, &d.Status, &d.Expires, &d.Reason, &d.VerifiedAt, &d.Created); err != nil {
		return nil, err
	}
	return &d, nil
}

func expiryStatus(exp *time.Time) string {
	if exp == nil {
		return "none"
	}
	t := today()
	switch {
	case exp.Before(t):
		return "expired"
	case exp.Before(t.AddDate(0, 0, 30)):
		return "expiring"
	}
	return "valid"
}

func (d *docRec) out(urlBase string) documentOut {
	es := expiryStatus(d.Expires)
	status := d.Status
	if es == "expired" {
		status = "expired"
	}
	o := documentOut{ID: d.ID.String(), Name: d.Name, Type: d.Type, Status: status, Verification: d.Status, ExpiryStatus: es, UploadedAt: d.Created, SizeBytes: d.Size,
		ContentType: d.CType, VerifiedAt: d.VerifiedAt, URL: urlBase + d.ID.String() + "/download", DownloadURL: urlBase + d.ID.String() + "/download"}
	if d.Expires != nil {
		s := dateStr(*d.Expires)
		o.ExpiresAt = &s
	}
	if d.Reason != "" {
		r := d.Reason
		o.Reason = &r
	}
	return o
}

func listDocuments(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, urlBase string) ([]documentOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+docCols+` FROM employee_documents d WHERE d.tenant_id = $1 AND d.employee_id = $2 AND d.deleted_at IS NULL ORDER BY d.created_at DESC, d.id LIMIT 200`, tenant, emp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []documentOut{}
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d.out(urlBase))
	}
	return out, rows.Err()
}

func getDoc(ctx context.Context, db core.DBTX, tenant, emp, id uuid.UUID, lock bool) (*docRec, error) {
	q := `SELECT ` + docCols + ` FROM employee_documents d WHERE d.tenant_id = $1 AND d.employee_id = $2 AND d.id = $3 AND d.deleted_at IS NULL`
	if lock {
		q += ` FOR UPDATE`
	}
	d, err := scanDoc(db.QueryRowContext(ctx, q, tenant, emp, id))
	if isNoRows(err) {
		return nil, core.ErrNotFound("Document")
	}
	return d, err
}

// downloadReply builds the file response: attachment, nosniff, canonical content type, no caching.
func downloadReply(ctx contractshttp.Context, d *docRec, data []byte) contractshttp.Response {
	fname := strings.NewReplacer(`"`, "_", "\\", "_", "\r", "", "\n", "").Replace(d.Filename)
	return core.Bytes(ctx, http.StatusOK, d.CType, data).
		Header("Content-Disposition", `attachment; filename="`+fname+`"`).
		Header("X-Content-Type-Options", "nosniff").
		Header("Cache-Control", "private, no-store").
		Header("Content-Security-Policy", "default-src 'none'; sandbox")
}

// decideDocument verifies or rejects a document (admin).
func decideDocument(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, emp, id uuid.UUID, verify bool, reason string) (*docRec, error) {
	e, err := getEmployeeScoped(ctx, db, p.TenantID, emp, scope)
	if err != nil {
		return nil, err
	}
	d, err := getDoc(ctx, db, p.TenantID, emp, id, true)
	if err != nil {
		return nil, err
	}
	if verify && d.Status != "pending" {
		return nil, core.ErrConflict("Only pending documents can be verified")
	}
	if !verify && d.Status == "rejected" {
		return nil, core.ErrConflict("The document is already rejected")
	}
	if verify {
		_, err = db.ExecContext(ctx, `UPDATE employee_documents SET status = 'verified', verified_by = $3, verified_at = now(), rejection_reason = NULL, updated_at = now() WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, p.UserID)
		d.Status = "verified"
	} else {
		_, err = db.ExecContext(ctx, `UPDATE employee_documents SET status = 'rejected', verified_by = $3, verified_at = now(), rejection_reason = $4, updated_at = now() WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, p.UserID, cleanText(reason, 500))
		d.Status, d.Reason = "rejected", cleanText(reason, 500)
	}
	if err != nil {
		return nil, err
	}
	action := "people.document.reject"
	if verify {
		action = "people.document.verify"
	}
	if err := recordAudit(ctx, action, e, nil, map[string]any{"document_id": id.String(), "type": d.Type, "status": d.Status}, d.Type == "government_id", nil); err != nil {
		return nil, err
	}
	if e.UserID.Valid {
		title := "Document verified"
		body := d.Name + " was verified."
		if !verify {
			title, body = "Document rejected", d.Name+" was rejected: "+d.Reason
		}
		if err := core.Notify(ctx, e.UserID.UUID, "people", title, body, "/profile"); err != nil {
			return nil, err
		}
	}
	return d, nil
}
