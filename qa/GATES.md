# Quality gates: exact pass criteria

Source: ARCHITECTURE.md sections 5, 6, 7. The Product Owner signs off only when every row below is green and recorded in `qa/reports/SIGNOFF.md` (copy `qa/reports/SIGNOFF.template.md`).
One command runs everything: `qa/run-all.sh` (exit code non-zero on any failure). Each gate also runs alone.

## 1. Functional

| # | Criterion | Pass condition | Command | Evidence |
|---|---|---|---|---|
| F1 | Go unit/integration | all pass, `go test -race ./...` clean | `cd backend && go test -race ./...` | terminal log |
| F2 | Go coverage | >= 80% line coverage on `app/core` and on each module's service layer | `cd backend && go test -coverprofile=c.out ./app/core/... ./app/modules/... && go tool cover -func=c.out` | coverage table in SIGNOFF |
| F3 | E2E, all projects | 0 failed, 0 flaky, `retries: 0` in config (a retry-pass is a failure) | `qa/run-all.sh e2e` | `qa/reports/e2e-junit.xml`, `e2e-html/` |
| F4 | Story coverage | every user story in ARCHITECTURE section 8 has a passing spec; every route in the API-CONTRACT web route map is loaded by `employee.portal.spec.ts`, `routes.admin.spec.ts` or `platform.spec.ts` | `node qa/scripts/list-testids.js --missing` exits 0 and the E2E run is green | missing-ids output empty |
| F5 | Viewports | desktop 1440x900, tablet 820x1180 (smoke), iPhone 13 (PWA flows) all green | part of F3 | junit per project |
| F6 | Tag subsets | `@smoke`, `@admin`, `@mobile`, `@security` each green on their own | `npm run e2e:smoke` etc. in `qa/` | |

## 2. Security

| # | Criterion | Pass condition | Command | Evidence |
|---|---|---|---|---|
| S1 | Dynamic suite | 0 failing Critical or High checks. Medium failures need a written accepted-risk note in SIGNOFF | `qa/run-all.sh security` | `qa/reports/security-dynamic.md` (gate line at the top) |
| S2 | Authz matrix | every route x principal cell matches expectation; every admin route returns 403 for an employee token | in S1 | matrix appendix in the report |
| S3 | Tenant isolation | IDOR, search, report, export, file and error-message probes all pass; RLS probes pass (app role is not superuser, no BYPASSRLS, FORCE RLS or non-owner, policies on every tenant table, fail closed without `app.tenant_id`) | in S1 + `e2e/tests/isolation.spec.ts` | |
| S4 | Static analysis | gosec: 0 HIGH; govulncheck: 0 reachable vulns; `go mod verify` ok; npm audit: 0 high/critical on frontend; gitleaks: 0 secrets; `.env` ignored; deps pinned | `qa/security/static.sh` | `qa/reports/security-static.md` |
| S5 | OWASP audit | security-audit skill run on `backend/` and `frontend/`: no open Critical/High (Top 10:2025); each Medium has an accepted-risk note | see `qa/security/README.md` | audit report attached to SIGNOFF |
| S6 | Headers / CSP / CORS / cookies | all header, CORS, cookie and CSRF checks green on the real stack | in S1 | |

## 3. Performance (ARCHITECTURE section 6; seeded dataset of 268 employees, 3 years of payroll and expenses, ~50k audit rows, 1 vCPU)

| # | Criterion | Pass condition | Command | Evidence |
|---|---|---|---|---|
| P1 | API reads | p95 < 150 ms and p99 < 400 ms at 60 concurrent users (sized for under 600 employees at launch; was 200), each pausing 1 s between requests like a person (`qa/perf/k6/heavy.js`; a no-pause closed loop measures raw throughput, not user experience, and is kept as an informational stress test only): dashboard, people list+search, directory search, payslips, expense list, audit page | `qa/run-all.sh perf` | `qa/reports/perf.md`, `perf.json` |
| P2 | API writes | p95 < 300 ms: login, report run, careers apply | same | same |
| P3 | Errors | error rate < 1% during the run; 429s are reported separately (rate limits must not mask failures: raise `RATE_LIMIT_IP_PER_MIN` for the run) | same | same |
| P4 | No N+1 | list endpoints issue the same number of queries at limit=5 and limit=50 (growth <= 3) and <= 20 queries per request | `node qa/perf/db/count-queries.js` | `qa/reports/perf-db-nplus1.md` |
| P5 | Indexes | no Seq Scan on tables > 1000 rows in the named list queries; every FK on large tables has a leading index | `node qa/perf/db/explain-lists.js` | `qa/reports/perf-db-explain.md` |
| P6 | Frontend | Lighthouse mobile performance >= 90 on `/`, `/admin`, `/careers`; JS per route < 200 KB (gzip); LCP < 3.0 s (relaxed for an internal tool; was 2.5 s), CLS < 0.1, TBT < 200 ms | `CHROME_PATH=... npm run lighthouse` | `qa/reports/lighthouse/` |
| P7 | Reports | reports over 5k rows stream CSV or run as a background job with a download link | `admin.reports-settings.spec.ts` (large report) | junit |

## 4. Coverage and process

| # | Criterion | Pass condition |
|---|---|---|
| C1 | Go coverage | F2 |
| C2 | Frontend unit | `cd frontend && npm test` green; `npm run lint` and `npm run typecheck` clean |
| C3 | QA harness | `cd qa && npx tsc --noEmit` clean |
| C4 | Reproducibility | the three gates ran against one commit SHA on a freshly seeded database; SHA recorded in SIGNOFF |
| C5 | Open defects | 0 open Critical/High; every Medium has an owner and an accepted-risk note |

## Reading results
- `qa/reports/run-all-summary.md`: one line per suite.
- A skipped check (name says why) is not a pass for a gate that requires it: set `QA_DB_REQUIRED=1` for the final run so a missing DB or query counter fails instead of skipping.
- Expectations in the authz matrix come from API-CONTRACT.md tags and `backend/app/core/rbac.go`; if roles change, update `qa/security/lib/principals.ts` (or `qa/security/roles.json`).
