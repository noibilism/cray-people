package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"runtime"
	"strings"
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
	evNames    = map[string][]string{}
)

// handlerName is a short stable label for a handler ("payroll.onHiredPay"), derived from its function symbol.
func handlerName(h EventHandler) string {
	f := runtime.FuncForPC(reflect.ValueOf(h).Pointer())
	if f == nil {
		return "handler"
	}
	n := f.Name()
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	return strings.TrimSuffix(n, "-fm")
}

// Subscribe registers a synchronous handler for an event name. Call it from a module's New() or init().
func Subscribe(name string, h EventHandler) {
	evMu.Lock()
	defer evMu.Unlock()
	evHandlers[name] = append(evHandlers[name], h)
	evNames[name] = append(evNames[name], handlerName(h))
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
	names := append([]string(nil), evNames[e.Name]...)
	evMu.RUnlock()
	for i, h := range hs {
		if !isolatedEvents[e.Name] {
			if err := h(ctx, db, tenantID, e); err != nil {
				return fmt.Errorf("event %s handler: %w", e.Name, err)
			}
			continue
		}
		if err := runIsolated(ctx, db, tenantID, e, rowID, i, names[i], h); err != nil {
			return err
		}
	}
	return nil
}

// isolatedEvents are events whose handlers must never abort the business change that emitted them. Each handler runs in
// its own savepoint: when it fails its partial writes are rolled back, the failure is logged and recorded on the
// domain_events row (status failed, last_error, attempts) for retry, and the emitter and the other handlers carry on.
var isolatedEvents = map[string]bool{"employee.hired": true}

// runSaved runs h inside a savepoint. herr is the handler's own failure (its writes and queued audits are rolled back);
// err is an infrastructure failure the caller must propagate.
func runSaved(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent, idx int, h EventHandler) (herr, err error) {
	sp, err := BeginSavepoint(ctx, db, fmt.Sprintf("sp_ev_%d", idx))
	if err != nil {
		return nil, err
	}
	if herr = h(ctx, db, tenantID, e); herr == nil {
		return nil, sp.Release(ctx, db)
	}
	// Rollback also drops the audits the handler queued, so the chain never records work that was undone.
	if err := sp.Rollback(ctx, db); err != nil {
		return herr, fmt.Errorf("event %s handler: %w", e.Name, herr) // cannot isolate: fail the transaction as before
	}
	return herr, nil
}

func runIsolated(ctx context.Context, db DBTX, tenantID uuid.UUID, e DomainEvent, rowID uuid.UUID, idx int, name string, h EventHandler) error {
	herr, err := runSaved(ctx, db, tenantID, e, idx, h)
	if err != nil {
		return err
	}
	if herr == nil {
		return nil
	}
	slog.Error("domain event handler failed; side effects rolled back, recorded as failed (an admin can retry it)", "event", e.Name, "handler", name, "object_id", e.ObjectID.String(), "error", herr.Error())
	return markHandlerFailed(ctx, db, tenantID, rowID, name, herr)
}

func markHandlerFailed(ctx context.Context, db DBTX, tenantID, rowID uuid.UUID, name string, herr error) error {
	msg := fmt.Sprintf("handler %s: %s", name, herr.Error())
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	_, err := db.ExecContext(ctx, `UPDATE domain_events SET status='failed', attempts=attempts+1, last_error=$3,
		failed_handlers = array_append(array_remove(failed_handlers, $4::text), $4::text)
		WHERE tenant_id=$1 AND id=$2`, tenantID, rowID, msg, name)
	return err
}

// FailedHandlers lists the isolated handlers of the named event that failed for an object and have not been retried
// successfully since.
func FailedHandlers(ctx context.Context, db DBTX, tenantID uuid.UUID, event string, objectID uuid.UUID) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT h FROM domain_events, unnest(failed_handlers) AS h
		WHERE tenant_id=$1 AND name=$2 AND object_id=$3 AND status='failed' ORDER BY h`, tenantID, event, objectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// RetryFailedHandlers re-runs the failed isolated handlers of one event for one object, each in its own savepoint.
// Only handlers that failed (and so were fully rolled back) are run, so it is safe to call repeatedly: with nothing
// failed it does nothing. It returns the handlers that now succeeded and those that still fail.
func RetryFailedHandlers(ctx context.Context, db DBTX, tenantID uuid.UUID, event string, objectID uuid.UUID) (done, failing []string, err error) {
	done, failing = []string{}, []string{}
	var rowID uuid.UUID
	var entity, actor uuid.NullUUID
	var otype string
	var body []byte
	var failed []string
	var arr = &pgTextArray{}
	err = db.QueryRowContext(ctx, `SELECT id, entity_id, object_type, actor_id, payload, failed_handlers::text FROM domain_events
		WHERE tenant_id=$1 AND name=$2 AND object_id=$3 AND status='failed' FOR UPDATE`, tenantID, event, objectID).
		Scan(&rowID, &entity, &otype, &actor, &body, arr)
	if errors.Is(err, sql.ErrNoRows) {
		return done, failing, nil
	}
	if err != nil {
		return nil, nil, err
	}
	failed = arr.v
	ev := DomainEvent{Name: event, ObjectType: otype, ObjectID: objectID, Payload: map[string]any{}}
	if entity.Valid {
		ev.EntityID = &entity.UUID
	}
	if actor.Valid {
		ev.ActorID = &actor.UUID
	}
	if err := json.Unmarshal(body, &ev.Payload); err != nil {
		return nil, nil, err
	}
	evMu.RLock()
	hs := append([]EventHandler(nil), evHandlers[event]...)
	names := append([]string(nil), evNames[event]...)
	evMu.RUnlock()
	for _, want := range failed {
		for i, n := range names {
			if n != want {
				continue
			}
			herr, ierr := runSaved(ctx, db, tenantID, ev, i, hs[i])
			if ierr != nil {
				return nil, nil, ierr
			}
			if herr != nil {
				slog.Error("domain event handler retry failed", "event", event, "handler", n, "object_id", objectID.String(), "error", herr.Error())
				if err := markHandlerFailed(ctx, db, tenantID, rowID, n, herr); err != nil {
					return nil, nil, err
				}
				failing = append(failing, n)
				continue
			}
			if _, err := db.ExecContext(ctx, `UPDATE domain_events SET failed_handlers = array_remove(failed_handlers, $3::text) WHERE tenant_id=$1 AND id=$2`, tenantID, rowID, n); err != nil {
				return nil, nil, err
			}
			done = append(done, n)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE domain_events SET status = CASE WHEN cardinality(failed_handlers)=0 THEN 'done' ELSE 'failed' END,
		processed_at = CASE WHEN cardinality(failed_handlers)=0 THEN now() ELSE processed_at END,
		last_error = CASE WHEN cardinality(failed_handlers)=0 THEN NULL ELSE last_error END WHERE tenant_id=$1 AND id=$2`, tenantID, rowID); err != nil {
		return nil, nil, err
	}
	return done, failing, nil
}

// pgTextArray scans a text[] rendered as text ({a,b}); handler names never contain commas, quotes or braces.
type pgTextArray struct{ v []string }

func (a *pgTextArray) Scan(src any) error {
	var s string
	switch t := src.(type) {
	case string:
		s = t
	case []byte:
		s = string(t)
	default:
		return fmt.Errorf("pgTextArray: unsupported %T", src)
	}
	s = strings.Trim(s, "{}")
	a.v = nil
	if s == "" {
		return nil
	}
	for _, p := range strings.Split(s, ",") {
		a.v = append(a.v, strings.Trim(p, `"`))
	}
	return nil
}
