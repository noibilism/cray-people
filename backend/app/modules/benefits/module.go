// Package benefits is the benefits module: providers, plans, dependants, open-enrolment windows, enrolments with
// premium snapshots, and the read API payroll uses to deduct premiums (BenefitDeductions in api.go).
package benefits

import (
	"context"
	"embed"
	"io/fs"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

var subOnce sync.Once

// Module implements core.Module and core.Seeder.
type Module struct{}

// New returns the module and subscribes it to the events it consumes.
func New() *Module {
	subOnce.Do(func() { core.Subscribe("employee.terminated", onTerminated) })
	return &Module{}
}

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "benefits" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the routes on r (rooted at /api/v1, no auth middleware). Every route states its guard.
func (*Module) Register(r route.Router) {
	me := core.Me(r)
	me.Get("/benefits", MyBenefits)
	me.Middleware(core.Idempotent(false)).Post("/benefits/enrol", Enrol)
	me.Middleware(core.Idempotent(false)).Post("/benefits/enrolments/{id}/cancel", CancelMine)
	me.Get("/dependants", MyDependants)
	me.Middleware(core.Idempotent(false)).Post("/dependants", AddDependant)
	me.Delete("/dependants/{id}", RemoveDependant)
	me.Post("/dependants/{id}/documents", UploadDependantDocument)
	me.Get("/dependants/{id}/document", DownloadDependantDocument)

	a := core.WithPerm(core.Admin(r), perm)
	a.Get("/benefits/providers", AdminProviders)
	a.Middleware(core.Idempotent(false)).Post("/benefits/providers", AdminProviderCreate)
	a.Patch("/benefits/providers/{id}", AdminProviderPatch)
	a.Get("/benefits/plans", AdminPlans)
	a.Middleware(core.Idempotent(false)).Post("/benefits/plans", AdminPlanCreate)
	a.Patch("/benefits/plans/{id}", AdminPlanPatch)
	a.Get("/benefits/enrolments", AdminEnrolments)
	a.Post("/benefits/enrolments/{id}/cancel", AdminCancelEnrolment)
	a.Get("/benefits/dependants", AdminDependants)
	a.Get("/benefits/dependants/{id}/document", AdminDependantDocument)
	a.Post("/benefits/dependants/{id}/review", AdminReviewDependant)
	a.Get("/benefits/open-enrolment", AdminOpenEnrolment)
	a.Middleware(core.Idempotent(false)).Post("/benefits/open-enrolment", AdminOpenEnrolmentCreate)
	a.Post("/benefits/open-enrolment/{id}/close", AdminOpenEnrolmentClose)
	a.Get("/benefits/premiums", AdminPremiums)
}

// onTerminated ends every live enrolment of a leaver on their last day (or the day before a future start).
func onTerminated(ctx context.Context, db core.DBTX, tenantID uuid.UUID, e core.DomainEvent) error {
	id, err := uuid.Parse(str(e.Payload["employee_id"]))
	if err != nil {
		return nil
	}
	last, err := parseDate(str(e.Payload["last_day"]))
	if err != nil {
		last = today()
	}
	_, err = db.ExecContext(ctx, `UPDATE benefit_enrolments SET status='cancelled', cancel_reason='Employment ended', updated_at=now(),
		end_date = GREATEST($3::date, effective_date - 1) WHERE tenant_id=$1 AND employee_id=$2 AND status='active'`, tenantID, id, fmtDate(last))
	return err
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

var _ = time.Now
