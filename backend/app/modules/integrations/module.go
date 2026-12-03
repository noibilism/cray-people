// Package integrations is the connector framework and provisioning engine: per tenant connectors
// (credentials encrypted, write only), access packs, scheduled joiner/mover/leaver provisioning
// actions with retry, manual-task fallback, the activity log and signed inbound webhooks.
// All vendor traffic goes through app/lib/providers (SSRF safe, host allowlists from platform config).
package integrations

import (
	"context"
	"embed"
	"io/fs"
	"os"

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
func (*Module) Name() string { return "integrations" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {
	// goravel appends Middleware to a shared slice: build a fresh chain per route (docs/CORE-REQUESTS.md).
	fresh := func() route.Router { return core.WithPerm(core.Admin(r), "integrations:manage") }
	a := fresh()
	idem := func() route.Router { return fresh().Middleware(core.Idempotent(false)) }
	// credentials, webhook secrets and provisioning actions: a key is mandatory (SEC-003).
	must := func() route.Router { return fresh().Middleware(core.Idempotent(true)) }

	a.Get("/integrations/apps", ListApps)
	must().Post("/integrations/apps/{provider}/connect", Connect)
	idem().Post("/integrations/apps/{provider}/test", TestApp)
	must().Post("/integrations/apps/{provider}/disconnect", Disconnect)
	must().Post("/integrations/apps/{provider}/webhook", EnableWebhook)
	must().Delete("/integrations/apps/{provider}/webhook", DisableWebhook)

	a.Get("/integrations/access-packs", ListPacks)
	idem().Post("/integrations/access-packs", CreatePack)
	idem().Post("/integrations/access-packs/preview", PreviewPacks)
	a.Get("/integrations/access-packs/{id}", GetPack)
	idem().Patch("/integrations/access-packs/{id}", PatchPack)

	a.Get("/integrations/activity", ListActivity)
	a.Get("/integrations/activity/{id}", GetActivity)
	must().Post("/integrations/activity/{id}/retry", RetryActivity)
	must().Post("/integrations/activity/{id}/approve", ApproveActivity)
	must().Post("/integrations/activity/{id}/cancel", CancelActivity)

	a.Get("/integrations/manual-tasks", ListManualTasks)
	idem().Post("/integrations/manual-tasks", CreateManualTask)
	idem().Post("/integrations/manual-tasks/{id}/complete", CompleteManualTask)

	// Inbound webhooks: no session. The tenant slug and the secret per-connector path token select the
	// connector, the signature authenticates the sender.
	core.Public(r).Post("/integrations/webhooks/{provider}/{token}", ReceiveWebhook)

	startWorkerFromEnv()
}

// startWorkerFromEnv starts the background worker unless disabled (tests, INTEGRATIONS_WORKER=false).
func startWorkerFromEnv() {
	if os.Getenv("INTEGRATIONS_WORKER") == "false" {
		return
	}
	if cfg := core.AppConfig(); cfg != nil && cfg.Env == "test" {
		return
	}
	StartJobs(context.Background())
}
