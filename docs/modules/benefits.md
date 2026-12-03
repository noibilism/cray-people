# Benefits module (`app/modules/benefits`)

Owner of providers, plans, eligibility, dependants (with supporting documents and HR review), open-enrolment windows, enrolments with premium snapshots, the premiums report, and the read API payroll uses to deduct premiums. Shares `app/lib/timeben` (file storage) with the time off module.

## Endpoints versus the contract
Everything in `docs/API-CONTRACT.md` section "Benefits" is implemented; that section was rewritten from the code and is authoritative. Additions beyond the original contract: `POST /me/benefits/enrolments/{id}/cancel`, dependant documents (employee upload and download), `POST /admin/benefits/enrolments/{id}/cancel`, the dependant review queue (`GET /admin/benefits/dependants`, `.../{id}/document`, `POST .../{id}/review`), `GET /admin/benefits/open-enrolment` and `POST .../{id}/close`.

Guards: `/me/*` need an employee record; every `/admin/benefits/*` route uses `core.WithPerm(core.Admin(r), "benefits:manage")` and honours entity scoped grants (objects outside the scope are 404).

## Design
- **Money.** `bigint` minor units plus `char(3)` currency on plans and enrolments. A plan is priced per employee per month (`employee_premium_minor`, `employer_premium_minor`) plus `per_dependant_minor` charged to the employee. The enrolment stores a **snapshot** of both premiums at the time of enrolling, so changing a plan price later never changes what is deducted for existing enrolments (tested). Totals are summed per currency, never across currencies.
- **Eligibility.** A plan is offered when it is active, in the employee's entity currency, within the grade (`min_grade_level`) and, when it lists entities, for their entity. The same check runs on enrol, so a forged plan id from another currency is 422.
- **Enrolment rules.** One live enrolment per employee and category (partial unique index). Enrolling needs an open window for the employee's entity (entity specific windows win over group wide ones) or the first 60 days after joining (new joiner period); otherwise 409. Same plan again updates the covered dependants; another plan in the same category ends the old enrolment the day before the new one starts. Everything runs under a per employee advisory lock (eight parallel enrols leave exactly one live HMO enrolment, tested).
- **Status is derived.** `active` and `cancelled` are stored; `pending` is an active enrolment whose `effective_date` is still ahead. Cancelling a pending enrolment ends it the day before it would have started, so it never costs anything. A running enrolment can only be cancelled by the employee during an open window, otherwise by HR.
- **Dependants.** Spouse, child (up to 25), parent, other; one spouse, at most 12; document status missing, submitted, verified, rejected. Uploads are pdf, png or jpg up to 5 MB with content sniffing; HR reviews (rejection needs a note, a verified document is final). Removing a dependant is a soft delete that leaves live enrolments and recalculates the premium. Dependant rows, documents and enrolment links are sensitive tables (platform and impersonation realms are denied by RLS); document downloads are audited and `no-store`.
- **Windows.** `POST /admin/benefits/open-enrolment` rejects overlapping active windows (409, serialised by an advisory lock), caps a window at 120 days, defaults the effective date to the first of the month after closing. `GET` returns the open window (or the next one) with `enrolled_pct`, `dependants_verified_pct` and `not_chosen_count` for the entity scope of the caller.
- **Premiums report.** One row per plan and currency for a month (`?month=YYYY-MM`, default current), counting enrolments in force on the last day of the month; the summary has `by_currency[]` and a single `currency` only when the result has one.

## Payroll read API (`api.go`)
`BenefitDeductions(ctx, db, entityID, "YYYY-MM") ([]Deduction, error)` and `EmployeeDeductions(ctx, db, employeeID, period)`. An enrolment is charged for a month when it is in force on the **last day** of that month (`effective_date <= last day` and `end_date` empty or `>= last day`), at its premium snapshot; a leaver whose enrolment ends mid month is therefore not charged that month, and a joiner starting mid month is charged from the next month end onward. Each `Deduction` carries employee, enrolment, plan, category, provider name, `Code` (`BEN-HMO`, `BEN-PENSION_ADDON`, `BEN-LIFE`, `BEN-WELLNESS`), employee amount (deduct from pay), employer amount (employer cost), currency and dates. Rows are ordered by employee and category. A bad period is a 422 `AppError`.

## Tables (migration 350)
`benefit_providers`, `benefit_plans`, `benefit_plan_entities`, `benefit_dependants`, `benefit_open_enrolments`, `benefit_enrolments`, `benefit_enrolment_dependants`. Forced RLS everywhere (sensitive flag on dependants, enrolments and their link table), composite tenant foreign keys, unique `(tenant, lower(name))` for providers and `(tenant, lower(name), currency)` for plans, the live enrolment partial unique index, and indexes for the payroll query and the admin list.

## Events
Emits none. Consumes `employee.terminated`: live enrolments are cancelled with `end_date = GREATEST(last_day, effective_date - 1)` and reason "Employment ended".

## Seeds (order 350)
Per currency in use by the tenant's entities (NGN, KES, GHS, CAD; GBP and NGN for Acme): five providers (for example Hygeia HMO, AXA Mansard Health, Leadway Assurance, Stanbic IBTC Pension, Jubilee Health, Acacia Health Insurance, Sun Life Health), six plans (Basic, Gold and Platinum HMO, group life, voluntary pension top-up, wellness allowance), one closed and one open window (open now, effective the first of next month), and enrolments for about 93 percent of employees in HMO (tier by grade and a hash), about 45 percent of those with dependants, documents mostly verified with a share submitted, missing or rejected (small valid PDFs under `STORAGE_DIR`), plus life, pension and wellness enrolments, a few pending (joined in the open window) and a few cancelled. Kwame Mensah has Gold HMO with a verified spouse and two children plus life cover; **Tunde Bello has nothing chosen** so the open window demo can enrol him. Written once (`source='seed'`), deterministic ids, second run adds nothing (tested).

## Deviations and known gaps
- Existing enrolments keep their snapshot when a plan price changes; there is no bulk repricing at renewal.
- A plan switch shows the old enrolment as `cancelled` from the moment of the switch even though it is charged until the day before the new one starts.
- Dependant documents are stored on the local filesystem (`STORAGE_DIR`), not in an object store.
- Claims, provider integrations and age banded pricing are out of scope.

## Tests
`go test -race -cover ./app/modules/benefits/`: every endpoint happy path, validation and mass assignment, 401, 403, cross tenant isolation, IDOR (enrolments, dependants, documents), eligibility (currency, grade), enrolment window rules, same plan update and plan switch, premium snapshot, dependants lifecycle with uploads and HR review, premiums totals per currency, search escaping, cursor paging, idempotency, concurrency, payroll API period logic and the termination event, seed shape (about 93 percent enrolled) and seed idempotency. Coverage above 80 percent of statements on a fresh database.
