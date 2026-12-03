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

	// recruiters: recruit:read is the only recruitment permission in the catalogue (see CORE-REQUESTS.md)
	a := core.WithPerm(core.Admin(r), permRead)
	a.Get("/recruitment/vacancies", AdminVacancyList)
	a.Middleware(idem).Post("/recruitment/vacancies", AdminVacancyCreate)
	a.Get("/recruitment/vacancies/{id}", AdminVacancyGet)
	a.Middleware(idem).Patch("/recruitment/vacancies/{id}", AdminVacancyPatch)
	a.Middleware(idem).Post("/recruitment/vacancies/{id}/publish", AdminVacancyPublish)
	a.Middleware(idem).Post("/recruitment/vacancies/{id}/close", AdminVacancyClose)

	a.Get("/recruitment/stages", AdminStagesGet)
	a.Middleware(idem).Patch("/recruitment/stages", AdminStagesPatch)

	a.Get("/recruitment/applications", AdminApplicationList)
	a.Get("/recruitment/applications/{id}", AdminApplicationGet)
	a.Get("/recruitment/applications/{id}/cv", AdminApplicationCV)
	a.Middleware(idem).Post("/recruitment/applications/{id}/move", AdminApplicationMove)
	a.Middleware(idem).Post("/recruitment/applications/{id}/notes", AdminApplicationNote)
	a.Middleware(idem).Post("/recruitment/applications/{id}/scorecards", AdminScorecardCreate)
	a.Middleware(idem).Patch("/recruitment/applications/{id}/scorecards/{sid}", AdminScorecardPatch)
	a.Middleware(idem).Post("/recruitment/applications/{id}/interviews", AdminInterviewCreate)
	a.Middleware(idem).Patch("/recruitment/applications/{id}/interviews/{iid}", AdminInterviewPatch)
	a.Middleware(idem).Post("/recruitment/applications/{id}/offer", AdminOfferCreate)
	a.Middleware(idem).Post("/recruitment/applications/{id}/offer/send", AdminOfferSend)
	a.Middleware(idem).Post("/recruitment/applications/{id}/offer/accept", AdminOfferAccept)
	a.Middleware(idem).Post("/recruitment/applications/{id}/offer/decline", AdminOfferDecline)
	a.Middleware(idem).Post("/recruitment/applications/{id}/offer/withdraw", AdminOfferWithdraw)
	a.Middleware(idem).Post("/recruitment/applications/{id}/hire", AdminApplicationHire)

	a.Get("/recruitment/funnel", AdminFunnel)
	a.Get("/recruitment/compare", AdminCompare)

	a.Middleware(idem).Post("/recruitment/candidates/{id}/anonymise", AdminCandidateAnonymise)
	a.Middleware(idem).Post("/recruitment/candidates/{id}/retention", AdminCandidateRetention)
	a.Middleware(idem).Post("/recruitment/retention/run", AdminRetentionRun)
}
