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
	if _, err := db.ExecContext(ctx, `UPDATE sessions SET revoked_at = now(), revoke_reason = $3 WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL`, tenantID, userID, reason); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE users SET status = 'disabled' WHERE tenant_id = $1 AND id = $2`, tenantID, userID)
	return err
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
