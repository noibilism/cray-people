# qa

| Path | What |
|---|---|
| `run-all.sh` | one command for every gate (stack boot, e2e, security, perf, DB checks, Lighthouse); non-zero exit on any failure |
| `run-stack.sh` | boots Postgres check, migrate + seed, Goravel :3000, Next :3001 (`all|api|web|seed|db`) |
| `e2e/` | Playwright (TypeScript): projects desktop 1440x900, tablet 820x1180 (smoke), mobile iPhone 13 (PWA); fixtures per persona; ~220 tests |
| `security/` | dynamic security suite and static audit scripts, see `security/README.md` |
| `perf/` | k6 load test, EXPLAIN + N+1 checks, Lighthouse CI, see `perf/README.md` |
| `TESTIDS.md` | `data-testid` contract for the frontend |
| `GATES.md`, `reports/SIGNOFF.template.md` | pass criteria and sign-off form |
| `scripts/` | `list-testids.js` (catalogue / missing ids), `dummy-server.js` (plumbing check without the real stack) |

Setup once: `cd qa && npm ci && npx playwright install chromium` (the sandbox already has browsers in `/opt/pw-browsers`; `PLAYWRIGHT_BROWSERS_PATH` is set).
Credentials: `lib/devenv.js` reads `SEED_TOTP_SECRET` and `SEED_DEMO_PASSWORD` from the environment, `backend/.env`, `backend/.env.example`; when the stack is booted through `run-stack.sh`/`run-all.sh` (`QA_STACK_DEFAULTS=1`) it falls back to the documented dev values, which the same scripts seed with. Missing values fail with a message naming the variable.

Useful env: `QA_NO_STACK=1` (stack already running), `WEB_URL`, `API_ORIGIN`, `QA_TENANT`, `QA_DB_URL`, `QA_RESET_CMD` (reseed between runs), `QA_PAYROLL_MAKER`/`QA_PAYROLL_CHECKER`, `QA_ACME_ADMIN_EMAIL`, `PROFILE=smoke|full`.
Personas: tunde (employee), kwame (manager), amina (hr_admin), ngozi (finance: payroll approve/pay), chidi (it_admin), owner@cray.test (tenant_owner; payroll maker), admin@acme.test and jane.doe@acme.test (second tenant), super@cray-platform.test (platform).
Tests are independent and create uniquely named data; they never depend on a reset. A reseed before the gate run is still required for the perf numbers and for the headcount assertion (268).
