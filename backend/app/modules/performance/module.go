// Package performance implements review cycles, goals/OKRs, reviews with calibration, feedback and
// 1:1 notes. Ratings, review text, feedback and 1:1 notes live in sensitive RLS tables.
package performance

import (
	"embed"
	"io/fs"
	"time"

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
func (*Module) Name() string { return "performance" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	// employee self service
	me := core.Me(r)
	me.Get("/performance", MyPerformance)
	me.Get("/goals", MyGoals)
	me.Middleware(core.Idempotent(false)).Post("/goals", CreateGoal)
	me.Patch("/goals/{id}", PatchGoal)
	me.Get("/feedback", MyFeedback)
	me.Middleware(core.RateLimit("perf-feedback", 40, time.Hour)).Middleware(core.Idempotent(false)).Post("/feedback", GiveFeedback)
	me.Middleware(core.Idempotent(false)).Post("/reviews/{id}/self", SubmitSelfReview)
	me.Get("/one-on-ones", MyOneOnOnes)

	// 1:1 detail and notes: the two parties only (checked in the handler, anyone else gets 404)
	core.Authed(r).Get("/one-on-ones/{id}", GetOneOnOne)
	core.Authed(r).Middleware(core.Idempotent(false)).Post("/one-on-ones/{id}/notes", AddOneOnOneNote)

	// managers: direct reports only
	t := core.Team(r)
	t.Get("/reviews", TeamReviews)
	t.Middleware(core.Idempotent(false)).Post("/reviews/{id}/manager", SubmitManagerReview)
	t.Get("/goals", TeamGoals)
	t.Get("/feedback", TeamFeedback)
	t.Get("/one-on-ones", TeamOneOnOnes)
	t.Middleware(core.Idempotent(false)).Post("/one-on-ones", CreateOneOnOne)

	// admin: performance:manage
	a := core.WithPerm(core.Admin(r), "performance:manage")
	a.Get("/performance/cycles", AdminListCycles)
	a.Middleware(core.Idempotent(false)).Post("/performance/cycles", AdminCreateCycle)
	a.Get("/performance/cycles/{id}", AdminGetCycle)
	a.Patch("/performance/cycles/{id}", AdminPatchCycle)
	a.Post("/performance/cycles/{id}/open", AdminOpenCycle)
	a.Post("/performance/cycles/{id}/close", AdminCloseCycle)
	a.Post("/performance/cycles/{id}/phase", AdminAdvancePhase)
	a.Get("/performance/calibration", AdminCalibration)
	a.Post("/performance/calibration/{id}/rating", AdminSetRating)
	a.Get("/performance/calibration/{id}/history", AdminRatingHistory)
	a.Get("/performance/completion", AdminCompletion)
}

// SeedOrder places the seed after people (100) and core.
func (*Module) SeedOrder() int { return 500 }
