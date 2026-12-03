package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

type manualTaskOut struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Instructions string     `json:"instructions"`
	Provider     string     `json:"provider"`
	App          string     `json:"app"`
	Person       string     `json:"person"`
	PersonEmail  string     `json:"person_email"`
	EmployeeID   *uuid.UUID `json:"employee_id"`
	ActionID     *uuid.UUID `json:"action_id"`
	Status       string     `json:"status"`
	DueDate      *string    `json:"due_date"`
	CompletedAt  *time.Time `json:"completed_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

const manualCols = `t.id, t.title, t.instructions, t.provider, t.person_name, t.person_email, t.employee_id, t.action_id, t.status, to_char(t.due_date,'YYYY-MM-DD'), t.completed_at, t.created_at`

func scanManual(r rowScanner) (manualTaskOut, error) {
	var t manualTaskOut
	var eid, aid uuid.NullUUID
	var due sql.NullString
	var done sql.NullTime
	if err := r.Scan(&t.ID, &t.Title, &t.Instructions, &t.Provider, &t.Person, &t.PersonEmail, &eid, &aid, &t.Status, &due, &done, &t.CreatedAt); err != nil {
		return t, err
	}
	t.App = t.Provider
	if eid.Valid {
		id := eid.UUID
		t.EmployeeID = &id
	}
	if aid.Valid {
		id := aid.UUID
		t.ActionID = &id
	}
	if due.Valid {
		t.DueDate = &due.String
	}
	if done.Valid {
		t.CompletedAt = &done.Time
	}
	return t, nil
}

// ListManualTasks handles GET /admin/integrations/manual-tasks?status=&provider=&q=&page=&limit=.
func ListManualTasks(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	q := ctx.Request().Origin().URL.Query()
	args := []any{core.TenantID(ctx)}
	where := ` WHERE t.tenant_id=$1`
	if s := q.Get("status"); s != "" {
		if s != "open" && s != "done" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be open or done"}))
		}
		args = append(args, s)
		where += ` AND t.status=$` + itoa(len(args))
	}
	if s := q.Get("provider"); s != "" {
		if _, ok := lookupProvider(s); !ok {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"provider": "is not a known app"}))
		}
		args = append(args, s)
		where += ` AND t.provider=$` + itoa(len(args))
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		if len(s) > 100 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "must be at most 100 characters"}))
		}
		args = append(args, "%"+escapeLike(s)+"%")
		n := "$" + itoa(len(args))
		where += ` AND (t.title ILIKE ` + n + ` ESCAPE '\' OR t.person_name ILIKE ` + n + ` ESCAPE '\' OR t.person_email ILIKE ` + n + ` ESCAPE '\')`
	}
	db := core.DBFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM integration_manual_tasks t`+where, args...).Scan(&total); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	args = append(args, pq.Limit, pq.Offset)
	rows, err := db.QueryContext(ctx, `SELECT `+manualCols+` FROM integration_manual_tasks t`+where+
		` ORDER BY t.status DESC, t.due_date NULLS LAST, t.created_at DESC, t.id DESC LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []manualTaskOut{}
	for rows.Next() {
		t, err := scanManual(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	page := pq.Page
	if page == 0 {
		page = 1
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit, Total: core.Total(total), Page: page})
}

type manualTaskReq struct {
	Title        string `json:"title" validate:"required,notblank,max=300"`
	Provider     string `json:"provider" validate:"required,oneof=google_workspace slack jira github gitlab zoho_books microsoft_365 notion figma zoom aws_iam"`
	Instructions string `json:"instructions" validate:"max=3000"`
	DueDate      string `json:"due_date" validate:"max=10"`
	EmployeeID   string `json:"employee_id" validate:"omitempty,uuid"`
}

// CreateManualTask handles POST /admin/integrations/manual-tasks.
func CreateManualTask(ctx contractshttp.Context) contractshttp.Response {
	var req manualTaskReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	var due any
	if req.DueDate != "" {
		d, ok := parseDay(req.DueDate)
		if !ok || len(req.DueDate) != 10 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"due_date": "must be a date (YYYY-MM-DD)"}))
		}
		due = d
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	var emp any
	name, email := "", ""
	if req.EmployeeID != "" {
		eid, _ := uuid.Parse(req.EmployeeID)
		e, err := loadEmployee(ctx, db, tenantID, eid)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if e == nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"employee_id": "does not exist"}))
		}
		emp, name, email = e.ID, e.fullName(), e.Email
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO integration_manual_tasks (tenant_id, provider, title, instructions, person_name, person_email, employee_id, due_date, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, tenantID, req.Provider, strings.TrimSpace(req.Title), req.Instructions, name, email, emp, due, core.PrincipalFrom(ctx).UserID).Scan(&id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	t, err := loadManual(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.manual_task.create", ObjectType: "manual_task", ObjectID: id.String(), After: map[string]any{"provider": req.Provider, "title": t.Title}})
	return core.Created(ctx, t)
}

func loadManual(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID) (*manualTaskOut, error) {
	t, err := scanManual(db.QueryRowContext(ctx, `SELECT `+manualCols+` FROM integration_manual_tasks t WHERE t.tenant_id=$1 AND t.id=$2`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Manual task")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &t, nil
}

// CompleteManualTask handles POST /admin/integrations/manual-tasks/{id}/complete. A task raised by a
// provisioning action also settles that action (manual -> done) and tells the lifecycle module.
func CompleteManualTask(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Manual task")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	var status string
	var actionID uuid.NullUUID
	err = db.QueryRowContext(ctx, `SELECT status, action_id FROM integration_manual_tasks WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&status, &actionID)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Manual task"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if status == "done" {
		return core.Fail(ctx, core.ErrConflict("This task is already complete"))
	}
	p := core.PrincipalFrom(ctx)
	if _, err := db.ExecContext(ctx, `UPDATE integration_manual_tasks SET status='done', completed_at=now(), completed_by=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, id, p.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if actionID.Valid {
		var a actionRow
		var eid uuid.NullUUID
		var grp []byte
		err := db.QueryRowContext(ctx, `UPDATE integration_actions SET status='done', finished_at=now(), last_error='', updated_at=now()
			WHERE tenant_id=$1 AND id=$2 AND status='manual' RETURNING id, employee_id, provider, kind, event_kind, group_ref`, tenantID, actionID.UUID).Scan(&a.ID, &eid, &a.Provider, &a.Kind, &a.EventKind, &grp)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err == nil && eid.Valid {
			e := eid.UUID
			a.EmployeeID = &e
			if len(grp) > 0 {
				var g providers.GroupRef
				if json.Unmarshal(grp, &g) == nil {
					a.Group = &g
				}
			}
			if err := applyAccount(ctx, db, tenantID, a, providers.Result{}, time.Now().UTC()); err != nil {
				return core.Fail(ctx, core.ErrInternal(err))
			}
			if err := emitDone(ctx, db, tenantID, a); err != nil {
				return core.Fail(ctx, core.ErrInternal(err))
			}
		}
	}
	t, err := loadManual(ctx, db, tenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.manual_task.complete", ObjectType: "manual_task", ObjectID: id.String(), After: map[string]any{"provider": t.Provider, "title": t.Title}})
	return core.OK(ctx, t)
}
