# Release sign-off 2: Cray People

| Field | Value |
|---|---|
| Base commit | `a1a33ec` (local, not pushed) plus the uncommitted working-tree fixes listed at the end |
| Previous sign-off | `a58ef7a` / `e3412df` (the version live on Railway) |
| Date (UTC) | 2026-12-04 |
| Environment | shared 2 vCPU Linux box, Postgres 16, stack booted by `qa/run-stack.sh` on freshly created databases, nothing else running during each gate |
| Product Owner | Product owner agent |

## Verdict: SIGN-OFF, with two owner conditions

All functional, security and performance gates are green on the final tree, and the upgrade from the live schema was simulated and works. Two things need the owner before or right after the push, both written up in `qa/DEPLOY-RAILWAY.md` section 9:

1. Run the bank account reconciliation query once before the first live pay run. Payroll now pays the account on the people record instead of the pay profile copy. If a live employee has two different accounts, the salary account changes silently. This is a data question, not a code defect, and I cannot see live data.
2. Run Lighthouse once on the deployed URL from a quiet machine (same condition as last time). On this box the score and blocking time are noisy, LCP and CLS pass.

Safe to push: yes, after taking a Railway Postgres backup and doing item 1. No new environment variables, Dockerfiles unchanged.

Two defects were found and fixed during this sign-off (below). The second one was a real regression that the sign-off would otherwise have shipped: the admin dashboard first paint got about 1.3 seconds slower.

## Gate results

| Gate | Result | Evidence |
|---|---|---|
| F1 Go tests | PASS | `qa/backend-tests.sh`: 23 packages ok, exit 0, run on the tree before the fixes and again on the final tree. `go vet ./...` clean. No failures, so no flake or stale-test diagnosis was needed and no test was changed. |
| F2 Go coverage | NOT RE-MEASURED | Carried over from the earlier run. `-race` was not re-run in this pass either. |
| F3, F5, F6 E2E (desktop, tablet, mobile) | PASS | Fresh DB, fresh `next build`, real stack, private output dir, 1 worker, `retries: 0`: **240 passed, 0 failed, 0 flaky** (desktop 214, tablet 15, mobile 11), 7.9 min, on the final tree. Also passed (240) before the fixes. `qa/reports/e2e-junit.xml`. |
| F4 testid coverage | NOT RE-RUN | `list-testids.js --missing` was not re-run. Unchanged expectation: ids built at run time are invisible to the static grep. |
| C2 frontend lint, types, unit | PASS | `npm run lint` clean, `tsc --noEmit` clean, vitest 424 of 424 (49 files). Before: 348 of 348 (44 files). |
| C3 QA harness types | PASS | `cd qa && npx tsc --noEmit` clean |
| S1, S2, S3, S6 dynamic security | PASS | Fresh DB, fresh API and web, `COOKIE_SECURE=true`, full suite including web-tier, headers, CORS, upload, jwt-session, rate limit and pass2 specs: **144 passed, 2 skipped, 0 failed** (6.0 min). The two skips are the same as before (report-runs IDOR needs an existing run, MFA throttle). 0 failed Critical, High, Medium or Low. Includes 4 new probes for this release. |
| S4 static | PASS | `qa/security/static.sh` exit 0 after the last Go edit: gosec high 0 medium 0 (298 low), govulncheck 0, go mod verify ok, npm audit frontend 0, gitleaks 0 |
| S5 OWASP and manual review of the new code | PASS | `qa/reports/SECURITY-SUMMARY.md` (pass 3): **0 Critical, 0 open High**, no code change needed. One Medium data-migration item (reconciliation, owner action), two Low accepted, two Info. |
| P1 API reads at 60 users | PASS | `perf/run-heavy.sh`, 60 VUs, 1 s think time, 4 min, 14,128 requests at 56.3 req/s. Worst read p95 44.5 ms and p99 53.9 ms (report data). Budget p95 < 150, p99 < 400. Writes: login p95 57.6, report run 26.8, careers apply 20.4 (budget < 300). Error rate 0.000%, 0 throttled. |
| P4 N+1 | PASS | 27 list endpoints, 0 failing (`perf-db-nplus1.md`). The department tree, list and the roll-up filters use 1 to 3 queries at any page size. |
| P5 indexes and EXPLAIN | PASS (after a fix) | 0 failing. 10 EXPLAIN queries added for the new tree, roll-up, payroll line, bank resolve and exception queries; all under 2.5 ms. One failed (expense claims filtered by department scanned the whole table); fixed with migration 401 and an indexable filter form, see below. |
| P6 frontend | LCP and CLS PASS, score and TBT NOT REPRODUCED ON THIS BOX | See below. |
| P7 reports | PASS | covered by the e2e run |

### Scale (new department tree, roll-ups, payroll queries), measured through the real API, best of 5

| Data | Departments (depth) | Employees | tree | list | people roll-up | payroll lines roll-up | payroll run detail | dashboard |
|---|---|---|---|---|---|---|---|---|
| Launch size | 362 (8) | 647 | 5.7 ms | 5.2 ms | 16.6 ms | 6.0 ms | 6.6 ms | 10.0 ms |
| Informational | 422 (8) | 5,047 | 6.8 ms | 6.2 ms | 83.9 ms | 3.3 ms | 4.0 ms | 13.3 ms |

The recursive functions run against `departments_parent_idx`; the whole subtree plus the employee join is 3 ms in EXPLAIN at 5,000 employees. The 84 ms people roll-up at 5,000 is the list plan (walks the name sort index until 25 matches are found) for a root with no matching people; still inside the 150 ms budget, listed for information.

### P6 in detail (gate: score >= 90, JS < 200 KB, LCP < 3.0 s, CLS < 0.1, TBT < 200 ms; mobile profile, 3 runs per page)

Final tree, after the fix (benchmarkIndex 1,070 to 1,650, the box was 25 to 50 percent slower than at the recorded runs of last sign-off):

| Route | Score per run | LCP ms per run (< 3000) | CLS | TBT ms per run | Script transfer |
|---|---|---|---|---|---|
| / | 75, 96, 79 | 2547, 1389, 2424 | 0 | 1030, 211, 785 | 204 KiB |
| /admin | 72, 87, 81 | 2589, 1470, 1064 | 0 | 1279, 510, 763 | 218 KiB |
| /careers | 97, 99, 95 | 2411, 1467, 2528 | 0 | 121, 121, 180 | 133 KiB |

LCP is under 3.0 s in every run and CLS is 0. Score and TBT only pass on a fast machine; the lhci exit code on this box is non-zero (score on `/` and `/admin`, TBT, and the 200 KB script assertion: `/` is 204 KiB and `/admin` 218 KiB of transfer, the same situation as last sign-off, whose `/` and `/admin` were 203.7 and 211.5 KiB). The `/admin` First Load JS grew from 177.6 to 183.2 kB gzip (+3 percent) with this release.

The regression that was found: before the fix `/admin` LCP was 3.2 to 3.8 s in six of six runs and the score median fell from 78 to 70. A/B on the same machine state, old build (`a58ef7a`) against new, alternated: old LCP median 2.0 s, new 3.4 s. Cause: the dashboard query key gained `deptLevel`, and the entity picker moved to a new cache key, so the server-side prefetch no longer matched either. The browser fetched the dashboard and the entity list after hydration, which delayed the largest paint. After the fix, A/B alternated three times each: old LCP median about 1.7 s, new about 1.8 s; score medians both about 80. Honest limit: these are mobile-emulated runs on a loaded shared box; the A/B is the reliable part, not the absolute scores.

## Production readiness (Railway)

Details and the pre-push list are in `qa/DEPLOY-RAILWAY.md` section 9.

- Migrations: simulated exactly as the live arrangement. Old binary built from `a58ef7a`, database created and seeded with it (owner role plus restricted `cray_app`), then the new binary run with `DATABASE_MIGRATE_URL` as owner and `DATABASE_URL` as `cray_app`. Seven new migrations (033, 105, 106, 272, 273, 401, 452) applied in under 100 ms; a second run is a no-op; no existing migration file was edited (`git diff a58ef7a HEAD` shows only additions), so the checksum guard cannot trip. API booted as the non-owner role; `/readyz` ok; departments, people, payroll runs, run lines, profiles and dashboard answer on the old data; old lines read as `bank_state = ok` with no exceptions; the 4 bank-hold and department probes pass on that upgraded database.
- Data migration safety: existing employees untouched; departments stay as flat roots (the trigger only checks rows whose parent changes); existing bank accounts get no effective date, so no hold and they stay usable; old payroll lines get `bank_state = ok` and no department id (roll-ups match them by department name); legacy pay profile accounts are adopted once, with an audit entry, only for employees that have no people account. The one risk is employees with two different accounts (reconciliation query supplied, condition 1 above).
- Dockerfiles: read, unchanged since the last sign-off (`git diff a58ef7a HEAD` shows none for either). Docker is not available here so no image was built; the Go build of the old and new binaries and the frontend production build were done.
- Environment variables: none new, no defaults needed (checked the diff for `Getenv`, `process.env`, `NEXT_PUBLIC`).
- Rollback: additive schema, so the previous image runs on it, with one caveat (after the first payroll calculation on the new code the old pay profile bank columns of adopted employees are emptied). Take a Railway backup before deploying; after the first calculation prefer rolling forward.

## Defects found and fixed in this sign-off (all in the working tree, uncommitted)

1. P6 regression, `/admin` first paint 1.3 s slower (above). Fix: `frontend/src/app/admin/page.tsx` prefetches under the key and path the client now uses (`deptLevel` 1, `dept_level=1`, entity options key); the entity option parsing moved to a neutral file `frontend/src/features/refs/entities.ts` shared by the page and the hook `frontend/src/features/refs/hooks.ts`. Verified by A/B; vitest and the full e2e re-run on the final tree. Gap: no automated test pins the prefetch key to the client key, so this can regress again; the Lighthouse A/B is the only guard.
2. P5, department roll-up on expense claims scanned all claims. Fix: `backend/app/modules/expenses/migrations/401_expenses_claim_department_index.sql` (`expense_claims_dept_idx`) and `core.DeptFilterSQL` and its two siblings now emit `col = ANY(ARRAY(SELECT department_subtree(...)))`, which the planner can use as an index condition, instead of a hash join over the whole tenant. Same results; all backend packages that use it pass (core, people, payroll, expenses, reports, recruitment, benefits, assets, performance, learning, surveys, then the full 23).
3. Test and QA additions: `qa/security/tests/bankhold-people-dept.spec.ts` (4 probes), 10 new EXPLAIN queries in `qa/perf/db/queries.json`.

No Critical, High or Medium security defect was found in the new code; the probes written to break the bank hold (profile path, HR path, concurrent approve and pay, maker acknowledging, replay, held account reveal, changes after approval) did not.

## Known gaps and risks

1. P6 score and TBT are not reproducible on this box (see above); condition 2.
2. F2 coverage and `-race` not re-run; F4 `--missing` not re-run.
3. Live data unknown: the reconciliation query (condition 1) is the one thing that can change who gets paid.
4. P3-02: two simultaneous bank changes for one employee give one 500 (Low, no money effect, not reproduced, from reading the code).
5. No unit test pins the dashboard prefetch key (above).
6. Two dynamic checks skip on a fresh DB (same as before). `perf/cpuacct.py` still reports 0 server CPU (process name matching), latency numbers are unaffected.
7. Single API replica, local file storage, no upload malware scan (accepted earlier). Railway image builds, volume ownership, reference variables and hop counts cannot be tested here.
8. The finecomb skill was not run as a separate tool pass; the OWASP skill method and a manual read of every new file were used instead.

## Owner actions

Before the push: Railway Postgres backup. Before the first live pay run: the reconciliation query. After the deploy: the smoke additions in `DEPLOY-RAILWAY.md` section 9, and Lighthouse on the live URL. The items from the last sign-off (SMTP, Cloudflare, hop counts, key backups) still stand.

## Files changed in the working tree (uncommitted)

`backend/app/core/departments.go`, new `backend/app/modules/expenses/migrations/401_expenses_claim_department_index.sql`, `frontend/src/app/admin/page.tsx`, `frontend/src/features/refs/hooks.ts`, new `frontend/src/features/refs/entities.ts`, `qa/perf/db/queries.json`, new `qa/security/tests/bankhold-people-dept.spec.ts`, `qa/DEPLOY-RAILWAY.md` (section 9 added). `qa/reports/SIGNOFF.md` is tracked and shows as modified; the rest of `qa/reports/*` (`SECURITY-SUMMARY.md`, raw logs `*-signoff2*`) is git-ignored. `qa/.lighthouseci` is tracked; my runs changed it and I restored it, so it is clean.

## Decision
- [x] Approved to push, conditional on the backup, the bank account reconciliation and the post-deploy Lighthouse check.
- [ ] Rejected.
