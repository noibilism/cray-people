# Frontend guide (Happy People)

For page agents. Foundation lives in `/frontend`. You replace the body of a stub `page.tsx`; you do not touch layouts, `src/components/ui`, `src/lib` or `middleware.ts` without asking the platform agent (add a note to `docs/CORE-REQUESTS.md`).

Stack: Next.js 15 App Router, React 19, TypeScript strict, Tailwind 3 (brand tokens in `tailwind.config.ts`), TanStack Query 5, zod 4, Vitest + Testing Library, MSW 2.

## 1. Commands
```
npm run dev          # Next dev server on :3000
npm run mock-api     # mock Goravel API on :8080 (MSW handlers, real HTTP, sets cookies)
npm run lint | typecheck | test | test:coverage | build
```
Run without a backend: `npm run mock-api` in one terminal, then `API_INTERNAL_URL=http://localhost:8080 npm run dev`.
Mock logins (password `CrayPeople#2026`, MFA code `123456`): `amina.okafor@cray.test` (admin, MFA), `tunde.bello@cray.test` (employee), platform `super@cray-platform.test` at `/platform/login`.
Against the real API: set `API_INTERNAL_URL` to the Goravel service. The browser always calls same-origin `/api/v1/*` and Next proxies it, so cookies are first party.

## 2. Where things live
```
src/app/(employee)/**     employee pages (shell + session loaded by the layout)
src/app/admin/**          admin pages (layout 403s users without an admin permission)
src/app/platform/(console)/**  super admin console;  platform/login is public
src/app/careers/**        public careers
src/app/(auth)/**         /login /mfa /forgot-password /reset-password
src/components/ui         design system (import from '@/components/ui')
src/components/charts     SVG charts (import from '@/components/charts')
src/components/<area>/    components for one area only: employee/, admin/, platform/, auth/
src/lib/api.ts            typed fetch client (`api`)
src/lib/schemas.ts        zod schemas for core types (add module schemas in your own file)
src/lib/auth/*            session context, permissions, guards
src/lib/format            money, dates, numbers
src/lib/server/session.ts server-side session + `serverFetch`
src/mocks/modules/<m>.ts  your MSW handlers
```
Rules:
- **Employee and admin never share nav or components that link across.** Put admin-only components in `src/components/admin/<module>/`, employee-only in `src/components/employee/<module>/`. Only `ui` and `charts` are shared. Do not link from an employee page to `/admin/...` (the shell adds the single "Admin console" link).
- One folder per module for your components: `src/components/admin/payroll/RunTable.tsx`. Name components in PascalCase, hooks `useThing`, query keys `['payroll', 'runs', params]`.
- Pages are server components by default. Mark interactive leaf components `'use client'`. Keep page.tsx thin and import a view component.
- Set `export const metadata = { title: '...' }` on every page.

## 3. Adding a screen
1. Open the board in `/home/claude/cray-people/project/<Board>.dc.html` (copy, spacing, colours). Generators are `lib.py` and `charts.py` next to it.
2. Replace the stub: `src/app/<route>/page.tsx`.
3. Build the view from `@/components/ui`: `PageHeader`, `Card`/`Panel`, `Kpi`/`KpiGrid`, `Table`/`DataTable`, `Tabs`, `FilterBar` + `SearchInput`, `Chip`, `Modal`/`Drawer`, `Field` + `Input`/`Select`/`Textarea`/`Checkbox`/`Switch`, `Pagination`, `Skeleton*`, `EmptyState`/`ErrorState`, `Stepper`, `Progress`, `Avatar`/`Person`. Charts: `AreaChart`, `MovementBars`, `StackedBars`, `Donut`, `HBars`, `Funnel`, `Heatmap`, `Sparkline`.
4. Every data view handles four states: loading (`Skeleton`), error (`ErrorState` with `errorMessage(e)` and a retry), empty (`EmptyState`), data.
5. Add zod schemas and a query hook next to your components, add MSW handlers, add a test.

### Data fetching (client)
```tsx
'use client';
const runs = useQuery({
  queryKey: ['payroll', 'runs', { year }],
  queryFn: () => api.get('/admin/payroll/runs', { query: { year }, schema: pageOf(runSchema) }),
});
const approve = useMutation({
  mutationFn: (id: string) => api.post(`/admin/payroll/runs/${id}/approve`, undefined, { idempotencyKey: crypto.randomUUID() }),
  onSuccess: () => qc.invalidateQueries({ queryKey: ['payroll'] }),
  onError: (e) => toast.error('Could not approve', errorMessage(e)),
});
```
Paths are relative to `/api/v1`. `api` sends cookies, adds `X-CSRF-Token` on unsafe methods, refreshes the session once on 401 (shared between concurrent calls), and throws `ApiError` (`status`, `code`, `details`, `requestId`, `fieldErrors`, `display`). Always show `err.display` or `errorMessage(err)` so support gets the request id. Use `schema:` so contract drift fails loudly. Helpers: `pageOf(schema)` for `{data, page}` lists, `oneOf(schema)` for a single resource that may arrive bare or as `{data}`.
Money is integer minor units plus an ISO currency: `formatMoney(minor, 'NGN')`. Dates: `formatDate`, `formatDateTime` (Africa/Lagos by default), `formatRelative`.

### Data fetching (server component)
```tsx
import { serverFetch } from '@/lib/server/session';
const data = await serverFetch('/me/pay-summary', (j) => summarySchema.parse(j));
```
Cookies are forwarded; it returns `null` on any non-2xx, so render an empty or error state.

### Permissions
`useSession()` gives `session`, `can('payroll:read')`, `canAny([...])`, `isAdmin`. `<Can permission="payroll:approve">...</Can>` hides UI. Hiding is cosmetic; the API enforces. Admin nav entries are filtered by permission in `src/lib/nav/admin.ts` (update it if you add a route that needs its own entry). Do not read the session from localStorage; there are no tokens in JS.

### Forms
Use `Field` + a control (ids, hint and error are wired for you). Validate with zod on submit, map `ApiError.fieldErrors` back onto fields, disable the submit button while `loading`, and toast on success.

### Accessibility
Every page has one `h1` (`PageHeader`). Icon-only buttons need `aria-label`. Tables need a `caption`. Do not rely on colour alone (chips carry text). Focus rings are global. Respect `prefers-reduced-motion` (global). Minimum body text colour is `text-muted` (`#4F6A94`) or darker; do not use `text-faint` for essential text under 14px bold.

### Mobile
Below 768px the employee shell shows the app experience (top app bar + bottom tab bar Home, Time off, Pay, Learn, Me) automatically. Build pages mobile first: single column, `md:` upgrades, tap targets 44px. The phone boards (`M*.dc.html`) are the same routes at phone width, not separate routes. Reserve bottom space: the shell already pads `pb-28` on mobile.

## 4. Mocking the API (MSW) while the backend is not ready
Create `src/mocks/modules/<module>.ts`:
```ts
import { http, HttpResponse } from 'msw';
export const payrollHandlers = [
  http.get('*/api/v1/admin/payroll/runs', () => HttpResponse.json({ data: [...], page: { total: 1 } })),
];
```
Spread it into `moduleHandlers` in `src/mocks/modules/index.ts`. Errors must use the contract envelope `{error:{code,message,details,request_id}}`. Handlers serve three places: `npm run mock-api` (real HTTP, works with server components), Vitest (`setupMockApi()` from `@/test/msw`), and the browser worker when `NEXT_PUBLIC_API_MOCKING=enabled` (client-side calls only; cookies cannot be set by the worker, so use `mock-api` for guarded routes). Delete nothing from the shared auth/platform handlers.

## 5. Tests
Vitest + Testing Library next to the code (`*.test.ts(x)`). Cover the logic you add (formatters, hooks, form validation, permission gating). Gate: `npm run typecheck && npm run lint && npm test && npm run build` must stay green. Coverage threshold applies to `src/lib` and `src/components/ui`.

## 6. Security checklist for pages
No `dangerouslySetInnerHTML` (lint error). Render user content as text; if rich text is unavoidable, sanitise on the server and ask the platform agent. No inline `<script>`; inline styles are allowed, inline scripts are not (strict nonce CSP). Never put secrets in `NEXT_PUBLIC_*`. Never store tokens or PII in localStorage/sessionStorage. Downloads go through the API (`responseType: 'blob'`) or signed URLs. Use `next/image` for images. External links: `rel="noopener noreferrer"`.

## 7. Assumptions the backend must meet (contract gaps)
Recorded here because `docs/API-CONTRACT.md` is silent. The platform agent should confirm or change them.
- Cookies: access `cray_at`, refresh `cray_rt`, platform `cray_pat`, CSRF `cray_csrf` (readable by JS). Names are env-configurable (`SESSION_COOKIE`, `REFRESH_COOKIE`, `PLATFORM_SESSION_COOKIE`, `CSRF_COOKIE`; build-time).
- `GET /auth/me` returns the login body `{user, permissions, tenant}`. `user` has `id,email,name,roles[]` plus optional `title,entity_name,avatar_url`.
- Login returns `{mfa_required:true, mfa_token, mfa_enroll_required?}` or the session body. Admins who have not enrolled get `mfa_enroll_required` and may call `/auth/mfa/enroll` + `/auth/mfa/confirm` with `Authorization: Bearer <mfa_token>`; enroll returns `{secret, otpauth_url, qr_svg?(base64)}`, confirm returns `{recovery_codes[]}`.
- Platform realm mirrors tenant auth: `POST /platform/auth/login|mfa/verify|refresh|logout`, `GET /platform/auth/me` returning `{admin:{id,email,name,role?}}`.
- Single resources may be bare or `{data: ...}`; lists are `{data, page:{total,next_cursor}}`.
- Platform tenants list accepts `q, status, page, limit`; tenant object fields are in `platformTenantSchema` (`status` is one of active, trial, suspended, pending_deletion, deleted). Usage: `{employees, active_users, entities?, storage_bytes, last_activity_at, logins_30d?[]}`.
- `PATCH /platform/plans/{id}` for plan edits; `POST /platform/tenants/{id}/suspend` takes `{reason}`; `schedule-deletion` takes `{days, reason?}`; `impersonate` returns `{expires_at, url?}`.
- `GET /auth/sessions` returns a list (or `{data}`) of `{id, device?, ip?, location?, created_at, last_seen_at?, current}`.
- Admin pages check "is admin" as: holds any permission not prefixed `self:`, `me:`, `employee:`.

## 8. Page checklist: board to route
Status column is for the owning agent. Phone boards (M*) are the same route at phone width.

| Board file | Route | Layout | Status |
|---|---|---|---|
| Main.dc.html, MHome.dc.html | `/` | employee | stub |
| News.dc.html | `/news`, `/news/[id]` | employee | stub |
| Directory.dc.html, MDirectory.dc.html | `/directory` | employee | stub |
| Policies.dc.html | `/policies` | employee | stub |
| Learning.dc.html, MLearn.dc.html | `/learning`, `/learning/[courseId]` | employee | stub |
| Profile.dc.html, MMe.dc.html | `/profile` (+ `/profile/security`, `/profile/sessions` done) | employee | stub (security, sessions done) |
| Performance.dc.html | `/performance` | employee | stub |
| TimeOff.dc.html, MTime.dc.html | `/time-off` | employee | stub |
| Payslips.dc.html, MPay.dc.html | `/payslips` | employee | stub |
| Benefits.dc.html | `/benefits` | employee | stub |
| Expenses.dc.html, MExpense.dc.html | `/expenses` | employee | stub |
| MyDevices.dc.html | `/devices` | employee | stub |
| Survey.dc.html | `/surveys`, `/surveys/[id]` | employee | stub |
| (no board) | `/onboarding` | employee | stub |
| MLogin.dc.html | `/login`, `/mfa` | auth | done |
| Careers.dc.html | `/careers`, `/careers/[vacancyId]` | careers | stub |
| AdminDashboard.dc.html | `/admin` | admin | stub |
| AdminPeople.dc.html | `/admin/people` | admin | stub |
| AdminEmployee.dc.html | `/admin/people/[id]` | admin | stub |
| AdminOnboarding.dc.html | `/admin/onboarding` | admin | stub |
| AdminOffboarding.dc.html | `/admin/offboarding`, `/admin/offboarding/[id]` | admin | stub |
| AdminPayroll.dc.html | `/admin/payroll`, `/admin/payroll/runs/[id]` | admin | stub |
| AdminPayrollHistory.dc.html | `/admin/reports/payroll-runs` | admin | stub |
| AdminBenefits.dc.html | `/admin/benefits` | admin | stub |
| AdminExpenses.dc.html | `/admin/expenses` | admin | stub |
| AdminExpenseHistory.dc.html | `/admin/reports/expenses` | admin | stub |
| AdminRecruitment.dc.html | `/admin/recruitment` | admin | stub |
| AdminPerformance.dc.html | `/admin/performance` | admin | stub |
| AdminCourses.dc.html | `/admin/courses` | admin | stub |
| AdminSurveys.dc.html | `/admin/surveys` | admin | stub |
| AdminAssets.dc.html | `/admin/assets` | admin | stub |
| AdminPolicies.dc.html | `/admin/policies` | admin | stub |
| AdminIntegrations.dc.html | `/admin/integrations` | admin | stub |
| AdminAccessPacks.dc.html | `/admin/integrations/access-packs` | admin | stub |
| AdminProvisioningLog.dc.html | `/admin/integrations/activity` | admin | stub |
| AdminReports.dc.html | `/admin/reports` | admin | stub |
| AdminReportBuilder.dc.html | `/admin/reports/builder` | admin | stub |
| AdminAuditLog.dc.html | `/admin/reports/audit-log` | admin | stub |
| (no board) | `/admin/settings` (tenant, entities, roles, users) | admin | stub |
| (platform, no boards) | `/platform/login`, `/platform/tenants`, `/tenants/new`, `/tenants/[id]`, `/plans`, `/audit`, `/health` | platform | done |

Extra routes added beyond the contract map (needed by nav): `/news`, `/surveys`, `/admin/offboarding`, `/admin/payroll`, `/profile/security`, `/profile/sessions`, `/forgot-password`, `/reset-password`, `/403`, `/offline`, `/platform/login/mfa`.

## Test ids (QA contract)
E2E tests select elements only by `data-testid`. The grammar (page roots `page-<route>`, `nav-*`, `field-*`, `btn-*`, `dialog-*`, `list-*`/`row-*`, `status-*`, `toast`) is in `qa/TESTIDS.md`. Run `node qa/scripts/list-testids.js --missing` to see which ids the suite expects that the UI does not yet render.
