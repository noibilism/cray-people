# qa/security

Two parts: the **dynamic suite** (executable, Playwright API tests, no browser) and the **static audit** (tools plus the OWASP skill).

## Dynamic suite

```
qa/run-all.sh security                                  # boots the stack, runs everything, exit code is the gate
npx playwright test -c security/playwright.config.ts    # against an already running stack (cd qa)
```
Output: `qa/reports/security-dynamic.md` (gate line, failures by severity, per-check table, observed authz grid), `security-junit.xml`.
Run it against a freshly seeded database; it creates a few records (policies, expenses, assets) and locks then unlocks the `tunde` account in the last file.
`global-setup` logs every principal in once (TOTP from the dev secret) and caches tokens in `security/.cache` (deleted afterwards).
Set `RATE_LIMIT_IP_PER_MIN` high (run-stack.sh does) so the 2,500-request matrix is not throttled; login/MFA/forgot-password limiters are separate and are what the rate-limit file tests.

| File | Covers |
|---|---|
| `authz-matrix.spec.ts` | Routes parsed live from `docs/API-CONTRACT.md` (~300) x {anonymous, employee, manager, hr_admin, finance, it_admin, tenant_owner, other-tenant admin, platform admin}. Expected result from the route tag ([E], [M], [A:perm], [P], [pub]) and the role table mirrored from `backend/app/core/rbac.go`. Also flags 5xx and leaked internals. One test per contract section; the grid goes into the report |
| `idor-isolation.spec.ts` | ids enumerated from tenant A list endpoints replayed with tenant B tokens (both hosts), horizontal IDOR between employees, manager scope, aggregates, error-oracle checks |
| `injection-fuzz.spec.ts` | SQLi, NoSQLi operator objects, XSS and odd strings across every query param of every GET route and every string field of POST/PATCH bodies; login SQLi; secret/sensitive-field leak scan |
| `mass-assignment.spec.ts` | unknown fields rejected, `role`/`tenant_id`/`is_admin`/`status`/`salary` extras ignored, role grant requires `settings` |
| `jwt-session.spec.ts` | alg none/None, signature strip/flip, kid traversal/injection, jku/jwk, payload tamper (exp, tid, roles, aud), expired, tenant swap, mfa_token and refresh token misuse, refresh rotation + reuse detection (family revoke), logout, session IDOR, TOTP replay. If `JWT_SECRET` is readable from `backend/.env`, it also forges validly signed expired / wrong-tenant / wrong-aud tokens |
| `transport-headers-cors-csrf.spec.ts` | HSTS, CSP (no unsafe-inline without nonce), nosniff, Referrer-Policy, Permissions-Policy, X-Frame-Options, server banner; CORS reflection/wildcard/null origin; cookie flags; CSRF double-submit (missing, wrong, cross-origin); open redirect |
| `upload-ssrf.spec.ts` | double extension, PHP/HTML/SVG/polyglot content, spoofed content type, traversal and NUL file names, 26 MB file, empty, archive-as-pdf on receipts, my documents and public CV upload; served with nosniff and attachment; SSRF probes (metadata, loopback, private ranges, decimal/hex IPs, file/gopher/dict, userinfo tricks) against every integration connect endpoint; secrets never echoed |
| `errors-audit.spec.ts` | error envelope and no stack/SQL/paths, size limits, generic login and forgot-password responses, existence oracles, audit evidence for denied requests, failed logins, cross-tenant attempts, append-only audit + chain verify, sensitive reads audited, platform audit separation |
| `rls-db.spec.ts` | direct `psql` as the **application role**: not superuser, no BYPASSRLS, FORCE RLS or non-owner, RLS enabled and policy on every `tenant_id` table, NOT NULL and leading index, no rows without `app.tenant_id`, tenant A context never sees B, cross-tenant UPDATE/DELETE/tenant flip blocked, hostile `app.tenant_id` values, `SET ROLE`, audit table UPDATE/DELETE blocked, sensitive columns not plaintext. Needs `psql` and `DATABASE_URL` (or `QA_DB_URL`); skips with a reason otherwise |
| `idempotency.spec.ts` | `Idempotency-Key` required (400) on payroll pay/approve/reject/reverse, expense batch pay, integration connect and webhook, offboarding; malformed keys refused everywhere; replay and body-mismatch behaviour (SEC-003) |
| `zz-ratelimit-lockout.spec.ts` | account lockout/throttle, per-IP throttle, MFA brute force, forgot-password limit, 429 envelope and Retry-After, honeypot. Runs last |

Severity per check is annotated in the spec (`severity('High', 'ref')`). Gate: any failed Critical/High fails the run.
Known blind spots, to be covered manually or by the static audit: webhook signature verification (no receiver routes in the contract yet), stored XSS in the rendered UI (covered partly by `@security` E2E tests), business-logic races (double submit of payments), dependency confusion.

## Static audit (lead runs this)

1. Tools: `qa/security/static.sh` (writes `qa/reports/security-static.md`, raw output in `qa/reports/static/`).
   Binaries are in `qa/.tools/bin` (installed with `GOBIN=qa/.tools/bin go install github.com/securego/gosec/v2/cmd/gosec@latest golang.org/x/vuln/cmd/govulncheck@latest github.com/zricethezav/gitleaks/v8@latest`). `trufflehog` is optional (not installed here; `gitleaks` is the gate).
   - `gosec` on `backend/` (fail on HIGH), `govulncheck ./...` (reachable vulns), `go mod verify`,
   - `npm audit --audit-level=high` for `frontend/` (the `qa/` harness result is informational),
   - `gitleaks detect --no-git` with `.gitleaks.toml` (allowlists `.env.example`, docs, node_modules), plus `.env` git-ignored and pinned dependency versions.
2. OWASP review: in a Claude Code session run the **`owasp-security-audit:security-audit`** skill, once on `backend/` (auth, RLS, crypto, SSRF, uploads, audit) and once on `frontend/` (token handling, CSP, XSS sinks, route guards, middleware). Ask for evidence-backed findings with severity and confidence separated. Attach the output to `qa/reports/SIGNOFF.md`. Triage: Critical/High block, Medium needs an accepted-risk note.
3. Cross-check the dynamic report: every static finding about authz or injection should have a matching failing dynamic check, and vice versa. Disagreements are the interesting ones.

### Running against your own stack (what the SEC-fix run used)
`COOKIE_SECURE=true` on the API is required for the HSTS check (the API only sends `Strict-Transport-Security` when cookies are Secure or `APP_ENV` is staging/production); `RATE_LIMIT_IP_PER_MIN=100000`; a freshly created and seeded database; the web tier on `WEB_URL` for the web header and open-redirect checks. The RLS probes need `psql` and `DB_DATABASE` (or `QA_DB_URL`) pointing at the same database. Example: `QA_STACK_DEFAULTS=1 API_ORIGIN=http://localhost:18091 WEB_URL=http://localhost:3002 DB_DATABASE=cray_secfix npx playwright test -c security/playwright.config.ts`.
Some routes document drift or shorthand in `docs/API-CONTRACT.md`; `lib/routes.ts` `applyOverrides` follows the implementation and says why for each entry.
