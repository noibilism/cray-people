// Package content is the intranet module: news, the social feed, policies and documents with
// acknowledgements, signed file downloads and the global search. It also owns the notification fan-out
// for domain events. See docs/modules/content.md.
package content

import (
	"context"
	"embed"
	"io/fs"
	"os"
	"time"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module and core.Seeder.
type Module struct{}

// New returns the module and wires its event subscribers.
func New() *Module {
	subscribe()
	return &Module{}
}

// Name is the module key.
func (*Module) Name() string { return "content" }

// Migrations returns the embedded migrations.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the routes. r is /api/v1 with no auth: compose with core helpers.
func (*Module) Register(r route.Router) {
	if os.Getenv("APP_ENV") != "test" && os.Getenv("CONTENT_JOBS") != "false" {
		StartJobs(context.Background())
	}
	// Every route gets a freshly built middleware chain: goravel's Group.Middleware appends to a shared
	// slice, so derived routers must never be kept and reused.
	emp := func(mw ...contractshttp.Middleware) route.Router { return core.Authed(r).Middleware(mw...) }
	adm := func(mw ...contractshttp.Middleware) route.Router {
		return core.WithPerm(core.Admin(r), "content:manage").Middleware(mw...)
	}
	idem := core.Idempotent(false)
	limit := func(name string, n int) contractshttp.Middleware { return core.RateLimit(name, n, time.Minute) }

	// ---- employee side: any authenticated user of the tenant; data is filtered by audience ----
	emp().Get("/news", News)
	emp().Get("/news/categories", Categories)
	emp().Get("/news/{id}", GetNews)

	emp().Get("/feed", Feed)
	emp().Get("/feed/widgets", Widgets)
	emp(idem, limit("feed-post", 20)).Post("/feed/posts", CreatePost)
	emp(limit("feed-react", 120)).Post("/feed/posts/{id}/react", React)
	emp(limit("feed-comment", 30)).Post("/feed/posts/{id}/comment", Comment)
	emp().Get("/feed/posts/{id}/comments", Comments)
	emp(limit("feed-vote", 60)).Post("/feed/posts/{id}/vote", Vote)
	emp(limit("feed-report", 20)).Post("/feed/posts/{id}/report", ReportPost)
	emp(limit("feed-report", 20)).Post("/feed/comments/{id}/report", ReportComment)
	emp().Delete("/feed/posts/{id}", DeleteOwnPost)
	emp().Delete("/feed/comments/{id}", DeleteOwnComment)

	emp().Get("/policies", Policies)
	emp().Get("/policies/{id}", GetPolicy)
	emp(idem, limit("policy-ack", 30)).Post("/policies/{id}/acknowledge", Acknowledge)
	emp(limit("file-download", 60)).Get("/files/policies/{id}", DownloadFile)

	emp(SearchRateLimit()).Get("/search", Search)

	// ---- admin: content:manage, deny by default ----
	adm().Get("/news", AdminList)
	adm(idem).Post("/news", AdminCreate)
	adm().Get("/news/categories", Categories)
	adm(idem).Post("/news/categories", AdminCategoryCreate)
	adm().Patch("/news/categories/{id}", AdminCategoryPatch)
	adm().Delete("/news/categories/{id}", AdminCategoryDelete)
	adm().Get("/news/{id}", AdminGet)
	adm().Patch("/news/{id}", AdminPatch)
	adm().Delete("/news/{id}", AdminDelete)

	adm().Get("/policies", AdminPolicies)
	adm(idem).Post("/policies", AdminPolicyCreate)
	adm().Get("/policies/{id}", AdminPolicyGet)
	adm().Patch("/policies/{id}", AdminPolicyPatch)
	adm().Delete("/policies/{id}", AdminPolicyDelete)
	adm(limit("policy-upload", 20)).Post("/policies/{id}/file", AdminPolicyFile)
	adm().Get("/policies/{id}/acknowledgements", AdminPolicyAcks)
	adm(limit("policy-remind", 10)).Post("/policies/{id}/remind", AdminPolicyRemind)

	adm().Get("/feed/posts", AdminPosts)
	adm().Patch("/feed/posts/{id}", AdminPinPost)
	adm().Post("/feed/posts/{id}/remove", AdminRemovePost)
	adm().Post("/feed/posts/{id}/restore", AdminRestorePost)
	adm().Delete("/feed/comments/{id}", AdminRemoveComment)
	adm().Get("/feed/reports", AdminReports)
	adm().Post("/feed/reports/{id}/resolve", AdminResolveReport)
}

// SeedOrder places content seeds after core data and the people foundation.
func (*Module) SeedOrder() int { return 900 }
