package assets

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/content/notify"
)

var subscribeOnce sync.Once

// subscribe wires the events this module consumes. It is safe to call many times.
func subscribe() {
	subscribeOnce.Do(func() {
		core.Subscribe("employee.terminated", onEmployeeTerminated)
	})
}

func payloadString(p map[string]any, k string) string {
	if v, ok := p[k]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprint(v)
	}
	return ""
}

func parseDay(s string) *time.Time {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return &t
		}
	}
	return nil
}

// onEmployeeTerminated opens (or refreshes) an asset recovery case for a leaver who still holds devices
// and tells the people who manage devices. It runs in the emitter's transaction: idempotent, no network.
func onEmployeeTerminated(ctx context.Context, db core.DBTX, tenant uuid.UUID, e core.DomainEvent) error {
	emp, err := uuid.Parse(payloadString(e.Payload, "employee_id"))
	if err != nil {
		return nil // malformed payload: nothing we can do, never block the emitter
	}
	var name string
	var entity uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT first_name || ' ' || last_name, entity_id FROM employees WHERE tenant_id=$1 AND id=$2`, tenant, emp).Scan(&name, &entity); err != nil {
		return nil // unknown employee in this tenant
	}
	var held int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM assets WHERE tenant_id=$1 AND assigned_employee_id=$2`, tenant, emp).Scan(&held); err != nil {
		return err
	}
	if held == 0 {
		return nil
	}
	reason := payloadString(e.Payload, "reason")
	if len(reason) > 500 {
		reason = reason[:500]
	}
	last := parseDay(payloadString(e.Payload, "last_day"))
	if _, err := db.ExecContext(ctx, `INSERT INTO asset_recovery_cases (tenant_id, employee_id, last_day, reason) VALUES ($1,$2,$3,$4)
		ON CONFLICT (tenant_id, employee_id) DO UPDATE SET last_day=EXCLUDED.last_day, reason=EXCLUDED.reason, status='open', closed_at=NULL, opened_at=now()`,
		tenant, emp, last, reason); err != nil {
		return err
	}
	_, err = notify.ToPermission(ctx, db, tenant, "assets:manage", &entity, notify.Message{
		Kind: "asset.recovery", Title: "Devices to recover from " + name,
		Body: fmt.Sprintf("%s is leaving and still holds %d device(s).", name, held), Link: "/admin/assets"})
	return err
}
