package core

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Hire-to-login: a person hired through people (or recruitment) gets an INVITED user linked to the employee
// (users.employee_id). The user has no password until the invite is accepted through POST /auth/password/reset,
// which also moves the user to active. Mail is out of scope: admins read the link from the invite endpoint.
// people emits employee.hired, core subscribes here, so modules never import each other.

// EmployeeIdentity is what core needs to know about an employee. It is supplied by the people module.
type EmployeeIdentity struct {
	ID       uuid.UUID
	EntityID *uuid.UUID
	Email    string
	Name     string
}

// LoginAccess is the sign-in state of an employee as shown in the profile Access block.
type LoginAccess struct {
	Status          string     `json:"status"` // none | invited | active | disabled
	UserID          *uuid.UUID `json:"user_id"`
	Email           string     `json:"email,omitempty"`
	Locked          bool       `json:"locked"`
	MFAEnabled      bool       `json:"mfa_enabled"`
	LastLoginAt     *time.Time `json:"last_login_at"`
	InviteExpiresAt *time.Time `json:"invite_expires_at"`
	InviteExpired   bool       `json:"invite_expired"`
}

// InviteLink is returned to admins when an invite is generated. When a real mail provider is configured the link is
// emailed to the person and is NOT returned (SEC2-003: whoever reads the link can accept it and become that person);
// with the development log mailer, or INVITE_RETURN_LINK=true, the admin gets the link to hand over. Shown once.
type InviteLink struct {
	UserID    uuid.UUID `json:"user_id"`
	Link      string    `json:"invite_link,omitempty"`
	SentTo    string    `json:"sent_to,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	Created   bool      `json:"created"`
}

// EmployeeLoginAccess reports the login state of one employee.
func EmployeeLoginAccess(ctx context.Context, db DBTX, tenant, employee uuid.UUID) (LoginAccess, error) {
	a := LoginAccess{Status: "none"}
	var uid uuid.UUID
	var locked bool
	var last sql.NullTime
	err := db.QueryRowContext(ctx, `SELECT id, email, status, (admin_locked OR (locked_until IS NOT NULL AND locked_until > now())), mfa_enabled, last_login_at
		FROM users WHERE tenant_id=$1 AND employee_id=$2`, tenant, employee).Scan(&uid, &a.Email, &a.Status, &locked, &a.MFAEnabled, &last)
	if err == sql.ErrNoRows {
		return LoginAccess{Status: "none"}, nil
	}
	if err != nil {
		return a, err
	}
	a.UserID, a.Locked = &uid, locked
	if last.Valid {
		a.LastLoginAt = &last.Time
	}
	if a.Status == "invited" {
		var exp time.Time
		err := db.QueryRowContext(ctx, `SELECT expires_at FROM auth_tokens WHERE tenant_id=$1 AND user_id=$2 AND purpose='invite' AND used_at IS NULL ORDER BY created_at DESC LIMIT 1`, tenant, uid).Scan(&exp)
		if err == nil {
			a.InviteExpiresAt = &exp
			a.InviteExpired = time.Now().After(exp)
		} else if err != sql.ErrNoRows {
			return a, err
		}
	}
	return a, nil
}

// ProvisionEmployeeLogin makes sure the employee has exactly one user. It is idempotent and never duplicates a
// user for the same work email: an existing user with that email is linked when it is not linked yet, unless it
// holds the tenant owner role (SEC-002: offboarding must never be able to disable an owner through a link).
// The new user is invited, has the employee role, no password and no token.
func ProvisionEmployeeLogin(ctx context.Context, db DBTX, tenant uuid.UUID, actor *uuid.UUID, emp EmployeeIdentity, source string) (userID uuid.UUID, created bool, err error) {
	email := normEmail(emp.Email)
	if email == "" {
		return uuid.Nil, false, nil
	}
	// already linked
	err = db.QueryRowContext(ctx, `SELECT id FROM users WHERE tenant_id=$1 AND employee_id=$2`, tenant, emp.ID).Scan(&userID)
	if err == nil {
		return userID, false, nil
	}
	if err != sql.ErrNoRows {
		return uuid.Nil, false, err
	}
	var linked uuid.NullUUID
	var status string
	err = db.QueryRowContext(ctx, `SELECT id, employee_id, status FROM users WHERE tenant_id=$1 AND lower(email)=$2 FOR UPDATE`, tenant, email).Scan(&userID, &linked, &status)
	switch {
	case err == nil:
		if linked.Valid {
			return userID, false, nil // belongs to another employee record: leave it alone
		}
		var owner bool
		if e := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id WHERE ur.tenant_id=$1 AND ur.user_id=$2 AND r.key=$3)`, tenant, userID, RoleTenantOwner).Scan(&owner); e != nil {
			return uuid.Nil, false, e
		}
		if owner {
			return userID, false, nil
		}
		// SEC2-004: linking makes the login subject to offboarding (it gets disabled when the person leaves), so a person
		// who can only create employee records must not be able to attach, and later disable, the login of an admin who
		// holds permissions they lack. The system (no actor) never links an admin login by email alone.
		if ok, e := actorCoversUser(ctx, db, tenant, actor, userID); e != nil {
			return uuid.Nil, false, e
		} else if !ok {
			_ = Audit.Record(ctx, AuditEvent{TenantID: tenant, Action: "core.user.link_refused", Result: ResultDenied, ObjectType: "user", ObjectID: userID.String(), Sensitive: true,
				Meta: map[string]any{"employee_id": emp.ID.String(), "source": source, "reason": "target_holds_permissions_actor_lacks"}})
			return userID, false, nil
		}
		if _, e := db.ExecContext(ctx, `UPDATE users SET employee_id=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, userID, emp.ID); e != nil {
			return uuid.Nil, false, e
		}
		auditProvision(ctx, tenant, actor, userID, email, source, "linked")
		InvalidateUser(userID)
		return userID, false, nil
	case err != sql.ErrNoRows:
		return uuid.Nil, false, err
	}
	name := strings.TrimSpace(emp.Name)
	if name == "" {
		name = email
	}
	if err = db.QueryRowContext(ctx, `INSERT INTO users (tenant_id, email, name, status, entity_id, employee_id) VALUES ($1,$2,$3,'invited',$4,$5)
		ON CONFLICT DO NOTHING RETURNING id`, tenant, email, name, emp.EntityID, emp.ID).Scan(&userID); err != nil {
		if err == sql.ErrNoRows { // lost a race with another creator of the same email
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO user_roles (tenant_id, user_id, role_id, granted_by)
		SELECT $1,$2,r.id,$4 FROM roles r WHERE r.tenant_id=$1 AND r.key=$3 ON CONFLICT DO NOTHING`, tenant, userID, RoleEmployee, actor); err != nil {
		return uuid.Nil, false, err
	}
	auditProvision(ctx, tenant, actor, userID, email, source, "created")
	return userID, true, nil
}

func auditProvision(ctx context.Context, tenant uuid.UUID, actor *uuid.UUID, userID uuid.UUID, email, source, how string) {
	ev := AuditEvent{TenantID: tenant, Action: "core.user.provision", ObjectType: "user", ObjectID: userID.String(), Sensitive: true,
		After: map[string]any{"email": email, "status": "invited", "how": how}, Meta: map[string]any{"source": source}}
	if actor != nil {
		ev.ActorType, ev.ActorID = ActorUser, *actor
	} else {
		ev.ActorType = ActorSystem
	}
	_ = Audit.Record(ctx, ev)
}

// IssueEmployeeInvite creates (or rotates) the single-use invite link for the employee's login. The previous link
// stops working. It fails when the user already accepted, or is disabled (an offboarded person cannot be re-invited
// through this call; re-enable them deliberately in settings first).
func IssueEmployeeInvite(ctx context.Context, db DBTX, p *Principal, emp EmployeeIdentity) (*InviteLink, error) {
	uid, created, err := ProvisionEmployeeLogin(ctx, db, p.TenantID, &p.UserID, emp, "invite")
	if err != nil {
		return nil, ErrInternal(err)
	}
	if uid == uuid.Nil {
		return nil, ErrConflict("This person has no valid work email, so no login can be created")
	}
	var linked uuid.NullUUID
	var status, loginEmail string
	if err := db.QueryRowContext(ctx, `SELECT employee_id, status, email FROM users WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.TenantID, uid).Scan(&linked, &status, &loginEmail); err != nil {
		return nil, ErrInternal(err)
	}
	if !linked.Valid || linked.UUID != emp.ID {
		return nil, ErrConflict("The login for this work email is not linked to this person")
	}
	if err := checkTargetManageable(ctx, db, p, uid); err != nil {
		return nil, err
	}
	switch status {
	case "active":
		return nil, ErrConflict("This person already accepted the invitation")
	case "disabled":
		return nil, ErrConflict("This person's access is disabled, so they cannot be invited")
	}
	ref := TenantRef{ID: p.TenantID, Slug: p.Tenant.Slug, Name: p.Tenant.Name, Status: p.Tenant.Status}
	_, link, exp, err := issueAuthToken(ctx, db, ref, uid, "invite")
	if err != nil {
		return nil, ErrInternal(err)
	}
	out := &InviteLink{UserID: uid, ExpiresAt: exp, Created: created}
	delivered := "link_returned"
	if _, dev := Mail().(*LogMailer); !dev {
		if err := sendInviteMail(ctx, ref, loginEmail, emp.Name, link, exp); err != nil {
			LogFor(ctx).Error("invite email failed", "err", err.Error())
			return nil, ErrConflict("The invitation email could not be sent. Check the mail settings and try again.")
		}
		out.SentTo, delivered = loginEmail, "emailed"
	}
	if delivered == "link_returned" || EnvBool("INVITE_RETURN_LINK", false) {
		out.Link = link
	}
	_ = Audit.Record(ctx, AuditEvent{Action: "core.user.invite", ObjectType: "user", ObjectID: uid.String(), Sensitive: true,
		After: map[string]any{"employee_id": emp.ID.String(), "expires_at": exp.UTC().Format(time.RFC3339), "delivery": delivered}})
	return out, nil
}

func init() {
	Subscribe("employee.hired", func(ctx context.Context, db DBTX, tenant uuid.UUID, e DomainEvent) error {
		s, _ := e.Payload["employee_id"].(string)
		eid, err := uuid.Parse(s)
		if err != nil {
			return nil
		}
		email, _ := e.Payload["work_email"].(string)
		name, _ := e.Payload["full_name"].(string)
		_, _, err = ProvisionEmployeeLogin(ctx, db, tenant, e.ActorID, EmployeeIdentity{ID: eid, EntityID: e.EntityID, Email: email, Name: name}, "employee.hired")
		return err
	})
}

// actorCoversUser is true when the actor holds every permission the target user holds (the rule checkTargetManageable
// applies to a request principal), read from the database so it also works inside event handlers. With no actor the
// target must hold no admin permission at all.
func actorCoversUser(ctx context.Context, db DBTX, tenant uuid.UUID, actor *uuid.UUID, target uuid.UUID) (bool, error) {
	if actor == nil || *actor == uuid.Nil {
		admin, err := userIsAdmin(ctx, db, tenant, target)
		return !admin, err
	}
	if *actor == target {
		return true, nil
	}
	var missing bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.tenant_id=ur.tenant_id AND rp.role_id=ur.role_id
		WHERE ur.tenant_id=$1 AND ur.user_id=$2
		  AND rp.perm NOT IN (SELECT rp2.perm FROM user_roles ur2 JOIN role_permissions rp2 ON rp2.tenant_id=ur2.tenant_id AND rp2.role_id=ur2.role_id
		                      WHERE ur2.tenant_id=$1 AND ur2.user_id=$3))`, tenant, target, *actor).Scan(&missing)
	return !missing, err
}
