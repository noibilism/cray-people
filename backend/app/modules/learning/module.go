// Package learning implements the LMS: courses with video, document, SCORM-lite and text lessons,
// validated and scanned content upload served through short lived signed URLs, quizzes graded on the
// server, assignments fanned out by an idempotent worker, certificates with a public verification
// endpoint, and the compliance figures behind the heatmap.
package learning

import (
	"context"
	"embed"
	"io/fs"
	"sync"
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
func (*Module) Name() string { return "learning" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// SeedOrder places the seed after people (100) and before the cross cutting dashboards.
func (*Module) SeedOrder() int { return 550 }

var startOnce sync.Once

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware) and starts the
// assignment fan-out worker (not in tests, where fan-out is run explicitly).
func (*Module) Register(r route.Router) {
	// employee
	au := core.Authed(r)
	au.Get("/learning/catalogue", Catalogue)
	au.Get("/learning/courses/{id}", GetCourse)
	au.Middleware(core.Idempotent(false)).Post("/learning/courses/{id}/enrol", Enrol)
	au.Middleware(core.Idempotent(false)).Post("/learning/lessons/{id}/progress", LessonProgress)
	au.Middleware(core.Idempotent(false)).Post("/learning/quizzes/{id}/attempt", Attempt)
	me := core.Me(r)
	me.Get("/learning", MyLearning)
	me.Get("/certificates/{id}", MyCertificate)

	// public: signed content and certificate verification
	pub := core.Public(r)
	pub.Get("/learning/files/{token}", ServeFile)
	pub.Middleware(core.RateLimit("learning-verify", 30, time.Minute)).Get("/learning/certificates/{code}", VerifyCertificate)

	// admin (learning:manage)
	a := core.WithPerm(core.Admin(r), adminPerm)
	a.Get("/learning/courses", AdminListCourses)
	a.Middleware(core.Idempotent(false)).Post("/learning/courses", AdminCreateCourse)
	a.Get("/learning/courses/{id}", AdminGetCourse)
	a.Patch("/learning/courses/{id}", AdminPatchCourse)
	a.Middleware(core.Idempotent(false)).Post("/learning/courses/{id}/content", AdminUploadContent)
	a.Get("/learning/courses/{id}/stats", AdminCourseStats)
	a.Middleware(core.Idempotent(false)).Post("/learning/assignments", AdminAssign)
	a.Get("/learning/assignments", AdminListAssignments)
	a.Get("/learning/compliance", AdminCompliance)
	a.Get("/learning/compliance/expiring", AdminExpiring)

	startOnce.Do(func() {
		if core.Env("APP_ENV", "production") != "test" {
			StartWorker(context.Background())
		}
	})
}
