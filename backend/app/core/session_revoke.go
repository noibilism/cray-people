package core

import (
	"context"

	"github.com/google/uuid"
)

// RevokeUserSessions ends every active session of the user linked to employeeID and blocks
// further sign-in (users.status = disabled). It is idempotent.
func RevokeUserSessions(ctx context.Context, db DBTX, tenantID, employeeID uuid.UUID, reason string) error {
	var userID uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM users WHERE tenant_id = $1 AND employee_id = $2`, tenantID, employeeID).Scan(&userID)
	if err != nil {
		return nil // no login for this employee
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

func init() {
	Subscribe("offboarding.access_revoked", func(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent) error {
		s, _ := e.Payload["employee_id"].(string)
		id, err := uuid.Parse(s)
		if err != nil {
			return nil
		}
		return RevokeUserSessions(ctx, db, tenantID, id, "offboarding")
	})
}
