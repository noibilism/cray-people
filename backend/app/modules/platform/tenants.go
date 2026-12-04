package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

var reservedSlugs = map[string]bool{"www": true, "api": true, "app": true, "admin": true, "platform": true, "support": true, "static": true, "cdn": true,
	"mail": true, "auth": true, "login": true, "status": true, "docs": true, "blog": true, "help": true, "assets": true, "localhost": true, "root": true}

type tenantAdminDTO struct {
	Email string `json:"email" validate:"required,email,max=254"`
	Name  string `json:"name" validate:"required,notblank,max=120"`
}

type createTenantReq struct {
	Name            string          `json:"name" validate:"required,notblank,max=120"`
	Slug            string          `json:"slug" validate:"required,slug"`
	PlanID          string          `json:"plan_id" validate:"required,max=40"`
	Limits          map[string]int  `json:"limits" validate:"omitempty,max=20"`
	Modules         []string        `json:"modules" validate:"omitempty,max=30,dive,max=40"`
	Branding        *brandingDTO    `json:"branding"`
	DefaultCurrency string          `json:"default_currency" validate:"omitempty,len=3,uppercase"`
	Country         string          `json:"country" validate:"omitempty,len=2,uppercase"`
	Admin           *tenantAdminDTO `json:"admin"`
}

type brandingDTO struct {
	LogoURL      *string `json:"logo_url" validate:"omitempty,max=500"`
	PrimaryColor *string `json:"primary_color" validate:"omitempty,len=7"`
	AccentColor  *string `json:"accent_color" validate:"omitempty,len=7"`
}

type patchTenantReq struct {
	Name            *string         `json:"name" validate:"omitempty,notblank,max=120"`
	Slug            *string         `json:"slug" validate:"omitempty,slug"`
	PlanID          *string         `json:"plan_id" validate:"omitempty,max=40"`
	Limits          *map[string]int `json:"limits" validate:"omitempty,max=20"`
	Modules         *[]string       `json:"modules" validate:"omitempty,max=30,dive,max=40"`
	Branding        *brandingDTO    `json:"branding"`
	DefaultCurrency *string         `json:"default_currency" validate:"omitempty,len=3,uppercase"`
	Country         *string         `json:"country" validate:"omitempty,len=2,uppercase"`
}

var limitKeys = map[string]bool{"max_employees": true, "max_users": true, "storage_mb": true, "max_entities": true}

func checkTenantInputs(slug *string, limits map[string]int, modules []string, branding *brandingDTO) error {
	f := map[string]string{}
	if slug != nil && reservedSlugs[*slug] {
		f["slug"] = "is reserved"
	}
	for k, v := range limits {
		if !limitKeys[k] {
			f["limits."+k] = "is not a known limit"
		} else if v < 0 || v > 10_000_000 {
			f["limits."+k] = "is out of range"
		}
	}
	known := map[string]bool{}
	for _, m := range core.KnownModules() {
		known[m] = true
	}
	for _, m := range modules {
		if !known[m] {
			f["modules"] = "contains an unknown module: " + m
			break
		}
	}
	if branding != nil {
		for k, c := range map[string]*string{"branding.primary_color": branding.PrimaryColor, "branding.accent_color": branding.AccentColor} {
			if c != nil && !isHex(*c) {
				f[k] = "must be a hex colour like #0B2E66"
			}
		}
		if branding.LogoURL != nil && *branding.LogoURL != "" && !strings.HasPrefix(*branding.LogoURL, "https://") && !(strings.HasPrefix(*branding.LogoURL, "/") && !strings.HasPrefix(*branding.LogoURL, "//")) {
			f["branding.logo_url"] = "must be an https URL or a site-relative path"
		}
	}
	if len(f) > 0 {
		return core.ErrValidation(f)
	}
	return nil
}

func isHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

type tenantOut struct {
	ID                  uuid.UUID       `json:"id"`
	Slug                string          `json:"slug"`
	Name                string          `json:"name"`
	Status              string          `json:"status"`
	PlanID              string          `json:"plan_id"`
	Limits              json.RawMessage `json:"limits"`
	Modules             json.RawMessage `json:"modules"`
	Branding            json.RawMessage `json:"branding"`
	Country             string          `json:"country"`
	DefaultCurrency     string          `json:"default_currency"`
	AllowSupportAccess  bool            `json:"allow_support_access"`
	SuspendedAt         *time.Time      `json:"suspended_at"`
	SuspendReason       string          `json:"suspend_reason,omitempty"`
	DeletionScheduledAt *time.Time      `json:"deletion_scheduled_at"`
	CreatedAt           time.Time       `json:"created_at"`
	// Usage counts, filled by the list endpoint only (null elsewhere).
	EmployeeCount *int64 `json:"employee_count"`
	EntityCount   *int64 `json:"entity_count"`
}

const tenantCols = `id, slug, name, status, coalesce(plan_id,''), limits, to_json(modules)::text, branding, coalesce(country,''), coalesce(default_currency,''),
	allow_support_access, suspended_at, coalesce(suspend_reason,''), deletion_scheduled_at, created_at`

func scanTenant(row interface{ Scan(...any) error }) (tenantOut, error) {
	var t tenantOut
	var limits, modules, branding []byte
	var susp, del sql.NullTime
	if err := row.Scan(&t.ID, &t.Slug, &t.Name, &t.Status, &t.PlanID, &limits, &modules, &branding, &t.Country, &t.DefaultCurrency, &t.AllowSupportAccess, &susp, &t.SuspendReason, &del, &t.CreatedAt); err != nil {
		return t, err
	}
	t.Limits, t.Modules, t.Branding = limits, modules, branding
	if susp.Valid {
		t.SuspendedAt = &susp.Time
	}
	if del.Valid {
		t.DeletionScheduled(del.Time)
	}
	return t, nil
}

func (t *tenantOut) DeletionScheduled(ts time.Time) { t.DeletionScheduledAt = &ts }

// ListTenants handles GET /platform/tenants?q=&status=&page=&limit=.
func ListTenants(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	page := pq.Page
	if page == 0 {
		page = 1
	}
	where, args := []string{"TRUE"}, []any{}
	if q := strings.TrimSpace(ctx.Request().Query("q")); q != "" {
		args = append(args, "%"+core.EscapeLike(q)+"%")
		where = append(where, fmt.Sprintf("(name ILIKE $%[1]d ESCAPE '\\' OR slug ILIKE $%[1]d ESCAPE '\\')", len(args)))
	}
	if s := ctx.Request().Query("status"); s != "" {
		switch s {
		case "active", "suspended", "pending_deletion", "deleted":
		default:
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "is invalid"}))
		}
		args = append(args, s)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	w := strings.Join(where, " AND ")
	var total int64
	out := []tenantOut{}
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		if e := db.QueryRowContext(c, "SELECT count(*) FROM tenants WHERE "+w, args...).Scan(&total); e != nil {
			return e
		}
		a := append(append([]any{}, args...), pq.Limit, (page-1)*pq.Limit)
		rows, e := db.QueryContext(c, fmt.Sprintf("SELECT %s FROM tenants WHERE %s ORDER BY lower(name), id LIMIT $%d OFFSET $%d", tenantCols, w, len(a)-1, len(a)), a...)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			t, e := scanTenant(rows)
			if e != nil {
				return e
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	if err == nil {
		err = fillUsageCounts(ctx, out)
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.PageReply(ctx, out, core.PageInfo{Total: core.Total(total), Page: page, Limit: pq.Limit})
}

// fillUsageCounts adds employee and entity counts (numbers only) to the tenants of one list page. Row level
// security scopes a transaction to one tenant, so each tenant gets its own short read-only transaction.
func fillUsageCounts(ctx context.Context, list []tenantOut) error {
	for i := range list {
		var emp, ent int64
		err := core.WithTx(ctx, core.TxOptions{TenantID: list[i].ID, Realm: core.RealmPlatform, ReadOnly: true}, func(c context.Context, db core.DBTX) error {
			return db.QueryRowContext(c, `SELECT (SELECT count(*) FROM employees WHERE tenant_id=$1), (SELECT count(*) FROM entities WHERE tenant_id=$1)`, list[i].ID).Scan(&emp, &ent)
		})
		if err != nil {
			return err
		}
		list[i].EmployeeCount, list[i].EntityCount = &emp, &ent
	}
	return nil
}

func parseTenantID(ctx contractshttp.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return uuid.Nil, core.ErrNotFound("Tenant")
	}
	return id, nil
}

func getTenant(ctx context.Context, db core.DBTX, id uuid.UUID, lock bool) (tenantOut, error) {
	q := "SELECT " + tenantCols + " FROM tenants WHERE id=$1"
	if lock {
		q += " FOR UPDATE"
	}
	t, err := scanTenant(db.QueryRowContext(ctx, q, id))
	if err == sql.ErrNoRows {
		return t, core.ErrNotFound("Tenant")
	}
	return t, err
}

// GetTenant handles GET /platform/tenants/{id}.
func GetTenant(ctx contractshttp.Context) contractshttp.Response {
	id, err := parseTenantID(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var t tenantOut
	if err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		var e error
		t, e = getTenant(c, db, id, false)
		return e
	}); err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, t)
}

// CreateTenant handles POST /platform/tenants. Duplicate slugs return 409, which makes retries safe.
func CreateTenant(ctx contractshttp.Context) contractshttp.Response {
	var req createTenantReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := checkTenantInputs(&req.Slug, req.Limits, req.Modules, req.Branding); err != nil {
		return core.Fail(ctx, err)
	}
	var t tenantOut
	var inviteErr error
	err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		var plan struct {
			Limits  []byte
			Modules string
		}
		if e := db.QueryRowContext(c, `SELECT limits, to_json(modules)::text FROM plans WHERE id=$1 AND active`, req.PlanID).Scan(&plan.Limits, &plan.Modules); e != nil {
			if e == sql.ErrNoRows {
				return core.ErrValidation(map[string]string{"plan_id": "unknown or inactive plan"})
			}
			return e
		}
		limits := core.ParseJSONMap(plan.Limits)
		for k, v := range req.Limits {
			limits[k] = v
		}
		lj, _ := json.Marshal(limits)
		modules := req.Modules
		if modules == nil {
			_ = json.Unmarshal([]byte(plan.Modules), &modules)
		}
		bj := []byte("{}")
		if req.Branding != nil {
			bj, _ = json.Marshal(req.Branding)
		}
		var id uuid.UUID
		e := db.QueryRowContext(c, `INSERT INTO tenants (slug, name, plan_id, limits, modules, branding, country, default_currency)
			VALUES ($1,$2,$3,$4::jsonb,$5,$6::jsonb,NULLIF($7,''),NULLIF($8,'')) RETURNING id`, req.Slug, req.Name, req.PlanID, string(lj), modules, string(bj), req.Country, req.DefaultCurrency).Scan(&id)
		if core.IsUniqueViolation(e) {
			return core.ErrConflict("A tenant with this slug already exists")
		}
		if e != nil {
			return e
		}
		t, e = getTenant(c, db, id, false)
		if e != nil {
			return e
		}
		return record(c, db, pevent{Action: "platform.tenant.create", ObjectType: "tenant", ObjectID: id.String(), TenantID: id, Meta: map[string]any{"slug": req.Slug, "plan": req.PlanID}})
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	// Tenant-scoped bootstrap: system roles, then the optional first admin.
	err = core.WithTx(ctx, core.TxOptions{TenantID: t.ID, Realm: core.RealmPlatform}, func(c context.Context, db core.DBTX) error {
		if _, e := core.SeedTenantRoles(c, db, t.ID); e != nil {
			return e
		}
		if req.Admin != nil {
			inviteErr = inviteOwner(c, db, t, req.Admin.Email, req.Admin.Name)
		}
		return nil
	})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	core.ForgetTenant(t.ID)
	if inviteErr != nil {
		return core.Fail(ctx, inviteErr)
	}
	return core.Created(ctx, t)
}

// inviteOwner creates (or re-invites) a tenant_owner user and emails the invitation.
func inviteOwner(ctx context.Context, db core.DBTX, t tenantOut, email, name string) error {
	email = core.NormalizeEmail(email)
	var uid uuid.UUID
	var status string
	err := db.QueryRowContext(ctx, `SELECT id, status FROM users WHERE tenant_id=$1 AND lower(email)=$2`, t.ID, email).Scan(&uid, &status)
	switch {
	case err == sql.ErrNoRows:
		if e := db.QueryRowContext(ctx, `INSERT INTO users (tenant_id, email, name, status) VALUES ($1,$2,$3,'invited') RETURNING id`, t.ID, email, name).Scan(&uid); e != nil {
			return e
		}
	case err != nil:
		return err
	case status != "invited":
		return core.ErrConflict("A user with this email already exists in this tenant")
	}
	for _, role := range []string{core.RoleEmployee, core.RoleTenantOwner} {
		if _, e := db.ExecContext(ctx, `INSERT INTO user_roles (tenant_id, user_id, role_id) SELECT $1,$2,id FROM roles WHERE tenant_id=$1 AND key=$3 ON CONFLICT DO NOTHING`, t.ID, uid, role); e != nil {
			return e
		}
	}
	ref := core.TenantRef{ID: t.ID, Slug: t.Slug, Name: t.Name, Status: t.Status}
	if e := core.SendInvite(ctx, db, ref, uid, email, name); e != nil {
		return e
	}
	return core.Audit.Record(ctx, core.AuditEvent{TenantID: t.ID, ActorType: core.ActorPlatformAdmin, ActorID: actorID(ctx), ActorLabel: actorLabel(ctx),
		Action: "platform.tenant.admin_invited", ObjectType: "user", ObjectID: uid.String(), Sensitive: true, Meta: map[string]any{"email": email}})
}

func actorID(ctx context.Context) uuid.UUID {
	if p := core.PlatformFrom(ctx); p != nil {
		return p.AdminID
	}
	return uuid.Nil
}

func actorLabel(ctx context.Context) string {
	if p := core.PlatformFrom(ctx); p != nil {
		return "platform admin " + p.Email
	}
	return "platform"
}

// PatchTenant handles PATCH /platform/tenants/{id}.
func PatchTenant(ctx contractshttp.Context) contractshttp.Response {
	var req patchTenantReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	id, err := parseTenantID(ctx)
	if err != nil {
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
	if err := checkTenantInputs(req.Slug, lim, mods, req.Branding); err != nil {
		return core.Fail(ctx, err)
	}
	var out tenantOut
	err = pTx(ctx, func(c context.Context, db core.DBTX) error {
		cur, e := getTenant(c, db, id, true)
		if e != nil {
			return e
		}
		if cur.Status == "deleted" {
			return core.ErrConflict("A deleted tenant cannot be modified")
		}
		if req.PlanID != nil {
			var ok bool
			if e := db.QueryRowContext(c, `SELECT EXISTS (SELECT 1 FROM plans WHERE id=$1 AND active)`, *req.PlanID).Scan(&ok); e != nil {
				return e
			}
			if !ok {
				return core.ErrValidation(map[string]string{"plan_id": "unknown or inactive plan"})
			}
		}
		var lj, bj *string
		if req.Limits != nil {
			b, _ := json.Marshal(lim)
			s := string(b)
			lj = &s
		}
		if req.Branding != nil {
			m := core.ParseJSONMap(cur.Branding)
			if req.Branding.LogoURL != nil {
				m["logo_url"] = *req.Branding.LogoURL
			}
			if req.Branding.PrimaryColor != nil {
				m["primary_color"] = *req.Branding.PrimaryColor
			}
			if req.Branding.AccentColor != nil {
				m["accent_color"] = *req.Branding.AccentColor
			}
			b, _ := json.Marshal(m)
			s := string(b)
			bj = &s
		}
		e = nil
		_, e = db.ExecContext(c, `UPDATE tenants SET name=coalesce($2,name), slug=coalesce($3,slug), plan_id=coalesce($4,plan_id), limits=coalesce($5::jsonb,limits),
			modules=coalesce($6,modules), branding=coalesce($7::jsonb,branding), default_currency=coalesce($8,default_currency), country=coalesce($9,country), updated_at=now() WHERE id=$1`,
			id, req.Name, req.Slug, req.PlanID, lj, modsArg(req.Modules), bj, req.DefaultCurrency, req.Country)
		if core.IsUniqueViolation(e) {
			return core.ErrConflict("A tenant with this slug already exists")
		}
		if e != nil {
			return e
		}
		out, e = getTenant(c, db, id, false)
		if e != nil {
			return e
		}
		return record(c, db, pevent{Action: "platform.tenant.update", ObjectType: "tenant", ObjectID: id.String(), TenantID: id,
			Meta: map[string]any{"before": map[string]any{"slug": cur.Slug, "plan": cur.PlanID, "name": cur.Name}, "after": req}})
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	core.ForgetTenant(id)
	return core.OK(ctx, out)
}

func modsArg(m *[]string) any {
	if m == nil {
		return nil
	}
	return *m
}

type reasonReq struct {
	Reason string `json:"reason" validate:"required,notblank,min=5,max=500"`
}

type deletionReq struct {
	Reason string `json:"reason" validate:"required,notblank,min=5,max=500"`
	Days   int    `json:"days" validate:"omitempty,min=7,max=365"`
}

// Lifecycle returns the handler for suspend, reactivate, schedule-deletion and cancel-deletion.
func Lifecycle(action string) contractshttp.HandlerFunc {
	return func(ctx contractshttp.Context) contractshttp.Response {
		id, err := parseTenantID(ctx)
		if err != nil {
			return core.Fail(ctx, err)
		}
		var reason string
		days := 30
		switch action {
		case "suspend":
			var r reasonReq
			if err := core.Bind(ctx, &r); err != nil {
				return core.Fail(ctx, err)
			}
			reason = r.Reason
		case "schedule-deletion":
			var r deletionReq
			if err := core.Bind(ctx, &r); err != nil {
				return core.Fail(ctx, err)
			}
			reason = r.Reason
			if r.Days > 0 {
				days = r.Days
			}
		default:
			if ctx.Request().Origin().ContentLength != 0 {
				var r reasonReq
				if err := core.Bind(ctx, &r); err != nil {
					return core.Fail(ctx, err)
				}
				reason = r.Reason
			}
		}
		var out tenantOut
		err = pTx(ctx, func(c context.Context, db core.DBTX) error {
			cur, e := getTenant(c, db, id, true)
			if e != nil {
				return e
			}
			var q string
			args := []any{id}
			switch action {
			case "suspend":
				if cur.Status != "active" {
					return core.ErrConflict("Only an active tenant can be suspended")
				}
				q = `UPDATE tenants SET status='suspended', suspended_at=now(), suspend_reason=$2, updated_at=now() WHERE id=$1`
				args = append(args, reason)
			case "reactivate":
				if cur.Status != "suspended" {
					return core.ErrConflict("Only a suspended tenant can be reactivated")
				}
				q = `UPDATE tenants SET status='active', suspended_at=NULL, suspend_reason=NULL, updated_at=now() WHERE id=$1`
			case "schedule-deletion":
				if cur.Status != "active" && cur.Status != "suspended" {
					return core.ErrConflict("Deletion can only be scheduled for an active or suspended tenant")
				}
				q = `UPDATE tenants SET status='pending_deletion', deletion_scheduled_at=now() + make_interval(days => $2), suspend_reason=$3, updated_at=now() WHERE id=$1`
				args = append(args, days, reason)
			case "cancel-deletion":
				if cur.Status != "pending_deletion" {
					return core.ErrConflict("This tenant is not scheduled for deletion")
				}
				q = `UPDATE tenants SET status='active', deletion_scheduled_at=NULL, suspend_reason=NULL, updated_at=now() WHERE id=$1`
			}
			if _, e := db.ExecContext(c, q, args...); e != nil {
				return e
			}
			out, e = getTenant(c, db, id, false)
			if e != nil {
				return e
			}
			return record(c, db, pevent{Action: "platform.tenant." + strings.ReplaceAll(action, "-", "_"), ObjectType: "tenant", ObjectID: id.String(), TenantID: id,
				Meta: map[string]any{"reason": reason, "from": cur.Status, "to": out.Status}})
		})
		if err != nil {
			return core.Fail(ctx, err)
		}
		// Takes effect immediately: cached principals and tenant lookups are dropped; the DB status is checked on every load.
		core.ForgetTenant(id)
		return core.OK(ctx, out)
	}
}

// InviteAdmin handles POST /platform/tenants/{id}/invite-admin.
func InviteAdmin(ctx contractshttp.Context) contractshttp.Response {
	var req tenantAdminDTO
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	id, err := parseTenantID(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var t tenantOut
	if err := pTx(ctx, func(c context.Context, db core.DBTX) error {
		var e error
		t, e = getTenant(c, db, id, false)
		return e
	}); err != nil {
		return core.Fail(ctx, err)
	}
	if t.Status != "active" {
		return core.Fail(ctx, core.ErrConflict("Admins can only be invited to an active tenant"))
	}
	err = core.WithTx(ctx, core.TxOptions{TenantID: id, Realm: core.RealmPlatform}, func(c context.Context, db core.DBTX) error {
		if e := inviteOwner(c, db, t, req.Email, req.Name); e != nil {
			return e
		}
		return nil
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	recordStandalone(ctx, pevent{Action: "platform.tenant.invite_admin", ObjectType: "tenant", ObjectID: id.String(), TenantID: id, Meta: map[string]any{"email": core.NormalizeEmail(req.Email)}})
	return core.Raw(ctx, 202, map[string]any{"status": "invited"})
}

// Usage handles GET /platform/tenants/{id}/usage: counts only, never HR contents.
func Usage(ctx contractshttp.Context) contractshttp.Response {
	id, err := parseTenantID(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out := map[string]any{}
	err = core.WithTx(ctx, core.TxOptions{TenantID: id, Realm: core.RealmPlatform, ReadOnly: true}, func(c context.Context, db core.DBTX) error {
		t, e := getTenant(c, db, id, false)
		if e != nil {
			return e
		}
		var users, active int64
		var last sql.NullTime
		if e := db.QueryRowContext(c, `SELECT count(*), count(*) FILTER (WHERE status='active'), max(greatest(last_login_at, last_seen_at)) FROM users WHERE tenant_id=$1`, id).Scan(&users, &active, &last); e != nil {
			return e
		}
		var employees int64 = -1
		var has bool
		if e := db.QueryRowContext(c, `SELECT to_regclass('public.employees') IS NOT NULL`).Scan(&has); e != nil {
			return e
		}
		if has {
			// employees.tenant_id exists by convention; RLS scopes the count to this tenant.
			if e := db.QueryRowContext(c, `SELECT count(*) FROM employees`).Scan(&employees); e != nil {
				return e
			}
		}
		var entities int64
		if e := db.QueryRowContext(c, `SELECT count(*) FROM entities WHERE tenant_id=$1`, id).Scan(&entities); e != nil {
			return e
		}
		var audit int64
		if e := db.QueryRowContext(c, `SELECT count(*) FROM audit_log WHERE tenant_id=$1`, id).Scan(&audit); e != nil {
			return e
		}
		var lastAudit sql.NullTime
		_ = db.QueryRowContext(c, `SELECT max(occurred_at) FROM audit_log WHERE tenant_id=$1`, id).Scan(&lastAudit)
		out = map[string]any{
			"tenant_id": id, "status": t.Status, "plan_id": t.PlanID, "limits": t.Limits, "modules": t.Modules,
			"users": users, "active_users": active, "entities": entities, "audit_events": audit,
			"last_activity_at": coalesceTime(last, lastAudit),
			"employees":        nilIfNeg(employees), "storage_bytes": storageBytes(c, db, id),
		}
		return nil
	})
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, out)
}

func nilIfNeg(n int64) any {
	if n < 0 {
		return nil
	}
	return n
}

func coalesceTime(a, b sql.NullTime) any {
	switch {
	case a.Valid && b.Valid:
		if a.Time.After(b.Time) {
			return a.Time
		}
		return b.Time
	case a.Valid:
		return a.Time
	case b.Valid:
		return b.Time
	}
	return nil
}

func storageBytes(ctx context.Context, db core.DBTX, id uuid.UUID) any {
	var has bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.stored_files') IS NOT NULL`).Scan(&has); err != nil || !has {
		return nil
	}
	var n int64
	if err := db.QueryRowContext(ctx, `SELECT coalesce(sum(size_bytes),0) FROM stored_files`).Scan(&n); err != nil {
		return nil
	}
	return n
}

type impersonateReq struct {
	Reason  string     `json:"reason" validate:"required,notblank,min=10,max=500"`
	Minutes int        `json:"minutes" validate:"required,min=1,max=30"`
	UserID  *uuid.UUID `json:"user_id"`
}

// Impersonate handles POST /platform/tenants/{id}/impersonate: a read-only, time boxed
// support token that is audited and visible to the tenant. Opt-in per tenant.
func Impersonate(ctx contractshttp.Context) contractshttp.Response {
	var req impersonateReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	id, err := parseTenantID(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PlatformFrom(ctx)
	if err := core.CheckRate(ctx, "impersonate:"+p.AdminID.String(), 10, time.Hour); err != nil {
		return core.Fail(ctx, err)
	}
	s := core.Svc()
	var out map[string]any
	var denyEv *pevent
	err = core.WithTx(ctx, core.TxOptions{TenantID: id, Realm: core.RealmPlatform}, func(c context.Context, db core.DBTX) error {
		t, e := getTenant(c, db, id, false)
		if e != nil {
			return e
		}
		if t.Status != "active" {
			return core.ErrConflict("Support access is only available for an active tenant")
		}
		if !t.AllowSupportAccess {
			denyEv = &pevent{Action: "platform.impersonate", Result: core.ResultDenied, ObjectType: "tenant", ObjectID: id.String(), TenantID: id, Meta: map[string]any{"reason": "tenant_has_not_enabled_support_access"}}
			return nil
		}
		var uid uuid.UUID
		var email string
		if req.UserID != nil {
			e = db.QueryRowContext(c, `SELECT u.id, u.email FROM users u WHERE u.tenant_id=$1 AND u.id=$2 AND u.status='active'`, id, *req.UserID).Scan(&uid, &email)
		} else {
			e = db.QueryRowContext(c, `SELECT u.id, u.email FROM users u JOIN user_roles ur ON ur.tenant_id=u.tenant_id AND ur.user_id=u.id JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id
				WHERE u.tenant_id=$1 AND u.status='active' AND r.key='tenant_owner' ORDER BY u.created_at LIMIT 1`, id).Scan(&uid, &email)
		}
		if e == sql.ErrNoRows {
			return core.ErrNotFound("Tenant admin")
		}
		if e != nil {
			return e
		}
		sid := core.NewID()
		exp := time.Now().Add(time.Duration(req.Minutes) * time.Minute)
		if _, e := db.ExecContext(c, `INSERT INTO sessions (id, tenant_id, user_id, kind, absolute_expires_at, mfa_verified, ip, user_agent, impersonated_by, impersonation_reason)
			VALUES ($1,$2,$3,'impersonation',$4,true,$5,$6,$7,$8)`, sid, id, uid, exp, core.State(ctx).IP, core.Truncate(core.State(ctx).UserAgent, 256), p.AdminID, req.Reason); e != nil {
			return e
		}
		cl := core.Claims{RegisteredClaims: core.RegisteredClaims(uid.String(), core.AudTenant), Typ: core.TypAccess, TID: id.String(), SID: sid.String(), Realm: core.RealmImpersonation, ImpBy: p.AdminID.String()}
		token, e := core.SignClaims(cl, time.Until(exp))
		if e != nil {
			return e
		}
		// Visible to the tenant: audit trail entry and a notification for every owner.
		if e := core.Audit.Record(c, core.AuditEvent{TenantID: id, ActorType: core.ActorPlatformAdmin, ActorID: p.AdminID, ActorLabel: "platform admin " + p.Email,
			Action: "support.access.started", ObjectType: "session", ObjectID: sid.String(), Sensitive: true,
			Meta: map[string]any{"reason": req.Reason, "minutes": req.Minutes, "as_user": email, "read_only": true}}); e != nil {
			return e
		}
		rows, e := db.QueryContext(c, `SELECT DISTINCT u.id FROM users u JOIN user_roles ur ON ur.tenant_id=u.tenant_id AND ur.user_id=u.id JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id
			WHERE u.tenant_id=$1 AND r.key='tenant_owner' AND u.status='active'`, id)
		if e != nil {
			return e
		}
		var owners []uuid.UUID
		for rows.Next() {
			var o uuid.UUID
			if e := rows.Scan(&o); e != nil {
				rows.Close()
				return e
			}
			owners = append(owners, o)
		}
		rows.Close()
		for _, o := range owners {
			if e := core.Notify(c, o, "security", "Platform support access started",
				fmt.Sprintf("A Happy People support engineer has read-only access for %d minutes. Reason: %s", req.Minutes, req.Reason), "/admin/settings"); e != nil {
				return e
			}
		}
		if e := record(c, db, pevent{Action: "platform.impersonate", ObjectType: "tenant", ObjectID: id.String(), TenantID: id, Meta: map[string]any{"reason": req.Reason, "minutes": req.Minutes, "as_user": email, "session_id": sid.String()}}); e != nil {
			return e
		}
		out = map[string]any{"access_token": token, "expires_at": exp, "tenant": map[string]any{"id": id, "slug": t.Slug}, "as_user": map[string]any{"id": uid, "email": email}, "session_id": sid, "read_only": true}
		_ = s
		return nil
	})
	if denyEv != nil {
		recordStandalone(ctx, *denyEv)
		return core.Fail(ctx, core.ErrForbidden("This tenant has not enabled support access"))
	}
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Raw(ctx, 200, map[string]any{"data": out})
}
