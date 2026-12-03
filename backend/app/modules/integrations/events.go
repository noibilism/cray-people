package integrations

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

var subscribeOnce sync.Once

// subscribe wires the domain events this module consumes. Handlers run inside the emitter's
// transaction, so they only read people data and insert scheduled actions (no network).
//
//	employee.hired        employee_id, start_date            -> joiner plan
//	employee.moved        employee_id, effective_date        -> mover plan
//	employee.terminated   employee_id, last_day              -> leaver plan
//	provisioning.requested employee_id, kind, date|last_day|start_date|effective_date, immediate -> explicit plan (lifecycle revoke-access)
func subscribe() {
	subscribeOnce.Do(func() {
		core.Subscribe("employee.hired", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
			return handleLifecycle(ctx, db, tid, e, providers.EventJoiner, "start_date")
		})
		core.Subscribe("employee.moved", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
			return handleLifecycle(ctx, db, tid, e, providers.EventMover, "effective_date")
		})
		core.Subscribe("employee.terminated", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
			return handleLifecycle(ctx, db, tid, e, providers.EventLeaver, "last_day")
		})
		core.Subscribe("provisioning.requested", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
			kind := providers.EventKind(payloadString(e.Payload, "kind"))
			switch kind {
			case providers.EventJoiner, providers.EventMover, providers.EventLeaver:
			default:
				return nil
			}
			key := map[providers.EventKind]string{providers.EventJoiner: "start_date", providers.EventMover: "effective_date", providers.EventLeaver: "last_day"}[kind]
			return handleLifecycle(ctx, db, tid, e, kind, key)
		})
	})
}

func payloadString(p map[string]any, k string) string {
	if v, ok := p[k]; ok {
		switch t := v.(type) {
		case string:
			return t
		case fmt.Stringer:
			return t.String()
		}
	}
	return ""
}

func payloadBool(p map[string]any, k string) bool {
	b, _ := p[k].(bool)
	return b
}

func handleLifecycle(ctx context.Context, db core.DBTX, tenantID uuid.UUID, e core.DomainEvent, kind providers.EventKind, dateKey string) error {
	empID, err := uuid.Parse(payloadString(e.Payload, "employee_id"))
	if err != nil {
		return nil // malformed events never block the emitting business transaction
	}
	var date time.Time
	for _, k := range []string{dateKey, "date"} {
		if d, ok := parseDay(payloadString(e.Payload, k)); ok {
			date = d
			break
		}
	}
	if date.IsZero() {
		if kind == providers.EventJoiner {
			emp, err := loadEmployee(ctx, db, tenantID, empID)
			if err != nil {
				return err
			}
			if emp != nil {
				date = emp.StartDate
			}
		}
		if date.IsZero() {
			date = time.Now().UTC()
		}
	}
	req := PlanRequest{EmployeeID: empID, Kind: kind, Date: date, Immediate: payloadBool(e.Payload, "immediate"), RequestedBy: e.ActorID}
	if _, err := Plan(ctx, db, tenantID, req); err != nil {
		// A planning problem (for example an invalid email) must not roll back HR work:
		// leave a manual task so a person sees it.
		if isDBError(err) {
			return err
		}
		return recordPlanFailure(ctx, db, tenantID, empID, kind, err)
	}
	return nil
}

// isDBError reports whether err came from the database layer (which poisons the transaction).
func isDBError(err error) bool {
	var pe interface{ SQLState() string }
	return asErr(err, &pe)
}

func recordPlanFailure(ctx context.Context, db core.DBTX, tenantID, empID uuid.UUID, kind providers.EventKind, cause error) error {
	_, err := db.ExecContext(ctx, `INSERT INTO integration_manual_tasks (tenant_id, provider, title, instructions, employee_id, person_name, person_email)
		SELECT $1, 'google_workspace', $3, $4, e.id, e.first_name || ' ' || e.last_name, e.work_email FROM employees e WHERE e.tenant_id=$1 AND e.id=$2`,
		tenantID, empID, truncate("Provisioning could not be planned ("+string(kind)+")", 300), truncate("Plan access manually. Reason: "+cause.Error(), 3000))
	return err
}
