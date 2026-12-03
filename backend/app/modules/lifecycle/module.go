// Package lifecycle owns onboarding and offboarding: templates, per employee cases and their task checklists,
// asset recovery, exit interview and final pay flags, and the 90 day retention job. It talks to the integrations
// module through events (provisioning.requested, provisioning.action.done) and its exported read functions only.
package lifecycle

import (
	"embed"
	"io/fs"

	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module and core.Seeder.
type Module struct{}

// New returns the module and wires its event subscriptions (once per process).
func New() *Module {
	subscribe()
	return &Module{}
}

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "lifecycle" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	// goravel appends Middleware to a shared slice: build a fresh chain per route (docs/CORE-REQUESTS.md).
	fresh := func() route.Router { return core.WithPerm(core.Admin(r), "lifecycle:manage") }
	a := fresh()
	idem := func() route.Router { return fresh().Middleware(core.Idempotent(false)) }
	// offboarding start, access revocation and final pay: a key is mandatory (SEC-003).
	must := func() route.Router { return fresh().Middleware(core.Idempotent(true)) }

	a.Get("/lifecycle/templates", ListTemplates)
	idem().Post("/lifecycle/templates", CreateTemplate)
	a.Get("/lifecycle/templates/{id}", GetTemplate)
	idem().Patch("/lifecycle/templates/{id}", PatchTemplate)

	a.Get("/onboarding", ListOnboarding)
	a.Get("/onboarding/{id}", GetOnboarding)
	idem().Post("/onboarding/{id}/tasks/{taskId}/complete", CompleteOnboardingTask)

	a.Get("/offboarding", ListOffboarding)
	must().Post("/offboarding", StartOffboarding)
	a.Get("/offboarding/{id}", GetOffboarding)
	idem().Post("/offboarding/{id}/tasks/{taskId}/complete", CompleteOffboardingTask)
	must().Post("/offboarding/{id}/revoke-access", RevokeAccess)
	must().Post("/offboarding/{id}/final-pay", SetFinalPay)
	idem().Post("/offboarding/{id}/exit-interview", RecordExitInterview)
	idem().Post("/offboarding/{id}/handover", SetHandover)

	me := core.Me(r)
	me.Get("/onboarding", MyOnboarding)
	me.Middleware(core.Idempotent(false)).Post("/onboarding/tasks/{taskId}/complete", CompleteMyTask)

	team := core.Team(r)
	team.Get("/onboarding", TeamOnboarding)
	team.Get("/onboarding/{id}", TeamOnboardingDetail)
	team.Middleware(core.Idempotent(false)).Post("/onboarding/{id}/tasks/{taskId}/complete", CompleteTeamTask)

	startJobsFromEnv()
}
