package core

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

// ---------- permissions & roles ----------

// ListPermissions handles GET /admin/permissions.
func ListPermissions(ctx contractshttp.Context) contractshttp.Response {
	out := []map[string]any{}
	for _, p := range PermissionCatalogue() {
		out = append(out, map[string]any{"key": p.Key, "module": p.Module, "description": p.Description, "admin": p.Admin, "sensitive": p.Sensitive})
	}
	return OK(ctx, out)
}

type roleOut struct {
	ID          uuid.UUID `json:"id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	System      bool      `json:"system"`
	Permissions []string  `json:"permissions"`
	UserCount   int       `json:"user_count"`
}

func loadRoles(ctx context.Context, db DBTX, tenant uuid.UUID, onlyID *uuid.UUID) ([]roleOut, error) {
	q := `SELECT r.id, r.key, r.name, r.description, r.system,
		coalesce((SELECT json_agg(rp.perm ORDER BY rp.perm) FROM role_permissions rp WHERE rp.tenant_id=r.tenant_id AND rp.role_id=r.id), '[]'::json)::text,
		(SELECT count(DISTINCT ur.user_id) FROM user_roles ur WHERE ur.tenant_id=r.tenant_id AND ur.role_id=r.id)
		FROM roles r WHERE r.tenant_id=$1`
	args := []any{tenant}
	if onlyID != nil {
		q += ` AND r.id=$2`
		args = append(args, *onlyID)
	}
	q += ` ORDER BY r.system DESC, r.name`
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []roleOut{}
	for rows.Next() {
		var r roleOut
		var perms string
		if err := rows.Scan(&r.ID, &r.Key, &r.Name, &r.Description, &r.System, &perms, &r.UserCount); err != nil {
			return nil, err
		}
		r.Permissions = parseJSONStrings([]byte(perms))
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListRoles handles GET /admin/roles.
func ListRoles(ctx contractshttp.Context) contractshttp.Response {
	out, err := loadRoles(ctx, DBFor(ctx), PrincipalFrom(ctx).TenantID, nil)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	return OK(ctx, out)
}

type roleReq struct {
	Key         string   `json:"key" validate:"required,max=41"`
	Name        string   `json:"name" validate:"required,notblank,max=80"`
	Description string   `json:"description" validate:"max=300"`
	Permissions []string `json:"permissions" validate:"required,max=100,dive,max=64"`
}

type rolePatchReq struct {
	Name        *string   `json:"name" validate:"omitempty,notblank,max=80"`
	Description *string   `json:"description" validate:"omitempty,max=300"`
	Permissions *[]string `json:"permissions" validate:"omitempty,max=100,dive,max=64"`
}

// checkGrantable ensures the actor holds every permission they are handing out (no privilege escalation).
func checkGrantable(p *Principal, perms []string) error {
	bad := map[string]string{}
	for _, perm := range perms {
		if !IsValidPermission(perm) {
			bad["permissions"] = "contains an unknown permission: " + perm
			break
		}
		if !p.Has(perm) {
			bad["permissions"] = "you cannot grant a permission you do not hold: " + perm
			break
		}
	}
	if len(bad) > 0 {
		return ErrValidation(bad)
	}
	return nil
}

// checkTargetManageable stops a settings-only admin from acting on a user who holds permissions the actor
// lacks (the tenant owner, finance and payroll approvers): same rule as checkGrantable, applied to the target.
func checkTargetManageable(ctx context.Context, db DBTX, p *Principal, target uuid.UUID) error {
	if target == p.UserID {
		return nil
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT rp.perm FROM user_roles ur JOIN role_permissions rp ON rp.tenant_id=ur.tenant_id AND rp.role_id=ur.role_id
		WHERE ur.tenant_id=$1 AND ur.user_id=$2`, p.TenantID, target)
	if err != nil {
		return ErrInternal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var perm string
		if err := rows.Scan(&perm); err != nil {
			return ErrInternal(err)
		}
		if !p.Has(perm) {
			return ErrForbidden("You cannot manage a user who holds permissions you do not hold")
		}
	}
	if err := rows.Err(); err != nil {
		return ErrInternal(err)
	}
	return nil
}

// CreateRole handles POST /admin/roles.
func CreateRole(ctx contractshttp.Context) contractshttp.Response {
	var req roleReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	p := PrincipalFrom(ctx)
	req.Key = strings.ToLower(req.Key)
	if !roleKeyRe.MatchString(req.Key) {
		return Fail(ctx, ErrValidation(map[string]string{"key": "must be lowercase letters, digits and underscores, starting with a letter"}))
	}
	for _, sr := range systemRoles() {
		if sr.Key == req.Key {
			return Fail(ctx, ErrConflict("This key is reserved for a system role"))
		}
	}
	if err := checkGrantable(p, req.Permissions); err != nil {
		return Fail(ctx, err)
	}
	db := DBFor(ctx)
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO roles (tenant_id, key, name, description, system) VALUES ($1,$2,$3,$4,false) RETURNING id`, p.TenantID, req.Key, req.Name, req.Description).Scan(&id)
	if IsUniqueViolation(err) {
		return Fail(ctx, ErrConflict("A role with this key already exists"))
	}
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	for _, perm := range dedupe(req.Permissions) {
		if _, err := db.ExecContext(ctx, `INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1,$2,$3)`, p.TenantID, id, perm); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.role.create", ObjectType: "role", ObjectID: id.String(), Sensitive: true, After: map[string]any{"key": req.Key, "name": req.Name, "permissions": req.Permissions}})
	out, err := loadRoles(ctx, db, p.TenantID, &id)
	if err != nil || len(out) == 0 {
		return Fail(ctx, ErrInternal(fmt.Errorf("reload role: %v", err)))
	}
	return Created(ctx, out[0])
}

// UpdateRole handles PATCH /admin/roles/{id}. System roles are read-only.
func UpdateRole(ctx contractshttp.Context) contractshttp.Response {
	var req rolePatchReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("Role"))
	}
	db := DBFor(ctx)
	cur, err := loadRoles(ctx, db, p.TenantID, &id)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if len(cur) == 0 {
		return Fail(ctx, ErrNotFound("Role"))
	}
	if cur[0].System {
		return Fail(ctx, ErrConflict("System roles cannot be modified; create a custom role instead"))
	}
	if req.Permissions != nil {
		if err := checkGrantable(p, *req.Permissions); err != nil {
			return Fail(ctx, err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE roles SET name=coalesce($3,name), description=coalesce($4,description), updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id, req.Name, req.Description); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if req.Permissions != nil {
		if _, err := db.ExecContext(ctx, `DELETE FROM role_permissions WHERE tenant_id=$1 AND role_id=$2`, p.TenantID, id); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		for _, perm := range dedupe(*req.Permissions) {
			if _, err := db.ExecContext(ctx, `INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1,$2,$3)`, p.TenantID, id, perm); err != nil {
				return Fail(ctx, ErrInternal(err))
			}
		}
		// permissions changed for everyone holding the role
		rows, err := db.QueryContext(ctx, `SELECT DISTINCT user_id FROM user_roles WHERE tenant_id=$1 AND role_id=$2`, p.TenantID, id)
		if err == nil {
			for rows.Next() {
				var u uuid.UUID
				if rows.Scan(&u) == nil {
					InvalidateUser(u)
				}
			}
			rows.Close()
		}
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.role.update", ObjectType: "role", ObjectID: id.String(), Sensitive: true, Before: cur[0], After: req})
	out, err := loadRoles(ctx, db, p.TenantID, &id)
	if err != nil || len(out) == 0 {
		return Fail(ctx, ErrInternal(fmt.Errorf("reload role: %v", err)))
	}
	return OK(ctx, out[0])
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---------- users ----------

type userOut struct {
	ID            uuid.UUID  `json:"id"`
	Email         string     `json:"email"`
	Name          string     `json:"name"`
	Status        string     `json:"status"`
	EntityID      *uuid.UUID `json:"entity_id"`
	ManagerUserID *uuid.UUID `json:"manager_user_id"`
	Roles         []string   `json:"roles"`
	MFAEnabled    bool       `json:"mfa_enabled"`
	Locked        bool       `json:"locked"`
	LastLoginAt   *time.Time `json:"last_login_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

const userSelect = `SELECT u.id, u.email, u.name, u.status, u.entity_id, u.manager_user_id, u.mfa_enabled,
	(u.admin_locked OR (u.locked_until IS NOT NULL AND u.locked_until > now())), u.last_login_at, u.created_at,
	coalesce((SELECT json_agg(DISTINCT r.key) FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id WHERE ur.tenant_id=u.tenant_id AND ur.user_id=u.id), '[]'::json)::text
	FROM users u`

func scanUserOut(row interface{ Scan(...any) error }) (userOut, error) {
	var u userOut
	var ent, mgr uuid.NullUUID
	var last sql.NullTime
	var roles string
	if err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Status, &ent, &mgr, &u.MFAEnabled, &u.Locked, &last, &u.CreatedAt, &roles); err != nil {
		return u, err
	}
	if ent.Valid {
		u.EntityID = &ent.UUID
	}
	if mgr.Valid {
		u.ManagerUserID = &mgr.UUID
	}
	if last.Valid {
		u.LastLoginAt = &last.Time
	}
	u.Roles = parseJSONStrings([]byte(roles))
	if u.Roles == nil {
		u.Roles = []string{}
	}
	return u, nil
}

// ListUsers handles GET /admin/users?q=&status=&role=&page=&limit=.
func ListUsers(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	pq, err := ParsePage(ctx)
	if err != nil {
		return Fail(ctx, err)
	}
	page := pq.Page
	if page == 0 {
		page = 1
	}
	where, args := []string{"u.tenant_id = $1"}, []any{p.TenantID}
	if q := strings.TrimSpace(ctx.Request().Query("q")); q != "" {
		args = append(args, "%"+escapeLike(q)+"%")
		where = append(where, fmt.Sprintf("(u.name ILIKE $%[1]d ESCAPE '\\' OR u.email ILIKE $%[1]d ESCAPE '\\')", len(args)))
	}
	if s := ctx.Request().Query("status"); s != "" {
		if s != "active" && s != "invited" && s != "disabled" {
			return Fail(ctx, ErrValidation(map[string]string{"status": "is invalid"}))
		}
		args = append(args, s)
		where = append(where, fmt.Sprintf("u.status = $%d", len(args)))
	}
	if r := ctx.Request().Query("role"); r != "" {
		args = append(args, r)
		where = append(where, fmt.Sprintf("EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id WHERE ur.tenant_id=u.tenant_id AND ur.user_id=u.id AND r.key=$%d)", len(args)))
	}
	w := strings.Join(where, " AND ")
	var total int64
	if err := DBFor(ctx).QueryRowContext(ctx, "SELECT count(*) FROM users u WHERE "+w, args...).Scan(&total); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	args = append(args, pq.Limit, (page-1)*pq.Limit)
	rows, err := DBFor(ctx).QueryContext(ctx, fmt.Sprintf("%s WHERE %s ORDER BY lower(u.name), u.id LIMIT $%d OFFSET $%d", userSelect, w, len(args)-1, len(args)), args...)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	defer rows.Close()
	out := []userOut{}
	for rows.Next() {
		u, err := scanUserOut(rows)
		if err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	return PageReply(ctx, out, PageInfo{Total: Total(total), Page: page, Limit: pq.Limit})
}

type createUserReq struct {
	Email         string     `json:"email" validate:"required,email,max=254"`
	Name          string     `json:"name" validate:"required,notblank,max=120"`
	EntityID      *uuid.UUID `json:"entity_id"`
	ManagerUserID *uuid.UUID `json:"manager_user_id"`
	Roles         []string   `json:"roles" validate:"max=20,dive,max=41"`
}

type patchUserReq struct {
	Name          *string    `json:"name" validate:"omitempty,notblank,max=120"`
	EntityID      *uuid.UUID `json:"entity_id"`
	ManagerUserID *uuid.UUID `json:"manager_user_id"`
	Status        *string    `json:"status" validate:"omitempty,oneof=active disabled"`
}

// CreateUser handles POST /admin/users: creates an invited account and emails the invite.
func CreateUser(ctx contractshttp.Context) contractshttp.Response {
	var req createUserReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	p := PrincipalFrom(ctx)
	email := normEmail(req.Email)
	db := DBFor(ctx)
	roleIDs, err := resolveRoles(ctx, db, p, req.Roles)
	if err != nil {
		return Fail(ctx, err)
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO users (tenant_id, email, name, status, entity_id, manager_user_id) VALUES ($1,$2,$3,'invited',$4,$5) RETURNING id`,
		p.TenantID, email, req.Name, req.EntityID, req.ManagerUserID).Scan(&id)
	if IsUniqueViolation(err) {
		return Fail(ctx, ErrConflict("A user with this email already exists"))
	}
	if IsFKViolation(err) {
		return Fail(ctx, ErrValidation(map[string]string{"entity_id": "or manager_user_id refers to something that does not exist"}))
	}
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	for _, rid := range roleIDs {
		if _, err := db.ExecContext(ctx, `INSERT INTO user_roles (tenant_id, user_id, role_id, granted_by) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, p.TenantID, id, rid, p.UserID); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
	}
	ref := TenantRef{ID: p.TenantID, Slug: p.Tenant.Slug, Name: p.Tenant.Name, Status: p.Tenant.Status}
	if err := SendInvite(ctx, db, ref, id, email, req.Name); err != nil {
		LogFor(ctx).Error("invite email failed", "err", err.Error())
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.user.create", ObjectType: "user", ObjectID: id.String(), Sensitive: true, After: map[string]any{"email": email, "name": req.Name, "roles": req.Roles}})
	u, err := scanUserOut(db.QueryRowContext(ctx, userSelect+" WHERE u.tenant_id=$1 AND u.id=$2", p.TenantID, id))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	return Created(ctx, u)
}

// resolveRoles maps role keys to ids, always including employee, and checks no escalation.
func resolveRoles(ctx context.Context, db DBTX, p *Principal, keys []string) ([]uuid.UUID, error) {
	keys = dedupe(append([]string{RoleEmployee}, keys...))
	var ids []uuid.UUID
	for _, k := range keys {
		var id uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id=$1 AND key=$2`, p.TenantID, k).Scan(&id)
		if err == sql.ErrNoRows {
			return nil, ErrValidation(map[string]string{"roles": "unknown role: " + k})
		}
		if err != nil {
			return nil, ErrInternal(err)
		}
		rows, err := db.QueryContext(ctx, `SELECT perm FROM role_permissions WHERE tenant_id=$1 AND role_id=$2`, p.TenantID, id)
		if err != nil {
			return nil, ErrInternal(err)
		}
		var perms []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return nil, ErrInternal(err)
			}
			perms = append(perms, s)
		}
		rows.Close()
		if err := checkGrantable(p, perms); err != nil {
			return nil, ErrForbidden("You cannot assign the role " + k + " because it carries permissions you do not hold")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// PatchUser handles PATCH /admin/users/{id}.
func PatchUser(ctx contractshttp.Context) contractshttp.Response {
	var req patchUserReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("User"))
	}
	if id == p.UserID && req.Status != nil {
		return Fail(ctx, ErrConflict("You cannot change your own status"))
	}
	if req.ManagerUserID != nil && *req.ManagerUserID == id {
		return Fail(ctx, ErrValidation(map[string]string{"manager_user_id": "a person cannot manage themselves"}))
	}
	db := DBFor(ctx)
	before, err := scanUserOut(db.QueryRowContext(ctx, userSelect+" WHERE u.tenant_id=$1 AND u.id=$2 FOR UPDATE OF u", p.TenantID, id))
	if err == sql.ErrNoRows {
		return Fail(ctx, ErrNotFound("User"))
	}
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if req.Status != nil {
		if err := checkTargetManageable(ctx, db, p, id); err != nil {
			return Fail(ctx, err)
		}
	}
	if req.Status != nil && *req.Status == "disabled" && before.Status != "disabled" {
		if lastOwner, e := isLastOwner(ctx, db, p.TenantID, id); e != nil {
			return Fail(ctx, ErrInternal(e))
		} else if lastOwner {
			return Fail(ctx, ErrConflict("The last tenant owner cannot be disabled"))
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE users SET name=coalesce($3,name), entity_id=coalesce($4,entity_id), manager_user_id=coalesce($5,manager_user_id),
		status=coalesce($6,status), updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id, req.Name, req.EntityID, req.ManagerUserID, req.Status)
	if IsFKViolation(err) {
		return Fail(ctx, ErrValidation(map[string]string{"entity_id": "or manager_user_id refers to something that does not exist"}))
	}
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if req.Status != nil && *req.Status == "disabled" {
		if err := revokeUserSessions(ctx, db, p.TenantID, id, uuid.Nil, "user_disabled"); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
	}
	InvalidateUser(id)
	after, err := scanUserOut(db.QueryRowContext(ctx, userSelect+" WHERE u.tenant_id=$1 AND u.id=$2", p.TenantID, id))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.user.update", ObjectType: "user", ObjectID: id.String(), Sensitive: req.Status != nil, Before: before, After: after})
	return OK(ctx, after)
}

func isLastOwner(ctx context.Context, db DBTX, tenant, user uuid.UUID) (bool, error) {
	var isOwner bool
	var others int
	err := db.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id WHERE ur.tenant_id=$1 AND ur.user_id=$2 AND r.key='tenant_owner'),
		(SELECT count(DISTINCT ur.user_id) FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id JOIN users u ON u.tenant_id=ur.tenant_id AND u.id=ur.user_id
		   WHERE ur.tenant_id=$1 AND r.key='tenant_owner' AND u.id <> $2 AND u.status <> 'disabled')`, tenant, user).Scan(&isOwner, &others)
	return isOwner && others == 0, err
}

type setRolesReq struct {
	Roles []roleAssign `json:"roles" validate:"required,max=20,dive"`
}

type roleAssign struct {
	Role     string     `json:"role" validate:"required,max=41"`
	EntityID *uuid.UUID `json:"entity_id"`
}

// SetUserRoles handles POST /admin/users/{id}/roles: replaces the user's role set.
func SetUserRoles(ctx contractshttp.Context) contractshttp.Response {
	var req setRolesReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("User"))
	}
	if id == p.UserID {
		return Fail(ctx, ErrForbidden("You cannot change your own roles"))
	}
	db := DBFor(ctx)
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE tenant_id=$1 AND id=$2)`, p.TenantID, id).Scan(&exists); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if !exists {
		return Fail(ctx, ErrNotFound("User"))
	}
	if err := checkTargetManageable(ctx, db, p, id); err != nil {
		return Fail(ctx, err)
	}
	keys := make([]string, 0, len(req.Roles))
	for _, ra := range req.Roles {
		keys = append(keys, ra.Role)
	}
	if _, err := resolveRoles(ctx, db, p, keys); err != nil {
		return Fail(ctx, err)
	}
	keep := false
	for _, ra := range req.Roles {
		if ra.Role == RoleTenantOwner {
			keep = true
		}
	}
	if !keep {
		if last, err := isLastOwner(ctx, db, p.TenantID, id); err != nil {
			return Fail(ctx, ErrInternal(err))
		} else if last {
			return Fail(ctx, ErrConflict("The last tenant owner cannot lose the owner role"))
		}
	}
	prev, _ := scanUserOut(db.QueryRowContext(ctx, userSelect+" WHERE u.tenant_id=$1 AND u.id=$2", p.TenantID, id))
	if _, err := db.ExecContext(ctx, `DELETE FROM user_roles WHERE tenant_id=$1 AND user_id=$2`, p.TenantID, id); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	assigns := append([]roleAssign{{Role: RoleEmployee}}, req.Roles...)
	for _, ra := range assigns {
		if _, err := db.ExecContext(ctx, `INSERT INTO user_roles (tenant_id, user_id, role_id, entity_id, granted_by)
			SELECT $1,$2,r.id,$4,$5 FROM roles r WHERE r.tenant_id=$1 AND r.key=$3 ON CONFLICT DO NOTHING`, p.TenantID, id, ra.Role, ra.EntityID, p.UserID); err != nil {
			if IsFKViolation(err) {
				return Fail(ctx, ErrValidation(map[string]string{"roles": "entity_id does not exist"}))
			}
			return Fail(ctx, ErrInternal(err))
		}
	}
	InvalidateUser(id)
	u, err := scanUserOut(db.QueryRowContext(ctx, userSelect+" WHERE u.tenant_id=$1 AND u.id=$2", p.TenantID, id))
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.user.roles", ObjectType: "user", ObjectID: id.String(), Sensitive: true, Before: map[string]any{"roles": prev.Roles}, After: map[string]any{"roles": u.Roles, "assignments": req.Roles}})
	return OK(ctx, u)
}

// UserAction returns handlers for reset-mfa, lock, unlock and resend-invite.
func UserAction(action string) contractshttp.HandlerFunc {
	return func(ctx contractshttp.Context) contractshttp.Response {
		p := PrincipalFrom(ctx)
		id, err := uuid.Parse(ctx.Request().Route("id"))
		if err != nil {
			return Fail(ctx, ErrNotFound("User"))
		}
		if id == p.UserID && (action == "lock" || action == "reset-mfa") {
			return Fail(ctx, ErrConflict("You cannot do this to your own account"))
		}
		db := DBFor(ctx)
		var email, name, status string
		if err := db.QueryRowContext(ctx, `SELECT email, name, status FROM users WHERE tenant_id=$1 AND id=$2`, p.TenantID, id).Scan(&email, &name, &status); err != nil {
			if err == sql.ErrNoRows {
				return Fail(ctx, ErrNotFound("User"))
			}
			return Fail(ctx, ErrInternal(err))
		}
		if action == "reset-mfa" || action == "lock" {
			if e := checkTargetManageable(ctx, db, p, id); e != nil {
				return Fail(ctx, e)
			}
		}
		switch action {
		case "reset-mfa":
			err = ResetUserMFA(ctx, db, p.TenantID, id)
		case "lock":
			if last, e := isLastOwner(ctx, db, p.TenantID, id); e != nil {
				err = e
			} else if last {
				return Fail(ctx, ErrConflict("The last tenant owner cannot be locked"))
			} else if _, err = db.ExecContext(ctx, `UPDATE users SET admin_locked=true, updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err == nil {
				err = revokeUserSessions(ctx, db, p.TenantID, id, uuid.Nil, "admin_locked")
			}
		case "unlock":
			_, err = db.ExecContext(ctx, `UPDATE users SET admin_locked=false, failed_attempts=0, locked_until=NULL, updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id)
		case "resend-invite":
			if status != "invited" {
				return Fail(ctx, ErrConflict("This user has already accepted the invitation"))
			}
			err = SendInvite(ctx, db, TenantRef{ID: p.TenantID, Slug: p.Tenant.Slug, Name: p.Tenant.Name, Status: p.Tenant.Status}, id, email, name)
		}
		if err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		InvalidateUser(id)
		_ = Audit.Record(ctx, AuditEvent{Action: "admin.user." + strings.ReplaceAll(action, "-", "_"), ObjectType: "user", ObjectID: id.String(), Sensitive: true})
		return NoContent(ctx)
	}
}

// AuditList handles GET /admin/audit.
func AuditList(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	pq, err := ParsePage(ctx)
	if err != nil {
		return Fail(ctx, err)
	}
	var f AuditFilter
	q := ctx.Request()
	f.Action, f.Object, f.Result = q.Query("action"), q.Query("object"), q.Query("result")
	if f.Result != "" && f.Result != "success" && f.Result != "failure" && f.Result != "denied" {
		return Fail(ctx, ErrValidation(map[string]string{"result": "is invalid"}))
	}
	for name, dst := range map[string]**uuid.UUID{"actor": &f.Actor, "entity": &f.Entity} {
		if s := q.Query(name); s != "" {
			id, e := uuid.Parse(s)
			if e != nil {
				return Fail(ctx, ErrValidation(map[string]string{name: "must be a UUID"}))
			}
			*dst = &id
		}
	}
	for name, dst := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if s := q.Query(name); s != "" {
			t, e := time.Parse(time.RFC3339, s)
			if e != nil {
				return Fail(ctx, ErrValidation(map[string]string{name: "must be RFC3339"}))
			}
			*dst = &t
		}
	}
	if s := q.Query("sensitive"); s != "" {
		b := s == "true"
		f.Sensitive = &b
	}
	var cursor int64
	if len(pq.Cursor) == 1 {
		fmt.Sscan(pq.Cursor[0], &cursor)
	}
	// Reading the audit log is itself audited.
	rows, next, err := Audit.Query(ctx, DBFor(ctx), p.TenantID, f, cursor, pq.Limit)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	info := PageInfo{Limit: pq.Limit}
	if next > 0 {
		info.NextCursor = EncodeCursor(fmt.Sprint(next))
	}
	return PageReply(ctx, rows, info)
}

// AuditVerify handles GET /admin/audit/verify.
func AuditVerify(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	if err := CheckRate(ctx, "audit-verify:"+p.TenantID.String(), 6, time.Minute); err != nil {
		return Fail(ctx, err)
	}
	res, err := Audit.Verify(ctx, DBFor(ctx), p.TenantID)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	return OK(ctx, res)
}
