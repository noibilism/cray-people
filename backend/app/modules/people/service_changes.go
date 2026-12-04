package people

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

type crKind int

const (
	crText crKind = iota
	crPhone
	crDate
	crBank
	crBio
)

type crSpec struct {
	label     string
	kind      crKind
	max       int
	sensitive bool
}

// crFields is the allowlist of profile fields that can change through a request.
var crFields = map[string]crSpec{
	"legal_name":                     {"Legal name", crText, 160, false},
	"date_of_birth":                  {"Date of birth", crDate, 10, true},
	"address":                        {"Home address", crText, 300, false},
	"emergency_contact_name":         {"Emergency contact", crText, 120, false},
	"emergency_contact_phone":        {"Emergency contact phone", crPhone, 32, false},
	"emergency_contact_relationship": {"Emergency contact relationship", crText, 60, false},
	"phone":                          {"Phone", crPhone, 32, false},
	"bank_account":                   {"Bank account", crBank, 34, true},
}

// Bio data fields an employee can request to change (blood group and genotype are HR only and not listed).
func init() {
	for _, f := range bioSelfService {
		crFields[f] = crSpec{bioLabels[f], crBio, bioMax[f], false}
	}
}

const maskedAll = "****"

// crThirdPartyPII are requested fields that describe someone other than the employee (next of kin). The request screen
// shows them to the approver, but the append-only audit chain cannot honour erasure, so the audit entry carries the
// field name only: values are masked and the entry is flagged sensitive.
var crThirdPartyPII = map[string]bool{"next_of_kin_name": true, "next_of_kin_phone": true, "next_of_kin_address": true}

// auditSensitive reports whether audit entries for a change request on field must be flagged sensitive.
func (s crSpec) auditSensitive(field string) bool { return s.sensitive || crThirdPartyPII[field] }

// auditValue is the form of a value that may be written to the audit chain.
func (s crSpec) auditValue(field, v string) string {
	if crThirdPartyPII[field] {
		return maskedAll
	}
	return s.display(v)
}

// normaliseCR validates a requested value and returns the canonical text to store.
func normaliseCR(field, value string, details *changeRequestDetails) (crSpec, string, map[string]any, error) {
	spec, ok := crFields[field]
	if !ok {
		return spec, "", nil, core.ErrValidation(map[string]string{"field": "is not a field that can be changed by request"})
	}
	v := strings.TrimSpace(value)
	det := map[string]any{}
	switch spec.kind {
	case crText:
		v = cleanText(v, spec.max)
		if v == "" {
			return spec, "", nil, core.ErrValidation(map[string]string{"value": "cannot be empty"})
		}
	case crPhone:
		v = cleanText(v, spec.max)
		if !validPhone(v) {
			return spec, "", nil, core.ErrValidation(map[string]string{"value": "must be a valid phone number"})
		}
	case crBio:
		n, err := normaliseBio(field, v)
		if err != nil {
			// the request body names the field "value"
			var ae *core.AppError
			if errors.As(err, &ae) {
				if f, ok := ae.Details["fields"].(map[string]string); ok {
					return spec, "", nil, core.ErrValidation(map[string]string{"value": f[field]})
				}
			}
			return spec, "", nil, err
		}
		if n == "" {
			return spec, "", nil, core.ErrValidation(map[string]string{"value": "cannot be empty"})
		}
		v = n
	case crDate:
		d, err := parseDate("value", v)
		if err != nil {
			return spec, "", nil, err
		}
		if d.After(today().AddDate(-14, 0, 0)) || d.Before(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
			return spec, "", nil, core.ErrValidation(map[string]string{"value": "is not a plausible date of birth"})
		}
		v = dateStr(d)
	case crBank:
		n, err := normaliseAccountNumber(v)
		if err != nil {
			return spec, "", nil, core.ErrValidation(map[string]string{"value": "must be 6 to 34 letters or digits"})
		}
		v = n
		if details == nil || cleanText(details.BankName, 120) == "" || cleanText(details.AccountName, 120) == "" {
			return spec, "", nil, core.ErrValidation(map[string]string{"details": "bank_name and account_name are required"})
		}
		det["bank_name"] = cleanText(details.BankName, 120)
		det["account_name"] = cleanText(details.AccountName, 120)
		det["bank_code"] = cleanText(details.BankCode, 12)
	}
	return spec, v, det, nil
}

func (s crSpec) display(value string) string {
	if !s.sensitive {
		return value
	}
	if s.kind == crBank {
		return maskLast4(last4(value))
	}
	return maskedAll
}

// currentDisplay returns the current value of a field for the request screen (masked when sensitive).
func currentDisplay(ctx context.Context, db core.DBTX, tenant uuid.UUID, e *empRec, pr *profileRec, field string) (string, error) {
	switch field {
	case "legal_name":
		if pr.LegalName != "" {
			return pr.LegalName, nil
		}
		return e.name(), nil
	case "address":
		return pr.Address, nil
	case "emergency_contact_name":
		return pr.ECName, nil
	case "emergency_contact_phone":
		return pr.ECPhone, nil
	case "emergency_contact_relationship":
		return pr.ECRelation, nil
	case "phone":
		return e.Phone, nil
	case "date_of_birth":
		if pr.DOBEnc != "" {
			return maskedAll, nil
		}
		return "", nil
	case "bank_account":
		b, err := activeBank(ctx, db, tenant, e.ID)
		if err != nil || b == nil {
			return "", err
		}
		return maskLast4(b.Last4), nil
	}
	if spec, ok := crFields[field]; ok && spec.kind == crBio {
		return pr.Bio[field], nil
	}
	return "", nil
}

// createChangeRequest stores a pending request. A newer request for the same field supersedes an open one.
func createChangeRequest(ctx context.Context, db core.DBTX, p *core.Principal, e *empRec, field, value string, details *changeRequestDetails, reason string) (*changeRequestOut, error) {
	spec, v, det, err := normaliseCR(field, value, details)
	if err != nil {
		return nil, err
	}
	tenant := p.TenantID
	pr, err := loadProfile(ctx, db, tenant, e.ID)
	if err != nil {
		return nil, err
	}
	if spec.kind == crBank && !accountNameMatches(fmt.Sprint(det["account_name"]), e.First, e.Last, e.Preferred, pr.LegalName) {
		// reject a request for an account that is not the employee's own up front (the same check runs again at approval)
		return nil, core.ErrValidation(map[string]string{"account_name": "does not match the employee's name (" + e.name() + ")"})
	}
	cur, err := currentDisplay(ctx, db, tenant, e, pr, field)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE change_requests SET status = 'cancelled', reason = 'Superseded by a newer request', decided_at = now(), updated_at = now()
		WHERE tenant_id = $1 AND employee_id = $2 AND field = $3 AND status = 'pending'`, tenant, e.ID, field); err != nil {
		return nil, err
	}
	var plain, enc any
	if spec.sensitive {
		s, err := core.Svc().Crypto.EncryptString(tenant, lblCRValue, v)
		if err != nil {
			return nil, err
		}
		enc = s
	} else {
		plain = v
	}
	if spec.kind == crBank {
		det["currency"] = e.Currency
	}
	detJSON, err := json.Marshal(det)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var created time.Time
	err = db.QueryRowContext(ctx, `INSERT INTO change_requests (tenant_id, employee_id, field, current_display, new_value, new_value_enc, details, requested_by, reason)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id, created_at`, tenant, e.ID, field, nilIfEmpty(cur), plain, enc, detJSON, p.UserID, nilIfEmpty(cleanText(reason, 500))).Scan(&id, &created)
	if err != nil {
		return nil, err
	}
	if err := recordAudit(ctx, "people.change_request.create", e, nil, map[string]any{"field": field, "requested": spec.auditValue(field, v), "request_id": id.String()}, spec.auditSensitive(field), nil); err != nil {
		return nil, err
	}
	return &changeRequestOut{ID: id.String(), EmployeeID: e.ID.String(), EmployeeName: e.name(), Field: field, Label: spec.label, Current: cur, Requested: spec.display(v),
		OldValue: cur, NewValue: spec.display(v), Status: "pending", CreatedAt: created}, nil
}

type crRow struct {
	Tenant    uuid.UUID
	ID        uuid.UUID
	EmpID     uuid.UUID
	EmpName   string
	EmpUser   uuid.NullUUID
	EntityID  uuid.UUID
	Field     string
	Current   string
	NewValue  string
	NewEnc    string
	Details   []byte
	Status    string
	Reason    string
	CreatedAt time.Time
	DecidedAt *time.Time
}

const crSelect = `SELECT c.id, c.employee_id, e.first_name || ' ' || e.last_name, e.user_id, e.entity_id, c.field, coalesce(c.current_display,''), coalesce(c.new_value,''), coalesce(c.new_value_enc,''),
 c.details, c.status, coalesce(c.reason,''), c.created_at, c.decided_at
 FROM change_requests c JOIN employees e ON e.tenant_id = c.tenant_id AND e.id = c.employee_id`

func scanCR(r rowScanner, tenant uuid.UUID) (*crRow, error) {
	c := crRow{Tenant: tenant}
	if err := r.Scan(&c.ID, &c.EmpID, &c.EmpName, &c.EmpUser, &c.EntityID, &c.Field, &c.Current, &c.NewValue, &c.NewEnc, &c.Details, &c.Status, &c.Reason, &c.CreatedAt, &c.DecidedAt); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *crRow) out(withName bool) changeRequestOut {
	spec := crFields[c.Field]
	requested := c.NewValue
	if c.NewEnc != "" {
		// sensitive: show the mask only (bank gets the last 4 which are not secret to the owner)
		requested = maskedAll
		if spec.kind == crBank {
			if v, err := core.Svc().Crypto.DecryptString(c.Tenant, lblCRValue, c.NewEnc); err == nil {
				requested = maskLast4(last4(v))
			}
		}
	}
	o := changeRequestOut{ID: c.ID.String(), EmployeeID: c.EmpID.String(), Field: c.Field, Label: spec.label, Current: c.Current, Requested: requested,
		OldValue: c.Current, NewValue: requested, Status: c.Status, CreatedAt: c.CreatedAt, DecidedAt: c.DecidedAt}
	if withName {
		o.EmployeeName = c.EmpName
	}
	if c.Reason != "" {
		r := c.Reason
		o.Reason = &r
	}
	var det map[string]any
	if json.Unmarshal(c.Details, &det) == nil && len(det) > 0 {
		o.Details = det
	}
	return o
}

type rowsIter interface {
	Next() bool
	Scan(...any) error
	Err() error
}

func scanCRs(tenant uuid.UUID, rows rowsIter) ([]*crRow, error) {
	var out []*crRow
	for rows.Next() {
		c, err := scanCR(rows, tenant)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// listChangeRequests lists requests newest first with keyset pagination. scope limits by employee (and entity).
func listChangeRequests(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, employee *uuid.UUID, status string, pq core.PageQuery) ([]*crRow, string, error) {
	b := &qb{}
	b.add(`c.tenant_id = ?`, tenant)
	if scope != nil {
		where, sargs := scope.SQL("e.user_id", "e.entity_id", b.next())
		b.args = append(b.args, sargs...)
		b.conds = append(b.conds, where)
	}
	if employee != nil {
		b.add(`c.employee_id = ?`, *employee)
	}
	switch status {
	case "":
	case "pending", "approved", "rejected", "cancelled":
		b.add(`c.status = ?`, status)
	default:
		return nil, "", core.ErrValidation(map[string]string{"status": "must be pending, approved, rejected or cancelled"})
	}
	if len(pq.Cursor) > 0 {
		if len(pq.Cursor) != 2 {
			return nil, "", core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		ts, err := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, err2 := uuid.Parse(pq.Cursor[1])
		if err != nil || err2 != nil {
			return nil, "", core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		b.add(`(c.created_at, c.id) < (?, ?)`, ts, id)
	}
	b.args = append(b.args, pq.Limit+1)
	rows, err := db.QueryContext(ctx, crSelect+` WHERE `+b.where()+` ORDER BY c.created_at DESC, c.id DESC LIMIT $`+itoa(len(b.args)), b.args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out, err := scanCRs(tenant, rows)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		next = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return out, next, nil
}

// decideChangeRequest approves (applying the change atomically with the audit event) or rejects a pending request.
func decideChangeRequest(ctx context.Context, db core.DBTX, p *core.Principal, scope core.Scope, id uuid.UUID, approve bool, reason string) (*changeRequestOut, error) {
	tenant := p.TenantID
	where, sargs := scope.SQL("e.user_id", "e.entity_id", 3)
	args := append([]any{tenant, id}, sargs...)
	c, err := scanCR(db.QueryRowContext(ctx, crSelect+` WHERE c.tenant_id = $1 AND c.id = $2 AND `+where+` FOR UPDATE OF c`, args...), tenant)
	if isNoRows(err) {
		return nil, core.ErrNotFound("Change request")
	}
	if err != nil {
		return nil, err
	}
	if c.Status != "pending" {
		return nil, core.ErrConflict("This request has already been " + c.Status)
	}
	if c.EmpUser.Valid && c.EmpUser.UUID == p.UserID {
		return nil, core.ErrForbidden("You cannot decide your own change request")
	}
	if !approve && strings.TrimSpace(reason) == "" {
		return nil, core.ErrValidation(map[string]string{"reason": "is required when rejecting"})
	}
	e, err := getEmployee(ctx, db, tenant, c.EmpID, true)
	if err != nil {
		return nil, err
	}
	spec := crFields[c.Field]
	status := "rejected"
	if approve {
		status = "approved"
		value := c.NewValue
		if c.NewEnc != "" {
			if value, err = core.Svc().Crypto.DecryptString(tenant, lblCRValue, c.NewEnc); err != nil {
				return nil, err
			}
		}
		if err := applyChange(ctx, db, p, e, c, value); err != nil {
			return nil, err
		}
	}
	res := db.QueryRowContext(ctx, `UPDATE change_requests SET status = $3, decided_by = $4, decided_at = now(), reason = $5, updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND status = 'pending' RETURNING decided_at`, tenant, id, status, p.UserID, nilIfEmpty(cleanText(reason, 500)))
	var decided time.Time
	if err := res.Scan(&decided); err != nil {
		if isNoRows(err) {
			return nil, core.ErrConflict("This request has already been decided")
		}
		return nil, err
	}
	c.Status, c.DecidedAt, c.Reason = status, &decided, cleanText(reason, 500)
	action := "people.change_request." + map[bool]string{true: "approve", false: "reject"}[approve]
	if err := recordAudit(ctx, action, e, map[string]any{"field": c.Field, "current": spec.auditValue(c.Field, c.Current)}, map[string]any{"field": c.Field, "status": status, "reason": c.Reason}, spec.auditSensitive(c.Field), map[string]any{"request_id": id.String()}); err != nil {
		return nil, err
	}
	if c.EmpUser.Valid {
		title, body := "Change request approved", "Your request to change "+strings.ToLower(spec.label)+" was approved."
		if !approve {
			title, body = "Change request rejected", "Your request to change "+strings.ToLower(spec.label)+" was rejected: "+c.Reason
		}
		if err := core.Notify(ctx, c.EmpUser.UUID, "people", title, body, "/profile"); err != nil {
			return nil, err
		}
	}
	o := c.out(true)
	return &o, nil
}

// applyChange writes an approved value to the profile, bank account or employee record.
func applyChange(ctx context.Context, db core.DBTX, p *core.Principal, e *empRec, c *crRow, value string) error {
	tenant := p.TenantID
	a := actorOf(p)
	switch c.Field {
	case "legal_name", "address", "emergency_contact_name", "emergency_contact_phone", "emergency_contact_relationship":
		if err := setProfileText(ctx, db, tenant, e.ID, c.Field, value); err != nil {
			return err
		}
	case "date_of_birth":
		if err := setProfileSecret(ctx, db, tenant, e.ID, "date_of_birth", value); err != nil {
			return err
		}
	case "gender", "marital_status", "nationality", "state_of_origin", "lga", "alternate_phone", "city", "state", "country_of_residence",
		"next_of_kin_name", "next_of_kin_relationship", "next_of_kin_phone", "next_of_kin_address":
		// re-validate at approval: the stored value is trusted no further than the API that wrote it
		v, err := normaliseBio(c.Field, value)
		if err != nil {
			return err
		}
		if err := setProfileText(ctx, db, tenant, e.ID, c.Field, v); err != nil {
			return err
		}
	case "phone":
		if _, err := db.ExecContext(ctx, `UPDATE employees SET phone = $3, updated_at = now() WHERE tenant_id = $1 AND id = $2`, tenant, e.ID, value); err != nil {
			return err
		}
	case "bank_account":
		var det map[string]string
		if err := json.Unmarshal(c.Details, &det); err != nil {
			return err
		}
		ccy := det["currency"]
		if ccy == "" {
			ccy = e.Currency
		}
		if err := setBank(ctx, db, tenant, e.ID, det["bank_code"], det["bank_name"], det["account_name"], value, ccy, "self_request", a); err != nil {
			return err
		}
	default:
		return core.ErrInternal(nil)
	}
	if _, err := addHistory(ctx, db, tenant, e.ID, "profile", "applied", today(), crFields[c.Field].label+" updated through an approved change request", map[string]any{"field": c.Field}, "", a); err != nil {
		return err
	}
	return emit(ctx, db, tenant, "employee.updated", e, a, map[string]any{"changed_fields": []string{c.Field}, "via": "change_request"}, "")
}

// cancelChangeRequest lets the owner withdraw a pending request.
func cancelChangeRequest(ctx context.Context, db core.DBTX, p *core.Principal, emp uuid.UUID, id uuid.UUID) error {
	res, err := db.ExecContext(ctx, `UPDATE change_requests SET status = 'cancelled', decided_at = now(), updated_at = now() WHERE tenant_id = $1 AND id = $2 AND employee_id = $3 AND status = 'pending'`, p.TenantID, id, emp)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM change_requests WHERE tenant_id = $1 AND id = $2 AND employee_id = $3)`, p.TenantID, id, emp).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return core.ErrNotFound("Change request")
		}
		return core.ErrConflict("Only pending requests can be cancelled")
	}
	return core.Audit.Record(ctx, core.AuditEvent{Action: "people.change_request.cancel", ObjectType: "change_request", ObjectID: id.String()})
}

func itoa(n int) string { return strconv.Itoa(n) }
