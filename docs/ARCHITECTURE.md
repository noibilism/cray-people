# Happy People: architecture and engineering rules

Single source of truth for every agent. If code and this file disagree, fix the code or open a change to this file. Do not silently diverge.

## 1. Product
Happy People is the HRIS and company intranet for Cray Group (6 entities: GPay Instant Solutions NG, Bloc MFB NG, ERL Payments NG, Mamlaka KE, Global Accelerex GH, UVA Global CA). Two products in one repo, never mixed:
- **Employee portal** (web routes `/…`, API `/api/v1/me/…` and shared read APIs). Mobile app is the same portal as a PWA with a phone layout.
- **Admin console** (web routes `/admin/…`, API `/api/v1/admin/…`). Every admin API requires an admin permission. The employee portal never links into `/admin` except one "Admin console" link shown only to users who hold an admin role.
- **Public careers** (`/careers`, API `/api/v1/public/…`), no auth.
Design source of truth: `/home/claude/cray-people/project/*.dc.html` (44 boards; open the HTML to read exact copy, layout, tokens). Brand tokens in section 9.

## 1b. Multi-tenancy (core requirement)
- **Tenant = a group** (for example "Cray Group"). A tenant owns many **entities** (legal companies), and everything else hangs off the tenant. You can create unlimited tenants; Cray Group is the first.
- **Model**: shared database, shared schema, `tenant_id uuid NOT NULL` on every tenant-owned table, with composite indexes starting with `tenant_id`. **Defence in depth**: Postgres **Row Level Security** on every tenant table (`USING (tenant_id = current_setting('app.tenant_id')::uuid)`), the app connects as a non-superuser role without `BYPASSRLS`, and each request runs in a transaction that does `SET LOCAL app.tenant_id = …`. A repo-layer scope also filters by tenant (belt and braces). A bug in one layer must not leak data.
- **Resolution**: tenant comes from the authenticated user's token (`tid` claim), cross-checked against the host (`{slug}.<APP_DOMAIN>`) or `X-Tenant` header in dev. A user belongs to exactly one tenant; the same email may exist in different tenants (unique on `(tenant_id, lower(email))`). Tokens from tenant A are rejected on tenant B hosts.
- **Platform console (super admin)**: a separate realm. Table `platform_admins` (own login, mandatory MFA, own audit trail), web routes `/platform/…`, API `/api/v1/platform/…`. Super admins can: create, edit, suspend, reactivate and schedule deletion of tenants; set plan, limits (max employees, modules enabled), branding (logo, colours), default country/currency; invite the first tenant admin; view tenant usage and health; impersonate a tenant admin **read-only, time-boxed, fully audited and visible to the tenant** (opt-in per tenant). Super admins can never read payroll, salary or bank data of a tenant.
- **Tenant admin vs platform admin**: `/admin` is a tenant's HR console. `/platform` is the SaaS operator console. They never mix, same rule as employee versus admin.
- **Per-tenant settings**: branding, modules enabled, SSO/MFA policy, retention, integrations credentials (encrypted with a per-tenant data key derived from `DATA_KEY` + tenant id), email sender, working week, fiscal year, currencies, public careers slug.
- **Isolation tests are a hard gate**: seed contains two tenants ("Cray Group", "Acme Holdings"). QA must prove no endpoint, search, report, export, file URL, job or cache key leaks across tenants, including via IDOR, joins, aggregate counts and error messages.
- **Background jobs** carry `tenant_id` and set the RLS context before touching data. Caches and rate limits are keyed by tenant. Object storage paths are prefixed `tenants/{tenant_id}/`.

## 2. Stack
- Backend: Go 1.24+/1.25, **Goravel** (gin driver), **PostgreSQL 16**. Module name `crayhr`. Code in `backend/`.
- Frontend: **Next.js 15 App Router, TypeScript strict, Tailwind**, in `frontend/`. Server components for reads where possible, client components for interactivity. No UI kit lock-in; port the design system.
- Tests: Go `testing` + testify; Playwright (TypeScript) in `qa/e2e`; k6 or Go-based load test in `qa/perf`; security in `qa/security`.
- Deploy: Railway (3 services: `api`, `web`, Postgres plugin). Dockerfiles in `backend/` and `frontend/`.
- Everything is built in the cloud workspace and pushed to GitHub repo `noibilism/cray-people`. Nothing depends on a local laptop.

## 3. Repo layout
```
backend/
  app/core/            platform (auth, rbac, audit, crypto, errors, pagination, middleware, migrate)
  app/modules/<name>/  one package per module: routes.go, handlers.go, service.go, repo.go, dto.go, *_test.go, migrations/*.sql
  app/modules/registry.go   the ONLY file that lists modules (owned by platform agent)
  cmd or main.go       boots Goravel, runs migrations, seeds when SEED=true
frontend/
  src/app/(employee)/…   employee portal
  src/app/(mobile)/…     phone-first views (or responsive variants)
  src/app/admin/…        admin console
  src/app/careers/…      public
  src/components, src/lib (api client, auth), src/styles
qa/{e2e,perf,security,reports}
docs/
```

## 4. Backend conventions
- **Module contract** (`app/core/module.go`): `type Module interface { Name() string; Migrations() fs.FS; Register(r route.Router) }`. Modules are added to `registry.go` by the platform agent only. Module agents never edit shared files outside their own package. If they need a core change, they message the platform agent or add a request to `docs/CORE-REQUESTS.md`.
- **Migrations**: plain SQL, embedded per module with `//go:embed migrations/*.sql`, named `NNN_<module>_<what>.sql`, applied in numeric order by the core runner, tracked in `schema_migrations`. Ranges: core 000-099 (includes tenants, RLS helpers), platform 050-099, people 100-199, timeoff 200-249, payroll 250-349, benefits 350-399, expenses 400-449, recruitment 450-499, performance 500-549, learning 550-599, career 600-649, surveys 650-699, assets 700-749, integrations 750-849, reports/audit 850-899, content (news, policies, directory) 900-949. Forward-only, idempotent where feasible, never edit an applied file.
- **Tenant column** on every table except `tenants`, `platform_admins` and platform audit. **IDs** UUID v7 (or gen_random_uuid()). **Timestamps** `timestamptz`, UTC. **Money** integer minor units + ISO currency, never float. **Soft delete** only where stated; otherwise real FKs with `ON DELETE RESTRICT`.
- **Entity scoping**: every employee-owned row has `entity_id`. Authorisation = permission + scope (self, direct reports, entity, group). Scope is enforced in the repo layer by a `Scope` argument, not in handlers.
- **Errors** JSON: `{"error":{"code":"forbidden","message":"…","details":{…},"request_id":"…"}}`. Codes: `bad_request, unauthenticated, forbidden, not_found, conflict, validation_failed, rate_limited, internal`. Never leak stack traces, SQL or internal IDs of other tenants.
- **Pagination**: `?limit=` (default 25, max 100) and `?cursor=` (opaque) for large lists, or `?page=` for small admin tables; response `{"data":[…],"page":{"next_cursor":"…","total":123}}`. Lists must be indexed for their default sort.
- **Validation**: DTO structs validated server-side with Goravel validation. Unknown JSON fields rejected. No mass assignment: handlers map DTO to model explicitly.
- **Idempotency**: money-moving and provisioning POSTs accept `Idempotency-Key`.
- **Audit**: every mutation and every read of sensitive data (salary, bank, ID docs, exports) writes an audit event through `core.Audit.Record(ctx, event)` with actor, action, object, entity, ip, user agent, result, before/after diff (sensitive values masked). Audit table is append-only (DB trigger blocks UPDATE and DELETE) with a per-row hash chain.
- **Config** only from env. `.env.example` lists every variable. No secrets in git, logs or responses.
- **Logging**: structured JSON, request id, no PII or secrets.
- **Jobs**: Goravel queue/schedule for provisioning retries, scheduled reports, reminders. Must be safe to run twice.

## 5. Security requirements (non-negotiable; security QA gate checks all of them)
Aligned to OWASP Top 10:2025 and ASVS L2.
1. **AuthN**: email + password (argon2id, per-user salt, pepper from env) , password policy, lockout and exponential backoff, constant-time compare, generic login errors. **MFA TOTP mandatory for any user with an admin permission**; recovery codes hashed. Access JWT 15 min (HS256 or EdDSA, `kid`, `aud`, `iss`), refresh token 7 days, rotating, stored hashed, reuse detection revokes the family. Web uses httpOnly, Secure, SameSite=Lax cookies plus CSRF double-submit token on unsafe methods. Sessions listable and revocable.
2. **AuthZ**: deny by default. Permission strings `module:action` (e.g. `payroll:read`, `payroll:approve`). Roles map to permissions in DB. Object-level checks on every id in a path (IDOR). Separate middleware groups: `/me` (authenticated), `/admin` (needs at least one admin permission AND the specific one per route). Tests assert a 403 for every admin route with an employee token.
3. **Sensitive data**: bank account numbers, tax IDs, national IDs, salary encrypted at rest with AES-256-GCM using a key from env (`DATA_KEY`, key id stored per row for rotation); masked by default in API responses (`****1234`); reveal requires permission and writes an audit event. Passwords and tokens never logged.
4. **Input and output**: parameterised queries only (no string-built SQL), strict JSON decoding, size limits, output encoded by framework. File uploads: size cap, content-type sniffing, extension allowlist, random storage names, no execution, stored outside web root or in object storage, served with `Content-Disposition` and `nosniff`.
5. **Transport and headers**: HSTS, CSP (no inline script without nonce), `X-Content-Type-Options`, `Referrer-Policy`, `Permissions-Policy`, `X-Frame-Options: DENY`, strict CORS allowlist from env, no wildcard with credentials.
6. **Rate limiting**: per IP and per account on login, MFA, password reset, report exports, search; global default.
7. **SSRF and integrations**: outbound calls only to allowlisted hosts; webhook receivers verify signatures; integration secrets encrypted at rest; least-privilege scopes; provisioning actions require idempotency keys and are audited.
8. **Supply chain**: pinned dependencies, `go mod verify`, `npm audit` clean of high/critical, no postinstall surprises, lockfiles committed.
9. **Errors/logging**: fail closed, no verbose errors in production, security events (failed logins, permission denials, exports) logged and visible in audit.
10. **Secrets**: `.env` ignored; production secrets set in Railway variables only.

## 6. Performance requirements (perf gate)
- API p95 < 150 ms and p99 < 400 ms for reads, p95 < 300 ms for writes, at 200 concurrent users on the seeded dataset (268 employees, 3 years of payroll and expense history, ~50k audit rows) on a 1 vCPU instance.
- No N+1 queries (tests count queries on list endpoints), all FK and filter columns indexed, `EXPLAIN` reviewed for list queries, connection pool sized (`DB_MAX_OPEN`, `DB_MAX_IDLE`), response compression, ETag/Cache-Control for static reads, gzip.
- Reports over 5k rows stream (CSV) or run as a background job with a download link.
- Frontend: Lighthouse performance ≥ 90 on `/`, `/admin`, `/careers` (mobile profile), JS first-load < 200 KB gz per route, images optimised, route-level code splitting, no blocking fonts.

## 7. Quality gates (what "done" means)
- **Unit/integration (Go)**: ≥ 80% line coverage on `app/core` and each module's service layer, all passing, race detector clean (`go test -race ./...`).
- **Functional (Playwright)**: E2E for every user story in section 8, run against the real stack (Next.js + Goravel + Postgres), covering employee, admin, mobile viewport and careers; zero failures, no flaky retries needed.
- **Security**: OWASP audit with the security-audit skill plus dynamic tests in `qa/security` (authz matrix, IDOR, injection, CSRF, JWT tampering, rate limit, headers, upload abuse, mass assignment). No open Critical/High; Medium needs a written accepted-risk note.
- **Performance**: perf report meets section 6.
- The **Product Owner** signs off only when all three gates are green and recorded in `qa/reports/SIGNOFF.md`, then triggers deploy.

## 8. Scope: modules and user stories
Payroll **calculation** is mocked (rules engine with Nigeria PAYE/pension/NHF, Ghana, Kenya, Canada simplified tables, clearly labelled mock), payout goes through `PayoutProvider` interface with `MockProvider` (default) and a `CrayProvider` stub for later. Everything else is real, end to end.
0. **platform** (super admin): tenants CRUD, plans/limits, branding, tenant admin invite, suspend/delete, usage, platform audit, read-only impersonation.
1. **core**: tenant context + RLS, auth, MFA, sessions, roles/permissions, entities, audit, notifications.
2. **people**: employees, org/departments/grades, documents, bank details (encrypted), change requests with approval, directory, org chart, employee lifecycle states.
3. **timeoff**: leave types/policies, balances, requests, approvals, calendar, public holidays per country.
4. **payroll** (mock calc): pay groups, salary structures, runs (draft, calculate, review, approve, pay, file), payslips (PDF), variance, statutory schedules, bank file, history, reversal; bonuses; loans/deductions.
5. **benefits**: plans, HMO providers, enrolment, dependants, open enrolment, premium and pay-link.
6. **expenses**: claims, receipts, policy limits, flags (duplicate, over limit), approval chain, reimbursement into payroll or payout, history.
7. **recruitment (ATS)**: vacancies, public careers page, applications, pipeline stages, interviews, scorecards, offers, convert to employee (starts onboarding).
8. **performance**: cycles, goals/OKRs, reviews, calibration, feedback, 1:1 notes.
9. **learning (LMS)**: courses (video/doc/SCORM-lite/quiz), assignments, enrolments, progress, quizzes, certificates, mandatory-training compliance, admin upload.
10. **surveys**: pulse and engagement surveys, anonymous responses, results with minimum-cohort size, eNPS.
11. **assets**: device inventory, assignment, returns, stocktake, employee "my devices".
12. **integrations**: connector framework + access packs + joiner/mover/leaver workflows for Slack, Google Workspace, Jira, GitHub, GitLab, Zoho Books, and others; real HTTP adapters where a token is configured, otherwise deterministic simulated adapter; provisioning log, retries, manual-task fallback.
13. **onboarding/offboarding**: checklists, tasks, owners, due dates, provisioning triggers, exit interview, asset recovery, final pay, 90 day deletion.
14. **content**: intranet feed/news, policies and docs with acknowledgement, directory search, global search.
15. **reports**: report library, builder (dataset, columns, filters, group, sort), run/export (CSV/XLSX/PDF), schedules, recent exports, payroll history, expense history, audit log viewer, dashboard metrics.

## 9. Brand and design tokens
navy `#0B2E66`, royal `#1E498F`, yellow `#F6CD58`, coral `#F76C6C`, sky `#B4CDED`, tint `#E8F0FB`, cream `#FFF6DC`, page bg `#F6F8FC`, border `#E3EAF6`, muted `#4F6A94`. Font Manrope. Tri-colour bar (yellow 560 / coral 280 / sky 240). Logo files extracted at `/home/claude/cray-people/logo_assets.py` (base64 PNG data URIs); export to `frontend/public/brand/`. Admin sidebar is white with ADMIN tag, route pill and audit banner. Charts: gradient area, stacked bars, donut, funnel, heatmap, hbars (see `/home/claude/cray-people/charts.py` for the exact SVG logic to port to React).

## 10. Seed data
`SEED=true` loads deterministic demo data: 6 entities, 268 employees with realistic names and departments, managers, 3 years of payroll runs and expense claims, leave, courses, surveys, vacancies and applicants, devices, integrations in simulated mode. Seed creates tenant **Cray Group** (slug `cray`) with everything below, plus tenant **Acme Holdings** (slug `acme`, 2 entities, 12 employees) for isolation tests. Platform super admin: `super@cray-platform.test`. Demo logins (tenant `cray`): `amina.okafor@cray.test` (hr_admin, MFA code from fixed dev secret in `.env.example`), `kwame.mensah@cray.test` (manager+employee), `tunde.bello@cray.test` (employee), `ngozi.amadi@cray.test` (finance), `chidi.eze@cray.test` (it_admin). Seed refuses to run when `APP_ENV=production` unless `SEED_PROD=true`.

## 11. Multi-currency and the future ledger (design for it now, build later)
Decision from the product owner: the platform becomes multi-currency, and each entity in a tenant will get its own multi-currency ledgers, likely backed by LedgerTrack. Not built in v1, but nothing in v1 may block it.
- **No hard-coded currency anywhere.** Every money value is `(amount_minor bigint, currency char(3))`. Never store money as a bare number. Exchange rates, when needed, are explicit rows with source and timestamp, never recomputed silently.
- **Currency belongs to the entity and to the pay group**, not the tenant. An employee can be paid in a currency different from the entity's base currency; payslips and runs record the pay currency and, when it differs from the entity base, the rate used.
- **Reporting** aggregates per currency and, only when a rate set is chosen, converts into a reporting currency. Dashboards must label the currency they show.
- **Ledger seam**: define `core.LedgerProvider` (interface) now with a `NoopLedger` default: `PostJournal(ctx, entityID, journal)`, `GetBalance(ctx, entityID, account, currency)`, `Reverse(ctx, journalID)`. Payroll approval/payment, expense reimbursement and payroll journals call the seam through a transactional outbox table (`ledger_outbox`: tenant_id, entity_id, idempotency_key, payload, status), so posting to LedgerTrack later is a worker, not a rewrite. Journals are balanced double-entry with minor-unit integers and an idempotency key.
- **Payout seam** already exists (`PayoutProvider`, mock now, Cray rails later); payouts reference the ledger journal they settle.
- Payroll mock keeps per-country statutory tables but must not assume NGN: amounts and thresholds carry their currency.

### 11.1 Ledger backend is LedgerTrack (decided)
All ledgers are managed by **LedgerTrack** (`github.com/noibilism/ledgertrack`, fork of Formance Ledger). Happy People never stores balances as truth; it posts journals and reads balances.
- Implement `LedgerTrackProvider` behind `core.LedgerProvider` (HTTP client, base URL and API key from env `LEDGERTRACK_URL`, `LEDGERTRACK_TOKEN`, secrets encrypted per tenant if stored in DB). `NoopLedger` stays the default when unconfigured, so v1 runs without it.
- Mapping: one LedgerTrack ledger per entity, named `t-{tenant_slug}-e-{entity_code}`; assets carry currency and precision (`NGN/2`, `USD/2`); each posting set is balanced; the outbox `idempotency_key` is sent as the ledger's idempotency key; journal and transaction ids are stored back on the payroll run, expense or payout.
- Account naming (draft): `payroll:expense:{pay_group}`, `payroll:payable:net`, `payroll:payable:paye`, `payroll:payable:pension`, `employees:{employee_id}:wallet` (when wallet payouts exist), `expenses:reimbursable`, `entity:cash:{bank}`. Final chart agreed when the ledger work starts.
- Not in scope for v1: building ledger UIs, multi-currency conversion postings, wallet-native flows. In scope for v1: the interface, outbox table, adapter skeleton with contract tests against a fake server, and config.

## 12. QA hooks required from the backend
- When `APP_ENV != production`, every API response carries `X-DB-Query-Count: <n>` (queries executed for that request) so the N+1 checker in `qa/perf` can assert exact counts. Never emitted in production.
- `token_delivery: "body"` may be requested on login in non-production for test Bearer tokens; production uses httpOnly cookies only.
- Fixed dev TOTP secret is `SEED_TOTP_SECRET` in `.env.example`; seeds refuse to run in production.
- gosec, govulncheck and gitleaks run via `qa/security/static.sh`; the first run showed 10 gosec HIGH and govulncheck failures that must be triaged and fixed before the security gate.
