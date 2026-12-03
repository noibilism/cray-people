# qa/perf

| Piece | Command | Output |
|---|---|---|
| k6 load test, 200 concurrent users, 9 scenarios | `qa/perf/run-perf.sh` (`PROFILE=smoke` for 10 s) | `qa/reports/perf.md`, `perf.json` |
| EXPLAIN review + FK index audit | `node qa/perf/db/explain-lists.js` | `qa/reports/perf-db-explain.md` |
| N+1 detection (queries per request vs page size) | `node qa/perf/db/count-queries.js` | `qa/reports/perf-db-nplus1.md` |
| Both DB checks | `qa/perf/db/run-db-checks.sh` | |
| Lighthouse CI (mobile, `/`, `/admin`, `/careers`) | `CHROME_PATH=/opt/pw-browsers/chromium npm run lighthouse` | `qa/reports/lighthouse/` |

k6 is vendored in `qa/.tools/bin` (v0.55.0). Thresholds mirror ARCHITECTURE section 6 and are encoded in `k6/load.js`.
Gate-quality numbers need the seeded dataset on a 1 vCPU instance.

## Backend requests (so N+1 detection is exact)
Add to the platform middleware when `APP_ENV != production`: response header `X-DB-Query-Count: <n>` with the number of SQL statements
executed for the request. Without it the checker falls back to `pg_stat_statements` (requires the extension and an otherwise idle DB).

## Editing the query list
`db/queries.json` has best-guess table names; missing relations are reported as SKIP. Update names as modules land.

## Heavy paths, scale and CPU accounting (added by the performance pass)
| Piece | Command | Output |
|---|---|---|
| Heavy-path k6 (22 endpoint series incl. report run + export, payroll lines, platform tenants, careers, login), 200 users with think time | `qa/perf/run-heavy.sh` (`THINK=1 LOGIN_RATE=5 VUS=200 PROFILE=smoke|full`) | `qa/reports/perf-heavy.md`, `perf-heavy.json` |
| Scale test: synthetic tenant with 5,000 employees and three 5,000-line payroll runs, measures calculate, search, lists, reports; drops the tenant | `node qa/perf/scale/scale.js [--keep] [--n 5000]` | `qa/reports/perf-scale.md` |
| CPU split (api / postgres / k6 / other processes) around a run, CPU ms per request | `qa/perf/cpuacct.py start|stop <requests>` (called by `run-heavy.sh`) | printed and appended to the report |

Start the API for load runs with `PERF_RATE_LIMIT_MULTIPLIER=1000 RATE_LIMIT_IP_PER_MIN=100000 ACCESS_TOKEN_TTL=3h APP_ENV=local` (the multiplier is ignored in staging and production). Without it a one-IP generator is answered with 429s by the per-route budgets (people-search 240 per minute, login 20 per minute, ...). `crayhr seed` ends with `ANALYZE`; if you load data another way, run `ANALYZE` before measuring, otherwise the planner has no statistics.
Use a database that nobody else is using and a quiet machine: `cpuacct.py` prints how much CPU other processes took during the run.
