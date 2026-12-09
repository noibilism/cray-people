// Package career implements Career and Growth (v1): job families, one ladder of levels (titles live inside grades),
// competencies per family and grade, HR mapping of employees to a family and level, and individual development plans
// with up to four goals that can point at published courses and the employee's own performance goals.
//
// Privacy: a plan belongs to its employee. Their managers (the reporting line above them) and HR inside the entity
// scope of career:manage can read it, and each such view is audited (one row per actor, employee and hour). The manager's
// readiness indicator is advisory and is never part of a /me response. Nothing here changes pay or title.
package career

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
func (*Module) Name() string { return "career" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// SeedOrder runs the seed before every module that reads the grade list (people 100, timeoff, payroll pay scales, benefits):
// the seed adds grades, and a module seeded earlier would otherwise see a different grade list when it is run again.
func (*Module) SeedOrder() int { return 50 }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	idem := core.Idempotent(false)

	// employee self service: own record only
	me := core.Me(r)
	me.Get("/career", MyCareer)
	me.Get("/career/checkins", MyCheckins)
	me.Middleware(idem).Post("/career/plan/checkins/{period}/confirm", MyConfirmCheckin)
	me.Middleware(idem).Post("/career/plan", MyCreatePlan)
	me.Middleware(idem).Patch("/career/plan", MyPatchPlan)
	me.Middleware(core.RateLimit("career-comment", 60, time.Hour), idem).Post("/career/plan/comments", MyPlanComment)
	me.Middleware(idem).Post("/career/plan/goals", MyAddGoal)
	me.Middleware(idem).Patch("/career/plan/goals/{id}", MyPatchGoal)
	me.Middleware(idem).Delete("/career/plan/goals/{id}", MyDeleteGoal)
	me.Middleware(core.RateLimit("career-comment", 60, time.Hour), idem).Post("/career/plan/goals/{id}/comments", MyGoalComment)

	// managers: the people below them in the reporting line
	t := core.Team(r)
	t.Get("/career", TeamCareer)
	t.Get("/career/{employee_id}", TeamEmployeeCareer)
	t.Get("/career/{employee_id}/checkins", TeamCheckins)
	t.Middleware(idem).Post("/career/{employee_id}/plan/checkins/{period}/confirm", TeamConfirmCheckin)
	t.Middleware(idem).Post("/career/{employee_id}/plan", TeamCreatePlan)
	t.Middleware(idem).Post("/career/{employee_id}/plan/goals", TeamAddGoal)
	t.Middleware(idem).Post("/career/{employee_id}/plan/goals/{goal_id}/agree", TeamAgreeGoal)
	t.Middleware(core.RateLimit("career-comment", 60, time.Hour), idem).Post("/career/{employee_id}/plan/comments", TeamPlanComment)
	t.Middleware(core.RateLimit("career-comment", 60, time.Hour), idem).Post("/career/{employee_id}/plan/goals/{goal_id}/comments", TeamGoalComment)

	// admin: career:manage (entity scope is applied in every handler)
	a := core.WithPerm(core.Admin(r), permManage)
	a.Get("/career/families", AdminFamilies)
	a.Middleware(idem).Post("/career/families", AdminCreateFamily)
	a.Middleware(idem).Patch("/career/families/{id}", AdminPatchFamily)
	a.Middleware(idem).Delete("/career/families/{id}", AdminArchiveFamily)
	a.Get("/career/levels", AdminLevels)
	a.Middleware(idem).Post("/career/levels", AdminCreateLevel)
	a.Middleware(idem).Patch("/career/levels/{id}", AdminPatchLevel)
	a.Get("/career/competencies", AdminCompetencies)
	a.Middleware(idem).Post("/career/competencies", AdminCreateCompetency)
	a.Middleware(idem).Patch("/career/competencies/{id}", AdminPatchCompetency)
	a.Middleware(idem).Delete("/career/competencies/{id}", AdminDeleteCompetency)
	a.Get("/career/level-notes", AdminLevelNotes)
	a.Middleware(idem).Put("/career/level-notes", AdminPutLevelNote)
	a.Get("/career/people", AdminPeople)
	a.Middleware(idem).Post("/career/map", AdminMap)
	a.Get("/career/employees/{id}", AdminEmployee)
	a.Get("/career/employees/{id}/checkins", AdminCheckins)
	a.Middleware(idem).Post("/career/employees/{id}/checkins/{period}/hr-confirm", AdminHRConfirmCheckin)
	a.Get("/career/coverage", AdminCoverage)
	a.Get("/career/settings", AdminSettings)
	a.Middleware(idem).Put("/career/settings", AdminPutSettings)
}
