package expenses

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/files"
)

const maxReceiptsPerClaim = 10

// MeReceiptUpload handles POST /me/expenses/{id}/receipts (multipart: file, optional line_id).
func MeReceiptUpload(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := meWriter(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	s := surface{kind: "me", emp: emp}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	form, unknown, err := files.ParseForm(ctx.Request().Origin(), files.FormSpec{FileField: "file", MaxFile: files.Receipt.MaxBytes, Allowed: map[string]bool{"line_id": true}})
	if err != nil {
		return core.Fail(ctx, uploadError(err))
	}
	if len(unknown) > 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{unknown[0]: "is not a known field"}))
	}
	if form.File == nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": "is required"}))
	}
	up, err := files.Receipt.Check(form.FileName, form.File)
	if err != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": err.Error()}))
	}
	var lineID any
	if v := form.Fields["line_id"]; v != "" {
		lid, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"line_id": "must be an id"}))
		}
		var one int
		if err := db.QueryRowContext(ctx, `SELECT 1 FROM expense_claim_lines WHERE tenant_id=$1 AND claim_id=$2 AND id=$3`, p.TenantID, id, lid).Scan(&one); err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"line_id": "does not belong to this claim"}))
		}
		lineID = lid
	}
	if _, ok, err := loadVisible(ctx, db, p.TenantID, s, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	} else if !ok {
		return core.Fail(ctx, core.ErrNotFound("Expense claim"))
	}
	l, err := lockClaim(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if l.Status != StDraft && l.Status != StInfoRequested {
		return core.Fail(ctx, invalidState(l, "changed (receipts can only be added to a draft or a claim sent back to you)"))
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM expense_receipts WHERE tenant_id=$1 AND claim_id=$2`, p.TenantID, id).Scan(&n); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n >= maxReceiptsPerClaim {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": fmt.Sprintf("a claim can have at most %d receipts", maxReceiptsPerClaim)}))
	}
	key, err := files.NewKey(p.TenantID, "expenses", up.Ext)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := files.Default().Put(ctx, key, up.Data); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var rid uuid.UUID
	var created = func() error {
		if err := db.QueryRowContext(ctx, `INSERT INTO expense_receipts (tenant_id, claim_id, line_id, storage_key, content_type, size_bytes, sha256, uploaded_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, p.TenantID, id, lineID, key, up.ContentType, len(up.Data), up.SHA256, p.UserID).Scan(&rid); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `UPDATE expense_claims SET receipts_count=(SELECT count(*) FROM expense_receipts WHERE tenant_id=$1 AND claim_id=$2), updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
			return err
		}
		if err := addHistory(ctx, db, p.TenantID, id, "receipt_added", "", "", &p.UserID, p.Name, ""); err != nil {
			return err
		}
		_, err := refreshFlags(ctx, db, p.TenantID, id, false)
		return err
	}
	if err := created(); err != nil {
		_ = files.Default().Delete(context.WithoutCancel(ctx), key)
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ent := l.EntityID
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.receipt.upload", ObjectType: "expense_claim", ObjectID: id.String(), EntityID: &ent,
		After: map[string]any{"receipt_id": rid.String(), "content_type": up.ContentType, "size_bytes": len(up.Data)}})
	return core.Created(ctx, receiptOut{ID: rid, LineID: uuidPtr(lineID), ContentType: up.ContentType, SizeBytes: len(up.Data), URL: receiptURL(s, id, rid), UploadedAt: timeNow()})
}

func uploadError(err error) error {
	switch {
	case errors.Is(err, files.ErrTooLarge):
		return core.ErrPayloadTooLarge()
	case errors.Is(err, files.ErrNotMultipart):
		return core.ErrUnsupportedMedia()
	}
	return core.ErrBadRequest("The upload could not be read")
}

func uuidPtr(v any) *uuid.UUID {
	if u, ok := v.(uuid.UUID); ok {
		return &u
	}
	return nil
}

// receiptFile streams a receipt after the surface visibility check.
func receiptFile(ctx contractshttp.Context, s surface) contractshttp.Response {
	cid, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	rid, err := uuid.Parse(ctx.Request().Route("rid"))
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	db := dbFor(ctx)
	tenant := core.TenantID(ctx)
	c, ok, err := loadVisible(ctx, db, tenant, s, cid)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	var key, ct string
	var pos int
	err = db.QueryRowContext(ctx, `SELECT storage_key, content_type, (SELECT count(*) FROM expense_receipts r2 WHERE r2.tenant_id=r.tenant_id AND r2.claim_id=r.claim_id AND (r2.created_at, r2.id) <= (r.created_at, r.id))
		FROM expense_receipts r WHERE r.tenant_id=$1 AND r.claim_id=$2 AND r.id=$3`, tenant, cid, rid).Scan(&key, &ct, &pos)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	// defence in depth: the key must live under this tenant's prefix
	if files.TenantOf(key) != tenant.String() {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	data, err := files.Default().Get(ctx, key)
	if errors.Is(err, files.ErrNotFound) {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if s.kind != "me" {
		ent := c.EntityID
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.receipt.view", ObjectType: "expense_claim", ObjectID: cid.String(), EntityID: &ent, Sensitive: true,
			Meta: map[string]any{"receipt_id": rid.String(), "claim_number": c.ClaimNumber}})
	}
	ext := map[string]string{"application/pdf": "pdf", "image/png": "png", "image/jpeg": "jpg", "image/webp": "webp"}[ct]
	return core.Bytes(ctx, 200, ct, data).
		Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-receipt-%d.%s"`, c.ClaimNumber, pos, ext)).
		Header("X-Content-Type-Options", "nosniff").
		Header("Cache-Control", "private, no-store")
}

// MeReceiptGet handles GET /me/expenses/{id}/receipts/{rid}.
func MeReceiptGet(ctx contractshttp.Context) contractshttp.Response {
	emp, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if emp == nil {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	return receiptFile(ctx, surface{kind: "me", emp: emp})
}

// MeReceiptDelete handles DELETE /me/expenses/{id}/receipts/{rid}.
func MeReceiptDelete(ctx contractshttp.Context) contractshttp.Response {
	cid, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	rid, err := uuid.Parse(ctx.Request().Route("rid"))
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	emp, err := meWriter(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	s := surface{kind: "me", emp: emp}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	if _, ok, err := loadVisible(ctx, db, p.TenantID, s, cid); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	} else if !ok {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	}
	l, err := lockClaim(ctx, db, p.TenantID, cid)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if l.Status != StDraft && l.Status != StInfoRequested {
		return core.Fail(ctx, invalidState(l, "changed"))
	}
	var key string
	if err := db.QueryRowContext(ctx, `DELETE FROM expense_receipts WHERE tenant_id=$1 AND claim_id=$2 AND id=$3 RETURNING storage_key`, p.TenantID, cid, rid).Scan(&key); err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Receipt"))
	} else if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE expense_claims SET receipts_count=(SELECT count(*) FROM expense_receipts WHERE tenant_id=$1 AND claim_id=$2), updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, cid); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := addHistory(ctx, db, p.TenantID, cid, "receipt_removed", "", "", &p.UserID, p.Name, ""); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := refreshFlags(ctx, db, p.TenantID, cid, false); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = files.Default().Delete(ctx, key)
	ent := l.EntityID
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.receipt.delete", ObjectType: "expense_claim", ObjectID: cid.String(), EntityID: &ent, Meta: map[string]any{"receipt_id": rid.String()}})
	return core.NoContent(ctx)
}
