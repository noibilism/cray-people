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
	a := core.WithPerm(core.Admin(r), "lifecycle:manage")
	w := a.Middleware(core.Idempotent(false))

	a.Get("/lifecycle/templates", ListTemplates)
	w.Post("/lifecycle/templates", CreateTemplate)
	a.Get("/lifecycle/templates/{id}", GetTemplate)
	w.Patch("/lifecycle/templates/{id}", PatchTemplate)

	a.Get("/onboarding", ListOnboarding)
	a.Get("/onboarding/{id}", GetOnboarding)
	w.Post("/onboarding/{id}/tasks/{taskId}/complete", CompleteOnboardingTask)

	a.Get("/offboarding", ListOffboarding)
	w.Post("/offboarding", StartOffboarding)
	a.Get("/offboarding/{id}", GetOffboarding)
	w.Post("/offboarding/{id}/tasks/{taskId}/complete", CompleteOffboardingTask)
	w.Post("/offboarding/{id}/revoke-access", RevokeAccess)
	w.Post("/offboarding/{id}/final-pay", SetFinalPay)
	w.Post("/offboarding/{id}/exit-interview", RecordExitInterview)
	w.Post("/offboarding/{id}/handover", SetHandover)

	me := core.Me(r)
	me.Get("/onboarding", MyOnboarding)
	me.Middleware(core.Idempotent(false)).Post("/onboarding/tasks/{taskId}/complete", CompleteMyTask)

	team := core.Team(r)
	team.Get("/onboarding", TeamOnboarding)
	team.Get("/onboarding/{id}", TeamOnboardingDetail)
	team.Middleware(core.Idempotent(false)).Post("/onboarding/{id}/tasks/{taskId}/complete", CompleteTeamTask)

	startJobsFromEnv()
}
