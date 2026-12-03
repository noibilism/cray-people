// Package reports is the reporting layer: a catalogue of ready made reports across every module, a
// generic runner with CSV and XLSX export, saved report definitions and schedules, the admin and
// personal dashboards, and the audit log viewer. It reads other modules' tables but never writes to
// them; the only data it owns is in the report_* tables.
package reports

import (
	"embed"
	"io/fs"
	"time"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module and core.Seeder.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "reports" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// SeedOrder runs after every other module, so the history it tops up is already in place.
func (*Module) SeedOrder() int { return 1000 }

// Register mounts the routes. r is /api/v1 with no auth: compose with core helpers.
func (*Module) Register(r route.Router) {
	// Every route gets a freshly built middleware chain: goravel's Group.Middleware appends to a shared
	// slice, so derived routers must never be kept and reused.
	adm := func(perm string, mw ...contractshttp.Middleware) route.Router {
		return core.WithPerm(core.Admin(r), perm).Middleware(mw...)
	}
	rep := func(mw ...contractshttp.Middleware) route.Router { return adm("reports:read", mw...) }
	aud := func(mw ...contractshttp.Middleware) route.Router { return adm("audit:read", mw...) }
	idem := core.Idempotent(false)
	limit := func(name string, n int) contractshttp.Middleware { return core.RateLimit(name, n, time.Minute) }

	// catalogue and runner
	rep().Get("/reports/library", Library)
	rep().Get("/reports/library/{key}", LibraryItem)
	rep(limit("report-data", 120)).Get("/reports/library/{key}/data", ReportData)
	rep(idem, limit("report-run", 30)).Post("/reports/run", Run)
	rep().Get("/reports/runs", Runs)
	rep().Get("/reports/runs/{id}", RunGet)
	rep(limit("report-download", 30)).Get("/reports/runs/{id}/download", RunDownload)

	// builder
	rep().Get("/reports/datasets", Datasets)
	rep(limit("report-preview", 60)).Post("/reports/preview", Preview)
	rep().Get("/reports/definitions", DefinitionsList)
	rep(idem).Post("/reports/definitions", DefinitionCreate)
	rep().Get("/reports/definitions/{id}", DefinitionGet)
	rep().Patch("/reports/definitions/{id}", DefinitionPatch)
	rep().Delete("/reports/definitions/{id}", DefinitionDelete)

	// schedules
	rep().Get("/reports/schedules", SchedulesList)
	rep(idem).Post("/reports/schedules", ScheduleCreate)
	rep().Get("/reports/schedules/{id}", ScheduleGet)
	rep().Patch("/reports/schedules/{id}", SchedulePatch)
	rep().Delete("/reports/schedules/{id}", ScheduleDelete)
	rep(idem, limit("report-run", 30)).Post("/reports/schedules/{id}/run", ScheduleRunNow)
	rep().Get("/reports/schedules/{id}/runs", ScheduleRuns)

	// audit viewer. Core owns GET /admin/audit and /admin/audit/verify; these are the enriched
	// variants plus the export that core does not provide.
	aud().Get("/reports/audit", AuditSearch)
	aud().Get("/reports/audit/verify", AuditVerify)
	aud(limit("audit-export", 6)).Get("/audit/export", AuditExport)
	aud(limit("audit-export", 6)).Get("/reports/audit/export", AuditExport)

	// dashboards
	adm("dashboard:read").Get("/dashboard", AdminDashboard)
	core.WithPerm(core.Me(r), core.PermMeAccess).Get("/dashboard", MeDashboard)
}
