# Release sign-off (copy to `SIGNOFF.md`)

| Field | Value |
|---|---|
| Release / commit SHA | |
| Date (UTC) | |
| Environment | seeded database (`SEED=true`), 1 vCPU API instance, stack booted by `qa/run-stack.sh` |
| QA run | `qa/run-all.sh` summary attached: `qa/reports/run-all-summary.md` |
| Product Owner | |

## Gate results (all must be PASS)

| Gate | Criteria (qa/GATES.md) | Result | Evidence | Notes |
|---|---|---|---|---|
| Functional: Go tests + race | F1 | | | |
| Functional: Go coverage >= 80% core + module services | F2 | | | core: __%  modules: __ |
| Functional: E2E desktop / tablet / mobile, 0 failed, 0 flaky | F3, F5, F6 | | `e2e-junit.xml` | total / failed: __ / __ |
| Functional: every story and route covered | F4 | | | |
| Security: dynamic suite, no Critical/High | S1, S2, S3, S6 | | `security-dynamic.md` | |
| Security: static (gosec, govulncheck, npm audit, gitleaks) | S4 | | `security-static.md` | |
| Security: OWASP security-audit skill | S5 | | audit report | |
| Performance: API p95/p99 at 200 users | P1, P2, P3 | | `perf.md` | worst read p95: __ ms, p99: __ ms; worst write p95: __ ms |
| Performance: N+1, EXPLAIN, indexes | P4, P5 | | `perf-db-*.md` | |
| Performance: Lighthouse mobile >= 90, JS < 200 KB | P6 | | `lighthouse/` | `/`: __  `/admin`: __  `/careers`: __ |
| Process: lint, typecheck, frontend tests, harness typecheck | C2, C3 | | | |

## Accepted risks (Medium only; Critical/High are never accepted)

| ID | Finding | Severity | Owner | Justification | Review date |
|---|---|---|---|---|---|
| | | | | | |

## Open defects
None. (List any Low items deferred, with ticket links.)

## Decision
- [ ] All three gates green, evidence attached. Approved to deploy.
- [ ] Rejected. Reason:

Signed: ____________________  (Product Owner)    Date: __________
Tested by: ____________________  (QA lead)
