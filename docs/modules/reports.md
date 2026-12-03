# Reports module (`app/modules/reports`)

The reporting layer the product was missing: a catalogue of ready made reports over every module, a generic runner with paging, totals and CSV or XLSX export, saved report definitions (the builder), schedule definitions with a record of each run, the admin and personal dashboards, and the audit log viewer. Migration range 850 to 899 (`850_reports_core.sql`). The module reads other modules' tables and never writes to them (one documented exception in the seed). Nothing is materialised: every number is a live grouped query.

## What exists

| Area | Routes (all under `/api/v1`) | Permission |
|---|---|---|
| Catalogue | `GET /admin/reports/library`, `GET /admin/reports/library/{key}` | `reports:read` (each report additionally needs its module permission) |
| Run, page, totals | `GET /admin/reports/library/{key}/data?<params>&page&limit&sort` | `reports:read` + report permission |
| Run and keep | `POST /admin/reports/run`, `GET /admin/reports/runs`, `GET /admin/reports/runs/{id}`, `GET /admin/reports/runs/{id}/download?format=csv\|xlsx` | `reports:read` |
| Builder | `GET /admin/reports/datasets`, `POST /admin/reports/preview`, `GET/POST /admin/reports/definitions`, `GET/PATCH/DELETE /admin/reports/definitions/{id}` | `reports:read` + dataset permission |
| Schedules | `GET/POST /admin/reports/schedules`, `GET/PATCH/DELETE /admin/reports/schedules/{id}`, `POST /admin/reports/schedules/{id}/run`, `GET /admin/reports/schedules/{id}/runs` | `reports:read` |
| Audit viewer | `GET /admin/reports/audit`, `GET /admin/reports/audit/verify`, `GET /admin/audit/export` (alias `/admin/reports/audit/export`) | `audit:read` |
| Dashboards | `GET /admin/dashboard?entity&from&to`, `GET /me/dashboard` | `dashboard:read`; any signed in employee (`me:access`) |

Every route has an explicit `WithPerm`. Run, schedule run, download, preview, data and export have per route rate limits; creating a run, definition or schedule honours `Idempotency-Key`.

### The catalogue (23 reports)
Each report declares key, title, description, category, module, required permission, a typed parameter schema (date, month, year, entity, department, status, currency, enum, id), typed columns (text, int, number, money, percent, date, datetime, bool), a default sort with a tie breaker, and its SQL. Parameters are parsed and validated before they reach SQL; the SQL only ever receives bound arguments. Sorting accepts visible column keys only.

| Group | Reports (key) |
|---|---|
| People | `headcount`, `headcount-movement`, `joiners-leavers`, `attrition` |
| Payroll (needs `payroll:read`) | `payroll-runs` (entity, year, status; totals, variance against the previous run), `payroll-cost-by-department`, `statutory-remittance` (PAYE, pension, NHF, other, due date) |
| Expenses | `expense-history` (category, employee, month, status, flags), `expense-summary` |
| Time off | `leave-balances`, `leave-liability` (the money column needs `payroll:read`), `absence-by-department` |
| Benefits | `benefits-enrolment` (enrolment and premiums) |
| Recruitment | `recruitment-funnel`, `time-to-hire` |
| Learning, performance, surveys | `training-compliance`, `performance-completion`, `survey-participation` |
| Assets | `asset-register`, `assets-unreturned` |
| Access | `provisioning-activity` |
| Content | `policy-acknowledgement` |
| Audit | `audit-log` |

A report is invisible (404, and absent from the library) to anyone who lacks its permission. Pay columns inside otherwise open reports (for example `leave-liability`) are removed from the columns, the SQL and the export when the caller lacks `payroll:read`. Entity scoping: every report applies the caller's grant (`ScopeFor(perm)`), so an entity limited role sees only its entities in rows, totals and exports.

### Runs, export and schedules
- `POST /admin/reports/run` takes one of `report_id` (catalogue key or saved definition id), `definition_id` or an inline `definition`, plus `params` and `format` (`csv` default, `xlsx`). It runs the query once, stores the result as gzip NDJSON in `report_run_files` (sensitive RLS table) and a metadata row in `report_runs` (row count, truncated flag, size, SHA-256, `sensitive`), and returns the run with a 10 row preview.
- Downloads re-render the stored rows as CSV or XLSX, so one run can be fetched in either format. Only the person who ran the report can download it, and only while they still hold `reports:read`, the report's permission and, for payroll runs, `payroll:read`. Responses are `attachment`, `no-store`, `nosniff`.
- Every run (`reports.run`), every download (`reports.download`, flagged `sensitive` when the run holds payroll data), every payroll data page view (`reports.view`), every definition and schedule change, and every audit export (`audit.export`) writes an audit event.
- Row cap: `MaxExportRows` = 100,000 per run, 30 second statement timeout; a capped run is marked `truncated`. Runs older than 30 days are deleted when the next run is stored.
- CSV: UTF-8 with BOM, money in major units using the currency's exponent (NGN 2, JPY 0, KWD 3), text cells that begin with `= + - @` or a tab are prefixed with an apostrophe. XLSX: own minimal writer (`archive/zip`, inline strings, frozen header, filter, styled money/date cells); text is XML escaped and never stored as a formula.
- PDF is not offered (the frontend lists it as a possibility); asking for it is a 422.
- Schedules store frequency (daily, weekly with weekday, monthly with day 1 to 28), time, time zone, recipients (max 20, validated, de-duplicated), format and parameters, and compute `next_run_at`. Emailing is out of scope: `POST /schedules/{id}/run` executes the schedule once as the caller, stores the run and records it in `report_schedule_runs` with `delivery: "not_sent"`. Schedules are private to their owner.

### Builder
Datasets `employees`, `payroll_lines` (payroll:read), `expenses`, `leave_requests`, `assets`, `learning`, `applications`. A definition is `{dataset, columns, filters[{column, op, value}], group_by, sort_by, sort_dir}`. Columns, filters, group and sort are checked against the dataset's static column list (never interpolated from input); operators `eq neq contains gt gte lt lte in is_null not_null` are type checked; values are bound. Money columns require a currency column and totals are per currency. Pay columns are filtered out for callers without `payroll:read` (both in `GET /datasets` and when compiling a definition). Saved definitions belong to their owner; `shared: true` lets anyone with the dataset permission read and run them, only the owner can change or delete them.

### Dashboards
`GET /admin/dashboard` returns exactly the shape in `frontend/src/features/dashboard/schemas.ts`: `currency`, `entity_count`, `entities`, `kpis{headcount, payroll_cost (minor units), attrition (%), open_vacancies, time_to_hire (days), compliance (%)}` each with `value, delta?, sub, spark`, `headcount{labels, values, hires, exits}`, `headcount_by_entity`, `payroll_by_entity{labels, series[{name, values}], currency}`, `attrition_by_department{target, rows}`, `funnel`, `approvals{total, breached, items}`, `payroll_run{title, subtitle, current, steps, href}`, `compliance{rows, cols, values}`, `attention`, `provisioning`, `upcoming`. A block whose permission the caller lacks is omitted, not emptied: HR sees workforce, recruiting, training and approvals but no payroll; finance sees payroll cost and the current run; IT sees provisioning health. Definitions: headcount counts everyone not terminated (268 on the reference demo data, including people who have not started yet); attrition is leavers in range over average monthly headcount; approvals are the pending items the caller can act on (leave `timeoff:manage`, profile changes `people:write`, expense claims `expenses:approve`, payroll runs `payroll:approve`, access requests `integrations:manage`) with a 3 day SLA; payroll cost is the employer cost of paid runs in the dashboard currency (the selected entity's, otherwise the most common among the caller's entities). Filters `entity`, `from`, `to` (at most 24 months, 422 otherwise).

`GET /me/dashboard` is the employee start page (no frontend consumer yet): `employee`, `leave{balances, pending, upcoming}`, `payslip` (latest paid line, own data), `tasks{training, policies, goals}`, `expenses` (open claims per currency) and `team{direct_reports, pending_leave}` for people with `team:access`. Everything is about the caller; nothing takes an employee id.

### Audit viewer
Core already owns `GET /admin/audit` and `/admin/audit/verify` with a different row shape. This module serves the shape the frontend codes to at `/admin/reports/audit` and `/admin/reports/audit/verify` and adds `/admin/audit/export` (the path the frontend and the e2e spec call). Rows carry `at`, `actor`, `actor_name`, `object`, `before`, `after`, `redacted`, `reason`, `hash`, `seq`; filters `actor`, `action` (exact, or prefix when it ends with a dot), `object`, `entity`, `from`, `to`, `sensitive`, `result`, `q`; cursor pagination on `seq`, limit max 100. Entries about payroll or salary (`payroll.*`, `*salary*`, `*compensation*`, payroll object types) keep who, what and when but have `before`/`after` removed and `redacted: true` for callers without `payroll:read`; the CSV export prints `[redacted]`. The verify endpoint recomputes the chain with `core.Audit.Verify` and answers `{ok, valid, status, checked, head_seq, head_hash, broken_seq?}`; it is rate limited and audited. The export is capped at 100,000 rows and audited as `audit.export` (sensitive). Platform admins and impersonation sessions cannot reach any of this: the routes need tenant permissions, impersonation loses `audit:read` and `payroll:*`, and `report_run_files` is a sensitive RLS table that returns no rows to the platform and impersonation realms.

## Tables
`report_definitions`, `report_schedules`, `report_runs`, `report_run_files` (sensitive), `report_schedule_runs`. Composite `(tenant_id, id)` foreign keys, CHECK constraints for every enum, forced RLS on all five, indexes for the list and due queries. No views over other modules' tables: the migration range runs before content and lifecycle, so the SQL lives in Go (static strings, bound arguments).

## Events
None emitted or consumed. Audit events are written through `core.Audit`.

## Seeds (`SeedOrder` 1000, after every other module)
The module inspected what the other seeds already left and adds only what is missing, set based or in batches, idempotent:
- Leavers: about 13% of headcount as terminated employees dated across the last three years (employee numbers `CRY-X0001…`, `end_date`, a `hired` and a `termination` employment history row with a reason). 34 for the demo tenant (headcount stays 268 because leavers are `terminated`).
- Recruitment history: 14 closed requisitions 4 to 33 months back with 14 to 35 applicants each (about 400 candidates and applications, stage history, hires with time to hire between 24 and 69 days).
- Audit: 50,000 chain valid rows for the demo tenant (about 187 per head, minimum 300, so the small second tenant gets about 2,200). Appended after the existing head with business hour timestamps over three years, realistic action mix (logins, people, time off, expenses, payroll, recruitment, benefits, assets, integrations, reports, denied and failed attempts), payroll entries flagged sensitive with before/after figures.
- Payroll (37 months, 195 runs), expenses (about 2,300 claims over 3 years), leave, learning, surveys, benefits, assets and integrations were already seeded by their modules and are untouched.
Seed time: the reports seed takes 2.3 s for the demo tenant (0.1 s for the second); the whole `crayhr seed` run, all modules and both tenants, took 3.1 s on the second run and the rebuild test (delete everything, seed again) measures 2.5 s.

## Performance
Measured on the seeded volume (302 employees, 195 payroll runs, 6,020 payroll lines, 2,300 expense claims, 2,100 leave requests, 50,000 audit rows): every catalogue report returns its first page, with totals, in under 250 ms (slowest: training compliance about 200 ms and leave balances about 165 ms); the admin dashboard answers in about 40 ms with 20 statements; the audit viewer's filtered page is a backwards index scan on `(tenant_id, seq)` (0.1 to 16 ms); verifying the 50,000 row chain takes about 1 s. EXPLAIN showed index or bitmap scans on the owning tables' tenant indexes everywhere; no additional indexes were needed. Tests pin a statement budget per endpoint: a report page issues the same number of statements for 1 or 100 rows (no N+1). In test mode (`APP_ENV=test` or `REPORTS_QUERY_COUNT=true`) the dashboard, personal dashboard and report data endpoints return `X-Query-Count`.

## Deviations from the contract and frontend
- Downloads are authenticated `GET /admin/reports/runs/{id}/download` rather than a signed short lived URL; the response is a file, not JSON. The run object carries `download_url`.
- `POST /admin/reports/run` is synchronous (201 with the finished run), never a background job; the cap and statement timeout bound it.
- `GET /admin/audit` and `/admin/audit/verify` still answer with core's shapes (see CORE-REQUESTS); the enriched pair is under `/admin/reports/audit`.
- Seed writes leavers, historic requisitions and applicants directly into people and recruitment tables because no API can backdate them. Rows are ordinary and recognisable (`-X` employee numbers, `hist…@candidates.example.test`). If the seeds are run again, other modules' seed loops may add profiles, documents and enrolments for the leavers; that is harmless.
- `payroll_runs.mock` is true for every seeded run (it marks runs using non statutory rule sets), so the module does not filter on it.

## Known gaps
- No emailing or background execution of schedules (stored and recordable only); `next_run_at` is computed but nothing consumes it.
- No PDF.
- Pay figures in runs are exported in the run's own currency; there is no cross currency conversion (totals are per currency).
- The personal dashboard has no frontend yet.
- Per tenant limits on stored runs are by age (30 days) only.
