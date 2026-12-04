package lifecycle

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/modules/integrations"
)

var ownerLabels = map[string]string{"hr": "HR", "it": "IT", "manager": "Line manager", "employee": "Employee", "finance": "Finance"}

// taskOut is a task as the admin and employee screens read it. It carries both the admin shape
// (done, due_at) and the employee shape (complete, due_date, category).
type taskOut struct {
	ID          uuid.UUID  `json:"id"`
	Key         string     `json:"key"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Owner       string     `json:"owner"`
	OwnerRole   string     `json:"owner_role"`
	Type        string     `json:"type"`
	Category    string     `json:"category"`
	Provider    string     `json:"provider"`
	Done        bool       `json:"done"`
	Complete    bool       `json:"complete"`
	Auto        bool       `json:"auto"`
	CompletedAt *time.Time `json:"completed_at"`
	DueAt       *string    `json:"due_at"`
	DueDate     *string    `json:"due_date"`
	Blocked     bool       `json:"blocked"`
	BlockedBy   []string   `json:"blocked_by"`
}

// caseHead is a case row joined with the employee facts the screens need.
type caseHead struct {
	ID, EmployeeID   uuid.UUID
	Kind, Status     string
	Anchor           time.Time
	Reason           string
	AccessStatus     string
	AccessRevokedAt  *time.Time
	Handover         []byte
	FinalPayStatus   string
	FinalPayCurrency string
	FinalPayMinor    *int64
	FinalPayNotes    string
	ExitStatus       string
	ExitScheduledAt  *time.Time
	ExitNotes        string
	RetentionUntil   *time.Time
	PurgedAt         *time.Time
	CompletedAt      *time.Time
	CreatedAt        time.Time
	First, Last      string
	Title, Entity    string
	EmpStatus        string
	ManagerID        *uuid.UUID
	UserID           *uuid.UUID
}

func (h *caseHead) name() string { return strings.TrimSpace(h.First + " " + h.Last) }

const headCols = `c.id, c.employee_id, c.kind, c.status, c.anchor_date, c.reason, c.access_status, c.access_revoked_at, c.handover::text,
	c.final_pay_status, c.final_pay_currency, c.final_pay_minor, c.final_pay_notes, c.exit_status, c.exit_scheduled_at, c.exit_notes,
	c.retention_until, c.purged_at, c.completed_at, c.created_at, e.first_name, e.last_name, e.job_title, en.name, e.status, e.manager_id, e.user_id`

const headFrom = ` FROM lifecycle_cases c JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.employee_id JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id`

func scanHead(r rowScanner) (*caseHead, error) {
	var h caseHead
	var hand string
	var rev, exitAt, done sql.NullTime
	var ret, purged sql.NullTime
	var minor sql.NullInt64
	var mgr, usr uuid.NullUUID
	if err := r.Scan(&h.ID, &h.EmployeeID, &h.Kind, &h.Status, &h.Anchor, &h.Reason, &h.AccessStatus, &rev, &hand,
		&h.FinalPayStatus, &h.FinalPayCurrency, &minor, &h.FinalPayNotes, &h.ExitStatus, &exitAt, &h.ExitNotes,
		&ret, &purged, &done, &h.CreatedAt, &h.First, &h.Last, &h.Title, &h.Entity, &h.EmpStatus, &mgr, &usr); err != nil {
		return nil, err
	}
	h.Handover = []byte(hand)
	if rev.Valid {
		h.AccessRevokedAt = &rev.Time
	}
	if exitAt.Valid {
		h.ExitScheduledAt = &exitAt.Time
	}
	if done.Valid {
		h.CompletedAt = &done.Time
	}
	if ret.Valid {
		h.RetentionUntil = &ret.Time
	}
	if purged.Valid {
		h.PurgedAt = &purged.Time
	}
	if minor.Valid {
		h.FinalPayMinor = &minor.Int64
	}
	if mgr.Valid {
		h.ManagerID = &mgr.UUID
	}
	if usr.Valid {
		h.UserID = &usr.UUID
	}
	return &h, nil
}

// loadHead reads one case of a kind (kind "" matches any). lock adds FOR UPDATE OF c.
func loadHead(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID, kind string, lock bool) (*caseHead, error) {
	q := `SELECT ` + headCols + headFrom + ` WHERE c.tenant_id=$1 AND c.id=$2 AND ($3='' OR c.kind=$3)`
	if lock {
		q += ` FOR UPDATE OF c`
	}
	h, err := scanHead(db.QueryRowContext(ctx, q, tenantID, id, kind))
	if errors.Is(err, sql.ErrNoRows) {
		if kind == "offboarding" {
			return nil, core.ErrNotFound("Offboarding case")
		}
		return nil, core.ErrNotFound("Onboarding case")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return h, nil
}

// caseStatus is the display status: preboarding/in_progress/scheduled depend on the anchor date.
func caseStatus(h *caseHead) string {
	switch {
	case h.PurgedAt != nil:
		return "archived"
	case h.Status != "active":
		return h.Status
	case h.Kind == "onboarding" && h.Anchor.After(today()):
		return "preboarding"
	case h.Kind == "offboarding" && h.Anchor.After(today()):
		return "scheduled"
	}
	return "in_progress"
}

func loadTasks(ctx context.Context, db core.DBTX, tenantID, caseID uuid.UUID, ownerOnly string) ([]taskOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, key, title, description, owner_role, task_type, provider, to_char(due_date,'YYYY-MM-DD'), to_jsonb(depends_on), status, completed_at, auto
		FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 ORDER BY position`, tenantID, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type raw struct {
		t    taskOut
		deps []string
	}
	var all []raw
	byKey := map[string]*taskOut{}
	for rows.Next() {
		var t taskOut
		var due sql.NullString
		var depsJSON []byte
		var status string
		var done sql.NullTime
		if err := rows.Scan(&t.ID, &t.Key, &t.Title, &t.Description, &t.OwnerRole, &t.Type, &t.Provider, &due, &depsJSON, &status, &done, &t.Auto); err != nil {
			return nil, err
		}
		var deps []string
		_ = json.Unmarshal(depsJSON, &deps)
		t.Owner = ownerLabels[t.OwnerRole]
		t.Category = t.Type
		t.Done = status == "done"
		t.Complete = t.Done
		if done.Valid {
			t.CompletedAt = &done.Time
		}
		if due.Valid {
			d := due.String
			t.DueAt, t.DueDate = &d, &d
		}
		t.BlockedBy = []string{}
		all = append(all, raw{t, deps})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range all {
		byKey[all[i].t.Key] = &all[i].t
	}
	out := make([]taskOut, 0, len(all))
	for i := range all {
		t := &all[i].t
		if !t.Done {
			for _, d := range all[i].deps {
				if dt := byKey[d]; dt != nil && !dt.Done {
					t.Blocked = true
					t.BlockedBy = append(t.BlockedBy, dt.Title)
				}
			}
		}
		if ownerOnly == "" || t.OwnerRole == ownerOnly {
			out = append(out, *t)
		}
	}
	return out, nil
}

// instantiate creates the case and its tasks from the default template. An existing active case is returned unchanged.
func instantiate(ctx context.Context, db core.DBTX, tenantID uuid.UUID, kind string, empID uuid.UUID, anchor time.Time, reason string, by *uuid.UUID) (uuid.UUID, bool, error) {
	tpl, err := ensureDefaultTemplate(ctx, db, tenantID, kind)
	if err != nil {
		return uuid.Nil, false, err
	}
	var retention any
	if kind == "offboarding" {
		retention = anchor.AddDate(0, 0, 90)
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO lifecycle_cases (tenant_id, kind, employee_id, template_id, anchor_date, reason, retention_until, started_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (tenant_id, kind, employee_id) WHERE status='active' DO NOTHING RETURNING id`,
		tenantID, kind, empID, tpl, anchor, reason, retention, by).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.QueryRowContext(ctx, `SELECT id FROM lifecycle_cases WHERE tenant_id=$1 AND kind=$2 AND employee_id=$3 AND status='active'`, tenantID, kind, empID).Scan(&id)
		return id, false, err
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO lifecycle_tasks (tenant_id, case_id, position, key, title, description, owner_role, task_type, provider, due_date, depends_on)
		SELECT $1, $2, position, key, title, description, owner_role, task_type, provider, $3::date + due_offset_days, depends_on
		FROM lifecycle_template_tasks WHERE tenant_id=$1 AND template_id=$4`, tenantID, id, anchor, tpl); err != nil {
		return uuid.Nil, false, err
	}
	if err := syncCase(ctx, db, tenantID, id); err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

// syncCase completes the tasks that other modules decide (devices, provisioning) from current facts, then closes the case
// when nothing is left. It is idempotent and runs inside the caller's transaction.
func syncCase(ctx context.Context, db core.DBTX, tenantID, caseID uuid.UUID) error {
	h, err := loadHead(ctx, db, tenantID, caseID, "", false)
	if err != nil {
		var ae *core.AppError
		if errors.As(err, &ae) && ae.Status == 404 {
			return nil
		}
		return err
	}
	if h.Status != "active" {
		return nil
	}
	rows, err := db.QueryContext(ctx, `SELECT id, task_type, provider FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND status='open' AND task_type IN ('asset','provisioning')`, tenantID, caseID)
	if err != nil {
		return err
	}
	type open struct {
		id             uuid.UUID
		typ, providerS string
	}
	var opens []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.id, &o.typ, &o.providerS); err != nil {
			rows.Close()
			return err
		}
		opens = append(opens, o)
	}
	rows.Close()
	if len(opens) > 0 {
		var assigned, outstanding int
		if err := db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE status='assigned') FROM lifecycle_asset_holdings WHERE tenant_id=$1 AND employee_id=$2`, tenantID, h.EmployeeID).Scan(&assigned, &outstanding); err != nil {
			return err
		}
		evKind := map[string]string{"onboarding": "joiner", "offboarding": "leaver"}[h.Kind]
		acts, err := integrations.ActionsForEmployee(ctx, db, tenantID, h.EmployeeID, evKind)
		if err != nil {
			return err
		}
		for _, o := range opens {
			done := false
			switch {
			case o.typ == "asset" && h.Kind == "onboarding":
				done = assigned > 0
			case o.typ == "asset" && h.Kind == "offboarding":
				done = assigned > 0 && outstanding == 0 // no recorded device: IT confirms by hand
			case o.typ == "provisioning":
				done = provisioningDone(h, acts, o.providerS)
			}
			if done {
				if _, err := db.ExecContext(ctx, `UPDATE lifecycle_tasks SET status='done', completed_at=now(), auto=true WHERE tenant_id=$1 AND id=$2 AND status='open'`, tenantID, o.id); err != nil {
					return err
				}
			}
		}
	}
	if h.Kind == "offboarding" && h.AccessStatus != "revoked" {
		acts, err := integrations.ActionsForEmployee(ctx, db, tenantID, h.EmployeeID, "leaver")
		if err != nil {
			return err
		}
		if allSuspended(acts) {
			// SEC2-001: "access revoked" on the case must mean the Happy People login is cut too, not only the connected apps.
			// No idempotency key on purpose: a refused attempt (last owner, or an owner target) must not leave a "handled" marker
			// that would swallow the manual button later, and the handler is idempotent. A refusal leaves the case "pending" so
			// nobody believes the login is closed.
			err := core.Emit(ctx, db, tenantID, core.DomainEvent{Name: "offboarding.access_revoked", ObjectType: "lifecycle_case", ObjectID: caseID,
				Payload: map[string]any{"employee_id": h.EmployeeID.String(), "case_id": caseID.String()}})
			var ae *core.AppError
			switch {
			case err == nil:
				if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET access_status='revoked', access_revoked_at=coalesce(access_revoked_at, now()), updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, caseID); err != nil {
					return err
				}
			case errors.As(err, &ae) && ae.Status < 500:
				// refused by policy: leave the case as it is
			default:
				return err
			}
		}
	}
	return closeIfDone(ctx, db, tenantID, caseID)
}

// allSuspended: at least one leaver suspend action exists and every one of them is done.
func allSuspended(acts []integrations.ActionSummary) bool {
	n := 0
	for _, a := range acts {
		if a.Kind == "suspend" {
			n++
			if a.Status != "done" {
				return false
			}
		}
	}
	return n > 0
}

func provisioningDone(h *caseHead, acts []integrations.ActionSummary, provider string) bool {
	if h.Kind == "offboarding" {
		return allSuspended(acts) || h.AccessStatus == "revoked" && !hasPending(acts, "suspend")
	}
	n := 0
	for _, a := range acts {
		if a.Kind != "activate" || (provider != "" && a.Provider != provider) {
			continue
		}
		n++
		if a.Status != "done" {
			return false
		}
	}
	return n > 0
}

func hasPending(acts []integrations.ActionSummary, kind string) bool {
	for _, a := range acts {
		if a.Kind == kind && a.Status != "done" {
			return true
		}
	}
	return false
}

// closeIfDone marks the case completed once every task is done.
func closeIfDone(ctx context.Context, db core.DBTX, tenantID, caseID uuid.UUID) error {
	res, err := db.ExecContext(ctx, `UPDATE lifecycle_cases c SET status='completed', completed_at=now(), updated_at=now()
		WHERE c.tenant_id=$1 AND c.id=$2 AND c.status='active'
		  AND EXISTS (SELECT 1 FROM lifecycle_tasks t WHERE t.tenant_id=c.tenant_id AND t.case_id=c.id)
		  AND NOT EXISTS (SELECT 1 FROM lifecycle_tasks t WHERE t.tenant_id=c.tenant_id AND t.case_id=c.id AND t.status<>'done')`, tenantID, caseID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return core.Emit(ctx, db, tenantID, core.DomainEvent{Name: "lifecycle.case.completed", ObjectType: "lifecycle_case", ObjectID: caseID,
			Payload: map[string]any{"case_id": caseID.String()}, IdempotencyKey: "case-completed:" + caseID.String()})
	}
	return nil
}

// extraPerms lists permissions beyond lifecycle:manage that completing a task of an owner role needs on the admin route.
var extraPerms = map[string][]string{
	"it":      {"assets:manage", "integrations:manage"},
	"finance": {"payroll:run", "payroll:approve", "payroll:pay"},
}

// canActOn decides whether a principal may complete a task, by the route it came through.
func canActOn(p *core.Principal, via string, h *caseHead, ownerRole string) bool {
	switch via {
	case "me":
		return ownerRole == "employee" && h.UserID != nil && *h.UserID == p.UserID
	case "team":
		return ownerRole == "manager"
	}
	if !p.Has("lifecycle:manage") {
		return false
	}
	need := extraPerms[ownerRole]
	if len(need) == 0 {
		return true
	}
	for _, perm := range need {
		if p.Has(perm) {
			return true
		}
	}
	return false
}

// completeTask marks a task done. via is "admin", "me" or "team". Dependencies must be done first.
func completeTask(ctx context.Context, db core.DBTX, tenantID, caseID, taskID uuid.UUID, p *core.Principal, via, kind string) (*taskOut, error) {
	h, err := loadHead(ctx, db, tenantID, caseID, kind, true)
	if err != nil {
		return nil, err
	}
	var key, ownerRole, status string
	var deps []byte
	err = db.QueryRowContext(ctx, `SELECT key, owner_role, status, to_jsonb(depends_on) FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND id=$3 FOR UPDATE`, tenantID, caseID, taskID).Scan(&key, &ownerRole, &status, &deps)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Task")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if !canActOn(p, via, h, ownerRole) {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.task.complete", ObjectType: "lifecycle_task", ObjectID: taskID.String(), Result: core.ResultDenied, Meta: map[string]any{"owner_role": ownerRole, "via": via}})
		return nil, core.ErrForbidden("You cannot complete tasks owned by " + ownerLabels[ownerRole])
	}
	if h.Status != "active" {
		return nil, core.ErrConflict("This case is closed")
	}
	if status == "done" {
		return nil, core.ErrConflict("This task is already complete")
	}
	var depKeys []string
	_ = json.Unmarshal(deps, &depKeys)
	if len(depKeys) > 0 {
		var waiting []string
		rows, err := db.QueryContext(ctx, `SELECT title FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND status<>'done' AND key = ANY(ARRAY(SELECT jsonb_array_elements_text($3::jsonb))) ORDER BY position`, tenantID, caseID, string(deps))
		if err != nil {
			return nil, core.ErrInternal(err)
		}
		for rows.Next() {
			var t string
			if err := rows.Scan(&t); err != nil {
				rows.Close()
				return nil, core.ErrInternal(err)
			}
			waiting = append(waiting, t)
		}
		rows.Close()
		if len(waiting) > 0 {
			return nil, core.ErrConflict("Waiting for: " + strings.Join(waiting, ", "))
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE lifecycle_tasks SET status='done', completed_at=now(), completed_by=$4 WHERE tenant_id=$1 AND case_id=$2 AND id=$3`, tenantID, caseID, taskID, p.UserID); err != nil {
		return nil, core.ErrInternal(err)
	}
	if err := closeIfDone(ctx, db, tenantID, caseID); err != nil {
		return nil, core.ErrInternal(err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.task.complete", ObjectType: "lifecycle_task", ObjectID: taskID.String(), After: map[string]any{"case_id": caseID.String(), "key": key, "kind": h.Kind, "via": via}})
	tasks, err := loadTasks(ctx, db, tenantID, caseID, "")
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	for i := range tasks {
		if tasks[i].ID == taskID {
			return &tasks[i], nil
		}
	}
	return nil, core.ErrNotFound("Task")
}

// provisionItem is one app account in a joiner or leaver plan.
type provisionItem struct {
	ID           uuid.UUID  `json:"id"`
	ActivityID   uuid.UUID  `json:"activity_id"`
	Provider     string     `json:"provider"`
	Name         string     `json:"name"`
	Detail       string     `json:"detail"`
	Status       string     `json:"status"`
	ScheduledFor *time.Time `json:"scheduled_for"`
	Error        string     `json:"error"`
	Retryable    bool       `json:"retryable"`
}

var doneWords = map[string]string{"create": "created", "activate": "active", "suspend": "suspended", "delete": "removed", "add_group": "added", "remove_group": "removed", "update": "updated"}

func provisionItems(acts []integrations.ActionSummary) []provisionItem {
	out := make([]provisionItem, 0, len(acts))
	for _, a := range acts {
		st := "scheduled"
		switch a.Status {
		case "done":
			st = doneWords[a.Kind]
			if st == "" {
				st = "done"
			}
		case "failed":
			st = "failed"
		case "manual":
			st = "manual_task"
		case "awaiting_approval":
			st = "awaiting_approval"
		}
		run := a.RunAt
		it := provisionItem{ID: a.ID, ActivityID: a.ID, Provider: a.Provider, Name: a.App, Detail: a.Title, Status: st, ScheduledFor: &run, Retryable: a.Status == "failed"}
		if a.Status == "failed" {
			it.Error = a.LastError
		}
		out = append(out, it)
	}
	return out
}
