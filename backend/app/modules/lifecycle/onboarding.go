package lifecycle

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/modules/integrations"
)

type caseOut struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmployeeName string    `json:"employee_name"`
	JobTitle     string    `json:"job_title"`
	EntityName   string    `json:"entity_name"`
	StartDate    string    `json:"start_date"`
	Status       string    `json:"status"`
	Pack         *string   `json:"pack"`
	TasksDone    int       `json:"tasks_done"`
	TasksTotal   int       `json:"tasks_total"`
	Badges       []string  `json:"badges"`
}

type onboardingDetail struct {
	caseOut
	Tasks            []taskOut       `json:"tasks"`
	Provisioning     []provisionItem `json:"provisioning"`
	ActivationAt     *time.Time      `json:"activation_at"`
	CreateAccountsAt *time.Time      `json:"create_accounts_at"`
}

func badgesFor(c integrations.ActionCounts) []string {
	out := []string{}
	if c["failed"] > 0 {
		out = append(out, "Provisioning failed")
	}
	if c["manual"] > 0 {
		out = append(out, "Manual task")
	}
	if c["awaiting_approval"] > 0 {
		out = append(out, "Approval needed")
	}
	return out
}

// listCases is shared by the admin and team onboarding lists. scopeSQL restricts the rows (it may reference $2 as extra arg).
func listCases(ctx contractshttp.Context, kind, scopeSQL string, scopeArg any) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	q := ctx.Request().Origin().URL.Query()
	args := []any{core.TenantID(ctx), kind}
	where := ` WHERE c.tenant_id=$1 AND c.kind=$2`
	if scopeSQL != "" {
		args = append(args, scopeArg)
		where += ` AND ` + strings.ReplaceAll(scopeSQL, "$X", "$"+itoa(len(args)))
	}
	st := q.Get("status")
	switch st {
	case "", "active":
		where += ` AND c.status='active'`
	case "completed", "cancelled":
		args = append(args, st)
		where += ` AND c.status=$` + itoa(len(args))
	case "all":
	default:
		return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be active, completed, cancelled or all"}))
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		if len(s) > 100 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "must be at most 100 characters"}))
		}
		args = append(args, "%"+escapeLike(s)+"%")
		n := "$" + itoa(len(args))
		where += ` AND (e.first_name || ' ' || e.last_name ILIKE ` + n + ` ESCAPE '\' OR e.job_title ILIKE ` + n + ` ESCAPE '\')`
	}
	db := core.DBFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*)`+headFrom+where, args...).Scan(&total); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	order := `c.anchor_date DESC, c.id DESC`
	if kind == "offboarding" {
		order = `c.anchor_date ASC, c.id`
	}
	args = append(args, pq.Limit, pq.Offset)
	rows, err := db.QueryContext(ctx, `SELECT `+headCols+`,
		(SELECT count(*) FROM lifecycle_tasks t WHERE t.tenant_id=c.tenant_id AND t.case_id=c.id AND t.status='done'),
		(SELECT count(*) FROM lifecycle_tasks t WHERE t.tenant_id=c.tenant_id AND t.case_id=c.id)`+headFrom+where+
		` ORDER BY `+order+` LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	type item struct {
		h          *caseHead
		done, size int
	}
	var items []item
	var empIDs []uuid.UUID
	for rows.Next() {
		var done, size int
		h, err := scanHead(&extraScan{rows, []any{&done, &size}})
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		items = append(items, item{h, done, size})
		empIDs = append(empIDs, h.EmployeeID)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows.Close()
	evKind := map[string]string{"onboarding": "joiner", "offboarding": "leaver"}[kind]
	counts, err := integrations.ActionCountsFor(ctx, db, core.TenantID(ctx), empIDs, evKind)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	page := pq.Page
	if page == 0 {
		page = 1
	}
	if kind == "offboarding" {
		out := make([]offboardingSummary, 0, len(items))
		for _, it := range items {
			out = append(out, summarizeOff(it.h, it.done, it.size, counts[it.h.EmployeeID]))
		}
		return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit, Total: core.Total(total), Page: page})
	}
	out := make([]caseOut, 0, len(items))
	for _, it := range items {
		out = append(out, summarize(it.h, it.done, it.size, counts[it.h.EmployeeID]))
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit, Total: core.Total(total), Page: page})
}

// extraScan lets scanHead read the leading columns and then fills extra trailing destinations.
type extraScan struct {
	r     rowScanner
	extra []any
}

func (e *extraScan) Scan(dest ...any) error { return e.r.Scan(append(dest, e.extra...)...) }

func summarize(h *caseHead, done, total int, c integrations.ActionCounts) caseOut {
	return caseOut{ID: h.ID, EmployeeID: h.EmployeeID, EmployeeName: h.name(), JobTitle: h.Title, EntityName: h.Entity, StartDate: fmtDay(h.Anchor),
		Status: caseStatus(h), TasksDone: done, TasksTotal: total, Badges: badgesFor(c)}
}

// ListOnboarding handles GET /admin/onboarding?status=&q=&page=&limit=.
func ListOnboarding(ctx contractshttp.Context) contractshttp.Response {
	return listCases(ctx, "onboarding", "", nil)
}

func loadOnboardingDetail(ctx context.Context, db core.DBTX, tenantID uuid.UUID, h *caseHead, ownerOnly string) (*onboardingDetail, error) {
	tasks, err := loadTasks(ctx, db, tenantID, h.ID, ownerOnly)
	if err != nil {
		return nil, err
	}
	done := 0
	for _, t := range tasks {
		if t.Done {
			done++
		}
	}
	acts, err := integrations.ActionsForEmployee(ctx, db, tenantID, h.EmployeeID, "joiner")
	if err != nil {
		return nil, err
	}
	counts := integrations.ActionCounts{}
	var createAt, activateAt *time.Time
	for _, a := range acts {
		counts[a.Status]++
		r := a.RunAt
		switch a.Kind {
		case "create":
			if createAt == nil || r.Before(*createAt) {
				createAt = &r
			}
		case "activate":
			if activateAt == nil || r.Before(*activateAt) {
				activateAt = &r
			}
		}
	}
	d := &onboardingDetail{caseOut: summarize(h, done, len(tasks), counts), Tasks: tasks, Provisioning: provisionItems(acts), ActivationAt: activateAt, CreateAccountsAt: createAt}
	packs, err := integrations.PackNamesForEmployee(ctx, db, tenantID, h.EmployeeID)
	if err != nil {
		return nil, err
	}
	if len(packs) > 0 {
		p := strings.Join(packs, ", ")
		d.Pack = &p
	}
	return d, nil
}

// GetOnboarding handles GET /admin/onboarding/{id}.
func GetOnboarding(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Onboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	h, err := loadHead(ctx, db, core.TenantID(ctx), id, "onboarding", false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := loadOnboardingDetail(ctx, db, core.TenantID(ctx), h, "")
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, d)
}

func completeHandler(ctx contractshttp.Context, kind, via string) contractshttp.Response {
	caseID, err := pathUUID(ctx, "id", "Case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	taskID, err := pathUUID(ctx, "taskId", "Task")
	if err != nil {
		return core.Fail(ctx, err)
	}
	t, err := completeTask(ctx, core.DBFor(ctx), core.TenantID(ctx), caseID, taskID, core.PrincipalFrom(ctx), via, kind)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, t)
}

// CompleteOnboardingTask handles POST /admin/onboarding/{id}/tasks/{taskId}/complete.
func CompleteOnboardingTask(ctx contractshttp.Context) contractshttp.Response {
	return completeHandler(ctx, "onboarding", "admin")
}

// myEmployeeID resolves the signed in user's employee record (nil when the user has none).
func myEmployeeID(ctx context.Context, db core.DBTX, tenantID, userID uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM employees WHERE tenant_id=$1 AND user_id=$2`, tenantID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

type myOnboarding struct {
	CaseID    *uuid.UUID `json:"case_id"`
	Status    string     `json:"status"`
	StartDate *string    `json:"start_date"`
	Tasks     []taskOut  `json:"tasks"`
}

// MyOnboarding handles GET /me/onboarding: the employee's own tasks of their active (else latest) onboarding case.
func MyOnboarding(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	tenantID := core.TenantID(ctx)
	out := myOnboarding{Status: "none", Tasks: []taskOut{}}
	emp, err := myEmployeeID(ctx, db, tenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if emp == nil {
		return core.OK(ctx, out)
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `SELECT id FROM lifecycle_cases WHERE tenant_id=$1 AND kind='onboarding' AND employee_id=$2 AND status IN ('active','completed')
		ORDER BY (status='active') DESC, created_at DESC LIMIT 1`, tenantID, *emp).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return core.OK(ctx, out)
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	h, err := loadHead(ctx, db, tenantID, id, "onboarding", false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tasks, err := loadTasks(ctx, db, tenantID, id, "employee")
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	sd := fmtDay(h.Anchor)
	out = myOnboarding{CaseID: &id, Status: caseStatus(h), StartDate: &sd, Tasks: tasks}
	return core.OK(ctx, out)
}

// CompleteMyTask handles POST /me/onboarding/tasks/{taskId}/complete. Only the employee's own tasks, only in their own case.
func CompleteMyTask(ctx contractshttp.Context) contractshttp.Response {
	taskID, err := pathUUID(ctx, "taskId", "Task")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	tenantID := core.TenantID(ctx)
	var caseID uuid.UUID
	err = db.QueryRowContext(ctx, `SELECT t.case_id FROM lifecycle_tasks t JOIN lifecycle_cases c ON c.tenant_id=t.tenant_id AND c.id=t.case_id
		JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.employee_id
		WHERE t.tenant_id=$1 AND t.id=$2 AND c.kind='onboarding' AND e.user_id=$3`, tenantID, taskID, p.UserID).Scan(&caseID)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Task"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	t, err := completeTask(ctx, db, tenantID, caseID, taskID, p, "me", "onboarding")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, t)
}

// teamScope limits cases to the signed in manager's direct reports.
const teamScope = `e.manager_id = (SELECT id FROM employees WHERE tenant_id=c.tenant_id AND user_id=$X)`

// TeamOnboarding handles GET /team/onboarding: onboarding cases of the manager's direct reports.
func TeamOnboarding(ctx contractshttp.Context) contractshttp.Response {
	return listCases(ctx, "onboarding", teamScope, core.PrincipalFrom(ctx).UserID)
}

// TeamOnboardingDetail handles GET /team/onboarding/{id}.
func TeamOnboardingDetail(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Onboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	h, err := loadTeamCase(ctx, db, core.TenantID(ctx), id, core.PrincipalFrom(ctx).UserID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := loadOnboardingDetail(ctx, db, core.TenantID(ctx), h, "")
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, d)
}

func loadTeamCase(ctx context.Context, db core.DBTX, tenantID, id, userID uuid.UUID) (*caseHead, error) {
	h, err := loadHead(ctx, db, tenantID, id, "onboarding", false)
	if err != nil {
		return nil, err
	}
	mgr, err := myEmployeeID(ctx, db, tenantID, userID)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if mgr == nil || h.ManagerID == nil || *h.ManagerID != *mgr {
		return nil, core.ErrNotFound("Onboarding case")
	}
	return h, nil
}

// CompleteTeamTask handles POST /team/onboarding/{id}/tasks/{taskId}/complete (manager owned tasks of a direct report).
func CompleteTeamTask(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathUUID(ctx, "id", "Onboarding case")
	if err != nil {
		return core.Fail(ctx, err)
	}
	taskID, err := pathUUID(ctx, "taskId", "Task")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	tenantID := core.TenantID(ctx)
	if _, err := loadTeamCase(ctx, db, tenantID, id, core.PrincipalFrom(ctx).UserID); err != nil {
		return core.Fail(ctx, err)
	}
	t, err := completeTask(ctx, db, tenantID, id, taskID, core.PrincipalFrom(ctx), "team", "onboarding")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, t)
}
