# Time off module (`app/modules/timeoff`)

Owner of leave types and policies, public holidays, the leave ledger (balances), requests with manager approval and HR override, attachments, the team calendar and three years of seeded leave history. Shares `app/lib/timeben` (file storage) with the benefits module.

## Endpoints versus the contract
Everything in `docs/API-CONTRACT.md` section "Time off" is implemented; that section was rewritten from the code and is authoritative. Additions beyond the original contract: `GET /me/leave/requests/{id}`, attachments (upload and download), `/admin/leave/requests/{id}/approve|reject|cancel`, `/admin/leave/balances`, `/admin/leave/ledger`, `/admin/leave/reconcile`, `/admin/leave/accruals/run`, `PATCH|DELETE /admin/leave/holidays/{id}`, and `scope=org` on the calendar.

Guards: `/me/*` need a signed-in user with an employee record (`core.Me`); `/team/*` need `team:access` and only ever touch direct reports; `/admin/leave/*` use `core.WithPerm(core.Admin(r), "timeoff:manage")` and honour entity scoped grants (objects outside the scope are 404). `/calendar/team`, `/holidays` and the attachment download are signed-in routes that authorise per object inside the handler (owner, manager, or HR in scope).

## Design
- **Ledger, not counters.** `leave_ledger` is append-only (trigger `leave_ledger_immutable` refuses UPDATE and DELETE). Rows: accrual, carry_out, carry_over (with `expires_on`), expiry, usage, reversal, adjustment. A balance is the sum of rows; `ref_key` makes every system grant idempotent (`grant:2026`, `acc:2026-03`, `carry:2026:in`, `exp:2026`, `use:<request>:<year>`). `GET /admin/leave/reconcile` re-derives what the ledger should hold from the requests and lists differences (zero on seed and after every test).
- **Policies.** Per leave type, optionally per entity or grade (entity beats grade beats default; latest `effective_from` wins). Accrual is `upfront` (granted for this year and next), `monthly` (accrues on the first of each month, the last month absorbs rounding) or `none`. Mid-year joiners are pro-rated by whole months and rounded to half days. Carry-over is capped and may expire after N months (the unused part is written off as an `expiry` row, usage first consumes carry-over). `enforce_balance=false` types (maternity, paternity, unpaid) show `unlimited: true`.
- **Working days.** Monday to Friday minus the employee's country public holidays; a half day (`am|pm`) on a single day costs 0.5. Requests that cross a year are split per leave year. Public holidays are generated for NG, KE, GH, CA and GB for 2024 to 2027 (Easter based, weekend observance per country, a table of Islamic dates) and editable by HR.
- **Concurrency.** Every balance changing path takes `pg_advisory_xact_lock` per employee, then `FOR UPDATE` on the request. Six parallel requests against a two day balance never overspend (tested).
- **State machine.** pending to approved|rejected|cancelled, approved to cancelled; rejected and cancelled are final. A request that has started can only be cancelled by HR. Deciding or cancelling twice is 409. Nobody decides their own request (403), manager or HR route alike.
- **Privacy.** Types flagged `is_private` (sick, compassionate, maternity) never reveal their type to anyone but the owner, their manager and HR; the calendar shows only "away" to others, approved leave only.
- **Files.** Attachments go through `lib/timeben.Save`: 5 MB, extension allowlist (pdf, png, jpg, jpeg), content sniffing, random storage key under `tenants/{tenant}/leave/{request}/`, sanitised display name, max 5 per request; downloads are `attachment` with `nosniff` and audited.

## Tables (migration 200)
`leave_types`, `leave_policies`, `public_holidays`, `leave_requests` (status check, `year_days` jsonb, `version`, `source`), `leave_attachments`, `leave_ledger`. All have forced RLS (`enable_tenant_rls`), composite tenant foreign keys and list indexes on tenant plus lookup columns. Days are `numeric(6,2)`; the code carries hundredths as `int64`.

## Events
Emits `leave.approved` (`employee_id, request_id, from, to, days`; idempotent per request). Consumes `employee.hired` (pro-rated grants as of the start date) and `employee.terminated` (cancels pending and approved leave that starts after `last_day` and returns the days). Subscriptions are registered once from `New()`.

## Exported API for other modules (`api.go`)
`Balances(ctx, db, tenant, employee, year)`, `OutOn(ctx, db, tenant, date, entityID, limit)` (who is away, type never exposed), `UnpaidDays(ctx, db, tenant, entity, from, to)` (approved unpaid working days per employee inside a period, for payroll), `RunProvisioning(ctx, db, tenant, scope, asOf)` (idempotent monthly job body), `Reconcile`.

## Seeds (order 200)
6 leave types, 12 policies (group, Kenya, Canada, Ghana, senior grades), public holidays 2024 to 2027 for each entity country, and deterministic leave history for every employee for the current year and the two before it (hash seeded, set-based inserts, about 1 s for 280 employees): annual leave in believable blocks around holidays, sick days, some compassionate, a few maternity, paternity and unpaid, a small share rejected or cancelled, and about 25 pending requests. Tunde Bello has two pending requests inside the next ten days (2 days and a pm half day) and Kwame Mensah has one; neither collides with the e2e window of +21 to +90 days. Written once (`source='seed'`); a second run adds nothing (tested). Balances reconcile to zero differences.

## Deviations and known gaps
- Zero day requests (only weekends or holidays) are accepted with `days: 0` instead of refused, so a person can still record a note; they cost nothing.
- Leave can only be booked up to 31 December of next year (grants are written one year ahead), with a clear 422.
- The monthly accrual job has no scheduler (no `core.Job` yet, see `docs/CORE-REQUESTS.md`): accruals and carry-over expiry run lazily when an employee's balances or a request are read, and `POST /admin/leave/accruals/run` runs them for everyone.
- Attachments live on the local filesystem (`STORAGE_DIR`, default `storage/`), not in an object store.
- Leave type labels and colours are per tenant; there is no translation.

## Tests
`go test -race -cover ./app/modules/timeoff/` (integration through the real HTTP stack plus unit tests): every endpoint happy path, validation and mass assignment, 401, 403, cross tenant 404, IDOR (employee, manager, HR self approval), state machine table test, cancel and reject restore balances, half days and weekends, working day maths with holidays and year splits, monthly accrual, carry-over and expiry, policy resolution, idempotency key, concurrency on a small balance, calendar privacy, attachment abuse (type, content, size, traversal, ownership, headers), events in and out, the public API, seed idempotency and reconcile, a latency guard on list endpoints. Coverage above 80 percent of statements on a fresh database.
