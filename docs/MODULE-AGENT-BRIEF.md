# Backend module agent brief (shared by all module agents)

You build one or two backend modules of Happy People (Goravel/Go, Postgres 16, multi-tenant with RLS). Cloud workspace; never ask the user anything. Be meticulous: a security audit (OWASP + Cloudflare skill + finecomb), a load test and 200+ Playwright tests will run against your work, and the product owner will not sign off on failures.

## Read first (binding)
1. `docs/ARCHITECTURE.md` (all sections: tenancy, security, performance, multi-currency/ledger, QA hooks)
2. `docs/API-CONTRACT.md` (your module's endpoints; if you must add or change one, edit that file under your module in the same format; the frontend reads it)
3. `docs/MODULE-GUIDE.md` and the worked example `backend/app/modules/content`
4. `docs/CROSS-MODULE.md` (rules for events, reading other tables, shared tables)
5. `docs/FRONTEND-PAGES-DONE.md` (the frontend agents' assumed shapes for your endpoints; align field names where sensible, and where you diverge, update the contract and add a note to the section "Backend reconciliation" at the end of `docs/FRONTEND-PAGES-DONE.md`), `qa/e2e/**` (specs that will drive your endpoints through the UI), `qa/security/**` (the authz matrix that will probe every route).

## Isolation workflow (mandatory; several agents work in parallel)
Do NOT build inside `/home/claude/cray-people-app/backend` directly. Instead:
```
mkdir -p /home/claude/work/<you> && cp -r /home/claude/cray-people-app/backend /home/claude/work/<you>/backend && cd /home/claude/work/<you>/backend
createdb-style: PGPASSWORD=cray_dev_pw psql -h 127.0.0.1 -U cray postgres -c 'create database cray_<you>; create database cray_<you>_test;'   # two separate commands
edit .env in your copy: DB_DATABASE=cray_<you> (and test db settings as the core tests expect)
```
Build and test in your copy. Only the packages you own may differ from the main backend: `app/modules/<yours>/**` and, if you create one, `app/lib/<yours>/**`. Never change `app/core/**`, other modules, `routes/`, `bootstrap/`, `go.mod` major structure (adding a needed dependency with `go get` is allowed; mention it). If you need something from core, append the request to `docs/CORE-REQUESTS.md` and work around it locally.
**Delivery**: when your tests pass in your copy, rsync ONLY your owned directories into `/home/claude/cray-people-app/backend/` (`rsync -a --delete /home/claude/work/<you>/backend/app/modules/<mod>/ /home/claude/cray-people-app/backend/app/modules/<mod>/`), copy any `go.mod/go.sum` additions via `go get` in the main backend, run `go build ./... && go vet ./app/modules/<mod>/...` in the main backend, fix until green, then re-run your module tests there against a database you created for the main copy (`cray_<you>_main`). Do not run `go test ./...` for the whole repo in main while others deliver; scope to your packages. Never leave the main backend non-compiling: if a build fails because of someone else's package, wait a minute and retry, do not edit their code.

## Quality bar
- Every route registered with the right helper and an explicit `WithPerm`; deny by default; object-level checks on every id (IDOR); manager scope via `core.Scope`; admin vs employee APIs strictly separate. No raw SQL string concatenation; parameterised only; list endpoints paginated with indexed sort, no N+1 (use joins/batched queries); `limit` max 100.
- Every tenant table: `tenant_id`, composite FKs, forced RLS via `enable_tenant_rls` (sensitive tables use the sensitive flag), indexes for each filter/sort, CHECK constraints for enums and non-negative money. Money is `bigint` minor + `char(3)` currency. Sensitive fields encrypted with `core.Crypto`, masked in responses, reveal audited.
- Every mutation and sensitive read calls `core.Audit.Record`. Mutations that move money or provision access take `Idempotency-Key`.
- Validate inputs strictly (DTOs, unknown fields rejected, size limits, enum checks, date logic). Uploads: size cap, sniffed content type, extension allowlist, random storage name, stored under `tenants/{tenant_id}/…`, served with nosniff and attachment disposition.
- State machines (statuses and allowed transitions) enforced server-side with tests; concurrency safe (`SELECT … FOR UPDATE` or optimistic version column on approvals, payments, balances).
- Seeds: implement `core.Seeder` with realistic deterministic demo data (needs `employees` from the people foundation seed, SeedOrder 100; your SeedOrder is the start of your range). Cray tenant: 268 employees; include 3 years of history where your module has history (payroll runs, expenses, leave, reviews, course completions...). Acme tenant gets a small amount so isolation tests have something to try to read. Seeds must be idempotent and fast (< 20 s per module for the full dataset; use batch inserts / `generate_series`).
- Tests: table-driven unit tests for services and state machines, integration tests against your Postgres DB through the real HTTP handlers covering: happy path per endpoint, validation errors, 401, 403 for wrong permission, cross-tenant isolation (tenant B token reading tenant A ids returns 404), IDOR within tenant (employee reading another employee's record), idempotency, concurrency where relevant. `go vet`, `gofmt -l` empty, `go test -race` on your packages pass, ≥ 80% coverage on your service layer. Add a benchmark or query-count test for each list endpoint.
- No TODOs, stubs or fake success paths in shipped code except where the architecture says mock (payroll calculation rules, simulated provisioning). Mocked things must be explicit, labelled and swappable behind an interface.
- Do not commit to git. The lead handles git.

## Final deliverable
Write `docs/modules/<module>.md` (what exists, endpoints implemented vs contract, tables, events emitted/consumed, seeds, deviations, known gaps) and reply with under 250 words including pasted `go test -race -cover` and `go vet` evidence from the main backend after delivery.
