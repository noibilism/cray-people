package lifecycle

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/modules/integrations"
)

type offboardingSummary struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmployeeName string    `json:"employee_name"`
	JobTitle     string    `json:"job_title"`
	EntityName   string    `json:"entity_name"`
	Reason       string    `json:"reason"`
	LastDay      string    `json:"last_day"`
	Status       string    `json:"status"`
	AccessStatus string    `json:"access_status"`
	TasksDone    int       `json:"tasks_done"`
	TasksTotal   int       `json:"tasks_total"`
	Badges       []string  `json:"badges"`
}

func summarizeOff(h *caseHead, done, total int, c integrations.ActionCounts) offboardingSummary {
	return offboardingSummary{ID: h.ID, EmployeeID: h.EmployeeID, EmployeeName: h.name(), JobTitle: h.Title, EntityName: h.Entity, Reason: h.Reason,
		LastDay: fmtDay(h.Anchor), Status: caseStatus(h), AccessStatus: h.AccessStatus, TasksDone: done, TasksTotal: total, Badges: badgesFor(c)}
}

type handoverItem struct {
	Label string `json:"label" validate:"required,notblank,max=80"`
	Value string `json:"value" validate:"required,notblank,max=200"`
}

type assetOut struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Tag        string     `json:"tag"`
	Status     string     `json:"status"`
	ReturnedAt *time.Time `json:"returned_at"`
}

type finalPayOut struct {
	Status   string `json:"status"`
	Currency string `json:"currency"`
	Amount   *int64 `json:"amount"` // minor units
	Notes    string `json:"notes"`
}

type exitOut struct {
	Status      string     `json:"status"`
	ScheduledAt *time.Time `json:"scheduled_at"`
	Notes       string     `json:"notes"`
}

type offboardingDetail struct {
	offboardingSummary
	AccessRevokedAt *time.Time      `json:"access_revoked_at"`
	Tasks           []taskOut       `json:"tasks"`
	Access          []provisionItem `json:"access"`
	Handover        []handoverItem  `json:"handover"`
	Assets          []assetOut      `json:"assets"`
	FinalPay        *finalPayOut    `json:"final_pay"`
	ExitInterview   *exitOut        `json:"exit_interview"`
	RetentionUntil  *string         `json:"retention_until"`
}

func loadOffboardingDetail(ctx context.Context, db core.DBTX, tenantID uuid.UUID, h *caseHead) (*offboardingDetail, error) {
	tasks, err := loadTasks(ctx, db, tenantID, h.ID, "")
	if err != nil {
		return nil, err
	}
	done := 0
	for _, t := range tasks {
		if t.Done {
			done++
		}
	}
	acts, err := integrations.ActionsForEmployee(ctx, db, tenantID, h.EmployeeID, "leaver")
	if err != nil {
		return nil, err
	}
	counts := integrations.ActionCounts{}
	for _, a := range acts {
		counts[a.Status]++
	}
	d := &offboardingDetail{offboardingSummary: summarizeOff(h, done, len(tasks), counts), AccessRevokedAt: h.AccessRevokedAt, Tasks: tasks, Access: provisionItems(acts),
		Handover: []handoverItem{}, Assets: []assetOut{}}
	if h.PurgedAt == nil {
		_ = json.Unmarshal(h.Handover, &d.Handover)
	}
	if h.RetentionUntil != nil {
		r := fmtDay(*h.RetentionUntil)
		d.RetentionUntil = &r
	}
	if h.FinalPayStatus != "" {
		d.FinalPay = &finalPayOut{Status: h.FinalPayStatus, Currency: h.FinalPayCurrency, Amount: h.FinalPayMinor, Notes: h.FinalPayNotes}
	}
	if h.ExitStatus != "" {
		d.ExitInterview = &exitOut{Status: h.ExitStatus, ScheduledAt: h.ExitScheduledAt, Notes: h.ExitNotes}
	}
	rows, err := db.QueryContext(ctx, `SELECT asset_id, name, tag, status, returned_at FROM lifecycle_asset_holdings WHERE tenant_id=$1 AND employee_id=$2 ORDER BY assigned_at, asset_id`, tenantID, h.EmployeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a assetOut
		var ret *time.Time
		if err := rows.Scan(&a.ID, &a.Name, &a.Tag, &a.Status, &ret); err != nil {
			return nil, err
		}
		a.ReturnedAt = ret
		d.Assets = append(d.Assets, a)
	}
	return d, rows.Err()
}

// ListOffboarding handles GET /admin/offboarding?status=&q=&page=&limit= (the list the frontend needs).
func ListOffboarding(ctx contractshttp.Context) contractshttp.Response {
	return listCases(ctx, "offboarding", "", nil)
}

// GetOffboarding handles GET /admin/offboarding/{id}.
func GetOffboarding(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Offboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	h, err := loadHead(ctx, db, core.TenantID(ctx), id, "offboarding", false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := loadOffboardingDetail(ctx, db, core.TenantID(ctx), h)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, d)
}

type startReq struct {
	EmployeeID string `json:"employee_id" validate:"required,uuid"`
	LastDay    string `json:"last_day" validate:"required,max=10"`
	Reason     string `json:"reason" validate:"required,oneof=resignation dismissal redundancy end_of_contract retirement other"`
}

// StartOffboarding handles POST /admin/offboarding: opens the case, creates the checklist and asks provisioning for a leaver plan.
func StartOffboarding(ctx contractshttp.Context) contractshttp.Response {
	var req startReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	last, ok := parseDay(req.LastDay)
	if !ok {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"last_day": "must be a date (YYYY-MM-DD)"}))
	}
	if last.Before(today().AddDate(0, 0, -30)) || last.After(today().AddDate(1, 0, 0)) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"last_day": "must be within 30 days ago and one year ahead"}))
	}
	empID, _ := uuid.Parse(req.EmployeeID)
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	var status string
	err := db.QueryRowContext(ctx, `SELECT status FROM employees WHERE tenant_id=$1 AND id=$2 FOR SHARE`, tenantID, empID).Scan(&status)
	if err != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"employee_id": "does not exist"}))
	}
	if status == "terminated" {
		return core.Fail(ctx, core.ErrConflict("This employee has already left"))
	}
	p := core.PrincipalFrom(ctx)
	id, created, err := instantiate(ctx, db, tenantID, "offboarding", empID, last, req.Reason, &p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !created {
		return core.Fail(ctx, core.ErrConflict("An offboarding case is already open for this employee"))
	}
	if err := emitStarted(ctx, db, tenantID, id, empID, last, req.Reason, &p.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.offboarding.start", ObjectType: "lifecycle_case", ObjectID: id.String(), After: map[string]any{"employee_id": empID.String(), "last_day": req.LastDay, "reason": req.Reason}})
	h, err := loadHead(ctx, db, tenantID, id, "offboarding", false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := loadOffboardingDetail(ctx, db, tenantID, h)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.Created(ctx, d)
}

// emitStarted tells the world an offboarding began: people may mark the employee on notice, provisioning plans the leaver actions.
func emitStarted(ctx context.Context, db core.DBTX, tenantID, caseID, empID uuid.UUID, last time.Time, reason string, by *uuid.UUID) error {
	if err := core.Emit(ctx, db, tenantID, core.DomainEvent{Name: "offboarding.started", ObjectType: "lifecycle_case", ObjectID: caseID, ActorID: by,
		Payload:        map[string]any{"employee_id": empID.String(), "case_id": caseID.String(), "last_day": fmtDay(last), "reason": reason},
		IdempotencyKey: "offboarding-started:" + caseID.String()}); err != nil {
		return err
	}
	return core.Emit(ctx, db, tenantID, core.DomainEvent{Name: "provisioning.requested", ObjectType: "lifecycle_case", ObjectID: caseID, ActorID: by,
		Payload:        map[string]any{"employee_id": empID.String(), "kind": "leaver", "last_day": fmtDay(last)},
		IdempotencyKey: "provisioning-requested:leaver:" + caseID.String()})
}

// CompleteOffboardingTask handles POST /admin/offboarding/{id}/tasks/{taskId}/complete.
func CompleteOffboardingTask(ctx contractshttp.Context) contractshttp.Response {
	return completeHandler(ctx, "offboarding", "admin")
}

// RevokeAccess handles POST /admin/offboarding/{id}/revoke-access: access is revoked now, not at 17:00 on the last day.
func RevokeAccess(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Offboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	h, err := loadHead(ctx, db, tenantID, id, "offboarding", true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if h.Status != "active" {
		return core.Fail(ctx, core.ErrConflict("This case is closed"))
	}
	if h.AccessStatus == "revoked" {
		return core.Fail(ctx, core.ErrConflict("Access has already been revoked"))
	}
	p := core.PrincipalFrom(ctx)
	if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET access_status='revoked', access_revoked_at=now(), updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := core.Emit(ctx, db, tenantID, core.DomainEvent{Name: "provisioning.requested", ObjectType: "lifecycle_case", ObjectID: id, ActorID: &p.UserID,
		Payload:        map[string]any{"employee_id": h.EmployeeID.String(), "kind": "leaver", "last_day": fmtDay(today()), "immediate": true},
		IdempotencyKey: "provisioning-requested:revoke:" + id.String()}); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := core.Emit(ctx, db, tenantID, core.DomainEvent{Name: "offboarding.access_revoked", ObjectType: "lifecycle_case", ObjectID: id, ActorID: &p.UserID,
		Payload:        map[string]any{"employee_id": h.EmployeeID.String(), "case_id": id.String()},
		IdempotencyKey: "offboarding-access-revoked:" + id.String()}); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.offboarding.revoke_access", ObjectType: "lifecycle_case", ObjectID: id.String(), Sensitive: true, After: map[string]any{"employee_id": h.EmployeeID.String()}})
	return offboardingReply(ctx, db, tenantID, id)
}

func offboardingReply(ctx contractshttp.Context, db core.DBTX, tenantID, id uuid.UUID) contractshttp.Response {
	h, err := loadHead(ctx, db, tenantID, id, "offboarding", false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := loadOffboardingDetail(ctx, db, tenantID, h)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, d)
}

type finalPayReq struct {
	Status      string `json:"status" validate:"omitempty,oneof=flagged ready paid"`
	Currency    string `json:"currency" validate:"omitempty,len=3,uppercase"`
	AmountMinor *int64 `json:"amount_minor" validate:"omitempty,min=0,max=100000000000000"`
	Notes       string `json:"notes" validate:"max=1000"`
}

// SetFinalPay handles POST /admin/offboarding/{id}/final-pay: flags final pay for payroll (amounts need payroll:run).
func SetFinalPay(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Offboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req finalPayReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Status == "" {
		req.Status = "flagged"
	}
	p := core.PrincipalFrom(ctx)
	if (req.AmountMinor != nil || req.Currency != "") && !p.Has("payroll:run") {
		return core.Fail(ctx, core.ErrForbidden("Setting a final pay amount needs payroll access"))
	}
	if req.AmountMinor != nil && req.Currency == "" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"currency": "is required with an amount"}))
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	h, err := loadHead(ctx, db, tenantID, id, "offboarding", true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if h.PurgedAt != nil {
		return core.Fail(ctx, core.ErrConflict("This case has been archived"))
	}
	if h.FinalPayStatus == "paid" {
		return core.Fail(ctx, core.ErrConflict("Final pay is already marked as paid"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET final_pay_status=$3, final_pay_currency=CASE WHEN $4<>'' THEN $4 ELSE final_pay_currency END,
		final_pay_minor=coalesce($5, final_pay_minor), final_pay_notes=$6, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenantID, id, req.Status, req.Currency, req.AmountMinor, strings.TrimSpace(req.Notes)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := core.Emit(ctx, db, tenantID, core.DomainEvent{Name: "offboarding.final_pay.flagged", ObjectType: "lifecycle_case", ObjectID: id, ActorID: &p.UserID,
		Payload:        map[string]any{"employee_id": h.EmployeeID.String(), "case_id": id.String(), "last_day": fmtDay(h.Anchor), "status": req.Status},
		IdempotencyKey: "offboarding-final-pay:" + id.String() + ":" + req.Status}); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.offboarding.final_pay", ObjectType: "lifecycle_case", ObjectID: id.String(), Sensitive: true, After: map[string]any{"status": req.Status, "has_amount": req.AmountMinor != nil}})
	return offboardingReply(ctx, db, tenantID, id)
}

type exitReq struct {
	Status      string `json:"status" validate:"required,oneof=scheduled done declined"`
	ScheduledAt string `json:"scheduled_at" validate:"max=40"`
	Notes       string `json:"notes" validate:"max=5000"`
}

// RecordExitInterview handles POST /admin/offboarding/{id}/exit-interview. Finishing it completes the checklist task.
func RecordExitInterview(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Offboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req exitReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	var at any
	if req.ScheduledAt != "" {
		t, err := time.Parse(time.RFC3339, req.ScheduledAt)
		if err != nil {
			d, ok := parseDay(req.ScheduledAt)
			if !ok {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"scheduled_at": "must be an RFC 3339 time or a date"}))
			}
			t = d
		}
		at = t
	} else if req.Status == "scheduled" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"scheduled_at": "is required when scheduling"}))
	}
	if req.Notes != "" && req.Status != "done" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"notes": "can only be recorded once the interview is done"}))
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	h, err := loadHead(ctx, db, tenantID, id, "offboarding", true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if h.PurgedAt != nil {
		return core.Fail(ctx, core.ErrConflict("This case has been archived"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET exit_status=$3, exit_scheduled_at=coalesce($4, exit_scheduled_at), exit_notes=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenantID, id, req.Status, at, strings.TrimSpace(req.Notes)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Status != "scheduled" {
		if _, err := db.ExecContext(ctx, `UPDATE lifecycle_tasks SET status='done', completed_at=now(), completed_by=$3 WHERE tenant_id=$1 AND case_id=$2 AND key='exit_interview' AND status='open'`, tenantID, id, core.PrincipalFrom(ctx).UserID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err := closeIfDone(ctx, db, tenantID, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.offboarding.exit_interview", ObjectType: "lifecycle_case", ObjectID: id.String(), Sensitive: true, After: map[string]any{"status": req.Status}})
	return offboardingReply(ctx, db, tenantID, id)
}

type handoverReq struct {
	Items []handoverItem `json:"items" validate:"required,max=20,dive"`
}

// SetHandover handles POST /admin/offboarding/{id}/handover: replaces the data handover list.
func SetHandover(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Offboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req handoverReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	for i := range req.Items {
		req.Items[i].Label, req.Items[i].Value = strings.TrimSpace(req.Items[i].Label), strings.TrimSpace(req.Items[i].Value)
	}
	raw, _ := json.Marshal(req.Items)
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	h, err := loadHead(ctx, db, tenantID, id, "offboarding", true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if h.PurgedAt != nil {
		return core.Fail(ctx, core.ErrConflict("This case has been archived"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET handover=$3::jsonb, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, id, string(raw)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.offboarding.handover", ObjectType: "lifecycle_case", ObjectID: id.String(), After: map[string]any{"items": len(req.Items)}})
	return offboardingReply(ctx, db, tenantID, id)
}
