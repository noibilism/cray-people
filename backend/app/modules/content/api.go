package content

import (
	"context"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// PendingAcknowledgements counts the published policies an employee still has to acknowledge. Other
// modules (dashboards, onboarding checklists) may call it; it reads only this module's tables plus the
// employee's entity and department.
func PendingAcknowledgements(ctx context.Context, db core.DBTX, tenant, employeeID uuid.UUID) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM policies p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=$2
		LEFT JOIN policy_acknowledgements k ON k.tenant_id=p.tenant_id AND k.policy_id=p.id AND k.version=p.current_version AND k.employee_id=e.id
		WHERE p.tenant_id=$1 AND p.status='published' AND p.requires_acknowledgement AND k.id IS NULL AND `+audCond, tenant, employeeID).Scan(&n)
	return n, err
}
