// Package assets is the device inventory module: assets, assignment ledger, employee acknowledgement,
// issue reports, leaver recovery report, stocktakes and CSV import.
package assets

import (
	"time"

	"embed"
	"io/fs"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

const minute = time.Minute

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module and core.Seeder.
type Module struct{}

// New returns the module and subscribes to the events it consumes.
func New() *Module {
	subscribe()
	return &Module{}
}

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "assets" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	// Every route gets a freshly built middleware chain: goravel's Group.Middleware appends to a shared
	// slice, so derived routers must never be kept and reused.
	me := func(mw ...contractshttp.Middleware) route.Router { return core.Me(r).Middleware(mw...) }
	adm := func(mw ...contractshttp.Middleware) route.Router {
		return core.WithPerm(core.Admin(r), "assets:manage").Middleware(mw...)
	}
	idem := core.Idempotent(false)

	// employee self service: always the caller's own devices
	me().Get("/devices", MyDevices)
	me(idem, core.RateLimit("device-ack", 30, minute)).Post("/devices/{id}/acknowledge", MyDeviceAcknowledge)
	me(idem, core.RateLimit("device-issue", 10, minute)).Post("/devices/{id}/report-issue", MyDeviceReportIssue)

	// admin: assets:manage on every route (deny by default)
	adm().Get("/assets", AdminList)
	adm(idem).Post("/assets", AdminCreate)
	adm(core.RateLimit("asset-import", 10, minute)).Post("/assets/import", AdminImport)
	adm().Get("/assets/unreturned", AdminUnreturned)
	adm().Get("/assets/issues", AdminIssues)
	adm(idem).Post("/assets/issues/{id}/resolve", AdminResolveIssue)
	adm().Get("/assets/stocktakes", AdminStocktakes)
	adm(idem).Post("/assets/stocktakes", AdminStocktakeStart)
	adm().Get("/assets/stocktakes/{id}", AdminStocktakeGet)
	adm().Get("/assets/stocktakes/{id}/items", AdminStocktakeItems)
	adm().Post("/assets/stocktakes/{id}/scan", AdminStocktakeScan)
	adm(idem).Post("/assets/stocktakes/{id}/complete", AdminStocktakeComplete)
	adm(idem).Post("/assets/stocktakes/{id}/cancel", AdminStocktakeCancel)
	adm().Get("/assets/{id}", AdminGet)
	adm().Get("/assets/{id}/history", AdminHistory)
	adm().Patch("/assets/{id}", AdminPatch)
	// assignment and lifecycle changes accept an Idempotency-Key (they provision access to equipment)
	adm(idem).Post("/assets/{id}/assign", AdminAssign)
	adm(idem).Post("/assets/{id}/return", AdminReturn)
	adm(idem).Post("/assets/{id}/retire", AdminRetire)
	adm(idem).Post("/assets/{id}/repair", AdminRepair)
	adm(idem).Post("/assets/{id}/restore", AdminRestore)
	adm(idem).Post("/assets/{id}/lost", AdminLost)
}
