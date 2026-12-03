// Package recruitment is the applicant tracking module: vacancies, the public careers API,
// applications moving through a configurable pipeline, notes, scorecards, interviews, offers,
// hiring and candidate data retention. See docs/modules/recruitment.md.
package recruitment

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

// New returns the module and links the cross module event handlers.
func New() *Module {
	subscribeEvents()
	return &Module{}
}

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "recruitment" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	idem := core.Idempotent(false)

	// public careers site: tenant by slug, no login
	pub := core.Public(r)
	pub.Get("/vacancies", PublicVacancyList)
	pub.Get("/vacancies/{id}", PublicVacancyGet)
	pub.Middleware(core.RateLimit("careers-apply", applyPerIPPerHour, time.Hour)).Post("/vacancies/{id}/apply", PublicApply)

	// recruiters: recruit:read for views, recruit:write for every mutation
	a := core.WithPerm(core.Admin(r), permRead)
	w := core.WithPerm(core.Admin(r), permWrite)
	a.Get("/recruitment/vacancies", AdminVacancyList)
	w.Middleware(idem).Post("/recruitment/vacancies", AdminVacancyCreate)
	a.Get("/recruitment/vacancies/{id}", AdminVacancyGet)
	w.Middleware(idem).Patch("/recruitment/vacancies/{id}", AdminVacancyPatch)
	w.Middleware(idem).Post("/recruitment/vacancies/{id}/publish", AdminVacancyPublish)
	w.Middleware(idem).Post("/recruitment/vacancies/{id}/close", AdminVacancyClose)

	a.Get("/recruitment/stages", AdminStagesGet)
	w.Middleware(idem).Patch("/recruitment/stages", AdminStagesPatch)

	a.Get("/recruitment/applications", AdminApplicationList)
	a.Get("/recruitment/applications/{id}", AdminApplicationGet)
	a.Get("/recruitment/applications/{id}/cv", AdminApplicationCV)
	w.Middleware(idem).Post("/recruitment/applications/{id}/move", AdminApplicationMove)
	w.Middleware(idem).Post("/recruitment/applications/{id}/notes", AdminApplicationNote)
	w.Middleware(idem).Post("/recruitment/applications/{id}/scorecards", AdminScorecardCreate)
	w.Middleware(idem).Patch("/recruitment/applications/{id}/scorecards/{sid}", AdminScorecardPatch)
	w.Middleware(idem).Post("/recruitment/applications/{id}/interviews", AdminInterviewCreate)
	w.Middleware(idem).Patch("/recruitment/applications/{id}/interviews/{iid}", AdminInterviewPatch)
	w.Middleware(idem).Post("/recruitment/applications/{id}/offer", AdminOfferCreate)
	w.Middleware(idem).Post("/recruitment/applications/{id}/offer/send", AdminOfferSend)
	w.Middleware(idem).Post("/recruitment/applications/{id}/offer/accept", AdminOfferAccept)
	w.Middleware(idem).Post("/recruitment/applications/{id}/offer/decline", AdminOfferDecline)
	w.Middleware(idem).Post("/recruitment/applications/{id}/offer/withdraw", AdminOfferWithdraw)
	w.Middleware(idem).Post("/recruitment/applications/{id}/hire", AdminApplicationHire)

	a.Get("/recruitment/funnel", AdminFunnel)
	a.Get("/recruitment/compare", AdminCompare)

	w.Middleware(idem).Post("/recruitment/candidates/{id}/anonymise", AdminCandidateAnonymise)
	w.Middleware(idem).Post("/recruitment/candidates/{id}/retention", AdminCandidateRetention)
	w.Middleware(idem).Post("/recruitment/retention/run", AdminRetentionRun)
}
