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

## Results
See the final report in the session. Remaining notes: backend items are in CORE-REQUESTS.md under "Frontend integration findings".

## Known gaps
- list-testids --missing still lists names that are built dynamically (DataGrid/TabBar names); they resolve at runtime.
- Tablet and mobile projects were run on smoke only if listed in the report.
