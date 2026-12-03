package lifecycle

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

var (
	ownerRoles = []string{"hr", "it", "manager", "employee", "finance"}
	taskTypes  = []string{"manual", "provisioning", "document", "asset"}
	providers  = []string{"google_workspace", "slack", "jira", "github", "gitlab", "zoho_books", "microsoft_365", "notion", "figma", "zoom", "aws_iam"}
)

func inList(s string, l []string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

type templateTask struct {
	Key           string   `json:"key" validate:"required,max=40"`
	Title         string   `json:"title" validate:"required,notblank,max=200"`
	Description   string   `json:"description" validate:"max=1000"`
	OwnerRole     string   `json:"owner_role" validate:"required,oneof=hr it manager employee finance"`
	TaskType      string   `json:"task_type" validate:"omitempty,oneof=manual provisioning document asset"`
	Provider      string   `json:"provider" validate:"max=40"`
	DueOffsetDays int      `json:"due_offset_days" validate:"min=-365,max=365"`
	DependsOn     []string `json:"depends_on" validate:"max=20,dive,max=40"`
}

type templateOut struct {
	ID          uuid.UUID      `json:"id"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Active      bool           `json:"active"`
	IsDefault   bool           `json:"is_default"`
	TaskCount   int            `json:"task_count"`
	Tasks       []templateTask `json:"tasks,omitempty"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

type templateReq struct {
	Kind        string         `json:"kind" validate:"required,oneof=onboarding offboarding"`
	Name        string         `json:"name" validate:"required,notblank,max=120"`
	Description string         `json:"description" validate:"max=500"`
	IsDefault   bool           `json:"is_default"`
	Tasks       []templateTask `json:"tasks" validate:"required,min=1,max=40,dive"`
}

type templatePatch struct {
	Name        *string         `json:"name" validate:"omitempty,notblank,max=120"`
	Description *string         `json:"description" validate:"omitempty,max=500"`
	Active      *bool           `json:"active"`
	IsDefault   *bool           `json:"is_default"`
	Tasks       *[]templateTask `json:"tasks" validate:"omitempty,min=1,max=40,dive"`
}

var keyRe = func(s string) bool {
	if s == "" || len(s) > 40 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// checkTasks validates keys, owner/type/provider combinations and the dependency graph (no unknown keys, no cycles).
func checkTasks(tasks []templateTask) error {
	det := map[string]string{}
	seen := map[string]int{}
	for i := range tasks {
		t := &tasks[i]
		f := fmt.Sprintf("tasks[%d]", i)
		t.Key = strings.TrimSpace(t.Key)
		if !keyRe(t.Key) {
			det[f+".key"] = "must be lowercase letters, digits or underscore, starting with a letter"
		}
		if _, dup := seen[t.Key]; dup {
			det[f+".key"] = "duplicate key"
		}
		seen[t.Key] = i
		if t.TaskType == "" {
			t.TaskType = "manual"
		}
		if t.Provider != "" && (t.TaskType != "provisioning" || !inList(t.Provider, providers)) {
			det[f+".provider"] = "only provisioning tasks take a provider, and it must be a known app"
		}
		if t.DependsOn == nil {
			t.DependsOn = []string{}
		}
	}
	for i, t := range tasks {
		for _, d := range t.DependsOn {
			if _, ok := seen[d]; !ok {
				det[fmt.Sprintf("tasks[%d].depends_on", i)] = "unknown task key " + d
			} else if d == t.Key {
				det[fmt.Sprintf("tasks[%d].depends_on", i)] = "a task cannot depend on itself"
			}
		}
	}
	if len(det) == 0 && hasCycle(tasks) {
		det["tasks"] = "dependencies contain a cycle"
	}
	if len(det) > 0 {
		return core.ErrValidation(det)
	}
	return nil
}

func hasCycle(tasks []templateTask) bool {
	deps := map[string][]string{}
	for _, t := range tasks {
		deps[t.Key] = t.DependsOn
	}
	state := map[string]int{}
	var visit func(k string) bool
	visit = func(k string) bool {
		switch state[k] {
		case 1:
			return true
		case 2:
			return false
		}
		state[k] = 1
		for _, d := range deps[k] {
			if visit(d) {
				return true
			}
		}
		state[k] = 2
		return false
	}
	for k := range deps {
		if visit(k) {
			return true
		}
	}
	return false
}

func loadTemplateTasks(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID) ([]templateTask, error) {
	rows, err := db.QueryContext(ctx, `SELECT key, title, description, owner_role, task_type, provider, due_offset_days, to_jsonb(depends_on)
		FROM lifecycle_template_tasks WHERE tenant_id=$1 AND template_id=$2 ORDER BY position`, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []templateTask{}
	for rows.Next() {
		var t templateTask
		var deps []byte
		if err := rows.Scan(&t.Key, &t.Title, &t.Description, &t.OwnerRole, &t.TaskType, &t.Provider, &t.DueOffsetDays, &deps); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(deps, &t.DependsOn)
		if t.DependsOn == nil {
			t.DependsOn = []string{}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func loadTemplate(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID, withTasks bool) (*templateOut, error) {
	var t templateOut
	err := db.QueryRowContext(ctx, `SELECT t.id, t.kind, t.name, t.description, t.active, t.is_default, t.updated_at,
		(SELECT count(*) FROM lifecycle_template_tasks k WHERE k.tenant_id=t.tenant_id AND k.template_id=t.id)
		FROM lifecycle_templates t WHERE t.tenant_id=$1 AND t.id=$2`, tenantID, id).
		Scan(&t.ID, &t.Kind, &t.Name, &t.Description, &t.Active, &t.IsDefault, &t.UpdatedAt, &t.TaskCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Template")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if withTasks {
		if t.Tasks, err = loadTemplateTasks(ctx, db, tenantID, id); err != nil {
			return nil, core.ErrInternal(err)
		}
	}
	return &t, nil
}

func insertTemplateTasks(ctx context.Context, db core.DBTX, tenantID, id uuid.UUID, tasks []templateTask) error {
	for i, t := range tasks {
		if _, err := db.ExecContext(ctx, `INSERT INTO lifecycle_template_tasks (tenant_id, template_id, position, key, title, description, owner_role, task_type, provider, due_offset_days, depends_on)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,ARRAY(SELECT jsonb_array_elements_text($11::jsonb)))`, tenantID, id, i, t.Key, strings.TrimSpace(t.Title), t.Description, t.OwnerRole, t.TaskType, t.Provider, t.DueOffsetDays, jsonArr(t.DependsOn)); err != nil {
			return err
		}
	}
	return nil
}

// ListTemplates handles GET /admin/lifecycle/templates?kind=&include_inactive=.
func ListTemplates(ctx contractshttp.Context) contractshttp.Response {
	q := ctx.Request().Origin().URL.Query()
	args := []any{core.TenantID(ctx)}
	where := ` WHERE t.tenant_id=$1`
	if k := q.Get("kind"); k != "" {
		if k != "onboarding" && k != "offboarding" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"kind": "must be onboarding or offboarding"}))
		}
		args = append(args, k)
		where += ` AND t.kind=$2`
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT t.id, t.kind, t.name, t.description, t.active, t.is_default, t.updated_at,
		(SELECT count(*) FROM lifecycle_template_tasks k WHERE k.tenant_id=t.tenant_id AND k.template_id=t.id)
		FROM lifecycle_templates t`+where+` ORDER BY t.kind, t.is_default DESC, lower(t.name), t.id`, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []templateOut{}
	for rows.Next() {
		var t templateOut
		if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Description, &t.Active, &t.IsDefault, &t.UpdatedAt, &t.TaskCount); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

// GetTemplate handles GET /admin/lifecycle/templates/{id}.
func GetTemplate(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Template")
	if err != nil {
		return core.Fail(ctx, err)
	}
	t, err := loadTemplate(ctx, core.DBFor(ctx), core.TenantID(ctx), id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, t)
}

func isUnique(err error) bool {
	var se interface{ SQLState() string }
	return errors.As(err, &se) && se.SQLState() == "23505"
}

// CreateTemplate handles POST /admin/lifecycle/templates.
func CreateTemplate(ctx contractshttp.Context) contractshttp.Response {
	var req templateReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := checkTasks(req.Tasks); err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	if req.IsDefault {
		if _, err := db.ExecContext(ctx, `UPDATE lifecycle_templates SET is_default=false, updated_at=now() WHERE tenant_id=$1 AND kind=$2 AND is_default`, tenantID, req.Kind); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO lifecycle_templates (tenant_id, kind, name, description, is_default, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		tenantID, req.Kind, strings.TrimSpace(req.Name), req.Description, req.IsDefault, core.PrincipalFrom(ctx).UserID).Scan(&id)
	if isUnique(err) {
		return core.Fail(ctx, core.ErrConflict("A template with this name already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := insertTemplateTasks(ctx, db, tenantID, id, req.Tasks); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	t, err := loadTemplate(ctx, db, tenantID, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.template.create", ObjectType: "lifecycle_template", ObjectID: id.String(), After: map[string]any{"kind": t.Kind, "name": t.Name, "tasks": t.TaskCount}})
	return core.Created(ctx, t)
}

// PatchTemplate handles PATCH /admin/lifecycle/templates/{id}. Changing tasks replaces the list; existing cases keep their own copy.
func PatchTemplate(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Template")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req templatePatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Tasks != nil {
		if err := checkTasks(*req.Tasks); err != nil {
			return core.Fail(ctx, err)
		}
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	var kind string
	var wasDefault bool
	err = db.QueryRowContext(ctx, `SELECT kind, is_default FROM lifecycle_templates WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&kind, &wasDefault)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Template"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Active != nil && !*req.Active && (wasDefault && (req.IsDefault == nil || *req.IsDefault)) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"active": "the default template cannot be deactivated; make another template the default first"}))
	}
	if req.IsDefault != nil && !*req.IsDefault && wasDefault {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"is_default": "choose another template as the default instead"}))
	}
	if req.IsDefault != nil && *req.IsDefault {
		if _, err := db.ExecContext(ctx, `UPDATE lifecycle_templates SET is_default=false, updated_at=now() WHERE tenant_id=$1 AND kind=$2 AND is_default AND id<>$3`, tenantID, kind, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if req.Active == nil {
			t := true
			req.Active = &t
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE lifecycle_templates SET name=coalesce($3,name), description=coalesce($4,description), active=coalesce($5,active), is_default=coalesce($6,is_default), updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, id, trimPtr(req.Name), req.Description, req.Active, req.IsDefault)
	if isUnique(err) {
		return core.Fail(ctx, core.ErrConflict("A template with this name already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Tasks != nil {
		if _, err := db.ExecContext(ctx, `DELETE FROM lifecycle_template_tasks WHERE tenant_id=$1 AND template_id=$2`, tenantID, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err := insertTemplateTasks(ctx, db, tenantID, id, *req.Tasks); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	t, err := loadTemplate(ctx, db, tenantID, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "lifecycle.template.update", ObjectType: "lifecycle_template", ObjectID: id.String(), After: map[string]any{"name": t.Name, "active": t.Active, "default": t.IsDefault, "tasks": t.TaskCount}})
	return core.OK(ctx, t)
}

func trimPtr(s *string) any {
	if s == nil {
		return nil
	}
	return strings.TrimSpace(*s)
}

// defaultTemplates are created for a tenant the first time a case needs one.
var defaultTemplates = map[string]struct {
	Name, Desc string
	Tasks      []templateTask
}{
	"onboarding": {"Standard onboarding", "Contract, accounts, devices and the first 30 days", []templateTask{
		{Key: "contract", Title: "Sign employment contract", OwnerRole: "employee", TaskType: "document", DueOffsetDays: -7},
		{Key: "bank", Title: "Add bank and tax details", OwnerRole: "employee", TaskType: "manual", DueOffsetDays: -5},
		{Key: "payroll", Title: "Confirm payroll setup", OwnerRole: "finance", TaskType: "manual", DueOffsetDays: -1, DependsOn: []string{"bank"}},
		{Key: "accounts", Title: "Work accounts ready", OwnerRole: "it", TaskType: "provisioning", Provider: "google_workspace", DueOffsetDays: 0},
		{Key: "laptop", Title: "Assign laptop", OwnerRole: "it", TaskType: "asset", DueOffsetDays: -2},
		{Key: "desk", Title: "Set up desk and building access", OwnerRole: "hr", TaskType: "manual", DueOffsetDays: -1},
		{Key: "welcome", Title: "Welcome call with manager", OwnerRole: "manager", TaskType: "manual", DueOffsetDays: 0},
		{Key: "handbook", Title: "Read and acknowledge the handbook", OwnerRole: "employee", TaskType: "document", DueOffsetDays: 3, DependsOn: []string{"accounts"}},
		{Key: "security", Title: "Complete security awareness course", OwnerRole: "employee", TaskType: "manual", DueOffsetDays: 14, DependsOn: []string{"accounts"}},
		{Key: "checkin", Title: "30 day check-in", OwnerRole: "manager", TaskType: "manual", DueOffsetDays: 30},
	}},
	"offboarding": {"Standard offboarding", "Handover, devices, access and final pay", []templateTask{
		{Key: "notice", Title: "Confirm last day and reason", OwnerRole: "hr", TaskType: "manual", DueOffsetDays: -14},
		{Key: "handover", Title: "Agree work handover", OwnerRole: "manager", TaskType: "manual", DueOffsetDays: -10},
		{Key: "exit_interview", Title: "Hold exit interview", OwnerRole: "hr", TaskType: "manual", DueOffsetDays: -3},
		{Key: "assets", Title: "Recover laptop and devices", OwnerRole: "it", TaskType: "asset", DueOffsetDays: 0},
		{Key: "access", Title: "Remove app access", OwnerRole: "it", TaskType: "provisioning", DueOffsetDays: 0},
		{Key: "final_pay", Title: "Calculate final pay and leave payout", OwnerRole: "finance", TaskType: "manual", DueOffsetDays: 0},
		{Key: "clearance", Title: "Final clearance and sign off", OwnerRole: "hr", TaskType: "manual", DueOffsetDays: 1, DependsOn: []string{"assets", "access", "final_pay"}},
	}},
}

// ensureDefaultTemplate returns the default active template of a kind, creating the built in one on first use.
func ensureDefaultTemplate(ctx context.Context, db core.DBTX, tenantID uuid.UUID, kind string) (uuid.UUID, error) {
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM lifecycle_templates WHERE tenant_id=$1 AND kind=$2 AND is_default AND active`, tenantID, kind).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, err
	}
	d := defaultTemplates[kind]
	err = db.QueryRowContext(ctx, `INSERT INTO lifecycle_templates (tenant_id, kind, name, description, is_default) VALUES ($1,$2,$3,$4,true)
		ON CONFLICT DO NOTHING RETURNING id`, tenantID, kind, d.Name, d.Desc).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		// lost a race, or the name exists but is not the default: take whatever default now exists
		if err := db.QueryRowContext(ctx, `SELECT id FROM lifecycle_templates WHERE tenant_id=$1 AND kind=$2 AND is_default`, tenantID, kind).Scan(&id); err != nil {
			return uuid.Nil, err
		}
		return id, nil
	}
	if err != nil {
		return uuid.Nil, err
	}
	return id, insertTemplateTasks(ctx, db, tenantID, id, d.Tasks)
}

// jsonArr encodes a string list for ARRAY(SELECT jsonb_array_elements_text($n::jsonb)).
func jsonArr(s []string) string {
	if s == nil {
		s = []string{}
	}
	b, _ := json.Marshal(s)
	return string(b)
}
