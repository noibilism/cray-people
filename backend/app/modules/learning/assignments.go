package learning

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

type assignReq struct {
	CourseID   string  `json:"course_id" validate:"required,uuid"`
	TargetType string  `json:"target_type" validate:"required,oneof=person department entity role"`
	TargetID   string  `json:"target_id" validate:"omitempty,uuid"`
	TargetName string  `json:"target_name" validate:"omitempty,max=200"`
	DueDate    *string `json:"due_date" validate:"omitempty,datetime=2006-01-02"`
	Mandatory  bool    `json:"mandatory"`
}

// targetPredicate is the SQL fragment selecting the audience of an assignment on employees alias e.
// $4 is the target id. The fragments are constants chosen from a fixed set, never built from input.
func targetPredicate(targetType string) (string, bool) {
	switch targetType {
	case "person":
		return `e.id = $4`, true
	case "entity":
		return `e.entity_id = $4`, true
	case "department":
		return `e.department_id IN (WITH RECURSIVE d AS (SELECT id FROM departments WHERE tenant_id=$1 AND id=$4
			UNION ALL SELECT c.id FROM departments c JOIN d ON c.parent_id=d.id WHERE c.tenant_id=$1) SELECT id FROM d)`, true
	case "role":
		return `e.user_id IN (SELECT ur.user_id FROM user_roles ur WHERE ur.tenant_id=$1 AND ur.role_id=$4)`, true
	}
	return "", false
}

// resolveTarget finds the target id inside the tenant. The id is used when given, otherwise the name
// (exact, case insensitive) must match exactly one row.
func resolveTarget(ctx contractshttp.Context, typ, id, name string) (uuid.UUID, string, error) {
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var q string
	switch typ {
	case "person":
		q = `SELECT id, first_name || ' ' || last_name FROM employees WHERE tenant_id=$1 AND `
	case "entity":
		q = `SELECT id, name FROM entities WHERE tenant_id=$1 AND `
	case "department":
		q = `SELECT id, name FROM departments WHERE tenant_id=$1 AND `
	case "role":
		q = `SELECT id, name FROM roles WHERE tenant_id=$1 AND `
	}
	if id != "" {
		var out uuid.UUID
		var label string
		if err := db.QueryRowContext(ctx, q+`id=$2`, tid, id).Scan(&out, &label); err != nil {
			if talent.IsNoRows(err) {
				return uuid.Nil, "", core.ErrValidation(map[string]string{"target_id": "unknown " + typ})
			}
			return uuid.Nil, "", core.ErrInternal(err)
		}
		return out, label, nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return uuid.Nil, "", core.ErrValidation(map[string]string{"target_id": "choose who to assign the course to"})
	}
	cond := `lower(name)=lower($2)`
	if typ == "person" {
		cond = `lower(first_name || ' ' || last_name)=lower($2)`
	} else if typ == "role" {
		cond = `(lower(name)=lower($2) OR key=lower($2))`
	}
	rows, err := db.QueryContext(ctx, q+cond+` LIMIT 2`, tid, name)
	if err != nil {
		return uuid.Nil, "", core.ErrInternal(err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	var label string
	for rows.Next() {
		var x uuid.UUID
		if err := rows.Scan(&x, &label); err != nil {
			return uuid.Nil, "", core.ErrInternal(err)
		}
		ids = append(ids, x)
	}
	switch len(ids) {
	case 0:
		return uuid.Nil, "", core.ErrValidation(map[string]string{"target_name": "no " + typ + " with that name"})
	case 1:
		return ids[0], label, nil
	}
	return uuid.Nil, "", core.ErrValidation(map[string]string{"target_name": "more than one " + typ + " has that name; use target_id"})
}

// AdminAssign handles POST /admin/learning/assignments. It validates, records the assignment as a
// pending job and returns at once; the fan-out worker creates the enrolments (see fanout.go).
func AdminAssign(ctx contractshttp.Context) contractshttp.Response {
	var req assignReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	courseID, _ := uuid.Parse(req.CourseID)
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM learn_courses WHERE tenant_id=$1 AND id=$2`, tid, courseID).Scan(&status); err != nil {
		if talent.IsNoRows(err) {
			return core.Fail(ctx, core.ErrNotFound("Course"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if status != "published" {
		return core.Fail(ctx, core.ErrConflict("Only a published course can be assigned"))
	}
	var due any
	if req.DueDate != nil {
		d, _ := time.Parse("2006-01-02", *req.DueDate)
		if d.Before(time.Now().UTC().Truncate(24 * time.Hour)) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"due_date": "must not be in the past"}))
		}
		due = d
	}
	target, label, err := resolveTarget(ctx, req.TargetType, req.TargetID, req.TargetName)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var scopeEnts any
	if sc.Kind != core.ScopeGroup {
		ids := make([]string, len(sc.Entities))
		for i, e := range sc.Entities {
			ids[i] = e.String()
		}
		scopeEnts = "{" + strings.Join(ids, ",") + "}"
	}
	pred, _ := targetPredicate(req.TargetType)
	var audience int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employees e WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') AND `+pred+` AND ($2::uuid[] IS NULL OR e.entity_id = ANY($2::uuid[])) AND $3::int IS NULL`,
		tid, scopeEnts, nil, target).Scan(&audience); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if audience == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"target_id": "nobody you can manage is in that " + req.TargetType}))
	}
	p := core.PrincipalFrom(ctx)
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO learn_assignments (tenant_id, course_id, target_type, target_id, target_name, due_date, mandatory, audience, scope_entities, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::uuid[],$10) RETURNING id`, tid, courseID, req.TargetType, target, label, due, req.Mandatory, audience, scopeEnts, p.UserID).Scan(&id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "learning.assignment.create", ObjectType: "course", ObjectID: courseID.String(),
		After: map[string]any{"assignment_id": id.String(), "target_type": req.TargetType, "target": label, "mandatory": req.Mandatory, "audience": audience}})
	kick(tid)
	return core.JSON(ctx, 202, map[string]any{"data": map[string]any{"id": id, "course_id": courseID, "status": "pending", "audience": audience,
		"target_type": req.TargetType, "target_name": label, "mandatory": req.Mandatory}})
}

// AdminListAssignments handles GET /admin/learning/assignments?course_id= (newest first, max 100).
func AdminListAssignments(ctx contractshttp.Context) contractshttp.Response {
	args := []any{core.TenantID(ctx)}
	q := `SELECT a.id, a.course_id, c.title, a.target_type, a.target_name, a.due_date, a.mandatory, a.status, coalesce(a.audience,0), a.enrolled, a.created_at, a.finished_at
		FROM learn_assignments a JOIN learn_courses c ON c.tenant_id=a.tenant_id AND c.id=a.course_id WHERE a.tenant_id=$1`
	if v := strings.TrimSpace(ctx.Request().Query("course_id")); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"course_id": "must be a valid id"}))
		}
		args = append(args, id)
		q += ` AND a.course_id=$2`
	}
	q += ` ORDER BY a.created_at DESC, a.id DESC LIMIT 100`
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cid uuid.UUID
		var title, tt, st string
		var tn *string
		var due *time.Time
		var mand bool
		var aud, enr int
		var created time.Time
		var fin *time.Time
		if err := rows.Scan(&id, &cid, &title, &tt, &tn, &due, &mand, &st, &aud, &enr, &created, &fin); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, map[string]any{"id": id, "course_id": cid, "course_title": title, "target_type": tt, "target_name": tn, "due_date": dateOrNil(due),
			"mandatory": mand, "status": st, "audience": aud, "enrolled": enr, "created_at": created, "finished_at": fin})
	}
	return core.OK(ctx, out)
}

func dateOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format("2006-01-02")
}

// ---------------------------------------------------------------------------------------------
// fan-out worker
// ---------------------------------------------------------------------------------------------

const (
	fanChunk       = 200
	fanMaxAttempts = 3
	fanStuckAfter  = 10 * time.Minute
)

var (
	workerOn   bool
	workerOnce sync.Once
	fanMu      sync.Mutex // one pass per process at a time; across processes SKIP LOCKED keeps jobs apart
)

// kick asks the worker to look at a tenant soon. A no-op unless the worker runs in this process.
func kick(tenant uuid.UUID) {
	if !workerOn {
		return
	}
	time.AfterFunc(500*time.Millisecond, func() {
		if err := RunFanOutTenant(context.Background(), tenant); err != nil {
			core.Log().Error("learning fan-out failed", "tenant", tenant.String(), "err", err.Error())
		}
	})
}

// StartWorker starts the background fan-out loop once. It also sweeps every tenant each minute so a
// restart never strands a pending assignment.
func StartWorker(ctx context.Context) {
	workerOnce.Do(func() {
		workerOn = true
		go func() {
			t := time.NewTicker(time.Minute)
			defer t.Stop()
			time.Sleep(3 * time.Second)
			for {
				if _, err := RunFanOut(ctx); err != nil {
					core.Log().Error("learning fan-out sweep failed", "err", err.Error())
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	})
}

// RunFanOut processes pending assignments of every active tenant and returns how many it finished.
func RunFanOut(ctx context.Context) (int, error) {
	var tenants []uuid.UUID
	err := core.WithSystemTx(ctx, func(ctx context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(ctx, `SELECT id FROM tenants WHERE status='active' ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			tenants = append(tenants, id)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, t := range tenants {
		n, err := runTenant(ctx, t)
		total += n
		if err != nil {
			core.Log().Error("learning fan-out tenant failed", "tenant", t.String(), "err", err.Error())
		}
	}
	return total, nil
}

// RunFanOutTenant processes the pending assignments of one tenant.
func RunFanOutTenant(ctx context.Context, tenant uuid.UUID) error {
	_, err := runTenant(ctx, tenant)
	return err
}

func runTenant(ctx context.Context, tenant uuid.UUID) (int, error) {
	fanMu.Lock()
	defer fanMu.Unlock()
	done := 0
	for i := 0; i < 50; i++ {
		var id uuid.UUID
		var found bool
		err := core.WithTenantTx(ctx, tenant, func(ctx context.Context, db core.DBTX) error {
			// claim one job: pending, or running for too long (a crashed worker)
			err := db.QueryRowContext(ctx, `UPDATE learn_assignments SET status='running', claimed_at=now(), attempts=attempts+1
				WHERE id = (SELECT id FROM learn_assignments WHERE tenant_id=$1 AND (status='pending' OR (status='running' AND claimed_at < now() - $2::interval))
				  ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id`, tenant, fmt.Sprintf("%d seconds", int(fanStuckAfter.Seconds()))).Scan(&id)
			if talent.IsNoRows(err) {
				return nil
			}
			found = err == nil
			return err
		})
		if err != nil {
			return done, err
		}
		if !found {
			return done, nil
		}
		if err := FanOut(ctx, tenant, id); err != nil {
			core.Log().Error("learning assignment fan-out failed", "assignment", id.String(), "err", err.Error())
			_ = core.WithTenantTx(ctx, tenant, func(ctx context.Context, db core.DBTX) error {
				_, e := db.ExecContext(ctx, `UPDATE learn_assignments SET status=CASE WHEN attempts >= $3 THEN 'failed' ELSE 'pending' END, last_error=$4 WHERE tenant_id=$1 AND id=$2`,
					tenant, id, fanMaxAttempts, truncate(err.Error(), 300))
				return e
			})
			continue
		}
		done++
	}
	return done, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// FanOut creates the enrolments for one assignment in chunks of 200 employees, one transaction per
// chunk. It is idempotent: enrolments are keyed (course, employee), a second run changes nothing and
// the course.assigned events carry the key assign:{assignment}:{employee}, so a retry after a crash
// neither duplicates enrolments nor events. It marks the assignment done when finished.
func FanOut(ctx context.Context, tenant, assignment uuid.UUID) error {
	var (
		course              uuid.UUID
		typ                 string
		target              uuid.UUID
		due                 *time.Time
		mandatory           bool
		scope               *string
		courseTitle, status string
	)
	err := core.WithTenantTx(ctx, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT a.course_id, a.target_type, a.target_id, a.due_date, a.mandatory, a.scope_entities::text, c.title, a.status
			FROM learn_assignments a JOIN learn_courses c ON c.tenant_id=a.tenant_id AND c.id=a.course_id WHERE a.tenant_id=$1 AND a.id=$2`, tenant, assignment).
			Scan(&course, &typ, &target, &due, &mandatory, &scope, &courseTitle, &status)
	})
	if err != nil {
		return err
	}
	if status == "done" {
		return nil
	}
	pred, ok := targetPredicate(typ)
	if !ok {
		return fmt.Errorf("unknown target type %q", typ)
	}
	var dueAny any
	if due != nil {
		dueAny = *due
	}
	last := uuid.Nil
	total := 0
	for {
		var ids, users []uuid.UUID
		err := core.WithTenantTx(ctx, tenant, func(ctx context.Context, db core.DBTX) error {
			rows, err := db.QueryContext(ctx, `SELECT e.id, coalesce(e.user_id, '00000000-0000-0000-0000-000000000000'::uuid) FROM employees e
				WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') AND e.id > $2 AND `+pred+` AND ($3::uuid[] IS NULL OR e.entity_id = ANY($3::uuid[]))
				ORDER BY e.id LIMIT `+fmt.Sprint(fanChunk), tenant, last, scopeArg(scope), target)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id, u uuid.UUID
				if err := rows.Scan(&id, &u); err != nil {
					return err
				}
				ids, users = append(ids, id), append(users, u)
			}
			return rows.Err()
		})
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		last = ids[len(ids)-1]
		err = core.WithTenantTx(ctx, tenant, func(ctx context.Context, db core.DBTX) error {
			n, err := enrolChunk(ctx, db, tenant, assignment, course, courseTitle, mandatory, dueAny, ids, users)
			total += n
			return err
		})
		if err != nil {
			return err
		}
		if len(ids) < fanChunk {
			break
		}
	}
	return core.WithTenantTx(ctx, tenant, func(ctx context.Context, db core.DBTX) error {
		if _, err := db.ExecContext(ctx, `UPDATE learn_assignments SET status='done', enrolled=$3, finished_at=now(), last_error=NULL WHERE tenant_id=$1 AND id=$2`, tenant, assignment, total); err != nil {
			return err
		}
		return core.Audit.Record(ctx, core.AuditEvent{TenantID: tenant, Action: "learning.assignment.fanout", ObjectType: "course", ObjectID: course.String(), ActorType: "system", ActorLabel: "learning worker",
			After: map[string]any{"assignment_id": assignment.String(), "enrolled": total}})
	})
}

func scopeArg(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func enrolChunk(ctx context.Context, db core.DBTX, tenant, assignment, course uuid.UUID, title string, mandatory bool, due any, ids, users []uuid.UUID) (int, error) {
	rows, err := db.QueryContext(ctx, `INSERT INTO learn_enrolments (tenant_id, course_id, employee_id, assignment_id, source, mandatory, due_date)
		SELECT $1, $2, x, $3, 'assigned', $4, $5::date FROM unnest($6::uuid[]) AS x
		ON CONFLICT (tenant_id, course_id, employee_id) DO UPDATE SET
		  mandatory = learn_enrolments.mandatory OR EXCLUDED.mandatory,
		  due_date = CASE WHEN EXCLUDED.due_date IS NULL THEN learn_enrolments.due_date WHEN learn_enrolments.due_date IS NULL THEN EXCLUDED.due_date
		                  ELSE least(learn_enrolments.due_date, EXCLUDED.due_date) END,
		  assignment_id = coalesce(learn_enrolments.assignment_id, EXCLUDED.assignment_id), updated_at = now()
		WHERE (learn_enrolments.mandatory OR EXCLUDED.mandatory) IS DISTINCT FROM learn_enrolments.mandatory
		   OR (EXCLUDED.due_date IS NOT NULL AND (learn_enrolments.due_date IS NULL OR EXCLUDED.due_date < learn_enrolments.due_date))
		RETURNING employee_id`, tenant, course, assignment, mandatory, due, uuidArr(ids))
	if err != nil {
		return 0, err
	}
	changed := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		changed[id] = true
	}
	rows.Close()
	dueStr := ""
	if d, ok := due.(time.Time); ok {
		dueStr = d.Format("2006-01-02")
	}
	n := 0
	for i, id := range ids {
		if !changed[id] {
			continue
		}
		n++
		if err := core.Emit(ctx, db, tenant, core.DomainEvent{Name: "course.assigned", ObjectType: "course", ObjectID: course,
			Payload:        map[string]any{"course_id": course.String(), "employee_id": id.String(), "due_date": dueStr},
			IdempotencyKey: "assign:" + assignment.String() + ":" + id.String()}); err != nil {
			return 0, err
		}
		if users[i] != uuid.Nil {
			msg := "A course has been assigned to you."
			if dueStr != "" {
				msg = "Due " + dueStr + "."
			}
			if err := core.Notify(ctx, users[i], "learning.assigned", "New course: "+title, msg, "/learning/"+course.String()); err != nil {
				return 0, err
			}
		}
	}
	return n, nil
}

func uuidArr(ids []uuid.UUID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = id.String()
	}
	return "{" + strings.Join(parts, ",") + "}"
}
