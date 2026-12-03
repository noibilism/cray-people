package routes

import (
	"fmt"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
	"crayhr/app/facades"
	"crayhr/app/modules"
)

// Extra lets tests mount additional routes under /api/v1 (never set in production code).
var Extra []func(api route.Router)

// API wires /api/v1: core endpoints first, then every module registered in
// app/modules/registry.go. Health probes (/healthz, /readyz) are served by the
// core handler wrapper (core.NewHandler) so they bypass auth and tenancy.
func API() {
	r := facades.Route()
	r.Recover(func(ctx contractshttp.Context, err any) {
		core.Log().Error("panic in handler", "panic", err)
		_ = core.Fail(ctx, core.ErrInternal(fmt.Errorf("panic: %v", err))).Render()
	})
	r.Fallback(func(ctx contractshttp.Context) contractshttp.Response {
		return core.Fail(ctx, core.ErrNotFound("Resource"))
	})
	api := r.Prefix("/api/v1")
	core.RegisterRoutes(api)
	for _, m := range modules.All() {
		m.Register(api)
	}
	for _, f := range Extra {
		f(api)
	}
}
