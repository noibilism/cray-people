package people

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// adminCtx returns the principal and the scope its permission grants (entity limited admins see only their entities).
func adminCtx(ctx contractshttp.Context, perm string) (*core.Principal, core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, core.Scope{}, core.ErrUnauthenticated("")
	}
	sc, ok := p.ScopeFor(perm)
	if !ok {
		return nil, core.Scope{}, core.ErrForbidden("You do not have permission to do this")
	}
	return p, sc, nil
}

func filterFromQuery(ctx contractshttp.Context) (listFilter, error) {
	r := ctx.Request()
	f := listFilter{Q: strings.TrimSpace(r.Query("q")), Entity: strings.TrimSpace(r.Query("entity")), Dept: strings.TrimSpace(r.Query("dept")),
		Location: strings.TrimSpace(r.Query("location")), Status: strings.TrimSpace(r.Query("status")), Country: strings.TrimSpace(r.Query("country")), Sort: strings.TrimSpace(r.Query("sort"))}
	if f.Dept == "" {
		f.Dept = strings.TrimSpace(r.Query("department"))
	}
	incl, err := core.IncludeDescendants(ctx)
	if err != nil {
		return f, err
	}
	f.ExactDept = !incl
	if len([]rune(f.Q)) > 100 {
		return f, core.ErrValidation(map[string]string{"q": "is too long"})
	}
	if m := strings.TrimSpace(r.Query("manager_id")); m != "" {
		id, err := uuid.Parse(m)
		if err != nil {
			return f, core.ErrValidation(map[string]string{"manager_id": "must be a valid id"})
		}
		f.ManagerID = &id
	}
	if ids := strings.TrimSpace(r.Query("ids")); ids != "" {
		parts := strings.Split(ids, ",")
		if len(parts) > 1000 {
			return f, core.ErrValidation(map[string]string{"ids": "at most 1000 ids"})
		}
		for _, s := range parts {
			id, err := uuid.Parse(strings.TrimSpace(s))
			if err != nil {
				return f, core.ErrValidation(map[string]string{"ids": "must be a comma separated list of ids"})
			}
			f.IDs = append(f.IDs, id)
		}
	}
	return f, nil
}

// AdminList handles GET /admin/people.
func AdminList(ctx contractshttp.Context) contractshttp.Response {
	p, scope, err := adminCtx(ctx, "people:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	f, err := filterFromQuery(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	if err := maintain(ctx, db, p); err != nil {
		return core.Fail(ctx, internal(err))
	}
	recs, next, total, err := listEmployees(ctx, db, p.TenantID, &scope, f, pq)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	out := make([]PersonRow, len(recs))
	for i, e := range recs {
		out[i] = e.personRow()
	}
	return core.PageReply(ctx, out, core.PageInfo{NextCursor: next, Total: total, Limit: pq.Limit})
}

// AdminGet handles GET /admin/people/{id}.
func AdminGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	if err := maintain(ctx, db, p); err != nil {
		return core.Fail(ctx, internal(err))
	}
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	d, err := buildDetail(ctx, db, p, e)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, d)
}

// AdminHistory handles GET /admin/people/{id}/history.
func AdminHistory(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	if _, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope); err != nil {
		return core.Fail(ctx, internal(err))
	}
	h, err := listHistory(ctx, db, p.TenantID, id, 200)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, h, core.PageInfo{Limit: len(h)})
}

type personWithChange struct {
	PersonRow
	ChangedFields []string `json:"changed_fields,omitempty"`
	HistoryID     string   `json:"history_id,omitempty"`
	State         string   `json:"state,omitempty"`
	DirectReports *int     `json:"direct_reports,omitempty"`
	// IncompleteSteps names onboarding steps that failed when the person was hired and still need attention.
	IncompleteSteps []string `json:"incomplete_steps,omitempty"`
}

// AdminCreate handles POST /admin/people.
func AdminCreate(ctx contractshttp.Context) contractshttp.Response {
	var req createEmployeeReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	e, err := createEmployee(ctx, core.DBFor(ctx), p, &scope, req, "admin", nil)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.Created(ctx, personWithChange{PersonRow: e.personRow(), IncompleteSteps: e.IncompleteSteps})
}

// onboardingRetryOut is the result of POST /admin/people/{id}/onboarding/retry.
type onboardingRetryOut struct {
	Retried      []string `json:"retried"`
	StillFailing []string `json:"still_failing"`
}

// AdminRetryOnboarding handles POST /admin/people/{id}/onboarding/retry: re-runs the employee.hired handlers that
// failed for this person. Scoped like any people write, safe to repeat (nothing failed means nothing runs) and audited.
func AdminRetryOnboarding(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	done, failing, err := core.RetryFailedHandlers(ctx, db, p.TenantID, "employee.hired", e.ID)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if len(done) > 0 || len(failing) > 0 {
		for _, h := range done {
			if _, err := addHistory(ctx, db, p.TenantID, e.ID, "note", "applied", time.Now().UTC(), "Onboarding step completed on retry: "+h, map[string]any{"handler": h}, "", actorOf(p)); err != nil {
				return core.Fail(ctx, internal(err))
			}
		}
		if err := recordAudit(ctx, "people.onboarding.retry", e, nil, map[string]any{"employee_id": e.ID.String(), "retried": done, "still_failing": failing}, false, nil); err != nil {
			return core.Fail(ctx, internal(err))
		}
	}
	return core.OK(ctx, onboardingRetryOut{Retried: done, StillFailing: failing})
}

// AdminPatch handles PATCH /admin/people/{id}.
func AdminPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req patchEmployeeReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	r, err := patchEmployee(ctx, core.DBFor(ctx), p, scope, id, req)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, personWithChange{PersonRow: r.Emp.personRow(), ChangedFields: r.Changed})
}

// AdminTransfer handles POST /admin/people/{id}/transfer.
func AdminTransfer(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req transferReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	r, err := transferEmployee(ctx, core.DBFor(ctx), p, scope, id, req)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, personWithChange{PersonRow: r.Emp.personRow(), HistoryID: r.HistoryID.String(), State: r.State})
}

// AdminPromote handles POST /admin/people/{id}/promote.
func AdminPromote(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req promoteReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	r, err := promoteEmployee(ctx, core.DBFor(ctx), p, scope, id, req)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, personWithChange{PersonRow: r.Emp.personRow(), HistoryID: r.HistoryID.String(), State: r.State})
}

// AdminTerminate handles POST /admin/people/{id}/terminate.
func AdminTerminate(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req terminateReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	r, reports, err := terminateEmployee(ctx, core.DBFor(ctx), p, scope, id, req)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, personWithChange{PersonRow: r.Emp.personRow(), HistoryID: r.HistoryID.String(), State: r.State, DirectReports: &reports})
}

// AdminCancelScheduled handles POST /admin/people/{id}/history/{hid}/cancel.
func AdminCancelScheduled(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	hid, err := routeUUID(ctx, "hid", "History entry")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if err := cancelScheduled(ctx, core.DBFor(ctx), p, scope, id, hid); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.NoContent(ctx)
}

type adminProfileReq struct {
	LegalName                    opt `json:"legal_name"`
	DateOfBirth                  opt `json:"date_of_birth"`
	Address                      opt `json:"address"`
	EmergencyContactName         opt `json:"emergency_contact_name"`
	EmergencyContactPhone        opt `json:"emergency_contact_phone"`
	EmergencyContactRelationship opt `json:"emergency_contact_relationship"`
	NationalID                   opt `json:"national_id"`
	TaxID                        opt `json:"tax_id"`
	PensionPIN                   opt `json:"pension_pin"`
	// bio data
	Gender                opt `json:"gender"`
	MaritalStatus         opt `json:"marital_status"`
	Nationality           opt `json:"nationality"`
	StateOfOrigin         opt `json:"state_of_origin"`
	LGA                   opt `json:"lga"`
	BloodGroup            opt `json:"blood_group"`
	Genotype              opt `json:"genotype"`
	AlternatePhone        opt `json:"alternate_phone"`
	City                  opt `json:"city"`
	State                 opt `json:"state"`
	CountryOfResidence    opt `json:"country_of_residence"`
	NextOfKinName         opt `json:"next_of_kin_name"`
	NextOfKinRelationship opt `json:"next_of_kin_relationship"`
	NextOfKinPhone        opt `json:"next_of_kin_phone"`
	NextOfKinAddress      opt `json:"next_of_kin_address"`
}

// AdminPatchProfile handles PATCH /admin/people/{id}/profile: HR maintains the extended record. Identity numbers and
// the date of birth are encrypted; the audit event never carries their values.
func AdminPatchProfile(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req adminProfileReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	var changed []string
	for _, t := range []struct {
		field string
		o     opt
		max   int
	}{{"legal_name", req.LegalName, 160}, {"address", req.Address, 300}, {"emergency_contact_name", req.EmergencyContactName, 120}, {"emergency_contact_relationship", req.EmergencyContactRelationship, 60}} {
		if !t.o.Set {
			continue
		}
		if err := setProfileText(ctx, db, p.TenantID, id, t.field, cleanText(t.o.str(), t.max)); err != nil {
			return core.Fail(ctx, internal(err))
		}
		changed = append(changed, t.field)
	}
	sensitiveBio := false
	for _, t := range []struct {
		field string
		o     opt
		max   int
	}{{"gender", req.Gender, 20}, {"marital_status", req.MaritalStatus, 20}, {"nationality", req.Nationality, 12}, {"state_of_origin", req.StateOfOrigin, 80},
		{"lga", req.LGA, 80}, {"blood_group", req.BloodGroup, 12}, {"genotype", req.Genotype, 12}, {"alternate_phone", req.AlternatePhone, 32},
		{"city", req.City, 80}, {"state", req.State, 80}, {"country_of_residence", req.CountryOfResidence, 12}, {"next_of_kin_name", req.NextOfKinName, 120},
		{"next_of_kin_relationship", req.NextOfKinRelationship, 60}, {"next_of_kin_phone", req.NextOfKinPhone, 32}, {"next_of_kin_address", req.NextOfKinAddress, 300}} {
		if !t.o.Set {
			continue
		}
		v, err := normaliseBio(t.field, t.o.str())
		if err != nil {
			return core.Fail(ctx, err)
		}
		if err := setProfileText(ctx, db, p.TenantID, id, t.field, v); err != nil {
			return core.Fail(ctx, internal(err))
		}
		changed = append(changed, t.field)
		if bioHealth[t.field] {
			sensitiveBio = true
		}
	}
	if req.EmergencyContactPhone.Set {
		v := cleanText(req.EmergencyContactPhone.str(), 32)
		if v != "" && !validPhone(v) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"emergency_contact_phone": "must be a valid phone number"}))
		}
		if err := setProfileText(ctx, db, p.TenantID, id, "emergency_contact_phone", v); err != nil {
			return core.Fail(ctx, internal(err))
		}
		changed = append(changed, "emergency_contact_phone")
	}
	sensitive := sensitiveBio
	for _, t := range []struct {
		field string
		o     opt
	}{{"date_of_birth", req.DateOfBirth}, {"national_id", req.NationalID}, {"tax_id", req.TaxID}, {"pension_pin", req.PensionPIN}} {
		if !t.o.Set {
			continue
		}
		v := t.o.str()
		if t.field == "date_of_birth" && v != "" {
			d, err := parseDate("date_of_birth", v)
			if err != nil {
				return core.Fail(ctx, err)
			}
			if d.After(today().AddDate(-14, 0, 0)) || d.Year() < 1900 {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"date_of_birth": "is not a plausible date of birth"}))
			}
			v = dateStr(d)
		} else if v != "" && (len(v) < 4 || len(v) > 40) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{t.field: "must be 4 to 40 characters"}))
		}
		if err := setProfileSecret(ctx, db, p.TenantID, id, t.field, v); err != nil {
			return core.Fail(ctx, internal(err))
		}
		changed = append(changed, t.field)
		sensitive = true
	}
	if len(changed) == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"legal_name": "provide at least one field to change"}))
	}
	if err := recordAudit(ctx, "people.profile.update", e, nil, map[string]any{"fields": changed}, sensitive, nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := emit(ctx, db, p.TenantID, "employee.updated", e, actorOf(p), map[string]any{"changed_fields": changed}, ""); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, map[string]any{"employee_id": id.String(), "changed_fields": changed})
}

type adminBankReq struct {
	BankCode      string `json:"bank_code" validate:"max=12"`
	BankName      string `json:"bank_name" validate:"required,notblank,max=120"`
	AccountName   string `json:"account_name" validate:"required,notblank,max=120"`
	AccountNumber string `json:"account_number" validate:"required,min=6,max=40"`
	Currency      string `json:"currency" validate:"omitempty,len=3"`
}

// AdminSetBank handles PUT /admin/people/{id}/bank.
func AdminSetBank(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req adminBankReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	// the account name check (must contain two of the employee's name parts) runs inside setBank, for every path
	ccy := req.Currency
	if ccy == "" {
		ccy = e.Currency
	}
	if err := setBank(ctx, db, p.TenantID, id, req.BankCode, req.BankName, req.AccountName, req.AccountNumber, ccy, "hr", actorOf(p)); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.bank.update", e, nil, map[string]any{"bank_name": req.BankName, "account_last4": last4(req.AccountNumber)}, true, nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := emit(ctx, db, p.TenantID, "employee.updated", e, actorOf(p), map[string]any{"changed_fields": []string{"bank_account"}}, ""); err != nil {
		return core.Fail(ctx, internal(err))
	}
	b, err := activeBank(ctx, db, p.TenantID, id)
	if err != nil || b == nil {
		return core.Fail(ctx, internal(err))
	}
	eff, hold := bankHold(b.EffectiveFrom)
	return core.OK(ctx, bankOut{BankName: b.BankName, AccountName: b.AccountName, AccountNumberMasked: maskLast4(b.Last4), Currency: b.Currency, UpdatedAt: b.UpdatedAt, EffectiveFrom: eff, OnHold: hold})
}

// AdminReveal handles POST /admin/people/{id}/reveal.
func AdminReveal(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req revealReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:reveal")
	if err != nil {
		return core.Fail(ctx, err)
	}
	v, err := revealField(ctx, core.DBFor(ctx), p, scope, id, strings.TrimSpace(req.Field), req.MFACode)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, map[string]any{"field": req.Field, "value": v, "expires_in": 30}).Header("Cache-Control", "no-store")
}

// ---------- documents (admin) ----------

// AdminUploadDocument handles POST /admin/people/{id}/documents (HR uploads on behalf; stored as verified).
func AdminUploadDocument(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	u, err := readUpload(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	in, err := parseDocInput(u)
	if err != nil {
		return core.Fail(ctx, err)
	}
	in.Verified = true
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	did, err := storeDocument(ctx, db, p, id, u, in)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.document.upload", e, nil, map[string]any{"document_id": did.String(), "type": in.Type, "size": len(u.Data), "by": "hr"}, in.Type == "government_id", nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	d, err := getDoc(ctx, db, p.TenantID, id, did, false)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.Created(ctx, d.out("/api/v1/admin/people/"+id.String()+"/documents/"))
}

// AdminDeleteDocument handles DELETE /admin/people/{id}/documents/{docId}: HR removes any document, verified or not.
func AdminDeleteDocument(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	did, err := routeUUID(ctx, "docId", "Document")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	d, err := getDoc(ctx, db, p.TenantID, id, did, true)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE employee_documents SET deleted_at = now(), updated_at = now() WHERE tenant_id = $1 AND id = $2`, p.TenantID, did); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.document.delete", e, map[string]any{"document_id": did.String(), "type": d.Type, "status": d.Status}, nil, d.Type == "government_id", map[string]any{"by": "hr"}); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.NoContent(ctx)
}

type historyNoteReq struct {
	Note      string `json:"note" validate:"required,notblank,max=1000"`
	Effective string `json:"effective" validate:"omitempty,max=10"`
}

// AdminAddHistoryNote handles POST /admin/people/{id}/history: HR adds a free-text entry to the employment history.
func AdminAddHistoryNote(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req historyNoteReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	eff := today()
	if strings.TrimSpace(req.Effective) != "" {
		if eff, err = parseDate("effective", req.Effective); err != nil {
			return core.Fail(ctx, err)
		}
		if eff.After(today()) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"effective": "a note cannot be dated in the future"}))
		}
		if eff.Year() < 1990 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"effective": "is out of range"}))
		}
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	note := cleanText(req.Note, 1000)
	if note == "" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"note": "is required"}))
	}
	hid, err := addHistory(ctx, db, p.TenantID, id, "note", "applied", eff, note, map[string]any{}, "", actorOf(p))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.history.note", e, nil, map[string]any{"history_id": hid.String()}, false, nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	h, err := listHistory(ctx, db, p.TenantID, id, 1)
	if err != nil || len(h) == 0 {
		return core.Created(ctx, map[string]any{"id": hid.String(), "kind": "note"})
	}
	return core.Created(ctx, h[0])
}

// AdminDownloadDocument handles GET /admin/people/{id}/documents/{docId}/download (audited sensitive read).
func AdminDownloadDocument(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	did, err := routeUUID(ctx, "docId", "Document")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	d, err := getDoc(ctx, db, p.TenantID, id, did, false)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	data, err := blobStore.Get(ctx, db, p.TenantID, d.ID, d.Key)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.document.download", e, nil, nil, true, map[string]any{"document_id": did.String(), "type": d.Type}); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return downloadReply(ctx, d, data)
}

// AdminVerifyDocument handles POST /admin/people/{id}/documents/{docId}/verify.
func AdminVerifyDocument(ctx contractshttp.Context) contractshttp.Response {
	return decideDoc(ctx, true)
}

// AdminRejectDocument handles POST /admin/people/{id}/documents/{docId}/reject.
func AdminRejectDocument(ctx contractshttp.Context) contractshttp.Response {
	return decideDoc(ctx, false)
}

func decideDoc(ctx contractshttp.Context, verify bool) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	did, err := routeUUID(ctx, "docId", "Document")
	if err != nil {
		return core.Fail(ctx, err)
	}
	reason := ""
	if !verify {
		var req rejectDocReq
		if err := core.Bind(ctx, &req); err != nil {
			return core.Fail(ctx, err)
		}
		reason = req.Reason
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := decideDocument(ctx, core.DBFor(ctx), p, scope, id, did, verify, reason)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, d.out("/api/v1/admin/people/"+id.String()+"/documents/"))
}

// ---------- change requests (admin) ----------

// AdminListChangeRequests handles GET /admin/change-requests.
func AdminListChangeRequests(ctx contractshttp.Context) contractshttp.Response {
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var emp *uuid.UUID
	if s := strings.TrimSpace(ctx.Request().Query("employee_id")); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"employee_id": "must be a valid id"}))
		}
		emp = &id
	}
	rows, next, err := listChangeRequests(ctx, core.DBFor(ctx), p.TenantID, &scope, emp, strings.TrimSpace(ctx.Request().Query("status")), pq)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	out := make([]changeRequestOut, len(rows))
	for i, r := range rows {
		out[i] = r.out(true)
	}
	return core.PageReply(ctx, out, core.PageInfo{NextCursor: next, Limit: pq.Limit})
}

// AdminCreateChangeRequest handles POST /admin/change-requests (HR raises a request that another admin approves).
func AdminCreateChangeRequest(ctx contractshttp.Context) contractshttp.Response {
	var req adminCreateChangeRequestReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, _ := uuid.Parse(req.EmployeeID)
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, emp, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	cr, err := createChangeRequest(ctx, db, p, e, strings.TrimSpace(req.Field), req.Value, req.Details, req.Reason)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.Created(ctx, cr)
}

// bindOptional decodes an optional JSON body (approve and reject may be sent without one).
func bindOptional(ctx contractshttp.Context, dst any) error {
	r := ctx.Request().Origin()
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return nil
	}
	return core.Bind(ctx, dst)
}

// AdminApproveChangeRequest handles POST /admin/change-requests/{id}/approve.
func AdminApproveChangeRequest(ctx contractshttp.Context) contractshttp.Response {
	return decideCR(ctx, true)
}

// AdminRejectChangeRequest handles POST /admin/change-requests/{id}/reject.
func AdminRejectChangeRequest(ctx contractshttp.Context) contractshttp.Response {
	return decideCR(ctx, false)
}

func decideCR(ctx contractshttp.Context, approve bool) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Change request")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req decideReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	out, err := decideChangeRequest(ctx, core.DBFor(ctx), p, scope, id, approve, req.Reason)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, out)
}

// ---------- import and export ----------

// AdminImport handles POST /admin/people/import (multipart: file; query or field dry_run, partial).
func AdminImport(ctx contractshttp.Context) contractshttp.Response {
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	r := ctx.Request().Origin()
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return core.Fail(ctx, core.ErrUnsupportedMedia())
	}
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		return core.Fail(ctx, core.ErrBadRequest("Invalid multipart form"))
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": "exactly one CSV file is required"}))
	}
	name, err := safeFilename(files[0].Filename)
	if err != nil || !strings.HasSuffix(strings.ToLower(name), ".csv") {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"file": "must be a .csv file"}))
	}
	if files[0].Size > maxImportBytes {
		return core.Fail(ctx, core.ErrPayloadTooLarge())
	}
	f, err := files[0].Open()
	if err != nil {
		return core.Fail(ctx, core.ErrBadRequest("Could not read the uploaded file"))
	}
	defer f.Close()
	data := make([]byte, 0, files[0].Size)
	buf := make([]byte, 32*1024)
	for {
		n, rerr := f.Read(buf)
		data = append(data, buf[:n]...)
		if len(data) > maxImportBytes {
			return core.Fail(ctx, core.ErrPayloadTooLarge())
		}
		if rerr != nil {
			break
		}
	}
	flag := func(k string) bool {
		v := strings.ToLower(strings.TrimSpace(ctx.Request().Query(k)))
		if v == "" {
			if vs := r.MultipartForm.Value[k]; len(vs) > 0 {
				v = strings.ToLower(strings.TrimSpace(vs[0]))
			}
		}
		return v == "1" || v == "true" || v == "yes"
	}
	res, err := runImport(ctx, core.DBFor(ctx), p, &scope, name, data, flag("dry_run"), flag("partial"))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.OK(ctx, res)
}

// AdminExport handles GET /admin/people/export (audited).
func AdminExport(ctx contractshttp.Context) contractshttp.Response {
	p, scope, err := adminCtx(ctx, "people:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	f, err := filterFromQuery(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	data, n, err := exportCSV(ctx, db, p.TenantID, &scope, f)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := core.Audit.Record(ctx, core.AuditEvent{Action: "people.export", ObjectType: "people_export", ObjectID: "csv", Sensitive: true,
		Meta: map[string]any{"rows": n, "q": cleanText(f.Q, 100), "entity": f.Entity, "status": f.Status, "ids": len(f.IDs)}}); err != nil {
		return core.Fail(ctx, internal(err))
	}
	name := "people-" + time.Now().UTC().Format(dateLayout) + ".csv"
	return core.Bytes(ctx, http.StatusOK, "text/csv; charset=utf-8", data).
		Header("Content-Disposition", `attachment; filename="`+name+`"`).
		Header("X-Content-Type-Options", "nosniff").
		Header("Cache-Control", "private, no-store")
}

// ---------- saved views ----------

type savedViewOut struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Sort      string         `json:"sort"`
	Filters   map[string]any `json:"filters"`
	CreatedAt time.Time      `json:"created_at"`
}

// ListSavedViews handles GET /admin/people/views (the signed in admin's own saved filters and sort).
func ListSavedViews(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT id, name, sort, filters, created_at FROM people_saved_views WHERE tenant_id = $1 AND user_id = $2 ORDER BY lower(name) LIMIT 50`, p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []savedViewOut{}
	for rows.Next() {
		var v savedViewOut
		var id uuid.UUID
		var raw []byte
		if err := rows.Scan(&id, &v.Name, &v.Sort, &raw, &v.CreatedAt); err != nil {
			return core.Fail(ctx, internal(err))
		}
		v.ID, v.Filters = id.String(), core.ParseJSONMap(raw)
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: len(out)})
}

var savedFilterKeys = map[string]bool{"entity": true, "status": true, "country": true, "dept": true, "location": true}

// SaveView handles POST /admin/people/views (upsert by name).
func SaveView(ctx contractshttp.Context) contractshttp.Response {
	var req savedViewReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	clean := map[string]any{}
	for k, v := range req.Filters {
		s, ok := v.(string)
		if !savedFilterKeys[k] || !ok || len(s) > 80 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"filters": "only entity, status, country, dept and location text filters can be saved"}))
		}
		clean[k] = s
	}
	sort := req.Sort
	if sort == "" {
		sort = "name"
	}
	p := core.PrincipalFrom(ctx)
	body, _ := jsonMarshal(clean)
	var id uuid.UUID
	var created time.Time
	err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO people_saved_views (tenant_id, user_id, name, sort, filters) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, user_id, lower(name)) DO UPDATE SET sort = EXCLUDED.sort, filters = EXCLUDED.filters RETURNING id, created_at`,
		p.TenantID, p.UserID, cleanText(req.Name, 80), sort, body).Scan(&id, &created)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.Created(ctx, savedViewOut{ID: id.String(), Name: cleanText(req.Name, 80), Sort: sort, Filters: clean, CreatedAt: created})
}

// DeleteView handles DELETE /admin/people/views/{id}.
func DeleteView(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Saved view")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	res, err := core.DBFor(ctx).ExecContext(ctx, `DELETE FROM people_saved_views WHERE tenant_id = $1 AND user_id = $2 AND id = $3`, p.TenantID, p.UserID, id)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Saved view"))
	}
	return core.NoContent(ctx)
}

// AdminInvite handles POST /admin/people/{id}/invite: creates the login for the person when missing and
// generates a fresh single-use invite link (7 days). Any earlier link stops working. Mail is not sent.
func AdminInvite(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if e.Status == "terminated" {
		return core.Fail(ctx, core.ErrConflict("A terminated person cannot be invited"))
	}
	ent := e.EntityID
	link, err := core.IssueEmployeeInvite(ctx, db, p, core.EmployeeIdentity{ID: e.ID, EntityID: &ent, Email: e.Email, Name: e.name()})
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, link).Header("Cache-Control", "no-store")
}

func containsStr(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
