package core

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/google/uuid"
)

// DomainEvent is a fact that happened in one module and that other modules may react to.
// Modules never write to each other's tables; they emit events or call exported functions.
//
// Catalogue (name: payload keys). Emitters own the payload shape; subscribers must tolerate extra keys.
//
//	employee.hired        employee_id, entity_id, start_date, department_id, role_key, source, job_title, employee_number, work_email, full_name (core subscribes: hire-to-login)
//	employee.updated      employee_id, changed_fields
//	employee.moved        employee_id, from{entity,department,role}, to{...}, effective_date
//	employee.terminated   employee_id, last_day, reason
//	leave.approved        employee_id, request_id, from, to, days
//	expense.approved      claim_id, employee_id, amount_minor, currency
//	expense.paid          claim_id, employee_id, payout_ref
//	payroll.run.approved  run_id, entity_id
//	payroll.run.paid      run_id, entity_id, total_net_minor, currency
//	asset.assigned|returned  asset_id, employee_id
//	course.assigned       course_id, employee_id, due_date
//	course.completed      course_id, employee_id
//	offer.accepted        application_id, vacancy_id
//	provisioning.requested  employee_id, kind(joiner|mover|leaver)
type DomainEvent struct {
	Name           string
	EntityID       *uuid.UUID
	ObjectType     string
	ObjectID       uuid.UUID
	ActorID        *uuid.UUID
	Payload        map[string]any
	IdempotencyKey string // optional; duplicate (tenant,name,key) is ignored
}

// EventHandler runs inside the emitting transaction. Returning an error rolls the whole transaction back.
type EventHandler func(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent) error

var (
	evMu       sync.RWMutex
	evHandlers = map[string][]EventHandler{}
)

// Subscribe registers a synchronous handler for an event name. Call it from a module's New() or init().
func Subscribe(name string, h EventHandler) {
	evMu.Lock()
	defer evMu.Unlock()
	evHandlers[name] = append(evHandlers[name], h)
}

// Emit records the event in domain_events and runs subscribers in the same transaction.
// db must be a tenant transaction (WithTenantTx or the request transaction).
func Emit(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent) error {
	if e.Name == "" || e.ObjectType == "" {
		return fmt.Errorf("core.Emit: name and object type are required")
	}
	if e.Payload == nil {
		e.Payload = map[string]any{}
	}
	body, err := json.Marshal(e.Payload)
	if err != nil {
		return err
	}
	var idem any
	if e.IdempotencyKey != "" {
		idem = e.IdempotencyKey
	}
	res, err := db.ExecContext(ctx,
		`INSERT INTO domain_events (tenant_id, name, entity_id, object_type, object_id, actor_id, payload, idempotency_key)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
		tenantID, e.Name, e.EntityID, e.ObjectType, e.ObjectID, e.ActorID, body, idem)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // duplicate idempotent event: already handled
	}
	evMu.RLock()
	hs := append([]EventHandler(nil), evHandlers[e.Name]...)
	evMu.RUnlock()
	for _, h := range hs {
		if err := h(ctx, db, tenantID, e); err != nil {
			return fmt.Errorf("event %s handler: %w", e.Name, err)
		}
	}
	return nil
}
