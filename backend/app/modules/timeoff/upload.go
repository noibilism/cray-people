package timeoff

import (
	"errors"
	"net/http"
	"strings"

	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/timeben"
)

// Upload handles POST /me/leave/requests/{id}/attachments (multipart field "file").
func Upload(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	db := core.DBFor(ctx)
	var status string
	var owner string
	err2 := db.QueryRowContext(ctx, `SELECT status, employee_id::text FROM leave_requests WHERE tenant_id=$1 AND id=$2`, p.TenantID, id).Scan(&status, &owner)
	if err2 != nil || owner != e.ID.String() {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	if status != "pending" && status != "approved" {
		return core.Fail(ctx, core.ErrConflict("Documents can only be added to pending or approved requests"))
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM leave_attachments WHERE tenant_id=$1 AND request_id=$2`, p.TenantID, id).Scan(&n); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n >= maxAttachments {
		return core.Fail(ctx, core.ErrConflict("A request can have at most 5 documents"))
	}
	r := ctx.Request().Origin()
	r.Body = http.MaxBytesReader(nil, r.Body, timeben.MaxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		return core.Fail(ctx, core.ErrBadRequest("Send the document as multipart/form-data with a file field named file"))
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return core.Fail(ctx, valErr("file", "is required"))
	}
	defer f.Close()
	st, err := timeben.Save(p.TenantID, "leave", id, f, hdr)
	var bad timeben.ErrBadFile
	if errors.As(err, &bad) {
		return core.Fail(ctx, valErr("file", bad.Msg))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var aid string
	if err := db.QueryRowContext(ctx, `INSERT INTO leave_attachments (tenant_id, request_id, storage_key, original_name, content_type, size_bytes, uploaded_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`,
		p.TenantID, id, st.Key, st.OrigName, st.ContentType, st.Size, p.UserID).Scan(&aid); err != nil {
		timeben.Remove(p.TenantID, st.Key)
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.attachment.upload", ObjectType: "leave_request", ObjectID: id.String(), EntityID: entityPtr(e.EntityID), Sensitive: true,
		After: map[string]any{"attachment_id": aid, "size": st.Size, "content_type": st.ContentType}})
	return core.Created(ctx, attachmentOut{ID: aid, Name: st.OrigName, Size: int(st.Size), Type: st.ContentType})
}

// Download handles GET /leave/requests/{id}/attachments/{aid} for the owner, their manager and HR (in scope).
func Download(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	rid, ok1 := parseUUID(ctx.Request().Route("id"))
	aid, ok2 := parseUUID(ctx.Request().Route("aid"))
	if !ok1 || !ok2 {
		return core.Fail(ctx, core.ErrNotFound("Attachment"))
	}
	db := core.DBFor(ctx)
	var key, name, ctype string
	var empUser, mgrUser *string
	var entity string
	var mgrEmp *string
	err := db.QueryRowContext(ctx, `SELECT a.storage_key, a.original_name, a.content_type, e.user_id::text, e.manager_id::text, e.entity_id::text
		FROM leave_attachments a JOIN leave_requests r ON r.tenant_id=a.tenant_id AND r.id=a.request_id JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
		WHERE a.tenant_id=$1 AND a.id=$2 AND a.request_id=$3`, p.TenantID, aid, rid).Scan(&key, &name, &ctype, &empUser, &mgrEmp, &entity)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Attachment"))
	}
	_ = mgrUser
	allowed := empUser != nil && *empUser == p.UserID.String()
	if !allowed && mgrEmp != nil {
		me, err := employeeByUser(ctx, db, p.TenantID, p.UserID)
		if err == nil && me != nil && me.ID.String() == *mgrEmp && p.Has(core.PermTeamAccess) {
			allowed = true
		}
	}
	if !allowed {
		if sc, ok := p.ScopeFor("timeoff:manage"); ok {
			if eid, ok := parseUUID(entity); ok && sc.Allows(p.UserID, entityPtr(eid), false) {
				allowed = true
			}
		}
	}
	if !allowed {
		return core.Fail(ctx, core.ErrNotFound("Attachment"))
	}
	data, err := timeben.Read(p.TenantID, key)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Attachment"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "timeoff.attachment.download", ObjectType: "leave_request", ObjectID: rid.String(), Sensitive: true, After: map[string]any{"attachment_id": aid.String()}})
	safe := strings.ReplaceAll(name, `"`, "_")
	return core.Bytes(ctx, http.StatusOK, ctype, data).Header("Content-Disposition", `attachment; filename="`+safe+`"`).Header("Cache-Control", "private, no-store")
}
