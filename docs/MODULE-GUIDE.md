# Module guide (backend)

How to add or extend a feature module. The worked example is `backend/app/modules/content` (migration, routes, handlers, seed, tests). Copy it. Read ARCHITECTURE.md section 4 first; this guide is the practical part.

## 1. What a module is

A Go package under `backend/app/modules/<name>` that implements `core.Module`:

```go
type Module interface {
    Name() string                 // "people", "payroll", ...
    Migrations() fs.FS            // embed.FS containing a "migrations" directory
    Register(r route.Router)      // r is rooted at /api/v1 and has NO auth middleware
}
```

All 14 modules plus `platform` are already listed in `backend/app/modules/registry.go` as compiling stubs. You only fill in your own package. Never edit another module's package, and never edit `app/core` (file a note in `docs/CORE-REQUESTS.md` instead).

Optional interfaces (implement what you need):

| Interface | Methods | Use |
|---|---|---|
| `core.Seeder` | `SeedOrder() int`, `Seed(ctx, tx, SeedCtx) error` | demo data, once per tenant, inside a tenant transaction. Must be idempotent. |
| `core.PermissionProvider` | `Permissions() []core.Permission`, `RoleGrants() map[string][]string` | add permissions to the catalogue and grant them to system roles |
| `core.GlobalSeeder` | `SeedGlobal(ctx, tx, SeedCtx) error` | data outside any tenant (only the platform module uses it) |

Seed order: core runs first (tenants, entities, roles, users), then modules by `SeedOrder()`. Use the start of your migration range (people 100, timeoff 200, payroll 250, ...). `SeedCtx` carries `TenantID`, `TenantSlug`, `Entities` (by code), `Users` (by email), `RoleIDs` (by role key), `Crypto`, `Hasher`. Seeding runs only when `SEED=true` and is refused in production unless `SEED_PROD=true`.

## 2. Migrations

- Files live in `app/modules/<name>/migrations/NNN_<module>_<what>.sql`, embedded with `//go:embed all:migrations`. Delete the `.keep` file when you add the first migration.
- Your numeric range (strict; the runner rejects files outside it):

| module | range | module | range |
|---|---|---|---|
| core | 0-49 | learning | 550-599 |
| platform | 50-99 | surveys | 650-699 |
| people | 100-199 | assets | 700-749 |
| timeoff | 200-249 | integrations | 750-849 |
| payroll | 250-349 | reports | 850-899 |
| benefits | 350-399 | content | 900-949 |
| expenses | 400-449 | lifecycle | 950-999 |
| career | 600-649 | | |
| recruitment | 450-499 | performance | 500-549 |

- The runner applies pending files in numeric order, inside one transaction per file, under a Postgres advisory lock (safe with several instances). Applied files are recorded with a checksum in `schema_migrations`; editing an applied file fails the next boot. To change a table, add a new file.
- It runs at boot when `AUTO_MIGRATE=true`, or explicitly with `go run . migrate`.
- Every tenant table needs `tenant_id uuid NOT NULL REFERENCES tenants(id)` and RLS. End each such file with:

```sql
SELECT enable_tenant_rls('my_table');                 -- tenant isolation
SELECT enable_tenant_rls('payslips', true);           -- sensitive: platform/impersonation realms see nothing
```

  `enable_tenant_rls(tbl, sensitive)` turns on and FORCES row level security and installs a policy that requires `tenant_id = app_tenant_id()` for the tenant realm, for both reads and writes (USING and WITH CHECK). Use `sensitive = true` for payroll, salary, bank, tax and similar tables: support (impersonation) and platform sessions then read zero rows even if a handler bug existed.
- Cross-table references inside a tenant use composite keys: `FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)`. This makes a cross-tenant reference impossible at the database level.
- A test in `app/core` (`TestEveryTenantTableHasForcedRLS`) fails the build if any table with a `tenant_id` column lacks forced RLS or a policy.
- Money is `bigint` minor units plus a `char(3)` currency. Ids are `uuid` (`gen_random_uuid()` default). Timestamps are `timestamptz`.
- Sensitive fields are encrypted in the application before storage (section 6).

## 3. Routes and permissions

Compose route groups with the helpers in `core`; do not write your own auth checks.

```go
func (*Module) Register(r route.Router) {
    core.Authed(r).Get("/feed", Feed)                       // any signed-in user, tenant data
    core.Me(r).Get("/payslips", MyPayslips)                 // /me/..., own data only
    core.Team(r).Get("/time-off", TeamTimeOff)              // /team/..., needs team:access
    a := core.WithPerm(core.Admin(r), "content:manage")     // /admin/..., any admin AND this permission
    a.Post("/news", Create)
    core.Public(r).Get("/jobs", PublicJobs)                 // /public/{tenantSlug}/..., no auth, rate limited
}
```

- `core.Admin(r)` already requires authentication, MFA-verified admin status and `RequireAnyAdmin`. Each route must still add `WithPerm(admin, "module:action")` (deny by default). The permission matrix test enumerates every registered route and fails if an employee reaches an `/admin` route.
- Extra middleware: `core.RequireAnyPerm(...)`, `core.RequireModule("payroll")` (tenant plan gate), `core.RequireNotImpersonating()`, `core.RateLimit(name, n, window)`, `core.Idempotent(required)`.
- Register permissions your module needs. Core already seeds every permission named in API-CONTRACT.md; implement `core.PermissionProvider` only for new ones. Permission keys are `module:action`.
- Support (impersonation) sessions are read-only at the framework level and any path matching payroll, payslip, bank, salary, loans, deductions, bonuses or statutory is blocked before your handler runs. Name sensitive routes accordingly.

### Scope (who may see which rows)

`p := core.PrincipalFrom(ctx)`; `p.Has("people:read")`; `scope, ok := p.ScopeFor("people:read")` (ok=false means deny). Scopes are `self`, `reports` (direct reports), `entity` (list of entities) and `group` (whole tenant). Repositories apply the scope in SQL:

```go
where, args := scope.SQL("e.user_id", "e.entity_id", 2) // next free placeholder is $2
rows, err := core.DBFor(ctx).QueryContext(ctx, "SELECT ... FROM employees e WHERE e.tenant_id=$1 AND "+where, append([]any{tenantID}, args...)...)
```

Handlers never filter in memory. Unknown scope kinds fail closed to `FALSE`.

## 4. Data access

- `core.DBFor(ctx)` returns the request's transaction. It is begun lazily with `SET LOCAL app.tenant_id`, `app.realm` and `app.actor_id`, committed before the response is written and rolled back on any error. Outside a request it fails closed.
- Always filter by `tenant_id` too (defence in depth and index use), and use bound parameters only: `$1, $2`. Never concatenate request values into SQL. Identifiers (table/column names) may only come from static code.
- Close rows before issuing the next query on the same transaction (`defer rows.Close()` and finish iterating, or collect then query). One connection serves the whole request.
- Background jobs and seeds use `core.WithTenantTx(ctx, tenantID, func(ctx, db core.DBTX) error {...})`.
- Use cursor pagination for large lists: `pq, err := core.ParsePage(ctx)`, fetch `pq.Limit+1`, build the next cursor with `core.EncodeCursor(...)` (signed, tamper evident), return `core.PageReply(ctx, items, core.PageInfo{...})`. Small admin tables may use `?page=` and `core.Total(n)`. Lists need an index that matches the default sort.

## 5. Requests, responses, errors

- `core.Bind(ctx, &req)` decodes strict JSON (unknown fields rejected, 1 MB cap, content type checked) and validates with `validate:"..."` tags (`required`, `max`, `email`, `oneof`, plus `slug` and `notblank`). Use pointer fields for PATCH so absent and zero are distinguishable.
- Reply with `core.OK`, `core.Created`, `core.NoContent`, `core.PageReply`, or `core.Fail(ctx, err)`. Errors: `core.ErrBadRequest`, `ErrUnauthenticated`, `ErrForbidden`, `ErrNotFound("Thing")`, `ErrConflict`, `ErrValidation(map[field]msg)`, `ErrInternal(err)`. The internal error is logged with the request id and never sent to the client. Use `core.IsUniqueViolation(err)` to turn duplicates into 409.
- Never log secrets, tokens, passwords, salaries or bank data. Log keys containing password, token, secret, salary, iban, bvn, nin and similar are redacted automatically; still do not pass them.
- Request bodies are capped by `BODY_LIMIT_KB` (default 1024). Core has no file upload helper yet: a module that accepts files must stream them with its own explicit size cap and validate type by content, not by name (see CORE-REQUESTS.md).

## 6. Audit, encryption, notifications

- Audit every state change and every reveal of sensitive data:

```go
_ = core.Audit.Record(ctx, core.AuditEvent{Action: "people.salary.reveal", ObjectType: "employee", ObjectID: id, Sensitive: true, Before: old, After: new})
```

  Actions are `module.object.verb`. `Before`/`After` are diffed and masked (keys such as salary, account, iban, password). The log is per tenant, append-only and hash chained; the database blocks UPDATE, DELETE and TRUNCATE. `GET /admin/audit/verify` recomputes the chain.
- Field encryption: `core.Svc().Crypto.EncryptString(tenantID, "people.bank.account", value)`; the label is bound to the ciphertext (a value copied to another column or tenant will not decrypt). Store the envelope string. For equality search store `Crypto.BlindIndex(tenantID, label, value)`. Show masked values by default (`core.MaskTail(v, 4)`) and audit the reveal.
- Notifications: `core.Notify(ctx, userID, kind, title, body, link)`.

## 7. Seeding

```go
func (*Module) SeedOrder() int { return 100 }
func (*Module) Seed(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
    // INSERT ... ON CONFLICT DO NOTHING, or WHERE NOT EXISTS; use sc.TenantID, sc.Users["tunde.bello@cray.test"], sc.Entities["GPAY"]
}
```

Demo tenants: Cray Group (`cray`, entities GPAY, GACCEL, BLOC and three more) and Acme Holdings (`acme`, ACME-UK and one more). Seed data for BOTH tenants so isolation can be tested. Demo password `SEED_DEMO_PASSWORD` (default `CrayDemo#2025!`), admin accounts have MFA pre-enrolled with `SEED_TOTP_SECRET` (dev value `JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP`).

Seeded logins (tenant header `X-Tenant: cray` in dev, or `tenant` in the login body):

| tenant | email | roles |
|---|---|---|
| cray | owner@cray.test | tenant_owner (MFA) |
| cray | amina.okafor@cray.test | hr_admin (MFA) |
| cray | kwame.mensah@cray.test | manager |
| cray | tunde.bello@cray.test | employee (reports to Kwame) |
| cray | ngozi.amadi@cray.test | finance (MFA) |
| cray | chidi.eze@cray.test | it_admin (MFA) |
| acme | admin@acme.test | tenant_owner (MFA) |
| acme | jane.doe@acme.test | employee |
| platform | super@cray-platform.test | super admin (`/platform/auth/login`, MFA) |

## 8. Tests

Tests run against `cray_people_test` (created and migrated automatically). Use `app/testkit`:

```go
tk := testkit.Demo(t, "cray", "amina.okafor@cray.test")   // logs in (MFA handled), cached per test binary
r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/news", Token: tk.Access, Body: map[string]any{"title": "x"}})
require.Equal(t, 201, r.Status, string(r.Body))
email, pw := testkit.NewUser(t, "cray", core.RoleHRAdmin)  // fresh user (own session, own lockout counters)
```

Minimum per module: happy path, validation errors, 403 for a user without the permission, 404 for another tenant's id (use `testkit.Demo(t, "acme", ...)`), audit written for writes, and no sensitive field in list responses. `go test -race ./...` and `go vet ./...` must stay green; the Go packages run one at a time because they share one database (testkit takes an advisory lock).

Notes: an MFA code can be used once per 30 seconds per account (replay guard), which is why `Demo` caches logins; use `NewUser` for tests that need fresh logins or that lock accounts. Every `testkit.Do` call uses its own client IP so per-IP limits never couple tests; pass `IP:` to test limits.

## 9. Checklist before you report done

1. Migration numbers inside your range, RLS on every tenant table (sensitive = true for pay data).
2. Every route uses a `core` helper; every admin route has `WithPerm`.
3. Parameterised SQL only, no string-built values, scopes applied in SQL.
4. Audit on writes and reveals; encrypted sensitive columns; masked by default.
5. Seeds for both tenants; tests cover tenant isolation and permission denial.
6. `go vet ./...` and `go test -race ./...` pass; document endpoints you added in API-CONTRACT.md.
