
## Request from admin part A page agent (people, dashboard, lifecycle, settings)
- `src/components/ui/Toast.tsx`: each toast element needs `data-testid="toast"` and `data-kind="success|error|info"` (qa/TESTIDS.md "Shell"; `expectToast` in qa/e2e/support/helpers.ts selects `[data-testid="toast"][data-kind="success"]`). Currently neither attribute exists, so every e2e `expectToast` fails. Admin part A pages call `useToast()` on every mutation and need no other change once this lands.
- `src/components/ui/Form.tsx` `Field`: optional `name` prop that sets `data-testid="field-<name>"` on the control and `data-testid="error-<name>"` on the error paragraph would let pages drop their local `FormField` (part A ships `src/components/admin/people/form.tsx` as a local workaround).
- `src/components/ui/FilterBar.tsx` `SearchInput`: accept `data-testid` for the input (part A uses a local `SearchBox`).

## Employee portal core + intranet agent (frontend)

1. **EmployeeShell wiring (blocking for the global search and notification e2e specs).** `src/components/employee/EmployeeShell.tsx` is a layout, so it was not edited. The finished components are ready:
   - Replace `CommandPaletteTrigger` + `CommandPalette` and the phone search button with `GlobalSearch` and `MobileSearch` from `@/components/employee/search/GlobalSearch`. Both take the same `commands` array the shell already builds. Desktop: `<GlobalSearch commands={commands} />` in the header (the `search-global` input, ⌘K or Ctrl+K focuses it, results popover `search-results`, calls `GET /search?q=`). Phone app bar: `<MobileSearch commands={commands} />` in place of the search icon button. Drop the `palette` state and the `<CommandPalette>` element.
   - Replace `NotificationsButton` (both header and app bar) with `NotificationsMenu` from `@/components/employee/notifications/NotificationsMenu` (dropdown on desktop, panel on phone, mark all read, internal links only). `Notifications.tsx` can then be deleted.
2. **Shell test ids missing** (QA specs rely on them): `user-menu`, `user-menu-logout`, `tenant-name`, `nav-<slug>` on sidebar links, `nav-admin-console`, `tab-bar`, `tab-<slug>` on the tab bar links, `sidebar` on the aside.
3. **Toast test ids**: `src/components/ui/Toast.tsx` needs `data-testid="toast"` and `data-kind="success|error|info"` on each toast item (specs call `expectToast`).
4. **Assumed endpoints not in API-CONTRACT.md** (backend to confirm, see `docs/FRONTEND-PAGES-DONE.md`): `GET /feed/widgets`, `POST /feed/posts/{id}/vote`, `GET /me/change-requests`, `POST /me/onboarding/tasks/{id}/complete`.

## Request from admin part C page agent (performance, courses, surveys, assets, policies, news, integrations, reports)
1. **Admin nav entry for the new News route.** Add to `src/lib/nav/admin.ts`, group "Talent and operations" (after Policies): `{ key: 'news', label: 'News', href: '/admin/news', icon: 'doc', anyOf: ['content:manage'] }`. The page `/admin/news` (list + editor, `page-admin-news`) is built and works without the nav entry. The e2e slug will be `nav-admin-news`.
2. **Reports sub-routes in nav matching.** `adminActive()` already highlights Reports for `/admin/reports/*`; nothing needed. Integrations: same for `/admin/integrations/*`.
3. **Toast test ids** (also requested by part A and the employee agent): `data-testid="toast"` and `data-kind` on each toast item. Every `expectToast` in `admin.ops.spec.ts` and `admin.reports-settings.spec.ts` depends on it.
4. **Shared form helpers.** Part C ships local helpers in `src/components/admin/ops/` (`forms.tsx` with `Fld`, `TextField`, `SelectField`, `FormModal` carrying `dialog-<name>`, `ConfirmDialog` carrying `btn-confirm`; `DataGrid` with `list-/row-/cell-` ids; `TabBar` with `tab-/panel-` ids; `SearchBox` with `search-<name>` on the input). If the platform agent adds `name` to `Field`, `Modal` test-id passthrough and `data-testid` on `SearchInput`/`Tabs`, these can be deleted.
5. **`Modal`/`Drawer`**: accept `data-testid` on the `<dialog>` so `dialog-<name>` can sit on the dialog itself instead of an inner form wrapper.

## Employee self-service pages (time off, payslips, benefits, expenses, devices, performance, surveys, learning)
- `Toast` (src/components/ui/Toast.tsx): add `data-testid="toast"` and `data-kind="success|error|info"` on each toast item. The QA helpers (`expectToast`) select `[data-testid="toast"][data-kind=...]`; without it every "success toast" assertion in qa/e2e fails.
- `Modal` / `Drawer` (src/components/ui/Modal.tsx): accept and forward `data-testid` (or `...rest`) to the `<dialog>`. Self-service dialogs work around this by putting `data-testid="dialog-<name>"` on a wrapper inside the modal body, which covers fields and buttons but not the header close button.
- CSP (`src/lib/csp.ts`): `media-src` falls back to `default-src 'self'`. Course videos served from a signed storage origin need that origin in `media-src` (or the API must proxy them same-origin through `/api/v1/...`). Images from `blob:` are already allowed (receipt preview).
- Shell mobile tab bar: QA expects `data-testid="tab-bar"` and `tab-<slug>` (for example `tab-time-off`, `tab-payslips`); the Pay tab should link to `/payslips` (slug `payslips`).

## Request from admin workflow agent (payroll, benefits, expenses, recruitment, public careers)
1. **`Modal` / `Drawer` test ids** (same as the other agents): forwarding `data-testid` to the `<dialog>` would let `dialog-<name>` sit on the dialog. Workflow forms put `dialog-<name>` on an inner `<form>` that also holds the submit and cancel buttons, which satisfies `Dialog` in `qa/e2e/support/pages.ts`.
2. **`Tabs` for in-page state**: `src/components/ui/Tabs.tsx` is link based. Workflow screens use local `TabBar`/`TabPanel` (`src/components/admin/workflow/TabBar.tsx`) that emit `tab-<id>` / `panel-<id>` and support arrow keys. Promote to `ui` if wanted.
3. **JSON-LD**: `/careers/[vacancyId]` needs an inline `application/ld+json` block. React escapes string children, so `src/components/careers/public/JsonLd.tsx` uses `dangerouslySetInnerHTML` with an eslint-disable on one line, fed only from `JSON.stringify` with `<`, `>`, `&`, U+2028/9 escaped (unit tested). If the lint rule must stay absolute, the platform agent should offer a sanctioned JSON-LD component.
4. **Mock handler order**: `src/mocks/modules/workflow-support.ts` (entities list, people search) is registered last in `moduleHandlers` so the owners of `/admin/entities` and `/admin/people` win.

## Request from the people module agent
1. **Step-up MFA helper.** `core` should expose `core.VerifyStepUp(ctx, db, principal, code) error` (TOTP check with its own replay guard, rate limit, 422 on `mfa_code`). `people/reveal.go` reads `users.mfa_secret_enc` itself and keeps a private `people_stepup` replay table; every module that reveals secrets will otherwise copy that.
2. **Module job hook.** There is no way to register a periodic job, so scheduled promotions, pre-hire activation (start date reached) and notice completion run lazily: `people.ApplyDueChanges(ctx, db, tenant)` is called on admin list and detail reads. A `core.Job` registry (per tenant, every N minutes) would let it run on time. The function is exported and idempotent.
3. **Streaming responses and upload helpers.** `core` has no streamed response or multipart helper, so CSV export buffers up to 100,000 rows (about 15 MB) in memory and uploads are parsed with `ParseMultipartForm(2 MB)` inside the module. A `core.Stream(ctx, contentType, fn(io.Writer))` that keeps the request transaction open until the writer returns, plus `core.ReadUpload(ctx, maxBytes, allowedExt)`, would remove both.
4. **Event catalogue (note only).** The four `employee.*` events follow the catalogue in `core/events.go`; `employee.hired` also carries `job_title` and `employee_number`, `employee.moved` carries `kind` (promotion, transfer, manager_change). No change needed beyond mentioning the extra keys.
5. **Blob store.** Document bytes live in Postgres (`employee_document_blobs`) behind `people.SetBlobStore`. A core object-store interface would let all modules share one backend.

## Request from the integlife agent (integrations, lifecycle)
1. **Start the module jobs from `main.go`.** `integrations.StartJobs(ctx)` (provisioning worker, every 15 s, plus webhook delivery pruning) and `lifecycle.StartJobs(ctx)` (retention, every 6 h) are exported and idempotent. Today each module starts its own goroutine from `Register` (skipped when `APP_ENV=test`, or `INTEGRATIONS_WORKER=false` / `LIFECYCLE_JOBS=false`) because `main.go` only calls `platform.StartJobs`. Please call them next to it with the process context so they stop on shutdown, or provide a `core.Job` registry.
2. **Event catalogue additions** for `core/events.go`: `provisioning.requested` (employee_id, kind joiner|mover|leaver, start_date | effective_date | last_day, immediate bool; emitted by lifecycle, consumed by integrations); `provisioning.action.done` (employee_id, provider, kind, event_kind, action_id; emitted by integrations); `offboarding.started` (employee_id, case_id, last_day, reason); `offboarding.access_revoked` (employee_id, case_id); `offboarding.final_pay.flagged` (employee_id, case_id, last_day, status); `offboarding.retention.purged`; `lifecycle.case.completed` (case_id).
3. **Login lock on revoke.** Revoking access should end the person's sessions and block login. Lifecycle only emits `offboarding.access_revoked`; core (auth) should subscribe, or expose `core.RevokeUserSessions(ctx, db, tenant, userID)` so lifecycle can call it.
4. **People** should subscribe to `offboarding.started` and move the employee to `notice` with the given `last_day` and reason (people owns `employees.status`); lifecycle never writes that table.
5. **Assets** should emit `asset.assigned` and `asset.returned` with `asset_id`, `employee_id`, and ideally `name` and `tag` (the offboarding screen lists devices from them).
6. **Payroll** should consume `offboarding.final_pay.flagged` to include final pay and leave payout in the next run.
7. **Env documentation.** `INTEGRATIONS_LIVE` (true, or a comma list of provider ids), `INTEGRATIONS_EXTRA_HOSTS` (operator allowlist for self managed vendor hosts), `INTEGRATIONS_WORKER`, `INTEGRATIONS_WORKER_INTERVAL_SECONDS` and `LIFECYCLE_JOBS` belong in `.env.example` and the deployment notes.
8. **Query counting for tests.** There is no way to count statements per request. A `core.QueryCounter` on the request context (test builds only) would let every module assert list endpoints stay flat.


## Request from the timeben module agent (timeoff, benefits)
1. **Scheduled jobs.** Leave accruals and carry-over expiry are lazy (run on reads) plus `POST /admin/leave/accruals/run`; benefits has no time based work yet, but window closing and start dates are evaluated at read time. A `core.Job` registry (per tenant, daily) would let `timeoff.RunProvisioning(ctx, db, tenant, nil, today)` run on time.
2. **Upload helper and object store.** Both modules parse multipart themselves and store files under `STORAGE_DIR` through `app/lib/timeben`. A shared `core.ReadUpload(ctx, maxBytes, allowedExt)` and an object store interface (the same request as the people agent) would remove that and make files survive container replacement.
3. **Payroll integration (note).** Payroll should call `benefits.BenefitDeductions` and `timeoff.UnpaidDays` inside its run transaction; both are read only and documented in `docs/modules/benefits.md` and `docs/modules/timeoff.md`.

## Request from the talent agent (performance, learning, surveys)
1. **Query counter header.** `X-DB-Query-Count` is not emitted by core, so the query budget assertions in the three modules log and skip. Emit it in test and dev mode.
2. **Background job hook.** There is no `core.Job` registry. Learning starts its own fan-out worker from `Register` (skipped when `APP_ENV=test`). A shared start/stop hook with tenant iteration would also serve survey auto-close at `closes_at`, review and certificate expiry reminders.
3. **Upload and stream helper plus object store.** Learning reads uploads into memory under the global `UPLOAD_LIMIT_MB` (default 25) and stores on the local filesystem (`LEARNING_STORAGE_DIR`). The UI promises 2 GB video and 500 MB SCORM; that needs a streaming multipart helper with a per route limit and an object store.
4. **Note.** `learning.SearchHit` is defined in `app/modules/learning/api.go`; the global search should import it from there.

## Request from the assetscontent agent (assets, content)
1. **Start the jobs from `main.go`.** `content.StartJobs(ctx)` (policy reminder sweep, every 6 h) is exported and idempotent. `Register` starts it itself with a background context unless `APP_ENV=test` or `CONTENT_JOBS=false`; calling it with the process context next to `platform.StartJobs` lets it stop on shutdown. A `core.Job` registry would replace all of these.
2. **Env documentation.** `STORAGE_DIR` (policy files, default `./storage`) and `CONTENT_JOBS` belong in `.env.example` and the deployment notes. An object store interface in core (same request as people and timeben) would let content use it instead of the local disk.
3. **Search providers.** people should register a `searchreg` provider `people` and learning a `courses` provider (`app/lib/content/searchreg`); until then search uses built in fallbacks for people, policies and news and returns no courses.
4. **Router middleware gotcha.** goravel `Group.Middleware` appends to a shared slice, so a derived router that is kept and reused leaks middleware into later routes (idempotency stopped replaying). Modules must build a fresh chain per route. A note in `MODULE-AGENT-BRIEF.md` or a core helper that returns a fresh chain would prevent it.
5. **Query counting for tests.** Same as the integlife request: a `core.QueryCounter` for list endpoint tests.
6. **Payload hygiene.** `core.Bind` does not reject NUL bytes or invalid UTF-8 (Postgres answers 500). `app/lib/content/clean.Struct` does the check after `Bind` today; core could do it for everyone.

## Request from the payroll agent
1. **Start jobs from `main.go`.** `payroll.StartJobs(ctx)` (ledger outbox worker) is exported and idempotent. `Register` starts it itself unless `APP_ENV=test` or `PAYROLL_WORKER=off`.
2. **Testkit database name.** `app/testkit/testkit.go` hardcodes the test database, so parallel agents and CI collide. Please read it from an env var such as `TEST_DB_DATABASE`.
3. **Query counter.** Same as earlier requests: a `core.QueryCounter` or `X-DB-Query-Count`. Payroll uses a package variable `dbFor` wrapped in tests as a workaround.
4. **Object store.** Payroll files go to the local filesystem (`PAYROLL_STORAGE_DIR`, default `storage/app`). A shared object store interface would replace it.
5. **Env documentation.** `PAYROLL_STORAGE_DIR` and `PAYROLL_WORKER` belong in `.env.example`.

## Request from the exprec agent (expenses, recruitment)
1. **Recruitment write permission.** Only `recruit:read` exists, so every recruiting action (move, notes, offers, hire, anonymise) is gated by it. Please add `recruit:write` (recruiter and hr_admin) and a separate `recruit:offer` if offers should be narrower; the module will switch the mutating routes to it.
2. **Start jobs from `main.go`.** `recruitment.StartJobs(ctx)` (offer expiry and PII retention sweep, every 6 h) is exported and idempotent. Expenses has no worker.
3. **Hire wiring (needs one adapter, which I may not write because I cannot import people).** In bootstrap: `recruitment.SetEmployeeCreator(recruitment.EmployeeCreatorFunc(func(ctx context.Context, db core.DBTX, p *core.Principal, in recruitment.NewHire) (uuid.UUID, error) { e, err := people.CreateEmployee(ctx, db, p, people.NewEmployee{ /* map in */ }); return e.ID, err }))`. Without it, `offer.accepted` is still emitted (`employee_created:false`) and people should subscribe, create the employee, and emit `employee.hired` with `application_id` so recruitment links it. People should skip when the payload says `employee_created:true`.
4. **Payroll seams.** `expenses.SetJournalPoster` (adapt `payroll.PostJournal`) and `expenses.SetPayer` (adapt the payout provider) are wired by payroll or main. Until then the default emits `ledger.journal.requested` and the payer is a labelled mock.
5. **Event catalogue.** Add `expense.approved` (claim_id, employee_id, amount_minor, currency, entity_id), `expense.paid` (same plus batch reference), `ledger.journal.requested` (entity_id, journal), `offer.accepted` (richer payload above) and the `application_id` key on `employee.hired`.
6. **Testkit database name.** `app/testkit/testkit.go` hardcodes the test database (same as the payroll request). I ran against a patched copy; main still needs `TEST_DB_DATABASE`.
7. **Query counter.** Same as earlier requests; both modules use a package variable `dbFor` wrapped in tests.
8. **Multipart parsing.** The framework parses multipart on the first `ctx.Request()` call, so `r.MultipartForm` is already populated in handlers and a streaming reader sees an empty body. `app/lib/exprec/files.ParseForm` handles both; a `core.ReadUpload` (requested before) would replace it. Also an object store interface: files live under `tenants/{id}/{expenses|recruitment}/` on local disk (`STORAGE_DIR`).


## Request from the reports agent
1. **Audit viewer shape.** Core's `/admin/audit` and `/admin/audit/verify` return rows without `at`, `actor`, `object`, `before`, `after`, `hash` and a verify answer without `valid`/`status`, which is what the frontend codes to. `reports.AuditSearch` and `reports.AuditVerify` (mounted at `/admin/reports/audit*`) already implement them with redaction, cursor paging and rate limiting. Either delegate core's two routes to them or add those fields in core, then the alias can go.
2. **Query counter.** A `core.QueryCounter` and an `X-DB-Query-Count` header in test mode. The reports module wraps the request transaction in its own `countingDB` to enforce N+1 budgets.
3. **Job registry and principal builder.** Schedules compute `next_run_at` but nothing runs them. Needs a timer/job registry in core plus an exported helper that builds a Principal for a stored user id so a due schedule can run with the owner's permissions and entity scope, then an email delivery hook.
4. **Streaming and object storage.** Large exports are rendered in memory (cap 100,000 rows) and stored as gzip NDJSON in a table. A streaming response helper and the object store interface (already requested by other modules) would let runs live outside Postgres.

## Frontend integration findings (real-stack run)

Found while clicking the Playwright suite through the real API. Frontend defects were fixed in the frontend; these are backend or contract items. Nothing here was patched in backend/app.

1. Audit `action` filter is an exact match. `GET /platform/audit?action=impersonate` returns nothing; rows store `platform.tenant.impersonate`. The platform e2e filters by the short verb. Expected: accept the short verb (suffix or prefix match) or document the full names in API-CONTRACT.
2. Platform tenant list has no employee or entity counts. `GET /platform/tenants` rows lack `employee_count` and `entity_count`; the UI shows the plan limit instead and reads usage from `/platform/tenants/{id}/usage` on the detail page only.
3. Impersonation has no cookie exchange. `POST /platform/tenants/{id}/impersonate` returns an `access_token` only. The frontend added a same-origin route (`POST /session/impersonate`) that sets the httpOnly `cray_at` cookie from the token and drops `cray_rt`. A first-class backend endpoint that sets `cray_at` (and a matching DELETE) would remove that shim.
4. Hrefs in API payloads do not match web routes. Notifications and dashboard items link to `/policies/{id}` and `/people/{id}`. The web routes are `/policies?doc={id}` and `/directory`. Worked around with redirects in next.config.ts. Preferred: emit the web route.
5. `GET /admin/people` returns 403 for the IT admin persona, while `/directory` is open to all employees. The asset assign picker therefore uses `/directory` (ids are employee ids, accepted by `POST /admin/assets/{id}/assign`). Confirm that is intended.
6. Expense status after finance approval is `finance_approved` (not `approved`). The frontend normalises it. API-CONTRACT lists `approved`; one of them should change.
7. Login rate limit (10 per 15 min per account) is shared across failed attempts and successful ones from repeated test runs. Local runs need an API restart to clear it. A test-only reset or a higher limit when `APP_ENV=test` would help.
8. Per-account login rate limit is hard-coded (10 per 15 min, in-memory) and cannot be configured. A full e2e run logs the same persona in dozens of times (API login plus UI login per test), so later specs get 429 on login (`tunde.bello` in isolation.spec and employee.portal.spec). Add an env knob (for example `LOGIN_RATE_PER_ACCOUNT`) so test stacks can raise it. The runs below restart the API between spec files as a workaround.
9. `GET /auth/me` has no `employee_id`. devices-policies-profile.spec reads `user.employee_id` to call `POST /admin/assets/{id}/assign`, which then 422s with `employee_id` invalid. Either expose it on the user object or have the spec use `/me/profile`.
10. Seeded persona `tunde` shows no bank account in `GET /me/bank` (payslips.spec "bank details are masked" finds no `bank-account`). Seed a masked bank record for tunde, or confirm the response shape.
11. E2E data accumulates across runs on one DB (headcount 285 vs the spec's "seeded 268"; the seed is idempotent so it does not reset). The headcount spec only passes on a fresh seed. A reseed/reset command (`seed --fresh`) would help.
12. TOTP replay protection plus API+UI login in the same step makes the first MFA login after an API restart fail intermittently ("That code is not correct or has expired"). Specs now run with a 120 s timeout; consider a tolerance of one step on verify when the previous step was used by a different session.
