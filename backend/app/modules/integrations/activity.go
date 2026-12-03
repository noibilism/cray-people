package integrations

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type activityOut struct {
	ID           uuid.UUID  `json:"id"`
	At           time.Time  `json:"at"`
	Person       string     `json:"person"`
	PersonEmail  string     `json:"person_email"`
	EmployeeID   *uuid.UUID `json:"employee_id"`
	App          string     `json:"app"`
	Provider     string     `json:"provider"`
	Action       string     `json:"action"`
	Detail       string     `json:"detail"`
	Status       string     `json:"status"`
	RawStatus    string     `json:"raw_status"`
	Trigger      string     `json:"trigger"`
	Attempts     int        `json:"attempts"`
	Retries      int        `json:"retries"`
	Error        string     `json:"error,omitempty"`
	Simulated    bool       `json:"simulated"`
	Retryable    bool       `json:"retryable"`
	Approvable   bool       `json:"approvable"`
	ScheduledFor time.Time  `json:"scheduled_for"`
	ExternalID   string     `json:"external_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

const activityCols = `a.id, coalesce(a.finished_at, a.created_at), a.person_name, a.person_email, a.employee_id, a.provider, a.kind, a.title, a.status, a.event_kind,
	a.attempts, a.retries, a.last_error, a.simulated, a.run_at, a.external_id, a.created_at`

// displayStatus maps the machine status to the label vocabulary of the activity log.
func displayStatus(raw string, retries int) string {
	switch raw {
	case "pending", "running":
		return "queued"
	case "done":
		if retries > 0 {
			return "retried"
		}
	}
	return raw
}

func scanActivity(r rowScanner) (activityOut, error) {
	var a activityOut
	var eid uuid.NullUUID
	if err := r.Scan(&a.ID, &a.At, &a.Person, &a.PersonEmail, &eid, &a.Provider, &a.Action, &a.Detail, &a.RawStatus, &a.Trigger,
		&a.Attempts, &a.Retries, &a.Error, &a.Simulated, &a.ScheduledFor, &a.ExternalID, &a.CreatedAt); err != nil {
		return a, err
	}
	if eid.Valid {
		id := eid.UUID
		a.EmployeeID = &id
	}
	a.App = a.Provider
	a.Status = displayStatus(a.RawStatus, a.Retries)
	a.Retryable = a.RawStatus == "failed"
	a.Approvable = a.RawStatus == "awaiting_approval"
	return a, nil
}

var statusFilters = map[string]string{
	"queued":            `a.status IN ('pending','running')`,
	"pending":           `a.status = 'pending'`,
	"running":           `a.status = 'running'`,
	"done":              `a.status = 'done'`,
	"success":           `a.status = 'done'`,
	"simulated":         `(a.status = 'done' AND a.simulated)`,
	"retried":           `(a.status = 'done' AND a.retries > 0)`,
	"failed":            `a.status = 'failed'`,
	"manual":            `a.status = 'manual'`,
	"awaiting_approval": `a.status = 'awaiting_approval'`,
	"cancelled":         `a.status = 'cancelled'`,
}

// ListActivity handles GET /admin/integrations/activity.
func ListActivity(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	q := ctx.Request().Origin().URL.Query()
	args := []any{tenantID}
	where := ` WHERE a.tenant_id=$1`
	add := func(cond string, v any) {
		args = append(args, v)
		where += strings.ReplaceAll(cond, "?", "$"+itoa(len(args)))
	}
	if s := strings.TrimSpace(q.Get("status")); s != "" {
		cond, ok := statusFilters[s]
		if !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "is not a known status"}))
		}
		where += " AND " + cond
	}
	if s := q.Get("app"); s != "" {
		if _, ok := lookupProvider(s); !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"app": "is not a known app"}))
		}
		add(" AND a.provider = ?", s)
	}
	if s := q.Get("trigger"); s != "" {
		if s != "joiner" && s != "mover" && s != "leaver" && s != "manual" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"trigger": "must be joiner, mover, leaver or manual"}))
		}
		add(" AND a.event_kind = ?", s)
	}
	if s := q.Get("employee_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"employee_id": "must be a valid UUID"}))
		}
		add(" AND a.employee_id = ?", id)
	}
	if s := q.Get("from"); s != "" {
		t, ok := parseTime(s)
		if !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"from": "must be an RFC3339 timestamp or date"}))
		}
		add(" AND a.created_at >= ?", t)
	}
	if s := q.Get("to"); s != "" {
		t, ok := parseTime(s)
		if !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"to": "must be an RFC3339 timestamp or date"}))
		}
		add(" AND a.created_at <= ?", t)
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		if len(s) > 100 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "must be at most 100 characters"}))
		}
		args = append(args, "%"+escapeLike(s)+"%")
		n := "$" + itoa(len(args))
		where += ` AND (a.person_name ILIKE ` + n + ` ESCAPE '\' OR a.person_email ILIKE ` + n + ` ESCAPE '\' OR a.title ILIKE ` + n + ` ESCAPE '\')`
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, ts, id)
		where += ` AND (a.created_at, a.id) < ($` + itoa(len(args)-1) + `,$` + itoa(len(args)) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	args = append(args, pq.Limit+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT `+activityCols+` FROM integration_actions a`+where+` ORDER BY a.created_at DESC, a.id DESC LIMIT $`+itoa(len(args)), args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []activityOut{}
	for rows.Next() {
		a, err := scanActivity(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

func loadActivity(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID) (*activityOut, error) {
	a, err := scanActivity(db.QueryRowContext(ctx, `SELECT `+activityCols+` FROM integration_actions a WHERE a.tenant_id=$1 AND a.id=$2`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Activity")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &a, nil
}

// GetActivity handles GET /admin/integrations/activity/{id}.
func GetActivity(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Activity")
	if err != nil {
		return core.Fail(ctx, err)
	}
	a, err := loadActivity(ctx, core.DBFor(ctx), core.TenantID(ctx), id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, a)
}

// lockStatus selects the current status of an action FOR UPDATE (404 when it is not this tenant's).
func lockStatus(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID) (status, provider string, err error) {
	err = db.QueryRowContext(ctx, `SELECT status, provider FROM integration_actions WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&status, &provider)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", core.ErrNotFound("Activity")
	}
	if err != nil {
		return "", "", core.ErrInternal(err)
	}
	return status, provider, nil
}

// RetryActivity handles POST /admin/integrations/activity/{id}/retry: failed -> pending (idempotent action keys prevent duplicates).
func RetryActivity(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Activity")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	status, provider, err := lockStatus(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if status != "failed" {
		return core.Fail(ctx, core.ErrConflict("Only failed actions can be retried (this one is "+status+")"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE integration_actions SET status='pending', attempts=0, retries=retries+1, next_attempt_at=now(), lease_until=NULL, finished_at=NULL, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status='failed'`, tenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.action.retry", ObjectType: "integration_action", ObjectID: id.String(), After: map[string]any{"provider": provider}})
	a, err := loadActivity(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, a)
}

// ApproveActivity handles POST /admin/integrations/activity/{id}/approve: releases the awaiting actions
// of the same person and app (one approval covers create, grants and activation of that app).
func ApproveActivity(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Activity")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	status, provider, err := lockStatus(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if status != "awaiting_approval" {
		return core.Fail(ctx, core.ErrConflict("This action is not waiting for approval (it is "+status+")"))
	}
	res, err := db.ExecContext(ctx, `UPDATE integration_actions t SET status='pending', approved_by=$3, approved_at=now(), updated_at=now()
		FROM integration_actions s WHERE s.tenant_id=$1 AND s.id=$2 AND t.tenant_id=s.tenant_id AND t.status='awaiting_approval'
		AND t.provider=s.provider AND t.employee_id IS NOT DISTINCT FROM s.employee_id AND t.event_kind=s.event_kind`, tenantID, id, core.PrincipalFrom(ctx).UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	n, _ := res.RowsAffected()
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.action.approve", ObjectType: "integration_action", ObjectID: id.String(), After: map[string]any{"provider": provider, "released": n}})
	a, err := loadActivity(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, a)
}

// CancelActivity handles POST /admin/integrations/activity/{id}/cancel: stops an action that has not run and everything that depends on it.
func CancelActivity(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Activity")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	status, provider, err := lockStatus(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	switch status {
	case "pending", "awaiting_approval", "failed":
	default:
		return core.Fail(ctx, core.ErrConflict("An action that is "+status+" cannot be cancelled"))
	}
	res, err := db.ExecContext(ctx, `WITH RECURSIVE d(k) AS (
			SELECT idempotency_key FROM integration_actions WHERE tenant_id=$1 AND id=$2
			UNION
			SELECT a.idempotency_key FROM integration_actions a JOIN d ON a.depends_on @> ARRAY[d.k] WHERE a.tenant_id=$1)
		UPDATE integration_actions SET status='cancelled', last_error='Cancelled by an administrator', lease_until=NULL, updated_at=now()
		WHERE tenant_id=$1 AND idempotency_key IN (SELECT k FROM d) AND status IN ('pending','awaiting_approval','failed')`, tenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	n, _ := res.RowsAffected()
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.action.cancel", ObjectType: "integration_action", ObjectID: id.String(), After: map[string]any{"provider": provider, "cancelled": n}})
	a, err := loadActivity(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, a)
}
