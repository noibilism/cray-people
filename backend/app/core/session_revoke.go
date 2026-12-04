package core

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

// RevokeUserSessions ends every active session of the user linked to employeeID and blocks
// further sign-in (users.status = disabled). It is idempotent. It acts as the system (no acting user), which is only
// right for jobs and for callers that already authorised the action; request handlers use RevokeUserAccess.
func RevokeUserSessions(ctx context.Context, db DBTX, tenantID, employeeID uuid.UUID, reason string) error {
	return RevokeUserAccess(ctx, db, tenantID, employeeID, nil, reason)
}

// RevokeUserAccess is RevokeUserSessions on behalf of an acting user. SEC2-004: a tenant owner can only be cut off
// by another tenant owner (or by the system, once an owner already started the offboarding), so an HR or offboarding
// permission is never a way to lock out the owner. The last active owner can never be disabled.
func RevokeUserAccess(ctx context.Context, db DBTX, tenantID, employeeID uuid.UUID, actor *uuid.UUID, reason string) error {
	var userID uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM users WHERE tenant_id = $1 AND employee_id = $2`, tenantID, employeeID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // no login for this employee
	}
	if err != nil {
		return err // SEC2-005: a failed lookup must not look like "nothing to revoke"
	}
	if actor != nil && *actor != uuid.Nil {
		owner, e := holdsRole(ctx, db, tenantID, userID, RoleTenantOwner)
		if e != nil {
			return e
		}
		if owner {
			if actorOwner, e := holdsRole(ctx, db, tenantID, *actor, RoleTenantOwner); e != nil {
				return e
			} else if !actorOwner {
				return ErrForbidden("Only a tenant owner can end access for a tenant owner")
			}
		}
	}
	if last, e := isLastOwner(ctx, db, tenantID, userID); e != nil {
		return e
	} else if last {
		return ErrConflict("The last tenant owner cannot be disabled; assign another owner first")
	}
	if _, err := db.ExecContext(ctx, `UPDATE sessions SET revoked_at = now(), revoke_reason = $3 WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL`, tenantID, userID, reason); err != nil {
		return err
	}
	// pending invite and reset links die with the access
	if _, err := db.ExecContext(ctx, `UPDATE auth_tokens SET used_at = now() WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL`, tenantID, userID); err != nil {
		return err
	}
	if _, err = db.ExecContext(ctx, `UPDATE users SET status = 'disabled', updated_at = now() WHERE tenant_id = $1 AND id = $2`, tenantID, userID); err != nil {
		return err
	}
	InvalidateUser(userID)
	_ = Audit.Record(ctx, AuditEvent{TenantID: tenantID, Action: "core.user.access_revoked", ObjectType: "user", ObjectID: userID.String(), Sensitive: true,
		Meta: map[string]any{"employee_id": employeeID.String(), "reason": reason}})
	return nil
}

func holdsRole(ctx context.Context, db DBTX, tenant, user uuid.UUID, key string) (bool, error) {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.tenant_id=ur.tenant_id AND r.id=ur.role_id
		WHERE ur.tenant_id=$1 AND ur.user_id=$2 AND r.key=$3)`, tenant, user, key).Scan(&ok)
	return ok, err
}

// employmentEnded is the SQL predicate (over users u) for "the linked employee has left": status terminated, or the
// notice period has run out. It is the authority at sign-in, refresh and on every uncached request, so a login stops
// working on the last day even when no job or admin read has run the status transition yet (SEC2-001).
const employmentEndedSQL = `EXISTS (SELECT 1 FROM employees emp WHERE emp.tenant_id = u.tenant_id AND emp.id = u.employee_id
	AND (emp.status = 'terminated' OR (emp.status = 'notice' AND emp.end_date IS NOT NULL AND emp.end_date <= (now() AT TIME ZONE 'UTC')::date)))`

func init() {
	Subscribe("offboarding.access_revoked", func(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent) error {
		s, _ := e.Payload["employee_id"].(string)
		id, err := uuid.Parse(s)
		if err != nil {
			return nil
		}
		return RevokeUserAccess(ctx, db, tenantID, id, e.ActorID, "offboarding")
	})
	// SEC2-001: ending employment ends the login, without waiting for someone to press "revoke access". A future last
	// day leaves the login alone until that day (the principal check above enforces it without a job).
	Subscribe("employee.terminated", func(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent) error {
		s, _ := e.Payload["employee_id"].(string)
		id, err := uuid.Parse(s)
		if err != nil {
			return nil
		}
		if d, _ := e.Payload["last_day"].(string); d > time.Now().UTC().Format("2006-01-02") { // ISO dates compare as text
			return nil
		}
		return RevokeUserAccess(ctx, db, tenantID, id, e.ActorID, "employment_ended")
	})
}
