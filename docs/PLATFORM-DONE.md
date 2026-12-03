# Backend platform: done report

Scope: `backend/` (Go 1.25, Goravel v1.18 used for routing only, module `crayhr`, Postgres 16). Nothing is committed to git.

## What exists

Core (`backend/app/core`)
- Config with fail-closed validation (weak or missing secrets, unsafe production flags), JSON error envelope, request ids, structured JSON logging with key based redaction.
- HTTP stack in `core.NewHandler`: panic recovery, security headers (CSP default-src none, nosniff, frame deny, referrer, COOP/CORP, no-store), CORS exact-origin allowlist (`*` refused), body size limit, per-IP rate limit, gzip, request timeout, `/healthz`, `/readyz`. Served by a stdlib `http.Server` with read/write/idle timeouts and graceful shutdown on SIGTERM.
- Rate limiting behind a `RateLimiter` interface (sharded in-memory fixed window; swap for Redis later). Limiter errors fail closed.
- Strict JSON binding (unknown fields, trailing data, wrong content type rejected; validator tags `slug`, `notblank`), cursor and page pagination with signed cursors.
- Crypto: AES-256-GCM field encryption, envelope `enc:v1:<kid>:...`, per-tenant keys by HKDF from `DATA_KEY`, AAD bound to tenant and label, key rotation (`DATA_KEY_OLD`, `Rewrap`), blind index, argon2id over HMAC(pepper, password), HMAC and constant time helpers, RFC 6238 TOTP with replay guard.
- Audit: `core.Audit.Record`, per-tenant hash chain (`seq`, `prev_hash`, `hash`), advisory lock per tenant, DB triggers block UPDATE, DELETE and TRUNCATE, `Verify`, query API. Separate chain for the platform realm.
- Idempotency: `core.Idempotent(required)` middleware, key scoped to tenant and user, request hash conflict detection, response replay, concurrent duplicates execute once.
- Multi-tenancy: `tenants`, `entities` (+ departments, grades, locations, cost centres), `enable_tenant_rls(tbl, sensitive)` (ENABLE + FORCE + policy with USING and WITH CHECK), `app_tenant_id()/app_realm()/app_actor_id()` fail closed, per-request lazy transaction with `SET LOCAL`, `core.DBFor(ctx)`, `WithTenantTx/WithSystemTx/WithTx`, boot-time role check (superuser or BYPASSRLS refused).
- AuthN/AuthZ: login (generic errors, dummy hash for unknown users, lockout with backoff), TOTP MFA (enrol, confirm, verify, 10 hashed recovery codes, mandatory for admin permissions), 15 minute access JWT (kid, type and audience checked) plus rotating refresh with reuse detection, httpOnly cookies and CSRF double submit bound to the session, origin guard, sessions list and revoke, password forgot/reset/change (log mailer in dev, SMTP optional), invites, roles and permission catalogue, `RequireAuth`, `RequirePerm`, `RequireAnyPerm`, `RequireAnyAdmin`, `RequireModule`, `RequireNotImpersonating`, `RateLimit`, scopes (self, reports, entity, group) with SQL generation, notifications.
- Module framework: `core.Module`, optional `Seeder`, `GlobalSeeder`, `PermissionProvider`; SQL migration runner (embedded per module, numeric ranges enforced, checksums, advisory lock, runs at boot when `AUTO_MIGRATE=true` or via `crayhr migrate`); seeding framework (`SEED=true`, refused in production unless `SEED_PROD`).

Modules (`backend/app/modules`, listed only in `registry.go`)
- `platform`: separate realm `platform_admins`, own login with mandatory MFA, own sessions and audit chain; tenants list/get/create/patch, suspend, reactivate, schedule and cancel deletion (hourly sweep marks `deleted`), invite first admin, plans, usage, health, admins, audit and chain verify; read-only time boxed audited impersonation (opt-in by the tenant, visible in the tenant audit log, notifies owners).
- `content`: worked example (news posts with RLS, CRUD, audit, idempotent create, seed, tests).
- 13 compiling stubs with `Register`, `migrations/.keep`: people, timeoff, payroll, benefits, expenses, recruitment, performance, learning, surveys, assets, integrations, lifecycle, reports.
- Tenant admin core endpoints under `/api/v1/admin`: tenant, entities, departments, grades, locations, cost-centres, roles, permissions, users (invite, patch, roles, reset-mfa, lock, unlock, resend-invite), audit and audit verify.

Ops
- `main.go` subcommands: `serve` (default), `migrate`, `seed`. `$PORT` honoured.
- `Dockerfile` (multi-stage, pinned base images, static binary, non-root uid 10001, healthcheck, no .env baked in), `railway.json` (start command runs `migrate` then `serve`, health check `/healthz`), `docker-compose.yml` for local Postgres plus API, `.env.example` fully documented without secrets.
- Demo `/users` route, controller and welcome view removed; `routes/web.go` is empty (API only); unused Goravel providers (ai, openai, grpc, telemetry) removed from `bootstrap/providers.go`.
- Docs: `docs/MODULE-GUIDE.md`, this file, `docs/API-CONTRACT.md` (implementation notes section appended; two list lines corrected).

## How to run

```
cd backend
cp .env.example .env        # fill JWT_SECRET, PASSWORD_PEPPER, DATA_KEY (openssl rand -base64 32), DB_PASSWORD
# local dev values: APP_ENV=local AUTO_MIGRATE=true SEED=true SEED_TOTP_SECRET=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP
go run . serve              # migrates (AUTO_MIGRATE) and seeds (SEED) then listens on :3000 or $PORT
go run . migrate            # migrations only
go run . seed               # migrate + seed
go vet ./... && go test -race ./...
```

Dev logins: see docs/MODULE-GUIDE.md section 7 (password `CrayDemo#2025!`, admin accounts need TOTP from secret `JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP`; the web login passes `tenant: "cray"` or the dev `X-Tenant` header). Platform console: `super@cray-platform.test`.

## Environment variables

All are documented in `backend/.env.example`. Required in every environment: `JWT_SECRET` (>=32 chars), `PASSWORD_PEPPER` (>=16), `DATA_KEY` (base64 of 32 bytes), database settings (`DATABASE_URL` or `DB_*`). Additionally required when `APP_ENV` is production or staging: `APP_DOMAIN`, `CORS_ALLOWED_ORIGINS` (no `*`), `COOKIE_SECURE=true`, `APP_DEBUG=false`. Optional: `DATABASE_MIGRATE_URL`, `DB_MAX_OPEN`, `DB_MAX_IDLE`, `DB_APP_ROLE`, `APP_DB_PASSWORD`, `AUTO_MIGRATE`, `SEED`, `SEED_PROD`, `SEED_TOTP_SECRET`, `SEED_DEMO_PASSWORD`, `TRUSTED_PROXY_HOPS`, `RATE_LIMIT_IP_PER_MIN`, `BODY_LIMIT_KB`, `MAIL_DRIVER`, `SMTP_*`, token TTLs, argon2 parameters.

## Verification (final run)

```
$ go vet ./...                      -> exit 0
$ go test -race -count=1 ./...      (run twice, both green)
ok  crayhr/app/core               3.6s
ok  crayhr/app/lib/payengine      1.3s
ok  crayhr/app/lib/providers      3.5s
ok  crayhr/app/modules/content    1.6s
ok  crayhr/app/modules/platform   1.8s
$ go test -cover ./app/core/...
ok  crayhr/app/core  coverage: 81.1% of statements
```

(`app/lib/*` belongs to other agents.) What the tests prove:
- RLS: every table with a `tenant_id` column has RLS enabled, forced and at least one policy; the application role is neither superuser nor BYPASSRLS; without tenant context zero rows are visible; a tenant context cannot read, insert (WITH CHECK), update or delete another tenant's rows; the platform realm reads zero rows from tenant data tables; the API never returns rows of the other tenant (IDOR checked).
- Auth: generic login errors, strict JSON, lockout, MFA mandatory for admins (step tokens are not sessions), TOTP replay rejected, recovery codes single use, refresh rotation and reuse detection revoking the session, logout, cookie delivery with CSRF (missing, forged and cross-origin rejected), password policy, uniform forgot-password answer, single use reset tokens, sessions list and revoke.
- Permission matrix: every registered route is enumerated; employees and managers without admin rights get 403 on every `/admin` route, tenant tokens are rejected on every `/platform` route, anonymous callers get 401 everywhere except the explicit public list.
- Audit: append-only (UPDATE, DELETE, TRUNCATE refused), chain verifies and extends, tampering with a row (trigger disabled by an owner) is detected by `Verify`.
- Crypto: round trips, tenant and label binding, tamper detection, key rotation and rewrap, blind index, argon2id and pepper, TOTP vectors (RFC 6238), JWT type and audience confusion and `alg=none`, CSRF binding.
- Suspension, scheduled deletion: the next request with an existing token is refused; reactivation restores access. Impersonation: opt-in, reason mandatory, reads work, every write is 403, payroll-like paths blocked, permissions filtered, tenant sees it in audit and notifications, platform audit chain verifies.
- Idempotency (replay, conflict, per user scoping, concurrent duplicates execute once), rate limiting, CORS allowlist, body limit (413) and content type (415), gzip, security headers, request id, panic containment without detail leaks, JSON 404.
- A race found by `-race` during this work (database/sql background goroutines read the pooled framework context after the handler returned) was fixed: the DB layer never hands the request object to database/sql.

Smoke check: with `RATE_LIMIT_IP_PER_MIN` at its default the limiter rejects an address above 600 requests per minute as designed; from a single client at 16 concurrent connections the feed endpoint answered about 1800 requests per second with p50 6.5 ms and p95 23 ms (python client, before the limiter engaged). A proper load test must raise the limit or spread client addresses (`TRUSTED_PROXY_HOPS` plus `X-Forwarded-For`).

## Deviations from the contract (all recorded in API-CONTRACT.md)
- PATCH `/platform/plans/{id}` instead of `/platform/plans`; extra endpoints `/auth/mfa/*` bodies, `/me/notifications/read-all`, `/admin/users` create, patch and resend-invite, `/admin/audit` and `/admin/audit/verify` (core), `/platform/audit/verify`, `/platform/auth/me`, GET and DELETE for `/admin/news`.
- `POST /admin/users/{id}/roles` replaces the whole role set.
- Auth endpoints return their payload unwrapped (no `data` envelope); everything else uses `data`/`page`.
- `token_delivery:"body"` option for tests and mobile; host or `X-Tenant` tenant hint only in `local` and `test`.
- Impersonation ends via `/auth/logout` with the support token, requires the tenant opt-in `allow_support_access`.
- Migration range for lifecycle is 950-999 (not in ARCHITECTURE.md).
- Error code for 413 and 415 is `bad_request` (the contract has no dedicated code).

## Known gaps
- The production role split (`DATABASE_MIGRATE_URL` owner, `DATABASE_URL` as the non-owner `cray_app`) is implemented (role creation guarded by CREATEROLE, grants, boot check) but could not be exercised here because the dev database user has no CREATEROLE. Tests run as the non-superuser table owner with FORCE RLS, which enforces the same policies. Verify the split on the real Railway database before go-live.
- Tenant data purge after the deletion date is not implemented: the sweep only sets status `deleted` and revokes access.
- Rate limiter and principal cache are per instance (`RateLimiter` interface ready for Redis); revocation propagates to other instances within `AUTH_CACHE_TTL` (5 s).
- The audit hash chain cannot detect truncation of the tail by someone with owner level database access; the head hash is exposed by `/admin/audit/verify` so it can be anchored externally.
- Job lag and queue health in `/platform/health` report `not_configured`; there is no job queue yet (only the hourly deletion sweep).
- No file upload helper in core yet (request body cap only); no refresh grace window for parallel tabs (a second tab presenting a just-rotated token is treated as reuse and signs the user out).
- Email delivery is log-only unless `MAIL_DRIVER=smtp` with `SMTP_*`.
- Migrations are forward only (no down files).
- The Dockerfile could not be built here (no Docker daemon in the sandbox); the same binary was built and run with `go build` from an empty working directory with env vars only (no .env), which is how the container runs.
