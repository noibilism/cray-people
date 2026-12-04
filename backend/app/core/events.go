package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	var rowID uuid.UUID
	err = db.QueryRowContext(ctx,
		`INSERT INTO domain_events (tenant_id, name, entity_id, object_type, object_id, actor_id, payload, idempotency_key)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING RETURNING id`,
		tenantID, e.Name, e.EntityID, e.ObjectType, e.ObjectID, e.ActorID, body, idem).Scan(&rowID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // duplicate idempotent event: already handled
	}
	if err != nil {
		return err
	}
	evMu.RLock()
	hs := append([]EventHandler(nil), evHandlers[e.Name]...)
	evMu.RUnlock()
	for i, h := range hs {
		if !isolatedEvents[e.Name] {
			if err := h(ctx, db, tenantID, e); err != nil {
				return fmt.Errorf("event %s handler: %w", e.Name, err)
			}
			continue
		}
		if err := runIsolated(ctx, db, tenantID, e, rowID, i, h); err != nil {
			return err
		}
	}
	return nil
}

// isolatedEvents are events whose handlers must never abort the business change that emitted them. Each handler runs in
// its own savepoint: when it fails its partial writes are rolled back, the failure is logged and recorded on the
// domain_events row (status failed, last_error, attempts) for retry, and the emitter and the other handlers carry on.
var isolatedEvents = map[string]bool{"employee.hired": true}

func runIsolated(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent, rowID uuid.UUID, idx int, h EventHandler) error {
	sp := fmt.Sprintf("sp_ev_%d", idx)
	if _, err := db.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
		return err
	}
	herr := h(ctx, db, tenantID, e)
	if herr == nil {
		_, err := db.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
		return err
	}
	if _, err := db.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp); err != nil {
		return fmt.Errorf("event %s handler: %w", e.Name, herr) // cannot isolate: fail the transaction as before
	}
	_, _ = db.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
	slog.Error("domain event handler failed; side effects rolled back, marked for retry", "event", e.Name, "handler", idx, "object_id", e.ObjectID.String(), "error", herr.Error())
	msg := fmt.Sprintf("handler %d: %s", idx, herr.Error())
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	if _, err := db.ExecContext(ctx, `UPDATE domain_events SET status='failed', attempts=attempts+1, last_error=$3, next_attempt_at=now()+interval '1 minute'
		WHERE tenant_id=$1 AND id=$2`,
		tenantID, rowID, msg); err != nil {
		return err
	}
	return nil
}
