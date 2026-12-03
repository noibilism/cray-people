package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// ---------- plans ----------

type planDTO struct {
	ID      string         `json:"id" validate:"required,max=40"`
	Name    string         `json:"name" validate:"required,notblank,max=80"`
	Limits  map[string]int `json:"limits" validate:"omitempty,max=20"`
	Modules []string       `json:"modules" validate:"omitempty,max=30,dive,max=40"`
	Active  *bool          `json:"active"`
}

type planPatch struct {
	Name    *string         `json:"name" validate:"omitempty,notblank,max=80"`
	Limits  *map[string]int `json:"limits" validate:"omitempty,max=20"`
	Modules *[]string       `json:"modules" validate:"omitempty,max=30,dive,max=40"`
	Active  *bool           `json:"active"`
}

func planCheck(limits map[string]int, modules []string) error {
	return checkTenantInputs(nil, limits, modules, nil)
}

// ListPlans handles GET /platform/plans.
func ListPlans(ctx contractshttp.Context) contractshttp.Response {
	out := []map[string]any{}
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, e := db.QueryContext(c, `SELECT id, name, limits, to_json(modules)::text, active, (SELECT count(*) FROM tenants t WHERE t.plan_id = plans.id) FROM plans ORDER BY name`)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id, name, mods string
			var limits []byte
			var active bool
			var n int
			if e := rows.Scan(&id, &name, &limits, &mods, &active, &n); e != nil {
				return e
			}
			out = append(out, map[string]any{"id": id, "name": name, "limits": core.RawJSON(limits), "modules": json.RawMessage(mods), "active": active, "tenants": n})
		}
		return rows.Err()
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

// CreatePlan handles POST /platform/plans.
func CreatePlan(ctx contractshttp.Context) contractshttp.Response {
	var req planDTO
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if !core.IsSlug(req.ID) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"id": "must be 3-40 lowercase letters, digits or hyphens"}))
	}
	if err := planCheck(req.Limits, req.Modules); err != nil {
		return core.Fail(ctx, err)
	}
	lj, _ := json.Marshal(req.Limits)
	if req.Limits == nil {
		lj = []byte("{}")
	}
	active := req.Active == nil || *req.Active
	if req.Modules == nil {
		req.Modules = []string{}
	}
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		if _, e := db.ExecContext(c, `INSERT INTO plans (id, name, limits, modules, active) VALUES ($1,$2,$3::jsonb,$4,$5)`, req.ID, req.Name, string(lj), req.Modules, active); e != nil {
			if core.IsUniqueViolation(e) {
				return core.ErrConflict("A plan with this id already exists")
			}
			return e
		}
		return record(c, db, pevent{Action: "platform.plan.create", ObjectType: "plan", ObjectID: req.ID, Meta: map[string]any{"name": req.Name}})
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, map[string]any{"id": req.ID, "name": req.Name, "limits": req.Limits, "modules": req.Modules, "active": active})
}

// PatchPlan handles PATCH /platform/plans/{id}.
func PatchPlan(ctx contractshttp.Context) contractshttp.Response {
	var req planPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	var lim map[string]int
	if req.Limits != nil {
		lim = *req.Limits
	}
	var mods []string
	if req.Modules != nil {
		mods = *req.Modules
	}
	if err := planCheck(lim, mods); err != nil {
		return core.Fail(ctx, err)
	}
	id := ctx.Request().Route("id")
	var lj *string
	if req.Limits != nil {
		b, _ := json.Marshal(lim)
		s := string(b)
		lj = &s
	}
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		res, e := db.ExecContext(c, `UPDATE plans SET name=coalesce($2,name), limits=coalesce($3::jsonb,limits), modules=coalesce($4,modules), active=coalesce($5,active), updated_at=now() WHERE id=$1`,
			id, req.Name, lj, modsArg(req.Modules), req.Active)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return core.ErrNotFound("Plan")
		}
		return record(c, db, pevent{Action: "platform.plan.update", ObjectType: "plan", ObjectID: id, Meta: map[string]any{"change": req}})
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Raw(ctx, 200, map[string]any{"data": map[string]any{"id": id, "updated": true}})
}

// ---------- admins ----------

// ListAdmins handles GET /platform/admins.
func ListAdmins(ctx contractshttp.Context) contractshttp.Response {
	out := []map[string]any{}
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, e := db.QueryContext(c, `SELECT id, email, name, status, mfa_enabled, last_login_at, created_at FROM platform_admins ORDER BY lower(email)`)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var email, name, status string
			var mfa bool
			var last sql.NullTime
			var created time.Time
			if e := rows.Scan(&id, &email, &name, &status, &mfa, &last, &created); e != nil {
				return e
			}
			m := map[string]any{"id": id, "email": email, "name": name, "status": status, "mfa_enabled": mfa, "created_at": created}
			if last.Valid {
				m["last_login_at"] = last.Time
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

type createAdminReq struct {
	Email string `json:"email" validate:"required,email,max=254"`
	Name  string `json:"name" validate:"required,notblank,max=120"`
}

// CreateAdmin handles POST /platform/admins: invites another super admin.
func CreateAdmin(ctx contractshttp.Context) contractshttp.Response {
	var req createAdminReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	email := core.NormalizeEmail(req.Email)
	var id uuid.UUID
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		if e := db.QueryRowContext(c, `INSERT INTO platform_admins (email, name, status) VALUES ($1,$2,'invited') RETURNING id`, email, req.Name).Scan(&id); e != nil {
			if core.IsUniqueViolation(e) {
				return core.ErrConflict("An administrator with this email already exists")
			}
			return e
		}
		if e := sendAdminInvite(c, db, id, email, req.Name); e != nil {
			return e
		}
		return record(c, db, pevent{Action: "platform.admin.invite", ObjectType: "platform_admin", ObjectID: id.String(), Meta: map[string]any{"email": email}})
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, map[string]any{"id": id, "email": email, "name": req.Name, "status": "invited"})
}

// ---------- audit & health ----------

// ListAudit handles GET /platform/audit?tenant=&action=&cursor=.
func ListAudit(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var tenant *uuid.UUID
	if s := ctx.Request().Query("tenant"); s != "" {
		id, e := uuid.Parse(s)
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"tenant": "must be a UUID"}))
		}
		tenant = &id
	}
	var cursor int64
	if len(pq.Cursor) == 1 {
		fmt.Sscan(pq.Cursor[0], &cursor)
	}
	var rows []auditRecord
	var next int64
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		var e error
		rows, next, e = listAudit(c, db, tenant, ctx.Request().Query("action"), cursor, pq.Limit)
		return e
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if next > 0 {
		info.NextCursor = core.EncodeCursor(fmt.Sprint(next))
	}
	if rows == nil {
		rows = []auditRecord{}
	}
	return core.PageReply(ctx, rows, info)
}

// VerifyAudit handles GET /platform/audit/verify.
func VerifyAudit(ctx contractshttp.Context) contractshttp.Response {
	var res core.VerifyResult
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		var e error
		res, e = VerifyChain(c, db)
		return e
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, res)
}

// Health handles GET /platform/health: database, migrations, tenants by status. Queue lag is not implemented yet.
func Health(ctx contractshttp.Context) contractshttp.Response {
	out := map[string]any{}
	start := time.Now()
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		if _, e := db.ExecContext(c, `SELECT 1`); e != nil {
			return e
		}
		out["db"] = map[string]any{"status": "ok", "latency_ms": time.Since(start).Milliseconds()}
		var v sql.NullInt64
		if e := db.QueryRowContext(c, `SELECT max(version) FROM schema_migrations`).Scan(&v); e != nil {
			return e
		}
		pending, e := core.PendingMigrations(c)
		if e != nil {
			return e
		}
		out["migrations"] = map[string]any{"version": v.Int64, "pending": pending}
		rows, e := db.QueryContext(c, `SELECT status, count(*) FROM tenants GROUP BY status`)
		if e != nil {
			return e
		}
		defer rows.Close()
		counts := map[string]int{}
		for rows.Next() {
			var s string
			var n int
			if e := rows.Scan(&s, &n); e != nil {
				return e
			}
			counts[s] = n
		}
		out["tenants"] = counts
		return rows.Err()
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	pool := core.Pool().Stats()
	out["pool"] = map[string]any{"open": pool.OpenConnections, "in_use": pool.InUse, "idle": pool.Idle, "wait_count": pool.WaitCount}
	out["queue"] = map[string]any{"status": "not_configured"}
	out["job_lag"] = []any{}
	return core.OK(ctx, out)
}

// SweepDeletions marks tenants whose scheduled deletion date has passed as deleted
// and revokes their sessions. Data purge is a separate, deliberate operation.
func SweepDeletions(ctx context.Context) (int, error) {
	var ids []uuid.UUID
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, e := db.QueryContext(c, `UPDATE tenants SET status='deleted', updated_at=now() WHERE status='pending_deletion' AND deletion_scheduled_at <= now() RETURNING id`)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if e := rows.Scan(&id); e != nil {
				return e
			}
			ids = append(ids, id)
		}
		if e := rows.Err(); e != nil {
			return e
		}
		for _, id := range ids {
			if e := record(c, db, pevent{Action: "platform.tenant.deleted", ObjectType: "tenant", ObjectID: id.String(), TenantID: id, ActorLabel: "system"}); e != nil {
				return e
			}
		}
		return nil
	})
	for _, id := range ids {
		core.ForgetTenant(id)
	}
	return len(ids), err
}

// StartJobs runs the deletion sweep hourly until ctx ends.
func StartJobs(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			if n, err := SweepDeletions(ctx); err != nil {
				core.Log().Error("deletion sweep failed", "err", err.Error())
			} else if n > 0 {
				core.Log().Info("tenants marked deleted", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
