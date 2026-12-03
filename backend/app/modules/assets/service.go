package assets

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// Asset statuses.
const (
	StInStock  = "in_stock"
	StAssigned = "assigned"
	StRepair   = "repair"
	StRetired  = "retired"
	StLost     = "lost"
)

// transitions is the asset state machine. assigned -> in_stock is "return"; the only way into
// assigned is Assign (from in_stock). retired is terminal.
var transitions = map[string][]string{
	StInStock:  {StAssigned, StRepair, StRetired, StLost},
	StAssigned: {StInStock, StRepair, StLost},
	StRepair:   {StInStock, StRetired, StLost},
	StLost:     {StInStock, StRetired},
	StRetired:  {},
}

// CanTransition reports whether the state machine allows from -> to.
func CanTransition(from, to string) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// AssetTypes are the allowed device types.
var AssetTypes = []string{"laptop", "desktop", "phone", "tablet", "monitor", "hardware_key", "peripheral", "access_card", "sim", "other"}

// Conditions are the allowed device conditions.
var Conditions = []string{"new", "good", "fair", "poor", "damaged"}

func inList(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// held is the minimal locked row used by state changes.
type held struct {
	ID         uuid.UUID
	EntityID   uuid.UUID
	Tag        string
	Status     string
	EmployeeID *uuid.UUID
}

// lockAsset selects the asset FOR UPDATE inside the caller's transaction. scope may be nil (system).
func lockAsset(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, scope *core.Scope) (*held, error) {
	q := `SELECT id, entity_id, asset_tag, status, assigned_employee_id FROM assets WHERE tenant_id=$1 AND id=$2`
	args := []any{tenant, id}
	if scope != nil {
		w, a := scope.SQL("", "entity_id", 3)
		q += ` AND ` + w
		args = append(args, a...)
	}
	q += ` FOR UPDATE`
	var h held
	err := db.QueryRowContext(ctx, q, args...).Scan(&h.ID, &h.EntityID, &h.Tag, &h.Status, &h.EmployeeID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Asset")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &h, nil
}

func badTransition(h *held, to string) error {
	return core.ErrConflict("A " + strings.ReplaceAll(h.Status, "_", " ") + " device cannot be set to " + strings.ReplaceAll(to, "_", " "))
}

// recordEvent appends to the history ledger.
func recordEvent(ctx context.Context, db core.DBTX, tenant, assetID uuid.UUID, kind string, employeeID *uuid.UUID, actor uuid.UUID, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	var a any
	if actor != uuid.Nil {
		a = actor
	}
	_, err = db.ExecContext(ctx, `INSERT INTO asset_events (tenant_id, asset_id, kind, employee_id, actor_user_id, detail) VALUES ($1,$2,$3,$4,$5,$6)`,
		tenant, assetID, kind, employeeID, a, b)
	return err
}

func actorPtr(actor uuid.UUID) *uuid.UUID {
	if actor == uuid.Nil {
		return nil
	}
	return &actor
}

func emit(ctx context.Context, db core.DBTX, tenant uuid.UUID, name string, h *held, employeeID uuid.UUID, actor uuid.UUID, extra map[string]any) error {
	p := map[string]any{"asset_id": h.ID.String(), "employee_id": employeeID.String(), "asset_tag": h.Tag}
	for k, v := range extra {
		p[k] = v
	}
	ent := h.EntityID
	return core.Emit(ctx, db, tenant, core.DomainEvent{Name: name, EntityID: &ent, ObjectType: "asset", ObjectID: h.ID, ActorID: actorPtr(actor), Payload: p})
}

func audit(ctx context.Context, action string, id uuid.UUID, entity *uuid.UUID, before, after any) {
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: action, ObjectType: "asset", ObjectID: id.String(), EntityID: entity, Before: before, After: after})
}

// Assign hands an in_stock asset to an employee.
func Assign(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, actor, assetID, employeeID uuid.UUID, notes string) error {
	h, err := lockAsset(ctx, db, tenant, assetID, scope)
	if err != nil {
		return err
	}
	if !CanTransition(h.Status, StAssigned) {
		return badTransition(h, StAssigned)
	}
	var estatus string
	var eEntity uuid.UUID
	err = db.QueryRowContext(ctx, `SELECT status, entity_id FROM employees WHERE tenant_id=$1 AND id=$2 FOR SHARE`, tenant, employeeID).Scan(&estatus, &eEntity)
	if errors.Is(err, sql.ErrNoRows) {
		return core.ErrValidation(map[string]string{"employee_id": "employee not found"})
	}
	if err != nil {
		return core.ErrInternal(err)
	}
	// an entity scoped administrator can only hand devices to people inside their scope; anything else
	// looks exactly like an unknown employee
	if scope != nil && !scope.Allows(uuid.Nil, &eEntity, false) {
		return core.ErrValidation(map[string]string{"employee_id": "employee not found"})
	}
	if estatus == "terminated" {
		return core.ErrValidation(map[string]string{"employee_id": "a terminated employee cannot receive devices"})
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO asset_assignments (tenant_id, asset_id, employee_id, assigned_by, notes) VALUES ($1,$2,$3,$4,$5)`,
		tenant, assetID, employeeID, actorPtr(actor), notes); err != nil {
		return core.ErrInternal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE assets SET status='assigned', assigned_employee_id=$3, assigned_at=now(), ack_at=NULL, version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, assetID, employeeID); err != nil {
		return core.ErrInternal(err)
	}
	if err := recordEvent(ctx, db, tenant, assetID, "assigned", &employeeID, actor, map[string]any{"notes": notes}); err != nil {
		return core.ErrInternal(err)
	}
	if err := emit(ctx, db, tenant, "asset.assigned", h, employeeID, actor, nil); err != nil {
		return core.ErrInternal(err)
	}
	audit(ctx, "assets.asset.assign", assetID, &h.EntityID, map[string]any{"status": h.Status}, map[string]any{"status": StAssigned, "employee_id": employeeID.String()})
	return nil
}

// ReturnOpts are the optional inputs of Return.
type ReturnOpts struct {
	Condition string // "" keeps the current condition
	Notes     string
	ToRepair  bool
}

// Return closes the open assignment and puts the asset back in stock (or to repair).
func Return(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, actor, assetID uuid.UUID, o ReturnOpts) error {
	h, err := lockAsset(ctx, db, tenant, assetID, scope)
	if err != nil {
		return err
	}
	if h.Status != StAssigned || h.EmployeeID == nil {
		return core.ErrConflict("Only an assigned device can be returned")
	}
	to := StInStock
	if o.ToRepair {
		to = StRepair
	}
	if o.Condition != "" && !inList(Conditions, o.Condition) {
		return core.ErrValidation(map[string]string{"condition": "is not a valid condition"})
	}
	emp := *h.EmployeeID
	var cond any
	if o.Condition != "" {
		cond = o.Condition
	}
	if _, err := db.ExecContext(ctx, `UPDATE asset_assignments SET returned_at=now(), returned_by=$3, return_condition=$4, return_notes=$5
		WHERE tenant_id=$1 AND asset_id=$2 AND returned_at IS NULL`, tenant, assetID, actorPtr(actor), cond, o.Notes); err != nil {
		return core.ErrInternal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE assets SET status=$3, assigned_employee_id=NULL, assigned_at=NULL, ack_at=NULL,
		condition=coalesce($4, condition), version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, assetID, to, cond); err != nil {
		return core.ErrInternal(err)
	}
	if err := recordEvent(ctx, db, tenant, assetID, "returned", &emp, actor, map[string]any{"to": to, "condition": o.Condition, "notes": o.Notes}); err != nil {
		return core.ErrInternal(err)
	}
	if err := closeRecoveryIfClear(ctx, db, tenant, emp); err != nil {
		return core.ErrInternal(err)
	}
	if err := emit(ctx, db, tenant, "asset.returned", h, emp, actor, map[string]any{"to": to}); err != nil {
		return core.ErrInternal(err)
	}
	audit(ctx, "assets.asset.return", assetID, &h.EntityID, map[string]any{"status": StAssigned, "employee_id": emp.String()}, map[string]any{"status": to})
	return nil
}

// closeRecoveryIfClear closes the leaver recovery case once the employee holds no device.
func closeRecoveryIfClear(ctx context.Context, db core.DBTX, tenant, employeeID uuid.UUID) error {
	_, err := db.ExecContext(ctx, `UPDATE asset_recovery_cases c SET status='closed', closed_at=now()
		WHERE c.tenant_id=$1 AND c.employee_id=$2 AND c.status='open'
		  AND NOT EXISTS (SELECT 1 FROM assets a WHERE a.tenant_id=c.tenant_id AND a.assigned_employee_id=c.employee_id)`, tenant, employeeID)
	return err
}

// Retire takes a device out of service for good. An assigned device must be returned first.
func Retire(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, actor, assetID uuid.UUID, reason string) error {
	h, err := lockAsset(ctx, db, tenant, assetID, scope)
	if err != nil {
		return err
	}
	if h.Status == StAssigned {
		return core.ErrConflict("Return the device before retiring it")
	}
	if !CanTransition(h.Status, StRetired) {
		return badTransition(h, StRetired)
	}
	if _, err := db.ExecContext(ctx, `UPDATE assets SET status='retired', retired_at=now(), retire_reason=$3, version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, assetID, reason); err != nil {
		return core.ErrInternal(err)
	}
	if err := recordEvent(ctx, db, tenant, assetID, "retired", nil, actor, map[string]any{"reason": reason}); err != nil {
		return core.ErrInternal(err)
	}
	audit(ctx, "assets.asset.retire", assetID, &h.EntityID, map[string]any{"status": h.Status}, map[string]any{"status": StRetired, "reason": reason})
	return nil
}

// SendToRepair moves an in_stock or assigned device to repair (an assignment is closed).
func SendToRepair(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, actor, assetID uuid.UUID, notes string) error {
	h, err := lockAsset(ctx, db, tenant, assetID, scope)
	if err != nil {
		return err
	}
	if !CanTransition(h.Status, StRepair) {
		return badTransition(h, StRepair)
	}
	if h.Status == StAssigned {
		return Return(ctx, db, tenant, nil, actor, h.ID, ReturnOpts{ToRepair: true, Notes: notes})
	}
	if _, err := db.ExecContext(ctx, `UPDATE assets SET status='repair', version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, assetID); err != nil {
		return core.ErrInternal(err)
	}
	if err := recordEvent(ctx, db, tenant, assetID, "repair", nil, actor, map[string]any{"notes": notes}); err != nil {
		return core.ErrInternal(err)
	}
	audit(ctx, "assets.asset.repair", assetID, &h.EntityID, map[string]any{"status": h.Status}, map[string]any{"status": StRepair})
	return nil
}

// Restore puts a repaired or found device back in stock.
func Restore(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, actor, assetID uuid.UUID, notes string) error {
	h, err := lockAsset(ctx, db, tenant, assetID, scope)
	if err != nil {
		return err
	}
	if h.Status != StRepair && h.Status != StLost {
		return badTransition(h, StInStock)
	}
	kind := "restored"
	if h.Status == StLost {
		kind = "found"
	}
	if _, err := db.ExecContext(ctx, `UPDATE assets SET status='in_stock', version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, assetID); err != nil {
		return core.ErrInternal(err)
	}
	if err := recordEvent(ctx, db, tenant, assetID, kind, nil, actor, map[string]any{"notes": notes}); err != nil {
		return core.ErrInternal(err)
	}
	audit(ctx, "assets.asset."+kind, assetID, &h.EntityID, map[string]any{"status": h.Status}, map[string]any{"status": StInStock})
	return nil
}

// MarkLost records a missing device; an open assignment is closed first.
func MarkLost(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, actor, assetID uuid.UUID, notes string) error {
	h, err := lockAsset(ctx, db, tenant, assetID, scope)
	if err != nil {
		return err
	}
	if !CanTransition(h.Status, StLost) {
		return badTransition(h, StLost)
	}
	var emp *uuid.UUID
	if h.Status == StAssigned && h.EmployeeID != nil {
		emp = h.EmployeeID
		if _, err := db.ExecContext(ctx, `UPDATE asset_assignments SET returned_at=now(), returned_by=$3, return_notes=$4 WHERE tenant_id=$1 AND asset_id=$2 AND returned_at IS NULL`,
			tenant, assetID, actorPtr(actor), "marked lost"); err != nil {
			return core.ErrInternal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE assets SET status='lost', assigned_employee_id=NULL, assigned_at=NULL, ack_at=NULL, version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, assetID); err != nil {
		return core.ErrInternal(err)
	}
	if err := recordEvent(ctx, db, tenant, assetID, "lost", emp, actor, map[string]any{"notes": notes}); err != nil {
		return core.ErrInternal(err)
	}
	if emp != nil {
		if err := closeRecoveryIfClear(ctx, db, tenant, *emp); err != nil {
			return core.ErrInternal(err)
		}
	}
	audit(ctx, "assets.asset.lost", assetID, &h.EntityID, map[string]any{"status": h.Status}, map[string]any{"status": StLost})
	return nil
}

// Acknowledge marks the employee's current assignment as received. It is idempotent: a second call
// changes nothing and reports already=true.
func Acknowledge(ctx context.Context, db core.DBTX, tenant, userID, employeeID, assetID uuid.UUID) (already bool, err error) {
	var id uuid.UUID
	var ack *time.Time
	err = db.QueryRowContext(ctx, `SELECT id, acknowledged_at FROM asset_assignments
		WHERE tenant_id=$1 AND asset_id=$2 AND employee_id=$3 AND returned_at IS NULL FOR UPDATE`, tenant, assetID, employeeID).Scan(&id, &ack)
	if errors.Is(err, sql.ErrNoRows) {
		return false, core.ErrNotFound("Device")
	}
	if err != nil {
		return false, core.ErrInternal(err)
	}
	if ack != nil {
		return true, nil
	}
	if _, err := db.ExecContext(ctx, `UPDATE asset_assignments SET acknowledged_at=now(), acknowledged_by=$3 WHERE tenant_id=$1 AND id=$2`, tenant, id, userID); err != nil {
		return false, core.ErrInternal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE assets SET ack_at=now(), version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, assetID); err != nil {
		return false, core.ErrInternal(err)
	}
	if err := recordEvent(ctx, db, tenant, assetID, "acknowledged", &employeeID, userID, nil); err != nil {
		return false, core.ErrInternal(err)
	}
	audit(ctx, "assets.asset.acknowledge", assetID, nil, nil, map[string]any{"employee_id": employeeID.String()})
	return false, nil
}

// EmployeeIDForUser maps a login to the employee record (employees.user_id).
func EmployeeIDForUser(ctx context.Context, db core.DBTX, tenant, userID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id FROM employees WHERE tenant_id=$1 AND user_id=$2`, tenant, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, core.ErrNotFound("Employee record")
	}
	if err != nil {
		return uuid.Nil, core.ErrInternal(err)
	}
	return id, nil
}
