# API contract v1

Base `/api/v1`. JSON. Auth by httpOnly cookie (web) or `Authorization: Bearer` (tests/mobile). Unsafe methods need `X-CSRF-Token` when cookie-authed. Tenant is derived from the token (`tid`), never from the body. Errors, pagination, ids, money: see ARCHITECTURE.md section 4.
Legend: **[E]** any authenticated employee (own data only), **[M]** manager (own reports), **[A:perm]** admin permission required, **[P]** platform super admin, **[pub]** public.
Backend agents may add endpoints they need, but must record them here (append under their module) in the same format, and must not change existing shapes without telling the frontend agents (edit this file; frontend re-reads it).

## Auth and session (core)
- POST `/auth/login` {email, password, tenant?} -> {mfa_required, mfa_token} or sets cookies, returns {user, permissions, tenant}
- POST `/auth/mfa/verify` {mfa_token, code | recovery_code}
- POST `/auth/refresh`, POST `/auth/logout`, GET `/auth/me`
- POST `/auth/password/forgot|reset|change`, POST `/auth/mfa/enroll` + `/auth/mfa/confirm`
- GET `/auth/sessions`, DELETE `/auth/sessions/{id}`
- GET `/me/notifications`, POST `/me/notifications/{id}/read`

## Platform console [P] (`/api/v1/platform/…`, separate login `/platform/auth/login` + MFA)
- GET/POST `/platform/tenants`; GET/PATCH `/platform/tenants/{id}` (name, slug, plan, limits, modules, branding, default_currency, country)
- POST `/platform/tenants/{id}/suspend|reactivate|schedule-deletion|cancel-deletion`
- POST `/platform/tenants/{id}/invite-admin` {email, name}
- GET `/platform/tenants/{id}/usage` (employees, active users, storage, last activity; never HR contents)
- POST `/platform/tenants/{id}/impersonate` {reason, minutes<=30} (read-only token, audited, tenant notified)
- GET `/platform/plans`, POST/PATCH `/platform/plans`
- GET `/platform/audit`, GET `/platform/admins`, POST `/platform/admins`
- GET `/platform/health` (db, queue, per-tenant job lag)

## Tenant admin: tenant, entities, roles (core) [A:settings]
- GET/PATCH `/admin/tenant` (branding, settings, modules view, MFA policy)
- GET/POST/PATCH `/admin/entities`; GET/POST/PATCH `/admin/departments|grades|locations|cost-centres`
- GET `/admin/roles`, POST/PATCH `/admin/roles`, GET `/admin/permissions`, POST `/admin/users/{id}/roles`
- GET `/admin/users` (login accounts), POST `/admin/users/{id}/reset-mfa|lock|unlock`

## People
- [E] GET/PATCH `/me/profile` (limited fields; sensitive changes create a change request), GET `/me/documents`, POST `/me/documents`, GET `/me/bank` (masked), POST `/me/change-requests`
- [E] GET `/directory?q=&entity=&dept=` (public fields only), GET `/directory/{id}`, GET `/org-chart?root=`
- [M] GET `/team` (direct reports), GET `/team/{id}/summary`
- [A:people:read] GET `/admin/people?filters&cursor`, GET `/admin/people/{id}` (tabs: overview, job, pay (needs payroll:read), documents, time off, devices, learning, performance, access, history)
- [A:people:write] POST `/admin/people`, PATCH `/admin/people/{id}`, POST `/admin/people/{id}/transfer|promote|terminate`
- [A:people:write] GET/POST `/admin/change-requests`, POST `/admin/change-requests/{id}/approve|reject`
- [A:people:read] POST `/admin/people/import` (CSV), GET `/admin/people/export`

## Time off
- [E] GET `/me/leave/balances`, GET/POST `/me/leave/requests`, POST `/me/leave/requests/{id}/cancel`, GET `/calendar/team`, GET `/holidays`
- [M] GET `/team/leave/requests`, POST `/team/leave/requests/{id}/approve|reject`
- [A:timeoff:manage] GET/POST/PATCH `/admin/leave/types|policies|holidays`, POST `/admin/leave/adjust`, GET `/admin/leave/requests`

## Payroll (calculation mocked; payout via provider interface)
- [E] GET `/me/payslips`, GET `/me/payslips/{id}` , GET `/me/payslips/{id}/pdf`, GET `/me/pay-summary`
- [A:payroll:read] GET `/admin/payroll/runs?entity&year&status` (history), GET `/admin/payroll/runs/{id}`, GET `/admin/payroll/runs/{id}/lines`, GET `/admin/payroll/runs/{id}/variance`, GET `/admin/payroll/runs/{id}/files/{bank|payslips|paye|pension|nhf|journal}`
- [A:payroll:run] POST `/admin/payroll/runs` {entity, period, pay_group}, POST `/admin/payroll/runs/{id}/calculate|submit`, POST `/admin/payroll/runs/{id}/inputs` (one-off adds/deductions), POST `/admin/payroll/runs/{id}/reverse`
- [A:payroll:approve] POST `/admin/payroll/runs/{id}/approve|reject` (maker-checker: approver != creator, enforced server-side)
- [A:payroll:pay] POST `/admin/payroll/runs/{id}/pay` (uses `PayoutProvider`; mock marks paid and writes a payout ledger; `CrayProvider` stub returns not_configured)
- [A:payroll:read] GET/POST/PATCH `/admin/payroll/structures|pay-groups|bonuses|loans|deductions`, GET `/admin/payroll/statutory-config`
- Money lines per employee: basic, allowances, bonus, gross, PAYE/tax, pension (employee, employer), NHF/NSITF etc, loans, other deductions, net, employer cost.

## Benefits
- [E] GET `/me/benefits`, POST `/me/benefits/enrol`, GET/POST/DELETE `/me/dependants`
- [A:benefits:manage] GET/POST/PATCH `/admin/benefits/plans|providers`, GET `/admin/benefits/enrolments`, POST `/admin/benefits/open-enrolment`, GET `/admin/benefits/premiums`

## Expenses
- [E] GET/POST `/me/expenses`, GET `/me/expenses/{id}`, POST `/me/expenses/{id}/submit|withdraw`, POST `/me/expenses/{id}/receipts` (upload), GET `/expense-policy`
- [M] GET `/team/expenses`, POST `/team/expenses/{id}/approve|reject`
- [A:expenses:approve] GET `/admin/expenses?status&flag&entity`, POST `/admin/expenses/{id}/approve|reject|request-info`, POST `/admin/expenses/batch-pay`
- [A:expenses:read] GET `/admin/expenses/history?filters`, GET `/admin/expenses/stats` (by category, month)
- [A:expenses:policy] GET/PATCH `/admin/expenses/policy`, GET/POST `/admin/expenses/categories`

## Recruitment (ATS)
- [pub] GET `/public/{tenantSlug}/vacancies`, GET `/public/{tenantSlug}/vacancies/{id}`, POST `/public/{tenantSlug}/vacancies/{id}/apply` (multipart CV, honeypot, rate limited, malware-safe handling)
- [A:recruit:read] GET/POST/PATCH `/admin/recruitment/vacancies`, POST `/admin/recruitment/vacancies/{id}/publish|close`
- [A:recruit:read] GET `/admin/recruitment/applications?vacancy&stage`, GET `/admin/recruitment/applications/{id}`, POST `/admin/recruitment/applications/{id}/move` {stage}, POST `.../notes`, POST `.../scorecards`, POST `.../interviews`, POST `.../offer`, POST `.../hire` (creates employee + onboarding)
- [A:recruit:read] GET `/admin/recruitment/funnel`, GET `/admin/recruitment/compare?ids=`

## Performance
- [E] GET `/me/performance` (cycle, goals, review status), POST/PATCH `/me/goals`, POST `/me/feedback` (give), GET `/me/feedback`, POST `/me/reviews/{id}/self`
- [M] GET `/team/reviews`, POST `/team/reviews/{id}/manager`, GET/POST `/team/one-on-ones`
- [A:performance:manage] GET/POST/PATCH `/admin/performance/cycles`, POST `/admin/performance/cycles/{id}/open|close`, GET `/admin/performance/calibration`, POST `/admin/performance/calibration/{id}/rating`, GET `/admin/performance/completion`

## Learning (LMS)
- [E] GET `/learning/catalogue`, GET `/me/learning` (assigned, in progress, completed, certificates), POST `/learning/courses/{id}/enrol`, GET `/learning/courses/{id}`, POST `/learning/lessons/{id}/progress`, POST `/learning/quizzes/{id}/attempt`, GET `/me/certificates/{id}` (PDF)
- [A:learning:manage] GET/POST/PATCH `/admin/learning/courses` (create, upload content files (validated), quizzes, publish), POST `/admin/learning/assignments` (by person, department, entity, role; due date; mandatory), GET `/admin/learning/compliance` (heatmap data), GET `/admin/learning/courses/{id}/stats`

## Surveys
- [E] GET `/me/surveys`, GET `/surveys/{id}`, POST `/surveys/{id}/respond` (anonymous mode never stores respondent id with answers)
- [A:surveys:manage] GET/POST/PATCH `/admin/surveys`, POST `/admin/surveys/{id}/launch|close`, GET `/admin/surveys/{id}/results` (min cohort 5), GET `/admin/surveys/enps`

## Assets
- [E] GET `/me/devices`, POST `/me/devices/{id}/report-issue`, POST `/me/devices/{id}/acknowledge`
- [A:assets:manage] GET/POST/PATCH `/admin/assets`, POST `/admin/assets/{id}/assign|return|retire`, POST/GET `/admin/assets/stocktakes`, GET `/admin/assets/unreturned`

## Onboarding and offboarding
- [E] GET `/me/onboarding` (my checklist tasks)
- [A:lifecycle:manage] GET/POST/PATCH `/admin/lifecycle/templates`, GET `/admin/onboarding`, GET `/admin/onboarding/{id}`, POST `/admin/onboarding/{id}/tasks/{taskId}/complete`, POST `/admin/offboarding` (start), GET `/admin/offboarding/{id}`, POST `/admin/offboarding/{id}/tasks/{taskId}/complete`, POST `/admin/offboarding/{id}/revoke-access`

## Integrations and provisioning
- [A:integrations:manage] GET `/admin/integrations/apps` (status, last sync, failures), POST `/admin/integrations/apps/{provider}/connect` (stores encrypted creds, tests connection), POST `.../disconnect`, POST `.../test`
- GET/POST/PATCH `/admin/integrations/access-packs` (role/department/entity to app permissions)
- GET `/admin/integrations/activity?filters` (provisioning log), POST `/admin/integrations/activity/{id}/retry`, GET/POST `/admin/integrations/manual-tasks`
- Providers: `google_workspace, slack, jira, github, gitlab, zoho_books, microsoft_365, notion, figma, zoom, aws_iam` (adapters share `Provider{Test, CreateUser, UpdateUser, Suspend, Delete, AddToGroup, RemoveFromGroup}`; simulated by default)
- Triggers: joiner (3 days before start, accounts suspended, activated start date 08:00), mover (add new pack, remove old after 14 days), leaver (suspend 17:00 last day, delete after 90 days). Job-driven and idempotent.

## Content (intranet)
- [E] GET `/feed`, POST `/feed/posts` (if allowed), POST `/feed/posts/{id}/react|comment`, GET `/news/{id}`, GET `/policies`, GET `/policies/{id}`, POST `/policies/{id}/acknowledge`, GET `/search?q=` (people, policies, courses, news; tenant scoped)
- [A:content:manage] GET/POST/PATCH `/admin/news`, `/admin/policies` (versioned, acknowledgement tracking, file upload), GET `/admin/policies/{id}/acknowledgements`

## Reports and audit
- [A:reports:read] GET `/admin/reports/library`, POST `/admin/reports/run` {report_id | definition}, GET `/admin/reports/runs`, GET `/admin/reports/runs/{id}/download` (signed, short lived), GET/POST/DELETE `/admin/reports/schedules`, GET/POST/PATCH `/admin/reports/definitions` (builder), POST `/admin/reports/preview`, GET `/admin/reports/datasets` (datasets, columns, filters; salary columns need payroll:read)
- [A:audit:read] GET `/admin/audit?actor&action&object&entity&from&to&sensitive`, GET `/admin/audit/export`, GET `/admin/audit/verify` (hash chain check)
- [A:dashboard:read] GET `/admin/dashboard` (KPIs, headcount series, movement, payroll by entity, attrition by department, funnel, approvals queue, compliance heatmap, expiring items, provisioning health, upcoming), accepts `entity, from, to`.

## Health
- GET `/healthz` (liveness), GET `/readyz` (db + migrations), no auth, no data.

## Web route map (frontend)
Employee: `/`, `/news/[id]`, `/directory`, `/policies`, `/learning`, `/learning/[courseId]`, `/profile`, `/time-off`, `/payslips`, `/benefits`, `/expenses`, `/devices`, `/performance`, `/surveys/[id]`, `/onboarding`, `/login`, `/mfa`. Mobile: same routes at phone width with bottom tab bar (installable PWA, `manifest.webmanifest`, service worker offline shell).
Admin (`/admin/…`): `dashboard` (index), `people`, `people/[id]`, `onboarding`, `offboarding/[id]`, `payroll`, `payroll/runs/[id]`, `benefits`, `expenses`, `recruitment`, `performance`, `courses`, `surveys`, `assets`, `policies`, `integrations`, `integrations/access-packs`, `integrations/activity`, `reports`, `reports/payroll-runs`, `reports/expenses`, `reports/builder`, `reports/audit-log`, `settings` (tenant, entities, roles, users).
Platform (`/platform/…`): `login`, `tenants`, `tenants/new`, `tenants/[id]`, `plans`, `audit`, `health`.
Public: `/careers`, `/careers/[vacancyId]`.
