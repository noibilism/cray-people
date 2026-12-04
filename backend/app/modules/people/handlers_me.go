package people

import (
	"strings"

	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// meEmployee resolves the signed in user's own employee record (never takes an id from the client).
func meEmployee(ctx contractshttp.Context) (*core.Principal, *empRec, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, nil, core.ErrUnauthenticated("")
	}
	db := core.DBFor(ctx)
	id, err := employeeIDForUser(ctx, db, p.TenantID, p.UserID)
	if err != nil {
		return nil, nil, err
	}
	e, err := getEmployee(ctx, db, p.TenantID, id, false)
	if err != nil {
		return nil, nil, err
	}
	return p, e, nil
}

func selfProfileView(ctx contractshttp.Context, p *core.Principal, e *empRec) (map[string]any, error) {
	db := core.DBFor(ctx)
	pr, err := loadProfile(ctx, db, p.TenantID, e.ID)
	if err != nil {
		return nil, err
	}
	legal := pr.LegalName
	if legal == "" {
		legal = e.name()
	}
	dob := ""
	if pr.DOBEnc != "" {
		if dob, err = core.Svc().Crypto.DecryptString(p.TenantID, lblDOB, pr.DOBEnc); err != nil {
			return nil, err
		}
	}
	var pending int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM change_requests WHERE tenant_id = $1 AND employee_id = $2 AND status = 'pending'`, p.TenantID, e.ID).Scan(&pending); err != nil {
		return nil, err
	}
	out := map[string]any{
		"id": e.ID.String(), "employee_number": e.Number, "name": e.name(), "legal_name": legal, "preferred_name": e.Preferred, "first_name": e.First, "last_name": e.Last,
		"email": e.Email, "personal_email": e.PersonalEmail, "phone": e.Phone, "date_of_birth": dob, "address": pr.Address,
		"emergency_contact_name": pr.ECName, "emergency_contact_phone": pr.ECPhone, "emergency_contact_relationship": pr.ECRelation,
		"title": e.Title, "job_title": e.Title, "department": e.Dept, "department_path": e.DeptPath, "entity": e.EntityName, "location": e.Loc, "country": e.Country, "grade": e.Grade,
		"employment_type": e.EmpType, "manager_id": uuidStrPtr(e.ManagerID), "manager_name": e.ManagerName, "start_date": dateStr(e.Start),
		"probation_ends": dateStrPtr(e.Probation), "status": apiStatus(e.Status), "avatar_url": nil, "pending_change_requests": pending,
	}
	// bio data the employee may see; blood group and genotype are HR only and never leave in a self-service response
	for _, f := range bioSelfService {
		out[f] = pr.Bio[f]
	}
	return out, nil
}

// GetMyProfile handles GET /me/profile.
func GetMyProfile(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	v, err := selfProfileView(ctx, p, e)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, v)
}

// PatchMyProfile handles PATCH /me/profile: phone, preferred name and personal email apply at once; fields HR
// must check become change requests. Unknown fields (role, salary, tenant_id ...) are rejected by strict decoding.
func PatchMyProfile(ctx contractshttp.Context) contractshttp.Response {
	var req selfPatchReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	direct := patchEmployeeReq{Phone: req.Phone, PreferredName: req.PreferredName, PersonalEmail: req.PersonalEmail}
	requests := []changeRequestOut{}
	if direct.Phone.Set || direct.PreferredName.Set || direct.PersonalEmail.Set {
		if _, err := patchEmployee(ctx, db, p, core.SelfScope(p), e.ID, direct); err != nil {
			return core.Fail(ctx, internal(err))
		}
	}
	for _, f := range []struct {
		field string
		o     opt
	}{{"legal_name", req.LegalName}, {"date_of_birth", req.DateOfBirth}, {"address", req.Address}, {"emergency_contact_name", req.EmergencyContactName},
		{"emergency_contact_phone", req.EmergencyContactPhone}, {"emergency_contact_relationship", req.EmergencyContactRelationship}} {
		if !f.o.Set {
			continue
		}
		cr, err := createChangeRequest(ctx, db, p, e, f.field, f.o.str(), nil, "")
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		requests = append(requests, *cr)
	}
	if !(direct.Phone.Set || direct.PreferredName.Set || direct.PersonalEmail.Set) && len(requests) == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"phone": "provide at least one field to change"}))
	}
	e, err = getEmployee(ctx, db, p.TenantID, e.ID, false)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	v, err := selfProfileView(ctx, p, e)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	v["change_requests"] = requests
	return core.OK(ctx, v)
}

// ListMyDocuments handles GET /me/documents.
func ListMyDocuments(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	docs, err := listDocuments(ctx, core.DBFor(ctx), p.TenantID, e.ID, "/api/v1/me/documents/")
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, docs, core.PageInfo{Limit: len(docs), Total: core.Total(int64(len(docs)))})
}

// UploadMyDocument handles POST /me/documents (multipart: file, type, name?, expires_at?).
func UploadMyDocument(ctx contractshttp.Context) contractshttp.Response {
	u, err := readUpload(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	in, err := parseDocInput(u)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	id, err := storeDocument(ctx, db, p, e.ID, u, in)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.document.upload", e, nil, map[string]any{"document_id": id.String(), "type": in.Type, "size": len(u.Data)}, in.Type == "government_id", nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	d, err := getDoc(ctx, db, p.TenantID, e.ID, id, false)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.Created(ctx, d.out("/api/v1/me/documents/"))
}

// DownloadMyDocument handles GET /me/documents/{id}/download.
func DownloadMyDocument(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Document")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	d, err := getDoc(ctx, db, p.TenantID, e.ID, id, false)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	data, err := blobStore.Get(ctx, db, p.TenantID, d.ID, d.Key)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return downloadReply(ctx, d, data)
}

// DeleteMyDocument handles DELETE /me/documents/{id}: only pending or rejected documents can be withdrawn.
func DeleteMyDocument(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Document")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	d, err := getDoc(ctx, db, p.TenantID, e.ID, id, true)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if d.Status == "verified" {
		return core.Fail(ctx, core.ErrConflict("A verified document can only be removed by HR"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE employee_documents SET deleted_at = now(), updated_at = now() WHERE tenant_id = $1 AND id = $2`, p.TenantID, id); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.document.delete", e, map[string]any{"document_id": id.String(), "type": d.Type}, nil, false, nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.NoContent(ctx)
}

// GetMyBank handles GET /me/bank: always masked; the full number is never returned to the employee either.
func GetMyBank(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	b, err := activeBank(ctx, db, p.TenantID, e.ID)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if b == nil {
		return core.OK(ctx, nil)
	}
	pending, err := hasPendingChange(ctx, db, p.TenantID, e.ID, "bank_account")
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	eff, hold := bankHold(b.EffectiveFrom)
	return core.OK(ctx, bankOut{BankName: b.BankName, AccountName: b.AccountName, AccountNumberMasked: maskLast4(b.Last4), Currency: b.Currency, UpdatedAt: b.UpdatedAt, PendingChange: pending, EffectiveFrom: eff, OnHold: hold})
}

// ListMyChangeRequests handles GET /me/change-requests.
func ListMyChangeRequests(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	rows, next, err := listChangeRequests(ctx, core.DBFor(ctx), p.TenantID, nil, &e.ID, ctx.Request().Query("status"), pq)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	out := make([]changeRequestOut, len(rows))
	for i, r := range rows {
		out[i] = r.out(false)
	}
	return core.PageReply(ctx, out, core.PageInfo{NextCursor: next, Limit: pq.Limit})
}

// CreateMyChangeRequest handles POST /me/change-requests.
func CreateMyChangeRequest(ctx contractshttp.Context) contractshttp.Response {
	var req createChangeRequestReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cr, err := createChangeRequest(ctx, core.DBFor(ctx), p, e, strings.TrimSpace(req.Field), req.Value, req.Details, req.Reason)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.Created(ctx, cr)
}

// CancelMyChangeRequest handles POST /me/change-requests/{id}/cancel.
func CancelMyChangeRequest(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Change request")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if err := cancelChangeRequest(ctx, core.DBFor(ctx), p, e.ID, id); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.NoContent(ctx)
}
