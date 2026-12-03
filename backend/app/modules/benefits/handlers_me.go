package benefits

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/timeben"
)

func self(ctx contractshttp.Context) (*core.Principal, *emp, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, nil, core.ErrUnauthenticated("")
	}
	e, err := empByUser(ctx, core.DBFor(ctx), p.TenantID, p.UserID)
	if err != nil {
		return nil, nil, core.ErrInternal(err)
	}
	if e == nil {
		return p, nil, core.ErrNotFound("Employee record")
	}
	return p, e, nil
}

type planOut struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Tier          *string  `json:"tier"`
	Category      string   `json:"category"`
	Provider      *string  `json:"provider"`
	ProviderID    *string  `json:"provider_id"`
	ProviderName  *string  `json:"provider_name"`
	Description   string   `json:"description"`
	Currency      string   `json:"currency"`
	EmployeePrem  int64    `json:"employee_premium_minor"`
	EmployerPrem  int64    `json:"employer_premium_minor"`
	PerDependant  int64    `json:"per_dependant_minor"`
	MaxDependants int      `json:"max_dependants"`
	MinGradeLevel *int     `json:"min_grade_level"`
	Recommended   bool     `json:"recommended"`
	Features      []string `json:"features"`
	Active        bool     `json:"active"`
	EntityIDs     []string `json:"entity_ids"`
	EnrolledCount int      `json:"enrolled_count"`
	PremiumMinor  int64    `json:"premium_minor"`
}

func toPlanOut(p *plan) planOut {
	o := planOut{ID: p.ID.String(), Name: p.Name, Category: p.Category, Provider: p.ProviderName, ProviderName: p.ProviderName, Description: p.Description, Currency: p.Currency,
		EmployeePrem: p.Employee, EmployerPrem: p.Employer, PerDependant: p.PerDependant, MaxDependants: p.MaxDependants, MinGradeLevel: p.MinGrade, Features: []string{},
		Active: p.Active, EntityIDs: []string{}, EnrolledCount: p.Enrolled, PremiumMinor: p.Employee}
	if p.ProviderID != nil {
		s := p.ProviderID.String()
		o.ProviderID = &s
	}
	for _, id := range p.EntityIDs {
		o.EntityIDs = append(o.EntityIDs, id.String())
	}
	return o
}

type openOut struct {
	Open          bool   `json:"open"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	OpensOn       string `json:"opens_on"`
	ClosesAt      string `json:"closes_at"`
	ClosesOn      string `json:"closes_on"`
	EffectiveDate string `json:"effective_date"`
	NewJoiner     bool   `json:"new_joiner_window"`
}

type otherBenefit struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Category     string  `json:"category"`
	Description  string  `json:"description"`
	Status       string  `json:"status"`
	Currency     string  `json:"currency"`
	EmployeePrem int64   `json:"employee_premium_minor"`
	EmployerPrem int64   `json:"employer_premium_minor"`
	EnrolmentID  *string `json:"enrolment_id"`
}

// MyBenefits handles GET /me/benefits: eligible plans, the current enrolments and the open-enrolment window.
func MyBenefits(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	now := today()
	plans, err := eligiblePlans(ctx, db, p.TenantID, e)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	live, err := liveEnrolments(ctx, db, p.TenantID, e.ID, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	w, err := openWindow(ctx, db, p.TenantID, e.EntityID, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	newJoiner := !e.Start.Before(now.AddDate(0, 0, -60))
	hmoPlans := []planOut{}
	other := []otherBenefit{}
	byPlan := map[string]*enrolmentOut{}
	var hmo *enrolmentOut
	for _, en := range live {
		byPlan[en.PlanID] = en
		if en.Category == "hmo" && hmo == nil {
			hmo = en
		}
	}
	for _, pl := range plans {
		if pl.Category == "hmo" {
			hmoPlans = append(hmoPlans, toPlanOut(pl))
			continue
		}
		o := otherBenefit{ID: pl.ID.String(), Name: pl.Name, Category: pl.Category, Description: pl.Description, Status: "available", Currency: pl.Currency, EmployeePrem: pl.Employee, EmployerPrem: pl.Employer}
		if en := byPlan[o.ID]; en != nil {
			o.Status, o.EnrolmentID = en.Status, &en.ID
		}
		other = append(other, o)
	}
	var oe *openOut
	if w != nil {
		oe = &openOut{Open: true, ID: w.ID.String(), Name: w.Name, OpensOn: fmtDate(w.Opens), ClosesAt: fmtDate(w.Closes), ClosesOn: fmtDate(w.Closes), EffectiveDate: fmtDate(w.Effective)}
	} else if newJoiner {
		eff := fmtDate(firstOfNextMonth(now))
		oe = &openOut{Open: true, Name: "New joiner enrolment", OpensOn: fmtDate(e.Start), ClosesAt: fmtDate(e.Start.AddDate(0, 0, 60)), ClosesOn: fmtDate(e.Start.AddDate(0, 0, 60)), EffectiveDate: eff, NewJoiner: true}
	}
	return core.OK(ctx, map[string]any{
		"plans": hmoPlans, "enrolment": hmo, "enrolments": nonNil(live), "open_enrolment": oe, "other_benefits": other,
		"can_enrol": w != nil || newJoiner,
	})
}

func nonNil(l []*enrolmentOut) []*enrolmentOut {
	if l == nil {
		return []*enrolmentOut{}
	}
	return l
}

type enrolReq struct {
	PlanID       string   `json:"plan_id" validate:"required,uuid"`
	DependantIDs []string `json:"dependant_ids" validate:"max=12,dive,uuid"`
}

// Enrol handles POST /me/benefits/enrol.
func Enrol(ctx contractshttp.Context) contractshttp.Response {
	var req enrolReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	planID, _ := uuid.Parse(req.PlanID)
	var deps []uuid.UUID
	for _, s := range req.DependantIDs {
		id, _ := uuid.Parse(s)
		deps = append(deps, id)
	}
	db := core.DBFor(ctx)
	id, err := enrol(ctx, db, p.TenantID, e, planID, deps, &p.UserID, today())
	if err != nil {
		return core.Fail(ctx, asApp(err))
	}
	o, err := enrolmentByID(ctx, db, p.TenantID, id, today())
	if err != nil || o == nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.enrolment.enrol", ObjectType: "benefit_enrolment", ObjectID: id.String(), EntityID: entityPtr(e.EntityID), Sensitive: true,
		After: map[string]any{"plan_id": o.PlanID, "category": o.Category, "dependants": o.DependantsCount, "effective_date": o.EffectiveDate, "currency": o.Currency, "employee_premium_minor": o.EmployeePremium}})
	return core.Created(ctx, o)
}

type cancelReq struct {
	Reason string `json:"reason" validate:"max=500"`
}

// CancelMine handles POST /me/benefits/enrolments/{id}/cancel (opt out; only while enrolment is open, or for a plan that has not started).
func CancelMine(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Enrolment"))
	}
	var req cancelReq
	if ctx.Request().Origin().ContentLength != 0 {
		if err := core.Bind(ctx, &req); err != nil {
			return core.Fail(ctx, err)
		}
	}
	db := core.DBFor(ctx)
	now := today()
	o, err := enrolmentByID(ctx, db, p.TenantID, id, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if o == nil || o.EmployeeID != e.ID.String() {
		return core.Fail(ctx, core.ErrNotFound("Enrolment"))
	}
	if o.Status == "active" {
		w, err := openWindow(ctx, db, p.TenantID, e.EntityID, now)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if w == nil {
			return core.Fail(ctx, core.ErrConflict("A running plan can only be cancelled during open enrolment. Contact HR."))
		}
	}
	if err := cancelEnrolment(ctx, db, p.TenantID, id, strings.TrimSpace(req.Reason), now); err != nil {
		return core.Fail(ctx, asApp(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.enrolment.cancel", ObjectType: "benefit_enrolment", ObjectID: id.String(), EntityID: entityPtr(e.EntityID), Sensitive: true, Before: map[string]any{"status": o.Status}})
	out, err := enrolmentByID(ctx, db, p.TenantID, id, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

// ---------------------------------------------------------------------------------------------- dependants

type depOut struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Relationship   string  `json:"relationship"`
	DOB            string  `json:"dob"`
	DocumentStatus string  `json:"document_status"`
	DocumentName   *string `json:"document_name"`
	ReviewNote     string  `json:"review_note"`
	Enrolled       bool    `json:"enrolled"`
}

const depCols = `d.id, d.name, d.relationship, d.dob, d.document_status, d.document_name, d.review_note,
	EXISTS (SELECT 1 FROM benefit_enrolment_dependants x JOIN benefit_enrolments en ON en.tenant_id=x.tenant_id AND en.id=x.enrolment_id WHERE x.tenant_id=d.tenant_id AND x.dependant_id=d.id AND en.status='active')`

func scanDep(r interface{ Scan(...any) error }) (*depOut, error) {
	var d depOut
	var dob time.Time
	if err := r.Scan(&d.ID, &d.Name, &d.Relationship, &dob, &d.DocumentStatus, &d.DocumentName, &d.ReviewNote, &d.Enrolled); err != nil {
		return nil, err
	}
	d.DOB = fmtDate(dob)
	return &d, nil
}

// MyDependants handles GET /me/dependants.
func MyDependants(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT `+depCols+` FROM benefit_dependants d WHERE d.tenant_id=$1 AND d.employee_id=$2 AND d.deleted_at IS NULL ORDER BY d.created_at, d.id LIMIT 50`, p.TenantID, e.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []*depOut{}
	for rows.Next() {
		d, err := scanDep(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	n := int64(len(out))
	return core.PageReply(ctx, out, core.PageInfo{Limit: len(out), Total: core.Total(n)})
}

type depCreate struct {
	Name         string `json:"name" validate:"required,notblank,min=2,max=120"`
	Relationship string `json:"relationship" validate:"required,oneof=spouse child parent other"`
	DOB          string `json:"dob" validate:"required,len=10"`
}

const maxDependants = 12

// AddDependant handles POST /me/dependants.
func AddDependant(ctx contractshttp.Context) contractshttp.Response {
	var req depCreate
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	dob, err := parseDate(req.DOB)
	if err != nil {
		return core.Fail(ctx, valErr("dob", err.Error()))
	}
	now := today()
	if dob.After(now) {
		return core.Fail(ctx, valErr("dob", "Date of birth cannot be in the future"))
	}
	if dob.Before(now.AddDate(-110, 0, 0)) {
		return core.Fail(ctx, valErr("dob", "Date of birth is not plausible"))
	}
	if req.Relationship == "child" && dob.Before(now.AddDate(-25, 0, 0)) {
		return core.Fail(ctx, valErr("dob", "Children can be covered up to age 25"))
	}
	if req.Relationship == "spouse" && dob.After(now.AddDate(-16, 0, 0)) {
		return core.Fail(ctx, valErr("dob", "A spouse must be at least 16"))
	}
	db := core.DBFor(ctx)
	if err := lockEmployee(ctx, db, p.TenantID, e.ID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var total, spouses int
	if err := db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE relationship='spouse') FROM benefit_dependants WHERE tenant_id=$1 AND employee_id=$2 AND deleted_at IS NULL`, p.TenantID, e.ID).Scan(&total, &spouses); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if total >= maxDependants {
		return core.Fail(ctx, core.ErrConflict("You can register at most 12 dependants"))
	}
	if req.Relationship == "spouse" && spouses > 0 {
		return core.Fail(ctx, valErr("relationship", "You already have a spouse registered"))
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO benefit_dependants (tenant_id, employee_id, name, relationship, dob) VALUES ($1,$2,$3,$4,$5::date) RETURNING id`,
		p.TenantID, e.ID, strings.TrimSpace(req.Name), req.Relationship, fmtDate(dob)).Scan(&id)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("This dependant is already registered"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	d, err := scanDep(db.QueryRowContext(ctx, `SELECT `+depCols+` FROM benefit_dependants d WHERE d.tenant_id=$1 AND d.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.dependant.add", ObjectType: "benefit_dependant", ObjectID: id.String(), EntityID: entityPtr(e.EntityID), Sensitive: true,
		After: map[string]any{"relationship": req.Relationship}})
	return core.Created(ctx, d)
}

// RemoveDependant handles DELETE /me/dependants/{id}: the dependant leaves any live enrolment (premium recalculated).
func RemoveDependant(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Dependant"))
	}
	db := core.DBFor(ctx)
	if err := lockEmployee(ctx, db, p.TenantID, e.ID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	res, err := db.ExecContext(ctx, `UPDATE benefit_dependants SET deleted_at=now(), updated_at=now() WHERE tenant_id=$1 AND id=$2 AND employee_id=$3 AND deleted_at IS NULL`, p.TenantID, id, e.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Dependant"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE benefit_enrolments en SET dependants_count = dependants_count - 1, updated_at=now(),
		employee_premium_minor = employee_premium_minor - (SELECT per_dependant_minor FROM benefit_plans p WHERE p.tenant_id=en.tenant_id AND p.id=en.plan_id)
		WHERE en.tenant_id=$1 AND en.status='active' AND EXISTS (SELECT 1 FROM benefit_enrolment_dependants x WHERE x.tenant_id=en.tenant_id AND x.enrolment_id=en.id AND x.dependant_id=$2)`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM benefit_enrolment_dependants x USING benefit_enrolments en WHERE x.tenant_id=$1 AND x.dependant_id=$2 AND en.tenant_id=x.tenant_id AND en.id=x.enrolment_id AND en.status='active'`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.dependant.remove", ObjectType: "benefit_dependant", ObjectID: id.String(), EntityID: entityPtr(e.EntityID), Sensitive: true})
	return core.NoContent(ctx)
}

// UploadDependantDocument handles POST /me/dependants/{id}/documents (multipart field "file").
func UploadDependantDocument(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Dependant"))
	}
	db := core.DBFor(ctx)
	var status string
	if err := db.QueryRowContext(ctx, `SELECT document_status FROM benefit_dependants WHERE tenant_id=$1 AND id=$2 AND employee_id=$3 AND deleted_at IS NULL`, p.TenantID, id, e.ID).Scan(&status); err != nil {
		return core.Fail(ctx, core.ErrNotFound("Dependant"))
	}
	if status == "verified" {
		return core.Fail(ctx, core.ErrConflict("This document has already been verified"))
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
	st, err := timeben.Save(p.TenantID, "dependants", id, f, hdr)
	var bad timeben.ErrBadFile
	if errors.As(err, &bad) {
		return core.Fail(ctx, valErr("file", bad.Msg))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE benefit_dependants SET document_key=$3, document_name=$4, document_content_type=$5, document_status='submitted', document_uploaded_at=now(), review_note='', updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, st.Key, st.OrigName, st.ContentType); err != nil {
		timeben.Remove(p.TenantID, st.Key)
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.dependant.document", ObjectType: "benefit_dependant", ObjectID: id.String(), EntityID: entityPtr(e.EntityID), Sensitive: true,
		After: map[string]any{"size": st.Size, "content_type": st.ContentType}})
	d, err := scanDep(db.QueryRowContext(ctx, `SELECT `+depCols+` FROM benefit_dependants d WHERE d.tenant_id=$1 AND d.id=$2`, p.TenantID, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, d)
}

// DownloadDependantDocument handles GET /me/dependants/{id}/document (owner only).
func DownloadDependantDocument(ctx contractshttp.Context) contractshttp.Response {
	p, e, err := self(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Document"))
	}
	return serveDocument(ctx, p.TenantID, id, &e.ID, nil)
}

func serveDocument(ctx contractshttp.Context, tenant, id uuid.UUID, owner *uuid.UUID, sc *core.Scope) contractshttp.Response {
	db := core.DBFor(ctx)
	var key, name, ctype *string
	var empID, entity uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT d.document_key, d.document_name, d.document_content_type, d.employee_id, e.entity_id FROM benefit_dependants d JOIN employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id
		WHERE d.tenant_id=$1 AND d.id=$2 AND d.deleted_at IS NULL`, tenant, id).Scan(&key, &name, &ctype, &empID, &entity)
	if err != nil || key == nil {
		return core.Fail(ctx, core.ErrNotFound("Document"))
	}
	if owner != nil && empID != *owner {
		return core.Fail(ctx, core.ErrNotFound("Document"))
	}
	if sc != nil && !sc.Allows(uuid.Nil, entityPtr(entity), false) {
		return core.Fail(ctx, core.ErrNotFound("Document"))
	}
	data, err := timeben.Read(tenant, *key)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Document"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.dependant.document.download", ObjectType: "benefit_dependant", ObjectID: id.String(), EntityID: entityPtr(entity), Sensitive: true})
	safe := strings.ReplaceAll(*name, `"`, "_")
	return core.Bytes(ctx, http.StatusOK, *ctype, data).Header("Content-Disposition", `attachment; filename="`+safe+`"`).Header("Cache-Control", "private, no-store")
}
