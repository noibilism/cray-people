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
