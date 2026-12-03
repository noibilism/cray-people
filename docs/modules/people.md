# People module (`app/modules/people`)

Owner of the employee record: profile, documents, bank, history, directory, team, admin people management, change requests, CSV import and export, and audited reveal of sensitive data.

## Endpoints versus the contract
All endpoints in `docs/API-CONTRACT.md` section "People" are implemented; that section was rewritten from the code and is authoritative. Additions beyond the original contract: saved views (`/admin/people/views`), `/admin/people/{id}/history`, history cancel, admin profile, bank, and document endpoints (upload, verify, reject, download), `/me/change-requests/{id}/cancel`, `DELETE /me/documents/{id}`, `/me/documents/{id}/download`.

Permissions: `/me/*`, `/directory*`, `/org-chart` need a signed-in user (`core.Me`/`Authed`); `/team*` need `team:access`; read admin routes `people:read`; writes, import and change-request decisions `people:write`; reveal `people:reveal`; the pay block of `GET /admin/people/{id}` additionally needs `payroll:read`. Every admin route uses `core.WithPerm` explicitly. Entity scoped grants are honoured through `core.Scope` on every admin read and write (object lookups return 404 outside the scope).

## Tables (migrations 100 to 104)
- `employees` (100, foundation): the record, plus generated `search_text` and a trigram GIN index (103) for directory and admin search; supporting indexes for country, grade, location, cost centre, start date, notice and onboarding sweeps.
- `employee_profiles` (101): legal name, address, emergency contact, and encrypted date of birth, national id, tax id, pension PIN (AES-GCM through `core.Crypto`, label bound; `*_last4` columns for masks).
- `employee_bank_accounts` (101): encrypted account number, `account_last4`, status active/superseded, one active row per employee (partial unique index). Changes supersede, never overwrite.
- `employee_documents`, `employee_document_blobs` (101): type, status pending/verified/rejected, `expires_at`, random storage key under `tenants/{tenant}/people/documents/`, sha256, soft delete; bytes in Postgres behind the `BlobStore` interface (`people.SetBlobStore`).
- `employment_history` (102): hired, promotion, transfer, manager_change, update, terminate rows with `effective_date`, `state` applied|scheduled|cancelled and a `changes` JSON diff.
- `change_requests` (102): field allowlist, value plain or encrypted (`new_value` XOR `new_value_enc`), one pending per (employee, field), decision fields.
- `people_saved_views`, `people_import_batches`, `people_stepup` (104).
All tables have forced RLS (`enable_tenant_rls`; sensitive ones with the sensitive flag), composite tenant foreign keys and indexes on the tenant plus lookup columns. Money is not stored here (the employee row only holds the pay currency).

## Events
Emitted (catalogue in `core/events.go`): `employee.hired` (create, import, `CreateEmployee`), `employee.updated` (patch, admin profile), `employee.moved` (promotion, transfer, manager change; scheduled ones fire when applied), `employee.terminated`. Idempotency keys are derived from the object so retries never double emit. Consumed: none.

## Exported API for other modules (`api.go`, `detail.go`)
`EmployeeBriefByID|ByUser`, `EmployeeBriefs` (batched), `DirectReports`, `ManagerChain`, `Search(ctx, db, q, limit)` (global search hits), `ExpiringDocuments`, `Anniversaries`, `CreateEmployee` (used by recruitment on offer acceptance; same validation, history, event and audit as the endpoint), `ApplyDueChanges`, `RegisterDetailTab` (time_off, devices, learning, performance, access providers for the admin detail), `SetPaySummaryProvider` (payroll registers its summary; salary-like keys are stripped), `SetBlobStore`.

## Privacy and security decisions
- `GET /admin/people/{id}` never contains salary. The `pay` block exists only with `payroll:read`, holds a link to payroll, masked tax id, pension PIN and bank, and whatever the payroll provider returns minus keys containing salary, base_pay, gross, net_pay, ctc, wage or bonus. Viewing it is audited (`people.pay.view`). The people module reads no payroll table.
- Date of birth, national id, tax id, pension PIN and bank number leave the server only through `POST /admin/people/{id}/reveal` (people:reveal plus a fresh TOTP, 12 attempts per 10 minutes, replay guarded, one code reusable for 90 seconds across fields, `Cache-Control: no-store`, audited as sensitive, value never logged) or to the owner on `/me/profile`.
- Uploads: 10 MB cap, extension allowlist, magic byte sniffing, markup and script content refused, sanitised names (NUL rejected), random storage keys, 60 documents per person, `attachment`, `nosniff`, `no-store` and a restrictive CSP on download.
- Import and export: formula injection guard (`'` prefix), UTF-8 check, 2000 rows or 5 MB, row errors with line numbers, savepoint per row, dry run, all-or-nothing unless `partial=true`; export is audited and never includes identity numbers, bank or salary.
- State machines are enforced under row locks: change requests pending to approved|rejected|cancelled, documents pending to verified|rejected (a verified document can be revoked by rejecting it), terminated people accept only name and contact corrections, manager loops and departed managers are refused, nobody decides their own change request.

## Seeds
`foundation_seed.go` keeps 268 Cray and 12 Acme employees, ids by employee number, demo user links. `seed_people.go` adds, in set-based statements (about 0.4 s for a re-run): profiles with encrypted identifiers and emergency contacts, one encrypted bank account each, contract, government id (some pending, some expired or expiring) and certificate documents with a small valid PDF, hire plus promotion, transfer and manager-change history over three years, and 7 Cray plus 1 Acme change requests (pending, approved, rejected; none for Tunde Bello or Kwame Mensah). Re-running backfills missing rows and duplicates nothing (tested).

## Tests
`go test -race -cover ./app/modules/people/` (integration through the real HTTP stack and unit tests): happy path per endpoint, validation, 401, 403, cross-tenant 404, IDOR (employee, manager), idempotency (create, import replay), concurrency (change request approve race, document decision race, terminate race, parallel employee numbers), upload abuse, import and export, reveal with replay and rate limit, events, scheduled changes, seed idempotency, plus benchmarks per list endpoint (`go test -bench . -run XXX ./app/modules/people/`). List endpoints use single joined queries with keyset pagination; a latency test fails if a full page is slow. Coverage is above 80 percent of statements.

## Deviations and known gaps
- Export buffers the CSV in memory (cap 100,000 rows) because core has no streaming response; see `docs/CORE-REQUESTS.md`.
- Scheduled changes, pre-hire activation and notice completion run lazily on admin reads (`ApplyDueChanges`) because core has no job hook.
- `/org-chart` is a flat list (no `root` parameter, no nesting).
- Search uses `LIKE` on a generated lower-cased column backed by a trigram GIN index; at 268 rows the planner prefers the tenant index, the trigram index takes over as the table grows. Not load tested at 20,000 rows in this environment.
- Document bytes are in Postgres; an object store can be plugged in with `SetBlobStore`.
- An entity-scoped admin was verified through the shared scope helper only, not with a dedicated integration test.
- The test database is shared and persistent: tests create people and never delete them, and assertions allow for that.

## Needs from other modules
- payroll: call `people.SetPaySummaryProvider` at start-up with a function returning a summary (last pay date, currency, next pay date); salary keys are dropped by this module anyway.
- time off, assets, learning, performance, integrations: call `people.RegisterDetailTab(name, fn)` to fill the matching tab of the admin detail.
- recruitment: call `people.CreateEmployee` when an offer is accepted.
- search/content: call `people.Search`.
- onboarding and integrations: subscribe to `employee.hired|moved|terminated`.
