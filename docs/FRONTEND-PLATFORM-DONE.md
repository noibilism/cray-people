# Frontend platform: done

Location: `/home/claude/cray-people-app/frontend`. Guide for page agents: `docs/FRONTEND-GUIDE.md`. Nothing committed to git.

## What exists
- **App**: Next.js 15.5.29, React 19, TypeScript strict (`noUncheckedIndexedAccess`), Tailwind 3 with brand tokens, ESLint (next + prettier, `react/no-danger` is an error), Prettier, `@/` alias, pinned versions, lockfile. Manrope via `next/font/local` (swap, no network at build). `overrides` pins postcss 8.5.34 to clear a Next 15 advisory.
- **Layouts**: `(employee)` shell (intranet nav Company + My work, header, notifications drawer, ⌘K, "Admin console" link only when the session holds a non-self permission; below 768px becomes app bar + bottom tab bar Home/Time off/Pay/Learn/Me); `admin` shell (white sidebar, ADMIN tag, org box, permission-filtered nav with badge support, audit card, "Switch to my employee portal", ADMIN CONSOLE banner, breadcrumb + route pill, ⌘K, mobile drawer); `platform/(console)` shell (dark navy top bar, PLATFORM tag, tri-colour bar); `careers` public layout; auth pages `/login /mfa /forgot-password /reset-password /platform/login /platform/login/mfa`; `/403`, `/offline`, 404 and error pages.
- **PWA**: `manifest.webmanifest`, icons (192, 512, maskable, apple-touch), theme colour, `public/sw.js` (offline shell only, never caches HTML or API), registered in production.
- **Design system** `src/components/ui`: Button/ButtonLink, Card, Panel, PageHeader, Chip, DeltaPill, Avatar, Person, Table/DataTable, Tabs, Field/Input/Select/Textarea/Checkbox/Switch, Modal/Drawer (native dialog), Toast, Skeleton, EmptyState/ErrorState, Pagination/LoadMore, FilterBar/SearchInput/FilterChip, Kpi/KpiGrid, Progress, Stepper, Breadcrumb, CommandPalette, Icon, Stub. **Charts** `src/components/charts`: AreaChart, MovementBars, StackedBars, Donut, HBars (target), Funnel, Heatmap, Sparkline, ported from charts.py. Contrast checked (muted and faint tokens meet AA on white and page bg).
- **Data layer**: `lib/api.ts` (cookies, CSRF header from cookie, single shared refresh on 401, contract error model with request id, zod validation, idempotency key, multipart, blob), `lib/errors.ts`, `lib/schemas.ts`, `lib/auth/*` (session context, `useSession`, `can`, `<Can>`, guards, in-memory MFA challenge, password policy), `lib/server/session.ts` (server fetch with forwarded cookies), silent refresh route `/session/refresh`, `lib/format` (minor-unit money, Africa/Lagos dates, relative, bytes), TanStack Query provider.
- **Security**: nonce CSP in `src/middleware.ts` (strict-dynamic, no inline script, frame-ancestors none, object-src none), `X-Frame-Options DENY`, nosniff, referrer policy, permissions policy, HSTS, COOP; no tokens in web storage; same-origin `/api/v1` proxy (`API_INTERNAL_URL`); open-redirect-safe `next`; admin layout returns the 403 view without an admin permission; platform routes require a platform cookie; tenant cookie never grants platform.
- **Implemented screens**: login, MFA (code, recovery code, enrolment with QR/secret and recovery codes), forgot/reset/change password, profile security and sessions (list and revoke), Platform console: tenants list (search, status filter, usage bars, KPIs), create-tenant wizard (company, plan and modules, first admin, review, invite), tenant detail (overview, branding, limits, modules and impersonation opt-in, usage chart, activity; suspend, reactivate, schedule/cancel deletion with slug confirmation, impersonation request with reason and minutes <= 30), plans (create/edit drawer), platform audit, health (auto refresh).
- **Stubs**: a `page.tsx` for every route in the contract web route map plus extras (listed in the guide), each `<Stub title board />`.
- **Mocking**: `src/mocks` MSW handlers (auth, platform, sessions, notifications), `npm run mock-api` standalone HTTP mock, browser worker (`NEXT_PUBLIC_API_MOCKING=enabled`), `src/mocks/modules/` for page agents.
- **Deploy**: multi-stage `Dockerfile` (standalone, non-root uid 1001, honours `$PORT`), `.dockerignore`, `railway.json` (`node server.js`, health `/offline`).

## Commands and results (final run)
| Command | Result |
|---|---|
| `npm run lint` | pass, 0 warnings |
| `npm run typecheck` | pass |
| `npm test` | 8 files, 98 tests pass |
| `npm run test:coverage` | 97% lines overall; `src/components/ui` 97% lines, `src/lib` 97% lines (thresholds 70/70/70/60 met) |
| `npm run build` | pass, 70 routes, middleware 35 kB |
| `npm audit --omit=dev` and `npm audit` | 0 vulnerabilities |
| `prettier --check .` | clean |

First-load JS (as reported by Next, gz): shared 103 kB; heaviest routes `/platform/tenants/[id]` 166 kB, `/platform/tenants` 162 kB, `/platform/plans` 155 kB, `/platform/tenants/new` 154 kB, `/profile/sessions` 152 kB, `/login` 145 kB. All under 200 kB.

Browser verification (Playwright, production build against `mock-api`): unauthenticated `/admin` and `/platform/tenants` redirect with `next`; admin login with MFA lands on `/admin`; employee sees no Admin console link and gets the 403 view on `/admin`; platform login with MFA; tenant wizard creates and invites; suspend, reactivate and impersonation dialogs work; zero console errors. Screenshots were reviewed for admin, employee desktop and mobile, platform list, detail and health. Standalone server (`node server.js` with `PORT`) starts and proxies `/api/v1`.

## Run
```
cd frontend && npm ci
npm run mock-api &                       # :8080
API_INTERNAL_URL=http://localhost:8080 npm run dev
```

## Gaps and risks
- `docker build` was not run (no Docker daemon here); the standalone output was run manually instead. `API_INTERNAL_URL`, `NEXT_PUBLIC_*` and cookie names are baked at build time (Next rewrites and middleware), so Railway must pass them as build variables.
- The admin 403 is a rendered view at HTTP 200 from the layout, not a 403 status (a layout cannot set status). Middleware only checks cookie presence; the API remains the real gate.
- Contract gaps assumed (full list in guide section 7): cookie names, `GET /auth/me` shape, `/platform/auth/*` endpoints incl. `/platform/auth/me`, MFA enrolment via `Authorization: Bearer <mfa_token>`, `PATCH /platform/plans/{id}`, suspend/schedule-deletion/impersonate bodies, tenant and usage field names. Needs confirmation by the backend agent.
- Not run: Lighthouse, automated axe scan, offline behaviour of the service worker in a real device, Playwright specs in `qa/e2e` (ad hoc scripts only). Platform page components are verified in a browser, not unit tested (coverage scope is lib and ui).
- All non-platform screens are stubs by design. Admin nav badges are supported (`badges` prop) but not wired to data.
- Vitest 5 and jest-dom 8 are used to keep `npm audit` fully clean.
