package lifecycle

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"crayhr/app/core"
)

var subscribeOnce sync.Once

// subscribe wires the events this module consumes. Handlers run in the emitter's transaction: they only write
// lifecycle tables and emit follow up events. A malformed payload is ignored, never an error, so it cannot block HR work.
//
//	employee.hired          employee_id, start_date   -> onboarding case + provisioning.requested(joiner)
//	employee.terminated     employee_id, last_day     -> offboarding case (when none is open), cancels open onboarding
//	asset.assigned|returned asset_id, employee_id[, name, tag] -> device holdings, asset tasks
//	provisioning.action.done employee_id              -> provisioning tasks, access status
func subscribe() {
	subscribeOnce.Do(func() {
		core.Subscribe("employee.hired", onHired)
		core.Subscribe("employee.terminated", onTerminated)
		core.Subscribe("asset.assigned", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
			return onAsset(ctx, db, tid, e, "assigned")
		})
		core.Subscribe("asset.returned", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
			return onAsset(ctx, db, tid, e, "returned")
		})
		core.Subscribe("provisioning.action.done", onProvisioned)
	})
}

func empFrom(e core.DomainEvent) (uuid.UUID, bool) {
	id, err := uuid.Parse(payloadString(e.Payload, "employee_id"))
	return id, err == nil
}

// knownEmployee reports whether the employee exists in the tenant. Handlers check first: a foreign key violation would
// poison the emitter's transaction, and an event about a person this tenant does not have is simply ignored.
func knownEmployee(ctx context.Context, db core.DBTX, tid, id uuid.UUID) (bool, error) {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE tenant_id=$1 AND id=$2)`, tid, id).Scan(&ok)
	return ok, err
}

func onHired(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
	empID, ok := empFrom(e)
	if !ok {
		return nil
	}
	if known, err := knownEmployee(ctx, db, tid, empID); err != nil || !known {
		return err
	}
	start, ok := parseDay(payloadString(e.Payload, "start_date"))
	if !ok {
		if err := db.QueryRowContext(ctx, `SELECT start_date FROM employees WHERE tenant_id=$1 AND id=$2`, tid, empID).Scan(&start); err != nil {
			return nil
		}
	}
	id, created, err := instantiate(ctx, db, tid, "onboarding", empID, start, "", e.ActorID)
	if err != nil || !created {
		return err
	}
	if err := core.Emit(ctx, db, tid, core.DomainEvent{Name: "provisioning.requested", ObjectType: "lifecycle_case", ObjectID: id, ActorID: e.ActorID,
		Payload:        map[string]any{"employee_id": empID.String(), "kind": "joiner", "start_date": fmtDay(start)},
		IdempotencyKey: "provisioning-requested:joiner:" + id.String()}); err != nil {
		return err
	}
	return core.Audit.Record(ctx, core.AuditEvent{TenantID: tid, Action: "lifecycle.onboarding.start", ObjectType: "lifecycle_case", ObjectID: id.String(),
		After: map[string]any{"employee_id": empID.String(), "start_date": fmtDay(start)}})
}

var reasons = map[string]bool{"resignation": true, "dismissal": true, "redundancy": true, "end_of_contract": true, "retirement": true, "other": true}

func onTerminated(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
	empID, ok := empFrom(e)
	if !ok {
		return nil
	}
	if known, err := knownEmployee(ctx, db, tid, empID); err != nil || !known {
		return err
	}
	last, ok := parseDay(payloadString(e.Payload, "last_day"))
	if !ok {
		last = today()
	}
	reason := payloadString(e.Payload, "reason")
	if !reasons[reason] {
		reason = "other"
	}
	if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET status='cancelled', updated_at=now() WHERE tenant_id=$1 AND kind='onboarding' AND employee_id=$2 AND status='active'`, tid, empID); err != nil {
		return err
	}
	id, created, err := instantiate(ctx, db, tid, "offboarding", empID, last, reason, e.ActorID)
	if err != nil || !created {
		return err
	}
	return core.Audit.Record(ctx, core.AuditEvent{TenantID: tid, Action: "lifecycle.offboarding.start", ObjectType: "lifecycle_case", ObjectID: id.String(),
		After: map[string]any{"employee_id": empID.String(), "last_day": fmtDay(last), "reason": reason}})
}

func onAsset(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent, state string) error {
	empID, ok := empFrom(e)
	if !ok {
		return nil
	}
	assetID, err := uuid.Parse(payloadString(e.Payload, "asset_id"))
	if err != nil {
		return nil
	}
	if known, err := knownEmployee(ctx, db, tid, empID); err != nil || !known {
		return err
	}
	name := firstNonEmpty(payloadString(e.Payload, "name"), payloadString(e.Payload, "asset_name"), "Device")
	tag := firstNonEmpty(payloadString(e.Payload, "tag"), payloadString(e.Payload, "asset_tag"))
	if len(name) > 200 {
		name = name[:200]
	}
	if len(tag) > 100 {
		tag = tag[:100]
	}
	if state == "assigned" {
		_, err = db.ExecContext(ctx, `INSERT INTO lifecycle_asset_holdings (tenant_id, employee_id, asset_id, name, tag, status) VALUES ($1,$2,$3,$4,$5,'assigned')
			ON CONFLICT (tenant_id, asset_id, employee_id) DO UPDATE SET status='assigned', returned_at=NULL, name=EXCLUDED.name, tag=EXCLUDED.tag`, tid, empID, assetID, name, tag)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO lifecycle_asset_holdings (tenant_id, employee_id, asset_id, name, tag, status, returned_at) VALUES ($1,$2,$3,$4,$5,'returned',now())
			ON CONFLICT (tenant_id, asset_id, employee_id) DO UPDATE SET status='returned', returned_at=now()`, tid, empID, assetID, name, tag)
	}
	if err != nil {
		return err
	}
	return syncEmployeeCases(ctx, db, tid, empID)
}

func onProvisioned(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
	empID, ok := empFrom(e)
	if !ok {
		return nil
	}
	return syncEmployeeCases(ctx, db, tid, empID)
}

func syncEmployeeCases(ctx context.Context, db core.DBTX, tid, empID uuid.UUID) error {
	rows, err := db.QueryContext(ctx, `SELECT id FROM lifecycle_cases WHERE tenant_id=$1 AND employee_id=$2 AND status='active'`, tid, empID)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := syncCase(ctx, db, tid, id); err != nil {
			return err
		}
	}
	return nil
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
