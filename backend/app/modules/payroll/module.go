// Package payroll owns pay groups, salary structures, pay profiles, payroll runs (draft to paid with maker-checker),
// loans, bonuses, files, employee payslips and the ledger outbox. It uses app/lib/payengine for all calculation.
package payroll

import (
	"context"
	"embed"
	"io/fs"

	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module.
type Module struct{}

// New returns the module.
func New() *Module {
	subscribePayOnHire()
	return &Module{}
}

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "payroll" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// SeedOrder places payroll after people (100) and the other foundation seeds.
func (*Module) SeedOrder() int { return 250 }

// Seed inserts demo payroll data for a tenant (idempotent).
func (*Module) Seed(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
	return seedPayroll(ctx, tx, sc)
}

// Register mounts the routes. r is /api/v1 with no auth: every route states its permission.
func (*Module) Register(r route.Router) {
	autoStart()
	idem := core.Idempotent(false)

	// employee self service (own payslips only, locked until pay day)
	me := core.Me(r)
	me.Get("/payslips", ListMyPayslips)
	me.Get("/payslips/{id}", GetMyPayslip)
	me.Get("/payslips/{id}/pdf", GetMyPayslipPDF)
	me.Get("/pay-summary", GetMyPaySummary)

	// payroll:read
	rd := core.WithPerm(core.Admin(r), "payroll:read")
	rd.Get("/payroll/runs", ListRuns)
	rd.Get("/payroll/runs/{id}", GetRun)
	rd.Get("/payroll/runs/{id}/lines", ListLines)
	rd.Get("/payroll/runs/{id}/variance", GetVariance)
	rd.Get("/payroll/runs/{id}/inputs", ListRunInputs)
	rd.Get("/payroll/runs/{id}/files/{kind}", GetFile)
	rd.Middleware(core.Idempotent(true)).Post("/payroll/runs/{id}/files/{kind}/link", CreateFileLink) // mints a signed download link: a key is mandatory (SEC2-003)
	rd.Get("/payroll/files/{file_id}/download", DownloadFile)
	rd.Get("/payroll/pay-groups", ListPayGroups)
	rd.Get("/payroll/structures", ListStructures)
	rd.Get("/payroll/components", ListComponents)
	rd.Get("/payroll/pay-scales", ListPayScales)
	rd.Get("/payroll/pay-scales/resolve", ResolvePayScale)
	rd.Get("/payroll/bonuses", ListBonuses)
	rd.Get("/payroll/deductions", ListDeductions)
	rd.Get("/payroll/loans", ListLoans)
	rd.Get("/payroll/loans/{id}", GetLoan)
	rd.Get("/payroll/recurring-items", ListRecurring)
	rd.Get("/payroll/profiles", ListProfiles)
	rd.Get("/payroll/profiles/{employee_id}", GetProfile)
	rd.Middleware(idem).Post("/payroll/profiles/{employee_id}/reveal", RevealProfileField)
	rd.Get("/payroll/statutory-config", StatutoryConfig)
	rd.Get("/payroll/settings", GetSettings)
	rd.Get("/payroll/ledger-outbox", ListOutbox)

	// payroll:run (prepare)
	run := core.WithPerm(core.Admin(r), "payroll:run").Middleware(idem)
	run.Post("/payroll/runs", CreateRun)
	run.Post("/payroll/runs/{id}/calculate", CalculateRun)
	run.Post("/payroll/runs/{id}/submit", SubmitRun)
	run.Post("/payroll/runs/{id}/inputs", AddRunInput)
	run.Delete("/payroll/runs/{id}/inputs/{input_id}", RemoveRunInput)
	run.Post("/payroll/pay-groups", CreatePayGroup)
	run.Patch("/payroll/pay-groups/{id}", PatchPayGroup)
	run.Post("/payroll/components", CreateComponent)
	run.Post("/payroll/components/standard", AddStandardComponents)
	run.Patch("/payroll/components/{id}", PatchComponent)
	run.Post("/payroll/pay-scales", CreatePayScale)
	run.Patch("/payroll/pay-scales/{id}", PatchPayScale)
	run.Post("/payroll/structures", CreateStructure)
	run.Patch("/payroll/structures/{id}", PatchStructure)
	run.Post("/payroll/bonuses", CreateBonus)
	run.Patch("/payroll/bonuses/{id}", PatchBonus)
	run.Post("/payroll/deductions", CreateDeduction)
	run.Patch("/payroll/deductions/{id}", PatchDeduction)
	run.Post("/payroll/loans", CreateLoan)
	run.Patch("/payroll/loans/{id}", PatchLoan)
	run.Post("/payroll/recurring-items", CreateRecurring)
	run.Delete("/payroll/recurring-items/{id}", StopRecurring)
	run.Put("/payroll/profiles/{employee_id}", PutProfile)
	run.Put("/payroll/profiles/{employee_id}/pension", PutPensionOverride)

	core.WithPerm(core.Admin(r), "payroll:run").Middleware(core.Idempotent(true)).Post("/payroll/runs/{id}/reverse", ReverseRun)

	// payroll:approve (checker)
	// money moving: a key is mandatory (SEC-003)
	ap := core.WithPerm(core.Admin(r), "payroll:approve").Middleware(core.Idempotent(true))
	ap.Post("/payroll/runs/{id}/approve", ApproveRun)
	ap.Post("/payroll/runs/{id}/reject", RejectRun)

	// payroll:pay (moves money)
	pay := core.WithPerm(core.Admin(r), "payroll:pay")
	pay.Middleware(core.Idempotent(true)).Post("/payroll/runs/{id}/pay", PayRun)
	pay.Patch("/payroll/settings", PatchSettings)
	pay.Middleware(idem).Post("/payroll/ledger-outbox/{id}/retry", RetryOutbox)
}
