package testkit

import (
	"time"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

// probeRoutes mounts tiny routes under /api/v1/_t that exercise the middleware and
// router helpers modules rely on. They exist only in the test binary.
func probeRoutes(api route.Router) {
	ok := func(ctx contractshttp.Context) contractshttp.Response {
		p := core.PrincipalFrom(ctx)
		who := ""
		if p != nil {
			who = p.Email
		}
		return core.OK(ctx, map[string]any{"ok": true, "who": who, "tenant": core.TenantID(ctx)})
	}
	r := api.Prefix("/_t")
	core.Team(r).Get("/team", ok)
	core.Public(r).Get("/ping", ok)
	core.Authed(r).Get("/authed", ok)
	core.Authed(r).Get("/payslips", ok)
	core.Authed(r).Get("/payroll/runs", ok)
	core.Authed(r).Get("/bank", ok)
	core.Authed(r).Middleware(core.RequireAnyPerm("people:read", "settings")).Get("/anyperm", ok)
	core.Authed(r).Middleware(core.RequireNotImpersonating()).Get("/not-imp", ok)
	core.Authed(r).Middleware(core.RequireModule("payroll")).Get("/module-payroll", ok)
	core.Authed(r).Middleware(core.RequireModule("content")).Get("/module-content", ok)
	core.Authed(r).Middleware(core.RateLimit("probe", 3, time.Minute)).Get("/limited", ok)
	core.Authed(r).Middleware(core.Idempotent(true)).Post("/idem", func(ctx contractshttp.Context) contractshttp.Response {
		var in struct {
			N int `json:"n" validate:"min=0"`
		}
		if err := core.Bind(ctx, &in); err != nil {
			return core.Fail(ctx, err)
		}
		return core.Created(ctx, map[string]any{"n": in.N, "at": time.Now().UnixNano()})
	})
	core.Authed(r).Get("/scope", func(ctx contractshttp.Context) contractshttp.Response {
		p := core.PrincipalFrom(ctx)
		sc, found := p.ScopeFor("people:read")
		return core.OK(ctx, map[string]any{"found": found, "kind": sc.Kind})
	})
	r.Get("/panic", func(ctx contractshttp.Context) contractshttp.Response { panic("boom: secret-detail") })
}
