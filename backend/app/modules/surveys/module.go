// Package surveys implements pulse, engagement and eNPS surveys with an anonymity guarantee: an
// anonymous response never stores who answered, and results below the minimum cohort are suppressed.
package surveys

import (
	"embed"
	"io/fs"
	"time"

	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "surveys" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// SeedOrder places survey seeds after the people data they need.
func (*Module) SeedOrder() int { return 650 }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	core.Me(r).Get("/surveys", MyList)
	au := core.Authed(r)
	au.Get("/surveys/{id}", MyGet)
	au.Middleware(core.Idempotent(false)).Middleware(core.RateLimit("survey-respond", 60, time.Hour)).Post("/surveys/{id}/respond", Respond)

	a := core.WithPerm(core.Admin(r), "surveys:manage")
	a.Get("/surveys", AdminList)
	a.Middleware(core.Idempotent(false)).Post("/surveys", AdminCreate)
	a.Get("/surveys/enps", AdminENPS)
	a.Get("/surveys/{id}", AdminGet)
	a.Patch("/surveys/{id}", AdminPatch)
	a.Middleware(core.Idempotent(false)).Post("/surveys/{id}/launch", AdminLaunch)
	a.Middleware(core.Idempotent(false)).Post("/surveys/{id}/close", AdminClose)
	a.Get("/surveys/{id}/results", AdminResults)
}
