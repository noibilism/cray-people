# Deploying Happy People on Railway

Owner runbook. Nothing here has been run against a real Railway project: the Docker daemon was not available in QA, so the Dockerfiles were checked by reading, the frontend build steps were replayed outside Docker, and the API start path was tested against a production-like Postgres (see "What was verified" at the end).

## 1. Services

One Railway project, one environment (production), three services.

| Service | Source | Public | Notes |
|---|---|---|---|
| `Postgres` | Railway Postgres template (16 or newer; QA ran on 16) | No | Private network only. Turn on backups. |
| `api` | GitHub repo, root directory `backend`, builder Dockerfile (`backend/railway.json`) | No public domain | Name the service exactly `api` so the default `API_INTERNAL_URL` in the web Dockerfile matches. Attach one volume mounted at `/data`. Run one replica (see 6). |
| `web` | GitHub repo, root directory `frontend`, builder Dockerfile (`frontend/railway.json`) | Yes, custom domain | The browser only talks to `web`. Next.js proxies `/api/v1/*` to `api` over the private network. |

The API has no need for a public domain. Keep it private: it removes the whole class of "bypass the web tier and forge headers" problems, and `TRUSTED_PROXY_HOPS` below assumes it.

Domains: attach `<your-domain>` and a wildcard `*.<your-domain>` to `web` (tenant hosts are `{slug}.<your-domain>`). Use a custom domain, not `*.up.railway.app`: the careers pages take the tenant from the first host label, so a Railway-generated host would be read as a tenant slug.

## 2. Secrets to generate (never commit, never paste into chat or tickets)

Generate each value on your own machine and paste it into the Railway variable editor. Use a different set per environment.

```bash
# API
openssl rand -hex 16        # APP_KEY          (framework key, exactly 32 characters)
openssl rand -base64 48     # JWT_SECRET       (min 32 characters)
openssl rand -base64 32     # PASSWORD_PEPPER  (min 16 characters; losing it locks every user out, back it up)
openssl rand -base64 32     # CSRF_SECRET
openssl rand -base64 32     # DATA_KEY         (must decode to exactly 32 bytes; field encryption, back it up)
openssl rand -hex 24        # APP_DB_PASSWORD  (login password of the restricted database role cray_app)

# First platform admin (one-off, section 5)
python3 -c "import base64,os;print(base64.b32encode(os.urandom(20)).decode())"   # SEED_TOTP_SECRET (base32)
openssl rand -base64 18 | tr -d '=+/'                                              # SEED_DEMO_PASSWORD, then append Aa1! to satisfy the policy
```

Back up `DATA_KEY` and `PASSWORD_PEPPER` in a password manager the same day. Without `DATA_KEY` encrypted fields (bank details, MFA secrets) are unreadable; without the pepper no password verifies. Rotation: `JWT_SECRET_PREVIOUS` keeps old tokens valid while you roll `JWT_SECRET`; `DATA_KEY_OLD` (`kid:base64`) plus a new `DATA_KEY_ID` rolls the data key.

## 3. Variables

Reference variables use Railway syntax `${{Service.VAR}}`. "Where it comes from" says who supplies the value.

### api

| Variable | Value | Where it comes from |
|---|---|---|
| `APP_ENV` | `production` | fixed. The image already sets it. In production the API refuses to start on weak secrets, missing `APP_DOMAIN` or CORS, `COOKIE_SECURE=false`, `APP_DEBUG=true`, `ALLOW_UNSAFE_DB_ROLE`, a superuser or BYPASSRLS runtime role, or a runtime role that owns the tables. |
| `PORT` | `8080` | fixed. Pin it so the private URL is predictable. The Dockerfile healthcheck reads `PORT`. |
| `APP_KEY` | 32 characters | generate (section 2). The framework exits at boot without it, even in production. |
| `APP_URL` | `https://<your-domain>` | your domain |
| `WEB_URL` | `https://<your-domain>` | your domain. Used in invite and reset links. |
| `APP_DOMAIN` | `<your-domain>` (no scheme, no wildcard) | your domain. Tenant host suffix. Required in production. |
| `CORS_ALLOWED_ORIGINS` | `https://<your-domain>` (comma separate more; exact origins, never `*`) | your domain. Required in production. If tenants use `{slug}.<your-domain>` list each tenant origin you serve. |
| `COOKIE_SECURE` | `true` | fixed |
| `COOKIE_DOMAIN` | empty | leave empty unless you need cookies shared across tenant subdomains |
| `JWT_SECRET`, `PASSWORD_PEPPER`, `CSRF_SECRET`, `DATA_KEY` | generated | section 2 |
| `DATA_KEY_ID` | `k1` | fixed until you rotate |
| `DATABASE_URL` | `postgres://cray_app:${{APP_DB_PASSWORD}}@${{Postgres.RAILWAY_PRIVATE_DOMAIN}}:5432/${{Postgres.PGDATABASE}}?sslmode=require` | built from Railway Postgres values and the generated `APP_DB_PASSWORD`. This is the runtime role. |
| `DATABASE_MIGRATE_URL` | `${{Postgres.DATABASE_URL}}` | Railway Postgres (the private URL, owner role `postgres`). Used only by `crayhr migrate`. |
| `APP_DB_PASSWORD` | generated | section 2. The migration step sets the login password of `cray_app` from it. |
| `DB_APP_ROLE` | `cray_app` | default, leave unset |
| `AUTO_MIGRATE` | `false` | the start command already runs `crayhr migrate` |
| `TRUSTED_PROXY_HOPS` | `2` | see section 4 |
| `RATE_LIMIT_IP_PER_MIN` | `600` | default. Keep unless Cloudflare rate rules replace it. |
| `MAIL_DRIVER` | `smtp` | fixed. With `log` invites are only logged and the admin is shown the link. |
| `SMTP_ADDR` | `host:port` of the provider (587 STARTTLS) | your SMTP provider (owner action) |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | provider credentials | your SMTP provider |
| `MAIL_FROM_ADDRESS` | an address on a domain you have SPF/DKIM set up for | your mail domain |
| `STORAGE_DIR`, `PAYROLL_STORAGE_DIR`, `LEARNING_STORAGE_DIR` | `/data/storage`, `/data/storage/app`, `/data/storage/learning` | already set by the image. Do not change. |
| `LOG_LEVEL` | `info` | default |
| `DB_MAX_OPEN` | `25` | default. Keep (replicas x 25) under the Postgres connection limit. |
| `SEED`, `SEED_PROD` | unset or `false` | never `true` in production: the seed loads demo tenants and demo accounts |
| `RECRUITMENT_RETENTION_DAYS` | optional, default 365 | policy decision |
| `CLAMAV_ADDR` | optional | only if you run a ClamAV sidecar (accepted risk SEC-005) |
| `RAILWAY_RUN_UID` | `0` only if uploads fail with "permission denied" on `/data` | Railway volumes can mount root owned while the image runs as uid 10001. Check the Railway volume docs for the current rule, then test an upload in the smoke checklist. |

Do not set: `ALLOW_UNSAFE_DB_ROLE`, `PERF_RATE_LIMIT_MULTIPLIER`, `SEED_*` (except during the one-off in section 5), `APP_DEBUG`.

### web

Variables marked "build" are baked into the bundle: changing one needs a redeploy (rebuild) of `web`. Railway passes service variables to the Docker build as build args and the Dockerfile declares each one.

| Variable | Value | Stage | Where it comes from |
|---|---|---|---|
| `API_INTERNAL_URL` | `http://${{api.RAILWAY_PRIVATE_DOMAIN}}:${{api.PORT}}` (resolves to `http://api.railway.internal:8080`) | build | the `api` service. Baked into the Next.js rewrite. Dockerfile default is the same value. |
| `NEXT_PUBLIC_APP_DOMAIN` | `<your-domain>` | build | your domain (display only) |
| `NEXT_PUBLIC_DEFAULT_TENANT` | tenant slug used when the host names none (single tenant setups) | build | your first tenant slug |
| `NEXT_PUBLIC_API_URL` | empty | build | leave empty: the browser calls same-origin `/api/v1` |
| `NEXT_PUBLIC_API_MOCKING` | `disabled` | build | the build refuses `enabled` |
| `NEXT_PUBLIC_DEV_TENANT` | empty | build | dev only |
| `SESSION_COOKIE`, `REFRESH_COOKIE`, `PLATFORM_SESSION_COOKIE`, `CSRF_COOKIE` | `cray_at`, `cray_rt`, `cray_pat`, `cray_csrf` | build | defaults match the API. Do not change one side only. |
| `WEB_TRUSTED_PROXY_HOPS` | `1` (Railway edge only) or `2` (Cloudflare plus Railway edge) | runtime | section 4 |
| `PORT` | leave unset | runtime | the image listens on 3000; Railway routes the domain to it. If Railway asks for a target port, enter 3000. |

## 4. TRUSTED_PROXY_HOPS guidance

The API rate limit, login throttle and audit trail use the client IP taken from `X-Forwarded-For`. Too low a hop count puts every user in one bucket (the Railway edge address). Too high lets a client forge its address.

Path: browser, (Cloudflare), Railway edge, `web` (Next.js), `api`.

| Setup | `WEB_TRUSTED_PROXY_HOPS` (web) | `TRUSTED_PROXY_HOPS` (api) |
|---|---|---|
| Railway edge only | 1 | 2 |
| Cloudflare in front of Railway | 2 | 3 |

Reason: the web middleware reduces the browser's header to the one client address the trusted edge appended, and the Next.js rewrite then appends the address of the edge it saw, so the API sees one more hop than the web tier does. The comment in `backend/.env.example` and `qa/reports/edge-checklist.md` section 1 describe the same chain. Treat these numbers as the starting point and verify them:

1. After deploy, call `GET /api/v1/auth/me` or any logged route from two different networks and read the client IP in the `api` access log. It must be each network's real address, not the same address twice and not a value you typed into a header.
2. Send a request with a forged `X-Forwarded-For: 1.2.3.4`. The logged IP must not be `1.2.3.4`.

If the API is ever made public, `TRUSTED_PROXY_HOPS` must be re-derived, and the web tier no longer guards it.

## 5. First deploy order

1. Create `Postgres`. Create `api` with the variables above (set `DATABASE_URL` last; it refers to `APP_DB_PASSWORD`). Add the volume at `/data`. Deploy. The start command is `crayhr migrate && crayhr serve`: migrate runs with `DATABASE_MIGRATE_URL` under an advisory lock, creates the `cray_app` role, sets its password from `APP_DB_PASSWORD` and grants it table access (no update or delete on the audit log), then the API boots and verifies its role is not superuser, not BYPASSRLS and owns no tables. The Railway healthcheck is `/healthz` (60 s timeout in `backend/railway.json`; raise it if the first migration on a slow database takes longer).
2. Create the first platform admin. No demo data is loaded. Use the Railway CLI shell into the running `api` container and pass the three values inline so they are not stored as service variables:
   ```bash
   railway ssh --service api
   SEED_PLATFORM_EMAIL=you@yourdomain SEED_DEMO_PASSWORD='<generated>' SEED_TOTP_SECRET='<base32>' /app/crayhr bootstrap-platform
   ```
   It loads the subscription plans and one platform super admin, and does nothing if that admin already exists. Add `SEED_TOTP_SECRET` to your authenticator app (manual entry, base32), then sign in at `/platform/login`, rotate the password if the console offers it, and create the first tenant and its owner invite from the platform console. Never run `crayhr seed` in production.
3. Create `web` with the variables above, attach the domain and the wildcard domain. Deploy. Railway healthcheck is `/offline`.
4. Configure the Cloudflare edge (`qa/reports/edge-checklist.md`), then set `WEB_TRUSTED_PROXY_HOPS=2` and `TRUSTED_PROXY_HOPS=3`, redeploy both, and repeat the section 4 checks.

## 6. Storage volume

Payroll files, receipts, CVs, learning files and exports are written to local disk (`/data/storage`). The volume is required: without it every redeploy loses those files. Constraints:

- One volume belongs to one service instance. Run `api` as a single replica. Scaling out needs object storage first (the file store is behind a small interface in `app/lib/exprec/files`).
- Payroll files are sensitive. Keep Railway volume backups on, and treat backups as sensitive data.
- The container runs as uid 10001. If uploads return a server error with "permission denied" in the log, see `RAILWAY_RUN_UID` in the api table.

## 7. Post-deploy smoke checklist

Run in order. Stop and roll back on the first failure.

1. `api` deploy log shows `migration applied` lines (first deploy) and `listening`, with no `fatal`. A single WARN about `MAIL_DRIVER` must not appear once SMTP is set.
2. From inside the project (`railway ssh --service web`, then `wget -qO- http://api.railway.internal:8080/readyz`): `{"status":"ready"}`. `/healthz` returns `{"status":"ok"}`.
3. The API has no public domain: `https://<api-public-host>` does not exist, and the web domain serves the app.
4. `https://<your-domain>/login` loads over HTTPS. Response headers include `Strict-Transport-Security`, a nonce based `Content-Security-Policy` and `X-Content-Type-Options: nosniff`.
5. `curl -i https://<your-domain>/api/v1/auth/me` without a session returns a 401 JSON error envelope (the web to api proxy works).
6. Platform login at `/platform/login` with MFA works. Create a tenant, invite the owner. The invite email arrives (SMTP works) and the response of the invite call does not contain the link.
7. Owner accepts the invite, sets a password, enrols MFA, signs in on `{slug}.<your-domain>`.
8. Create an employee, upload a document or receipt, download it, then redeploy `api` and download it again (volume persists).
9. Run a payroll draft for a test employee and open a payslip. Approve and pay are separate people and need an `Idempotency-Key` (the UI sends it).
10. Hop count check from section 4 passes (two networks, forged header).
11. Rate limit check on a throwaway account: repeated wrong passwords end in the lockout or a 429, and a second network is not throttled by the first one's attempts (this also confirms the hop count).
12. Offboard the test employee: their session ends and a new login is refused.
13. Careers page `https://<tenant>.<your-domain>/careers` loads and a test application is accepted.
14. Database role: from a Railway Postgres shell, `select rolsuper, rolbypassrls from pg_roles where rolname='cray_app';` returns `f | f`, and `select count(*) from pg_tables where tableowner='cray_app';` returns 0.
15. Seed check: `select count(*) from tenants;` shows only the tenants you created, and no `cray` or `acme` demo tenant exists.
16. Remove any temporary `SEED_*` variable you added, and confirm no secret appears in `railway variables` output that you did not intend to store.

## 8. What was verified, and what was not

Verified here:
- Dockerfiles read line by line: backend builder `golang:1.26.11-alpine3.23` (the earlier `alpine3.22` tag does not exist on Docker Hub and would have failed the build; fixed), static binary, runs as uid 10001, `/healthz` healthcheck reading `PORT`, migrate then serve. Frontend multi-stage standalone build, runs as uid 1001, healthcheck `/offline`, `API_INTERNAL_URL` and the cookie names declared as build args.
- Frontend build replayed with the exact Docker environment: it failed the image's own "no MSW in the bundle" guard because the mock worker chunk was still emitted. Fixed in `src/components/providers/MockProvider.tsx`; the replay now passes.
- Production-like boot against a fresh Postgres with an owner role and the restricted `cray_app` role: weak secret refused, owner as runtime role refused ("owns 146 tables"), seed refused in production, `migrate` creates and grants the role, API serves `/healthz` and `/readyz` as `cray_app`, `bootstrap-platform` creates one platform admin, zero tenants, three plans, and is idempotent.

Not verified (needs a real Railway project): the Docker image builds themselves, Railway reference variable resolution, volume permissions for uid 10001, Railway healthcheck host handling, private-network DNS name, and the hop counts in section 4.

## 9. Release 2 notes (department hierarchy, bank hold, people tabs): read before pushing

Applies to a live database that is at `a58ef7a` / `e3412df` (migrations up to 960 in the old tree).

**What changes in the database.** Seven new migrations, all additive, applied by `crayhr migrate` on start (no existing migration file was modified, so the checksum guard will not trip): `033` department functions, view and trigger; `105`, `106` bank hold columns and history note kind on `employee_bank_accounts` and `employment_history`; `272` `payroll_lines.department_id`; `273` bank hold columns, `payroll_run_exception_acks`, new run event actions; `401` index on `expense_claims`; `452` `vacancies.department_id`. Simulated on a database built by the old binary and seeded (16 departments, 280 profiles and bank accounts, 6,044 payroll lines), then upgraded with the new binary using an owner role in `DATABASE_MIGRATE_URL` and `cray_app` as the runtime role: all seven applied in under 100 ms, a second `migrate` is a no-op, the API booted as `cray_app`, old payroll runs and lines still read (`bank_state` defaults to `ok`, zero exceptions), departments stay flat roots, existing bank accounts have no effective date (no hold, still usable), the bank hold probes pass on the upgraded database.

**New environment variables.** None. The Dockerfiles, `go.mod`, `package.json` and `.env.example` files are unchanged since the last sign-off.

**Before the first live pay run, reconcile bank accounts (do this once, owner action).** Payroll now pays the account on the people record. The old pay profile copy is adopted only for an employee that has no people account. If both exist and differ, the people account wins, so the payee changes. Run as the database owner (RLS is bypassed for a superuser):

```sql
select t.slug, e.employee_number, p.bank_name as profile_bank, p.account_last4 as profile_last4,
       b.bank_name as people_bank, b.account_last4 as people_last4, b.effective_from
from payroll_pay_profiles p
join employees e on e.tenant_id = p.tenant_id and e.id = p.employee_id
join tenants t on t.id = p.tenant_id
join employee_bank_accounts b on b.tenant_id = p.tenant_id and b.employee_id = p.employee_id and b.status = 'active'
where p.bank_enc is not null and p.account_last4 <> b.account_last4
order by 1, 2;
```
Any row is an employee whose salary account will change. Decide per row which account is right and correct it in People (a correction is held for 3 working days, so do it at least that long before pay day) or accept it. Rows where `profile_last4` is set and the employee has no people account are adopted automatically on the first calculation with no hold and an audit entry `payroll.bank.legacy_import`.

**Behaviour the finance team should know.** A new or changed bank account waits 3 working days (Monday to Friday, minus the tenant's public holidays). During the wait payroll pays the previous account. With no previous account the employee is left out of the bank file and the payout and shows as an exception that the approver must acknowledge when approving (the maker still cannot approve). Pay can be pressed again later to pay the held lines once their account is effective.

**Rollback.** Schema changes are additive, so redeploying the previous image against the new schema boots and works for everything except one case. After the first payroll calculation on the new code, the old pay profile bank columns of adopted employees are emptied (their account now lives in `employee_bank_accounts`). The old code would then see no bank for those employees. So: take a Railway Postgres backup immediately before the deploy; if a rollback is needed before any payroll calculation has run on the new code it is safe; after that, prefer rolling forward, or restore the backup. The new indexes and tables can stay.

**Smoke test after deploy (add to section 7).** Open Settings, Departments and move a department under another (tree updates, depth limit message at 8). Open a person, Pay tab, add a bank account with a wrong name (refused) and a right name (shows "change pending until <date>"). Open `/admin` and confirm the dashboard appears without a loading flash.
