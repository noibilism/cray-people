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
Payroll bank hold: `bank-exceptions`, `exception-headline`, `row-bank-exception` (`data-code`, `data-severity=blocks_payment|warning`), `exception-severity|net|paying|pending|ack`, `cell-bank-status` (run line), `held-lines-notice`, `pay-held-warning`, `run-timeline`, `row-run-event` (`data-action`), dialog `dialog-approve-exceptions` with `field-acknowledge` and `field-note`, error `error-acknowledge`; Pay profiles tab `tab-profiles`, `list-pay-profiles`, `row-pay-profile`, `profile-bank-account`, `profile-bank-status`; people bank dialog `field-bank_code`; employee bank `bank-pending`.
Payslip: `payslip-detail`, `payslip-gross|tax|pension|net|currency`, `btn-download-pdf`, `pay-summary`, `bank-account` (masked `****1234`).
Learning: `course-card`, `lesson` (`data-complete`), `btn-complete-lesson`, `quiz-question`, `quiz-option`, `quiz-result` (`data-passed`), `btn-download-certificate`.
Surveys: `survey-card`, `badge-anonymous`, `anonymous-notice`, `survey-question`, `survey-scale-option`, `survey-thanks`, `min-cohort-notice`, `survey-result-value`.
Recruitment: `vacancy-card`, `pipeline-card`, `field-stage`, `btn-hire`, `apply-success`, `field-cv`, `btn-apply`.
Integrations: `app-card-<provider>` containing `status-app`, `badge-simulated`, `btn-connect|disconnect|test`.
Audit: `list-audit`, `field-action`, `field-object`, `toggle-sensitive`, `btn-verify-chain`, `chain-status`, `audit-diff`.
Mobile PWA: `link[rel=manifest]`, service worker, `page-offline`.

Keep the generated catalogue (`node qa/scripts/list-testids.js`) as the source of truth for exact ids; this document
defines the grammar. When a design needs a new id, add it to the spec in the same change.

## Searchable dropdowns (country, currency, entity, department, grade)
These are one shared combobox (`SearchableSelect`). The test id sits on the text input (`role=combobox`), for example `field-entity`, `filter-entity`, `field-country`, `field-default_currency`. The stored value is in its `data-value` attribute (id or ISO code). The clear button is `<test id>-clear`. Open it, type to filter, click a `role=option` (each option carries `data-value`); `qa/e2e/support/helpers.ts` has `pick()` and `pickedValue()`, and `fillForm` picks the best match for these fields. In unit tests use `pickOption()` from `src/test/combobox.ts`.

## Departments (hierarchy)
- Settings, "Entities and structure", chip "Departments": `ref-departments` (panel), `departments-tree` (`role=tree`), `row-departments` (one `role=treeitem` per visible node; `data-id`, `data-level`, `data-active`; `aria-expanded` on nodes with children), `headcount` (direct and total inside a row), `tree-toggle`, `search-departments`, `toggle-show-inactive`, `btn-expand-all`, `btn-collapse-all`, `list-departments`.
- Actions act on the selected node and live in `department-details`: `department-path`, `btn-add-subdepartment`, `btn-edit-department`, `btn-move-department`, `btn-deactivate-department` (reads Activate on an inactive one), `btn-delete-department`. Top level: `btn-new-department` (and `btn-empty-add-department` in the empty state).
- Dialogs: `dialog-department` (fields `name`, `code`, `entity_id`, `parent_id`, `active`), `dialog-move-department` (`parent_id`), `dialog-delete-department` (`delete-blockers`, `delete-usage`, `field-reassign_to`, `btn-confirm`, `btn-deactivate-instead`), the shared `dialog-confirm` for deactivate and activate.
- Filters: People `filter-department` and `toggle-include-sub` (shown once a department is chosen, checked by default); Directory `filter-dept` and `toggle-include-sub`; Dashboard `filter-dept-level` (Top level, Down to level 2 or 3, Full path).
