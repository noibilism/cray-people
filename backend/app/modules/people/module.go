// Package people owns the employee record end to end: employees, extended profile, documents, bank details,
// employment history, change requests, directory, org chart, team views and the admin people console APIs.
package people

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
func (*Module) Name() string { return "people" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	// ---- employee self service: always the caller's own record ----
	me := core.Me(r)
	me.Get("/profile", GetMyProfile)
	me.Patch("/profile", PatchMyProfile)
	me.Get("/documents", ListMyDocuments)
	me.Middleware(core.RateLimit("people-upload", 30, time.Minute)).Post("/documents", UploadMyDocument)
	me.Get("/documents/{id}/download", DownloadMyDocument)
	me.Delete("/documents/{id}", DeleteMyDocument)
	me.Get("/bank", GetMyBank)
	me.Get("/change-requests", ListMyChangeRequests)
	me.Middleware(core.Idempotent(false)).Post("/change-requests", CreateMyChangeRequest)
	me.Post("/change-requests/{id}/cancel", CancelMyChangeRequest)

	// ---- shared reads for every signed in employee: public fields only ----
	pub := core.Authed(r).Middleware(core.RateLimit("people-search", 240, time.Minute))
	pub.Get("/directory", Directory)
	pub.Get("/directory/{id}", DirectoryGet)
	pub.Get("/org-chart", OrgChart)

	// ---- managers: direct reports only ----
	team := core.Team(r)
	team.Get("", TeamList)
	team.Get("/{id}/summary", TeamSummary)

	// ---- admin console ----
	a := core.Admin(r)
	read := core.WithPerm(a, "people:read")
	write := core.WithPerm(a, "people:write")
	idem := core.Idempotent(false)

	read.Get("/people", AdminList)
	read.Middleware(core.RateLimit("people-export", 20, time.Minute)).Get("/people/export", AdminExport)
	read.Get("/people/views", ListSavedViews)
	read.Post("/people/views", SaveView)
	read.Delete("/people/views/{id}", DeleteView)
	read.Get("/people/{id}", AdminGet)
	read.Get("/people/{id}/history", AdminHistory)
	read.Get("/people/{id}/documents/{docId}/download", AdminDownloadDocument)

	write.Post("/people/work-email/suggest", SuggestWorkEmail)
	write.Middleware(idem).Post("/people", AdminCreate)
	write.Middleware(core.RateLimit("people-import", 20, time.Minute)).Post("/people/import", AdminImport)
	write.Patch("/people/{id}", AdminPatch)
	write.Patch("/people/{id}/profile", AdminPatchProfile)
	write.Put("/people/{id}/bank", AdminSetBank)
	write.Middleware(idem).Post("/people/{id}/transfer", AdminTransfer)
	write.Middleware(idem).Post("/people/{id}/promote", AdminPromote)
	write.Middleware(idem).Post("/people/{id}/terminate", AdminTerminate)
	write.Middleware(core.RateLimit("people-invite", 30, time.Minute), core.Idempotent(true)).Post("/people/{id}/invite", AdminInvite) // rotates a login credential: a key is mandatory (SEC2-003)
	write.Post("/people/{id}/history/{hid}/cancel", AdminCancelScheduled)
	write.Middleware(core.Idempotent(false)).Post("/people/{id}/history", AdminAddHistoryNote)
	write.Middleware(idem).Post("/people/{id}/dependants", AdminAddDependant)
	write.Delete("/people/{id}/dependants/{depId}", AdminRemoveDependant)
	write.Delete("/people/{id}/documents/{docId}", AdminDeleteDocument)
	write.Middleware(core.RateLimit("people-upload", 60, time.Minute)).Post("/people/{id}/documents", AdminUploadDocument)
	write.Post("/people/{id}/onboarding/retry", AdminRetryOnboarding)
	write.Post("/people/{id}/documents/{docId}/verify", AdminVerifyDocument)
	write.Post("/people/{id}/documents/{docId}/reject", AdminRejectDocument)

	core.WithPerm(a, "people:reveal").Post("/people/{id}/reveal", AdminReveal)

	write.Get("/change-requests", AdminListChangeRequests)
	write.Middleware(idem).Post("/change-requests", AdminCreateChangeRequest)
	write.Middleware(idem).Post("/change-requests/{id}/approve", AdminApproveChangeRequest)
	write.Middleware(idem).Post("/change-requests/{id}/reject", AdminRejectChangeRequest)
}
