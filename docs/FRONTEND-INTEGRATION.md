# Frontend integration (real API)

Work copy: /home/claude/work/feint/{frontend,qa}. Delivered into /home/claude/cray-people-app/{frontend,qa} with `cp -a` of changed files only. Main needs `npm ci` (new dependency: qrcode-generator).

## Running against the real stack
- `NEXT_PUBLIC_API_MODE=real` (default) or `mock` (MSW). `NEXT_PUBLIC_API_MOCKING=enabled` still selects mock.
- Real mode uses the same-origin proxy: browser calls `/api/v1/*`, Next rewrites to `API_INTERNAL_URL`. The rewrite is baked at build time and server code reads it at runtime, so set it for both `next build` and `next start`.
- qa/run-stack.sh exports these and rebuilds when `.next/.api-internal` differs.

## What changed
- Shell wiring: GlobalSearch, MobileSearch, NotificationsMenu, UserMenu, shell and nav test ids, News nav entry, support-session banner.
- UI kit: Toast/Modal/Table/Chip/Kpi test-id passthrough, Field name gives field-/error- ids, SearchInput id, Tabs and StateTabs, sanctioned JsonLd component.
- CSP: `media-src 'self' blob:`. Videos and policy files are served as signed same-origin /api/v1 URLs.
- Auth: unwrapped payloads, cookie names (cray_at/rt/csrf, cray_pat/prt/pcsrf), MFA enrol with QR, platform login, silent refresh on the login page, impersonation session route.
- Platform: tenants list/detail/new, audit paging, health, plans reconciled to real shapes; mocks mirror wire shapes.
- Admin: expenses status mapping, asset assign picker uses /directory and no longer overlays the submit button, payroll history row ids, People "Change requests" tab.

## Results (real stack, own DB cray_feint, API 18080, web 13000)
Backend copy was refreshed from main before the final runs. The API is restarted between spec files (`/tmp/e2e-batch.sh` style loop) because of the hard-coded login limit (CORE-REQUESTS item 8).
- desktop, per spec file after restart: dashboard-people 10/12, lifecycle 1/3, ops 11/12, payroll 8/8, reports-settings 10/12, benefits-learning-surveys 6/7, devices-policies-profile 8/10, employee.portal 18/21, expenses 3/4, isolation 22/35, leave 7/7, payslips 3/4, platform 5/6, routes.admin 14/14 (all pass), auth, admin.expenses-recruitment and the smoke set passed in earlier runs. Failures left are listed in the final report; most are login 429, TOTP step replay, or backend items 8 to 12.
- tablet (employee.portal only): 15/15.
- mobile: 11/11.
- vitest 344 passed, tsc and eslint clean.
- Build: shared 103 kB, middleware 35.4 kB, /admin/people 180 kB, /time-off 179 kB, /platform/tenants 170 kB, /admin/payroll 169 kB.

## Known gaps
- list-testids --missing still lists names that are built dynamically (DataGrid, TabBar, StateTabs names).
- Open frontend-side questions: expenses.spec manager tab `row-team-expenses` did not show the new claim in one run; surveys.spec `survey-thanks` not visible; reports builder `row-preview`. Not yet triaged.
