// Package expenses is the expense claims module: categories, policy limits,
// claims with lines and receipts, server computed flags, the manager then finance
// approval chain, batch payout and the ledger seam. See docs/modules/expenses.md.
package expenses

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
func (*Module) Name() string { return "expenses" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	idem := core.Idempotent(false)

	// employee self service
	core.Authed(r).Get("/expense-policy", ExpensePolicy)
	me := core.Me(r)
	me.Get("/expenses", MeList)
	me.Middleware(idem).Post("/expenses", MeCreate)
	me.Get("/expenses/{id}", MeGet)
	me.Middleware(idem).Patch("/expenses/{id}", MePatch)
	me.Middleware(idem).Post("/expenses/{id}/submit", MeSubmit)
	me.Middleware(idem).Post("/expenses/{id}/withdraw", MeWithdraw)
	me.Middleware(core.RateLimit("expense-receipt", 60, time.Minute)).Post("/expenses/{id}/receipts", MeReceiptUpload)
	me.Get("/expenses/{id}/receipts/{rid}", MeReceiptGet)
	me.Delete("/expenses/{id}/receipts/{rid}", MeReceiptDelete)

	// line managers (direct reports only)
	team := core.Team(r)
	team.Get("/expenses", TeamList)
	team.Get("/expenses/{id}", TeamGet)
	team.Get("/expenses/{id}/receipts/{rid}", TeamReceiptGet)
	team.Middleware(idem).Post("/expenses/{id}/approve", TeamApprove)
	team.Middleware(idem).Post("/expenses/{id}/reject", TeamReject)
	team.Middleware(idem).Post("/expenses/{id}/request-info", TeamRequestInfo)

	// finance and HR admin
	admin := core.Admin(r)
	approve := core.WithPerm(admin, "expenses:approve")
	approve.Get("/expenses", AdminQueue)
	approve.Middleware(core.Idempotent(true)).Post("/expenses/batch-pay", AdminBatchPay)
	approve.Middleware(idem).Post("/expenses/{id}/approve", AdminApprove)
	approve.Middleware(idem).Post("/expenses/{id}/reject", AdminReject)
	approve.Middleware(idem).Post("/expenses/{id}/request-info", AdminRequestInfo)

	read := core.WithPerm(admin, "expenses:read")
	read.Get("/expenses/history", AdminHistory)
	read.Get("/expenses/stats", AdminStats)
	read.Get("/expenses/{id}", AdminGet)
	read.Get("/expenses/{id}/receipts/{rid}", AdminReceiptGet)

	policy := core.WithPerm(admin, "expenses:policy")
	policy.Get("/expenses/policy", AdminPolicyGet)
	policy.Middleware(idem).Patch("/expenses/policy", AdminPolicyPatch)
	policy.Get("/expenses/categories", AdminCategories)
	policy.Middleware(idem).Post("/expenses/categories", AdminCategoryCreate)
	policy.Middleware(idem).Patch("/expenses/categories/{id}", AdminCategoryPatch)
}
