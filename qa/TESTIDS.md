# data-testid conventions (frontend contract with QA)

The E2E suite (`qa/e2e`) selects elements only by `data-testid`. Frontend agents must add these attributes to the
elements the specs need. The exact list the suite uses is generated: `node qa/scripts/list-testids.js`.
Check coverage once the UI exists: `node qa/scripts/list-testids.js --missing` (non-zero exit while ids are missing).

Rules: lowercase kebab-case, stable (never include data values or indexes), one id per element role, no id reuse for
different things on a page. Repeated items share an id (`row-people`), tests filter by text.

## Page roots
Every route renders a root element with `page-<route>` where the route has slashes replaced by dashes and a dynamic
segment replaced by `detail`:

| Route | testid |
|---|---|
| `/` | `page-home` |
| `/login`, `/mfa`, `/403`, `/offline` | `page-login`, `page-mfa`, `page-403`, `page-offline` |
| `/time-off`, `/payslips`, `/directory`, ... | `page-time-off`, `page-payslips`, `page-directory` |
| `/learning/[courseId]` | `page-learning-detail` |
| `/news/[id]`, `/surveys/[id]` | `page-news-detail`, `page-surveys-detail` |
| `/profile/security`, `/profile/sessions` | `page-profile-security`, `page-profile-sessions` |
| `/admin` | `page-admin` |
| `/admin/people/[id]` | `page-admin-people-detail` |
| `/admin/payroll/runs/[id]` | `page-admin-payroll-runs-detail` |
| `/admin/offboarding/[id]` | `page-admin-offboarding-detail` |
| `/admin/reports/audit-log` | `page-admin-reports-audit-log` |
| `/platform/login`, `/platform/tenants`, `/platform/tenants/new`, `/platform/tenants/[id]` | `page-platform-login`, `page-platform-tenants`, `page-platform-tenants-new`, `page-platform-tenants-detail` |
| `/careers`, `/careers/[vacancyId]` | `page-careers`, `page-careers-detail` |

## Shell
- `user-menu` (trigger, only when authenticated), `user-menu-logout`, `tenant-name`
- Sidebar links: `nav-<slug>` (`nav-time-off`, `nav-admin-people`, `nav-admin-payroll`, `nav-admin-settings`, ...). The slug is the route with dashes.
- `nav-admin-console`: the ONE link from the employee portal to `/admin`, rendered only for users holding an admin permission. It must not exist in the DOM for others (no hidden element).
- Mobile: `tab-bar` (bottom bar), `tab-<slug>` per tab (`tab-time-off`), `sidebar` (hidden at phone width).
- Admin chrome: `admin-audit-banner`, `route-pill`. Platform: `impersonation-banner`.
- `toast` with `data-kind="success|error"`.

## Forms and dialogs
- Dialog root `dialog-<name>` (`dialog-leave-request`, `dialog-person`, `dialog-reject`); primary action `btn-submit`, secondary `btn-cancel`. Destructive confirmations use a shared `btn-confirm`.
- Fields `field-<name>` placed on the actual input/select/textarea (snake_case names mirror the API field, `field-start_date`). File inputs `field-<name>` on the `<input type=file>`.
- Field errors `error-<name>`; form level error `form-error`; success message `form-success`.
- Login: `field-tenant` (optional), `field-email`, `field-password`, `btn-login`, `field-mfa-code`, `btn-mfa-verify`.

## Lists and tables
- Container `list-<name>`, repeated rows `row-<name>`, search input `search-<name>`, filter selects `filter-<name>`, tabs `tab-<name>` with panels `panel-<name>`.
- Row actions are buttons inside the row: `btn-<action>` (`btn-approve`, `btn-reject`, `btn-publish`, `btn-assign`, `btn-return`, `btn-retry`, `btn-cancel`, `btn-withdraw`, `btn-acknowledge`).
- Status chips `status-<thing>` with the human label as text (`status-leave`, `status-expense`, `status-run`, `status-cycle`, `status-survey`, `status-asset`, `status-device`, `status-policy`, `status-vacancy`, `status-employee`, `status-tenant`, `status-app`, `status-activity`, `status-stage`).
- Cells: `cell-<list>-<col>` where tests need a value (`cell-audit-actor`).

## Domain specifics
Dashboard: `kpi-headcount|open-vacancies|pending-approvals|attrition`, `chart-headcount|movement|attrition-by-department|funnel|compliance-heatmap|expenses-by-category`, `filter-entity`, `dashboard-currency`, `approvals-queue`.
Payroll run: `status-run`, `run-total-net`, `row-run-line`, `btn-calculate|submit-for-approval|approve|reject|pay|reverse`, `btn-file-<bank|payslips|paye|pension|nhf|journal>`, `payout-provider`, `mock-banner`.
Payslip: `payslip-detail`, `payslip-gross|tax|pension|net|currency`, `btn-download-pdf`, `pay-summary`, `bank-account` (masked `****1234`).
Learning: `course-card`, `lesson` (`data-complete`), `btn-complete-lesson`, `quiz-question`, `quiz-option`, `quiz-result` (`data-passed`), `btn-download-certificate`.
Surveys: `survey-card`, `badge-anonymous`, `anonymous-notice`, `survey-question`, `survey-scale-option`, `survey-thanks`, `min-cohort-notice`, `survey-result-value`.
Recruitment: `vacancy-card`, `pipeline-card`, `field-stage`, `btn-hire`, `apply-success`, `field-cv`, `btn-apply`.
Integrations: `app-card-<provider>` containing `status-app`, `badge-simulated`, `btn-connect|disconnect|test`.
Audit: `list-audit`, `field-action`, `field-object`, `toggle-sensitive`, `btn-verify-chain`, `chain-status`, `audit-diff`.
Mobile PWA: `link[rel=manifest]`, service worker, `page-offline`.

Keep the generated catalogue (`node qa/scripts/list-testids.js`) as the source of truth for exact ids; this document
defines the grammar. When a design needs a new id, add it to the spec in the same change.
