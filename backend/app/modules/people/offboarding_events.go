package people

import (
	"context"

	"github.com/google/uuid"

	"crayhr/app/core"
)

func init() {
	// Lifecycle owns the offboarding case; people owns employees.status. When a case starts,
	// the employee moves to notice with the planned last day.
	core.Subscribe("offboarding.started", func(ctx context.Context, db core.DBTX, tenantID uuid.UUID, e core.DomainEvent) error {
		id, err := uuid.Parse(str(e.Payload["employee_id"]))
		if err != nil {
			return nil
		}
		lastDay := str(e.Payload["last_day"])
		var ld any
		if lastDay != "" {
			ld = lastDay
		}
		_, err = db.ExecContext(ctx, `UPDATE employees SET status = 'notice', end_date = COALESCE($3::date, end_date), updated_at = now()
			WHERE tenant_id = $1 AND id = $2 AND status IN ('active','on_leave','onboarding')`, tenantID, id, ld)
		return err
	})
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
