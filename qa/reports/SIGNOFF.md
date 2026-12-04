# Release sign-off: Cray People

| Field | Value |
|---|---|
| Base commit | `f31c043` plus uncommitted working-tree changes listed below (nothing committed) |
| Date (UTC) | 2026-12-04 |
| Environment | shared 2 vCPU Linux box, Postgres 16, stack booted by `qa/run-stack.sh` on freshly created and freshly seeded databases |
| Product Owner | Product owner agent (verdict below) |

## Verdict: SIGN-OFF, with one conditional

Functional and security gates are green on the final tree. The API performance gate is green with wide margin. The Lighthouse score (P6) is green on the recorded numbers and was not reproducible today because the machine was slower; an A/B against the last passing commit shows no code regression. Condition: run Lighthouse once against the deployed URL from a quiet machine (owner action 1). Do not read this as a clean sweep of P6 on this box.

Three defects found during sign-off were fixed (listed under "Fixed during sign-off"). The two that matter: the frontend Docker build would have failed its own MSW guard on Railway, and the backend Dockerfile base image tag did not exist.

## Gate results

| Gate | Result | Evidence |
|---|---|---|
| F1 Go tests | PASS | `qa/backend-tests.sh`: 22 packages ok, exit 0, run twice (before and after the final Go edits). Same script with `-race`: 22 ok, exit 0. `go vet ./...` clean. |
| F2 Go coverage >= 80% | NOT RE-MEASURED | Not requested for this pass; last measured by the earlier QA run. Treat as carried over. |
| F3, F5, F6 E2E, all projects | PASS | Playwright on a fresh DB and fresh `next build`: 220 passed, 0 failed, 0 flaky, `retries: 0` (desktop 194, tablet 15, mobile 11). Run on the final tree (`qa/reports/e2e-junit.xml`). See flake note below. |
| F4 story and route coverage | PARTIAL | All e2e specs pass. `list-testids.js --missing` still exits 1 with 26 of 361 ids "not found": every one is built at run time (DataGrid, TabBar, StateTabs) and the specs using them pass. Was 25 in the last sign-off, the extra one is `tab-access`, same cause. Not a product gap, but the literal gate line is not met. |
| C2 frontend unit, lint, types | PASS | vitest 348 of 348 (44 files), `npm run lint` clean, `tsc --noEmit` clean |
| C3 QA harness types | PASS | `cd qa && npx tsc --noEmit` clean |
| S1, S2, S3, S6 dynamic suite | PASS | Fresh API process, fresh DB, `COOKIE_SECURE=true`: 136 passed, 2 skipped, 0 failed (5.8 min). Report `qa/reports/security-dynamic.md`: 0 failed Critical, High, Medium, Low. |
| S4 static | PASS | `qa/security/static.sh` exit 0, re-run after the last Go edit: gosec high 0 medium 0 (287 low), govulncheck exit 0, go mod verify ok, frontend npm audit 0, gitleaks 0, `.env` ignored, deps pinned. |
| S5 OWASP audit | PASS | `qa/reports/SECURITY-SUMMARY.md` (pass 2): 0 Critical, 0 open High. The one High found in pass 2 (SEC2-001, ending employment did not end the login) is fixed and has tests. |
| P1 API reads at 60 users | PASS | `qa/perf/k6/heavy.js`, 60 VUs, 1 s think time, 4 min, 14,276 requests at 56.6 req/s. Worst read p95 37.7 ms and worst read p99 50.8 ms, both on report data. Budget p95 < 150, p99 < 400. |
| P2 writes | PASS | login p95 53.0 ms, report run 23.3, careers apply 15.4 (budget < 300) |
| P3 errors | PASS | error rate 0.000%, 0 throttled (429) |
| P4 N+1 | PASS | `perf-db-nplus1.md`: all list endpoints within budget, 0 failing |
| P5 indexes | PASS | `perf-db-explain.md`: 0 failing |
| P6 frontend | PASS ON RECORD, NOT REPRODUCED TODAY | See below. |
| P7 reports | PASS | covered by the e2e run (`admin.reports-settings.spec.ts`) |

Scale test (5,000 employees) is informational and was not re-run.

### P6 in detail (gate: score >= 90 on `/`, `/admin`, `/careers`; JS < 200 KB gzip; LCP < 3.0 s; CLS < 0.1; TBT < 200 ms)

Recorded numbers (`qa/reports/lighthouse-summary.md`, taken at benchmarkIndex 2300 to 2800) against the new thresholds:

| Route | Score | LCP ms (< 3000) | CLS | TBT ms (< 200) | First Load JS gzip |
|---|---|---|---|---|---|
| / | 95 | 2633 | 0 | 146 | 176 kB |
| /admin | 94 | 2547 | 0 | 193 | 182 kB |
| /careers | 99 | 1895 | 0 | 61 | 106 kB |

All pass. Re-run today on the final tree, with the config updated to assert LCP 3000: two full runs gave `/` 78 to 94 (median 82 to 87), `/admin` 74 to 89 (median 82 to 84), `/careers` 90 to 96 (median 94). The machine benchmarkIndex was 1700 to 2000, about 25 percent slower than at the recorded run, and TBT rose from about 150 ms to 300 to 600 ms. Noise checks I ran:
- `/login`, which no recent change touches, fell from 99/98/99 to 92/89/97 on the same slow machine.
- A/B of the last passing commit (`c00225a`) against the final tree, alternated twice on the same machine state: `/` old 85 and 93, new 92 and 86; `/admin` old 78 and 84, new 81 and 84. Indistinguishable. JS size is identical (203.7 and 211.5 KiB transfer).
- LCP median stayed under 3.0 s in every run; the worst single run was 3002 ms. CLS 0 everywhere.

Honest reading: the code did not regress, LCP, CLS and JS pass, but the score and TBT parts of P6 only pass when the box is fast, and it was not fast today. The first-run lhci exit code today was non-zero (TBT and score assertions on `/` and `/admin`).

## Fixed during sign-off (all in the working tree)

1. `backend/Dockerfile`: `golang:1.26.11-alpine3.22` does not exist on Docker Hub, so the Railway build would fail. Now `golang:1.26.11-alpine3.23` and `alpine:3.23` (both tags confirmed to exist). The image also now creates `/data/storage/...` owned by the runtime user and points `STORAGE_DIR`, `PAYROLL_STORAGE_DIR` and `LEARNING_STORAGE_DIR` there so a Railway volume at `/data` is usable; before, uploads wrote to a root owned directory under `/app`.
2. `frontend/src/components/providers/MockProvider.tsx`: the production Docker build runs a guard that fails if the MSW runtime is in the bundle. Replaying the exact Docker build steps showed the MSW chunk was still emitted, so every Docker build would have failed. The dev-only import now sits directly inside the `NODE_ENV` check, the chunk is gone and the replayed build passes the guard. Dev mock mode still works.
3. Production first run: there was no way to create the first platform admin without loading demo tenants (`crayhr seed` creates `cray` and `acme` with demo users). Added `crayhr bootstrap-platform` (`backend/main.go`, `RunBootstrapPlatform` in `backend/app/core/seed.go`): plans plus one platform super admin, requires `SEED_PLATFORM_EMAIL`, `SEED_DEMO_PASSWORD`, `SEED_TOTP_SECRET`, idempotent. Checked by hand on a production-like database (no unit test written, see gaps).
4. `backend/.env.example`: documented `APP_KEY` (the framework exits at boot without it, even in production; 32 characters), `RECRUITMENT_RETENTION_DAYS`, the storage paths in the image. `frontend/Dockerfile` and `frontend/.env.example`: `NEXT_PUBLIC_DEFAULT_TENANT` is now a declared build arg.
5. Tests: `qa/e2e/tests/admin.lifecycle.spec.ts` read `process.env.WEB_URL`, which is unset when the stack is started by `run-all.sh`, so Playwright could not navigate to the invite link. It now uses the shared `WEB_URL` from `qa/e2e/support/env.ts`. This is a test bug, not a product bug; no control was weakened (the single-use, revocation and audit assertions are unchanged). `qa/perf/lighthouse/lighthouserc.json`: LCP assertion moved from 2500 to 3000 to match the resized gate.
6. `qa/reports/lighthouse-summary.md`: added the re-check section.

Not product changes, but note for the diff: the three Security pass 2 behaviour changes (employment end cuts logins, invite link mailed not returned with a real mailer, Idempotency-Key required on invite and payroll file-link routes) needed no e2e expectation changes beyond item 5.

## Flake note

The first full e2e run on the tree had 2 failures: the `WEB_URL` test bug above (deterministic, fixed), and `portal.mobile.spec.ts` "offline never serves cached private API data" (timeout clicking `user-menu` after logout on the phone layout). Two later full runs, one of them on the final tree, passed it. Probable cause: the server-rendered HTML carries the desktop `user-menu` test id until hydration finishes (`useIsDesktop` server value is true), and on a loaded box the click happened before hydration. I did not prove that, and I did not change the test. If it recurs, wait for hydration in `Shell.logout()` rather than adding a retry. Result for the gate: 0 failed, 0 flaky on the final run, but treat this test as the first suspect.

## Production readiness (Railway)

Details and the exact variable list are in `qa/DEPLOY-RAILWAY.md`.
- Dockerfiles: read line by line. Backend: static binary, uid 10001, healthcheck on `/healthz` using `PORT`, `crayhr migrate && crayhr serve`. Frontend: standalone, uid 1001, healthcheck `/offline`, build args `API_INTERNAL_URL`, cookie names, `NEXT_PUBLIC_*` declared, mock builds refused. Docker was not available, so no image was built.
- Boot guards, tested on a production-like Postgres: weak `JWT_SECRET` refused; the owner role as runtime role refused ("owns 146 tables"); `crayhr seed` refused; `migrate` with `DATABASE_MIGRATE_URL` (owner) creates and grants `cray_app` and sets its password; `serve` as `cray_app` answers `/healthz` and `/readyz`; missing `APP_KEY` stops the process.
- `.env.example` completeness: every environment variable the application code reads is present except framework internals (Goravel OTEL, session, grpc, http client) which are unused here.

## Known gaps

1. P6 score and TBT not reproduced on this box today (above).
2. F2 coverage figure not re-measured in this pass.
3. Two dynamic checks skip on a fresh database: the report-runs IDOR probe (no report runs exist yet) and the MFA throttle probe. Same two skip in pass 2; neither is a failure.
4. `bootstrap-platform` has no automated test, only the manual run above.
5. F4 literal `--missing` exit code is 1 (static grep cannot see run-time test ids).
6. `perf/cpuacct.py` reported api and postgres CPU as 0.0 s in the P1 run (process name matching failed); latency numbers are unaffected.
7. Single API replica only (volume, local file storage). No malware scan on uploads (accepted risk SEC-005). The audit head hash is not stored outside the database, so removal of the newest rows is not detectable.
8. Railway specifics not testable here: image builds, volume ownership for uid 10001 (`RAILWAY_RUN_UID` may be needed), reference variables, hop counts.
9. The box ran out of disk once during the race run (Go build cache at 15 GB); one `go clean -cache` fixed it and the race run was repeated clean. Not a product issue.

## Owner actions (before go-live)

1. Run Lighthouse once against the deployed URL (`npm run lighthouse` with the URL changed, or PageSpeed) from a quiet machine and record the three scores. If `/` or `/admin` is under 90 there, the cheapest fix is to move zod to zod/mini (largest app-side chunk).
2. SMTP provider: choose one, set `MAIL_DRIVER=smtp`, `SMTP_ADDR`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `MAIL_FROM_ADDRESS`, add SPF and DKIM. Without it invites are only logged, the admin is shown the link, and the log warns.
3. Non-owner database role: set `DATABASE_MIGRATE_URL` to the Railway Postgres owner URL and `DATABASE_URL` to `cray_app` with `APP_DB_PASSWORD` (exact values in the deploy doc). The API will not start otherwise.
4. Cloudflare edge: work through `qa/reports/edge-checklist.md` (origin lock, WAF, rate rules, Access on `/platform`, cache bypass for `/api` and file routes). Then set the hop counts (`WEB_TRUSTED_PROXY_HOPS=2`, `TRUSTED_PROXY_HOPS=3`) and verify with two networks and a forged `X-Forwarded-For`.
5. Generate and back up `DATA_KEY` and `PASSWORD_PEPPER` before first use.
6. Use a custom domain with a wildcard for tenant hosts; do not serve tenants from `*.up.railway.app`.
7. After the first deploy, run the smoke checklist in `qa/DEPLOY-RAILWAY.md` section 7.
8. Optional: store the audit head hash outside the database; add ClamAV if untrusted users upload files.

## Accepted risks

None new. Existing Low items stay as in `qa/reports/ACCEPTED-RISKS.md`. No Critical or High is open.

## Files changed in the working tree (uncommitted)

`backend/Dockerfile`, `backend/main.go`, `backend/app/core/seed.go`, `backend/.env.example`, `frontend/Dockerfile`, `frontend/.env.example`, `frontend/src/components/providers/MockProvider.tsx`, `qa/e2e/tests/admin.lifecycle.spec.ts`, `qa/perf/lighthouse/lighthouserc.json`, `qa/reports/lighthouse-summary.md`, new `qa/DEPLOY-RAILWAY.md`, this file (git ignored with the rest of `qa/reports/`).

## Decision
- [x] Approved to deploy, conditional on owner action 1 (Lighthouse on the real URL) and the infrastructure items 2 to 6.
- [ ] Rejected.
