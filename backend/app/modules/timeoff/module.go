// Package timeoff is the time-off module: leave types and policies, public holidays, a ledger-based balance
// engine, requests with manager approval and HR override, the team calendar and leave history seeds.
//
// Balances are never stored as a counter: every grant, accrual, carry-over, expiry, usage, reversal and manual
// adjustment is an append-only row in leave_ledger and a balance is the sum of those rows (see engine.go).
package timeoff

import (
	"context"
	"embed"
	"io/fs"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

var (
	codeRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	colorRe   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	countryRe = regexp.MustCompile(`^[A-Z]{2}$`)
	subOnce   sync.Once
)

// Module implements core.Module and core.Seeder.
type Module struct{}

// New returns the module and subscribes it to the events it consumes.
func New() *Module {
	subOnce.Do(func() {
		core.Subscribe("employee.hired", onHired)
		core.Subscribe("employee.terminated", onTerminated)
	})
	return &Module{}
}

// Name is the module key.
func (*Module) Name() string { return "timeoff" }

// Migrations returns the embedded migrations.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the routes. Every route states its guard; admin routes also carry timeoff:manage.
func (*Module) Register(r route.Router) {
	// employee self service (own data only)
	me := core.Me(r)
	me.Get("/leave/balances", MyBalances)
	me.Get("/leave/requests", MyRequests)
	me.Middleware(core.Idempotent(false)).Post("/leave/requests", CreateRequest)
	me.Get("/leave/requests/{id}", MyRequest)
	me.Post("/leave/requests/{id}/cancel", CancelMine)
	me.Post("/leave/requests/{id}/attachments", Upload)

	// shared reads: authorisation is per object inside the handler
	core.Authed(r).Get("/leave/requests/{id}/attachments/{aid}", Download)
	core.Authed(r).Get("/calendar/team", Calendar)
	core.Authed(r).Get("/holidays", Holidays)

	// managers (team:access) decide their direct reports' requests
	t := core.Team(r)
	t.Get("/leave/requests", TeamRequests)
	t.Middleware(core.Idempotent(false)).Post("/leave/requests/{id}/approve", TeamApprove)
	t.Middleware(core.Idempotent(false)).Post("/leave/requests/{id}/reject", TeamReject)

	// HR: policies, holidays, adjustments, all requests (+ override)
	a := core.WithPerm(core.Admin(r), "timeoff:manage")
	a.Get("/leave/types", AdminTypes)
	a.Post("/leave/types", AdminTypeCreate)
	a.Patch("/leave/types/{id}", AdminTypePatch)
	a.Get("/leave/policies", AdminPolicies)
	a.Post("/leave/policies", AdminPolicyCreate)
	a.Patch("/leave/policies/{id}", AdminPolicyPatch)
	a.Get("/leave/holidays", AdminHolidays)
	a.Post("/leave/holidays", AdminHolidayCreate)
	a.Patch("/leave/holidays/{id}", AdminHolidayPatch)
	a.Delete("/leave/holidays/{id}", AdminHolidayDelete)
	a.Middleware(core.Idempotent(false)).Post("/leave/adjust", AdminAdjust)
	a.Get("/leave/requests", AdminRequests)
	a.Middleware(core.Idempotent(false)).Post("/leave/requests/{id}/approve", AdminApprove)
	a.Middleware(core.Idempotent(false)).Post("/leave/requests/{id}/reject", AdminReject)
	a.Post("/leave/requests/{id}/cancel", AdminCancel)
	a.Get("/leave/balances", AdminBalances)
	a.Get("/leave/ledger", AdminLedger)
	a.Get("/leave/reconcile", AdminReconcile)
	a.Middleware(core.Idempotent(false)).Post("/leave/accruals/run", AdminRunAccruals)
}

// ------------------------------------------------------------------------------------------------ events

// onHired gives a new employee their entitlements (pro-rated) as soon as the hire is recorded.
func onHired(ctx context.Context, db core.DBTX, tenantID uuid.UUID, e core.DomainEvent) error {
	id, err := uuid.Parse(str(e.Payload["employee_id"]))
	if err != nil {
		return nil
	}
	emp, err := employeeByID(ctx, db, tenantID, id)
	if err != nil || emp == nil {
		return err
	}
	pols, err := loadPolicies(ctx, db, tenantID)
	if err != nil {
		return err
	}
	if err := lockEmployee(ctx, db, tenantID, emp.ID); err != nil {
		return err
	}
	asOf := today()
	if emp.Start.After(asOf) {
		asOf = emp.Start
	}
	return provisionEmployee(ctx, db, tenantID, emp, pols, asOf)
}

// onTerminated cancels leave that starts after the last working day and returns the days to the ledger.
func onTerminated(ctx context.Context, db core.DBTX, tenantID uuid.UUID, e core.DomainEvent) error {
	id, err := uuid.Parse(str(e.Payload["employee_id"]))
	if err != nil {
		return nil
	}
	last, err := parseDate(str(e.Payload["last_day"]))
	if err != nil {
		last = today()
	}
	rows, err := db.QueryContext(ctx, `SELECT id FROM leave_requests WHERE tenant_id=$1 AND employee_id=$2 AND status IN ('pending','approved') AND start_date > $3::date ORDER BY id`, tenantID, id, fmtDate(last))
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var rid uuid.UUID
		if err := rows.Scan(&rid); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, rid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, rid := range ids {
		l, err := lockRequest(ctx, db, tenantID, rid)
		if err != nil || l == nil {
			return err
		}
		if err := cancelLocked(ctx, db, tenantID, l, nil, "Employment ended"); err != nil {
			return err
		}
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

var _ = time.Now
