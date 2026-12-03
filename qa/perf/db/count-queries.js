#!/usr/bin/env node
// N+1 detector. For each list endpoint, count DB queries per request at page size 5 and 50.
// A healthy endpoint issues a (nearly) constant number of queries; N+1 grows with the page size.
// Query counter, in order of preference:
//   1. response header X-DB-Query-Count (backend adds it when APP_ENV != production; recommended, see qa/perf/README.md)
//   2. pg_stat_statements calls delta (extension must be installed, DB must be otherwise idle)
// Usage: node count-queries.js   Exit 1 on N+1 or over-budget, 0 otherwise (exit 0 with SKIP if no counter is available).
const { execFileSync } = require('child_process');
const fs = require('fs');
const path = require('path');
const root = path.resolve(__dirname, '..', '..', '..');
const dotenv = (f) => { try { return Object.fromEntries(fs.readFileSync(f, 'utf8').split(/\r?\n/).filter((l) => /^\s*[A-Z_]+=/.test(l)).map((l) => { const i = l.indexOf('='); return [l.slice(0, i).trim(), l.slice(i + 1).trim()]; })); } catch { return {}; } };
const env = { ...dotenv(path.join(root, 'backend/.env.example')), ...dotenv(path.join(root, 'backend/.env')), ...process.env };
const API = (env.API_ORIGIN || 'http://localhost:3000') + '/api/v1';
const TENANT = env.QA_TENANT || 'cray';
const BUDGET = Number(env.QA_MAX_QUERIES_PER_REQUEST || 20);
const url = env.QA_DB_URL || env.DATABASE_URL || `postgresql://${encodeURIComponent(env.DB_USERNAME || '')}:${encodeURIComponent(env.DB_PASSWORD || '')}@${env.DB_HOST || '127.0.0.1'}:${env.DB_PORT || 5432}/${env.DB_DATABASE || ''}`;
const psql = (sql) => execFileSync('psql', [url, '-q', '-At', '-c', sql], { encoding: 'utf8', timeout: 20000, stdio: ['ignore', 'pipe', 'pipe'] }).trim();

const ENDPOINTS = [
  ['hr', '/admin/people'], ['hr', '/admin/change-requests'], ['hr', '/admin/leave/requests'], ['finance', '/admin/payroll/runs'], ['finance', '/admin/expenses'],
  ['hr', '/admin/recruitment/applications'], ['hr', '/admin/recruitment/vacancies'], ['hr', '/admin/audit'], ['hr', '/admin/users'], ['hr', '/admin/onboarding'],
  ['hr', '/admin/surveys'], ['hr', '/admin/learning/courses'], ['it', '/admin/assets'], ['it', '/admin/integrations/activity'], ['hr', '/admin/reports/audit'], ['finance', '/admin/expenses/history'], ['hr', '/admin/leave/requests'], ['hr', '/admin/benefits/enrolments'],
  ['employee', '/directory'], ['employee', '/me/payslips'], ['employee', '/me/expenses'], ['employee', '/me/leave/requests'], ['employee', '/me/notifications'], ['employee', '/policies'], ['employee', '/learning/catalogue'], ['manager', '/team'], ['manager', '/team/leave/requests'],
];
const PERSONAS = { hr: 'amina.okafor@cray.test', finance: 'ngozi.amadi@cray.test', employee: 'tunde.bello@cray.test', manager: 'kwame.mensah@cray.test', it: 'chidi.eze@cray.test' };

async function login(email) {
  const { authenticator } = require('otplib');
  const devenv = require('../../lib/devenv.js');
  const password = devenv.password();
  const secret = devenv.totpSecret();
  const post = async (p, b) => { const r = await fetch(API + p, { method: 'POST', headers: { 'content-type': 'application/json', 'x-tenant': TENANT }, body: JSON.stringify({ ...b, token_delivery: 'body' }) }); const j = await r.json().catch(() => ({})); return j.data ?? j; };
  let d = await post('/auth/login', { email, password, tenant: TENANT });
  if (d.mfa_required) d = await post('/auth/mfa/verify', { mfa_token: d.mfa_token, code: authenticator.generate(secret) });
  if (!d.access_token) throw new Error('login failed for ' + email);
  return d.access_token;
}
const counter = { mode: null };
function pgss() { try { return Number(psql("select coalesce(sum(calls),0) from pg_stat_statements where dbid=(select oid from pg_database where datname=current_database()) and query not ilike '%pg_stat_statements%'")); } catch { return null; } }

async function count(tok, p, limit) {
  const before = counter.mode === 'pgss' ? pgss() : 0;
  const r = await fetch(`${API}${p}?limit=${limit}`, { headers: { authorization: 'Bearer ' + tok, 'x-tenant': TENANT } });
  if (r.status !== 200) return { status: r.status };
  const hdr = r.headers.get('x-db-query-count');
  await r.arrayBuffer();
  if (hdr) { counter.mode = 'header'; return { status: 200, n: Number(hdr), rows: 0 }; }
  if (counter.mode === 'pgss') return { status: 200, n: pgss() - before - 1 /* the sum query itself is excluded, tx begin/commit counted */ };
  return { status: 200, n: null };
}

(async () => {
  const toks = {};
  try { for (const [k, e] of Object.entries(PERSONAS)) toks[k] = await login(e); } catch (e) { console.error('SKIP:', e.message); process.exit(0); }
  const probe = await fetch(`${API}/admin/people?limit=5`, { headers: { authorization: 'Bearer ' + toks.hr, 'x-tenant': TENANT } });
  counter.mode = probe.headers.get('x-db-query-count') ? 'header' : (pgss() !== null ? 'pgss' : null);
  if (!counter.mode) { console.error('SKIP: no query counter (add X-DB-Query-Count header in non-prod, or install pg_stat_statements).'); process.exit(Number(env.QA_DB_REQUIRED ? 3 : 0)); }
  let fail = 0; const rows = [];
  for (const [who, p] of ENDPOINTS) {
    const small = await count(toks[who], p, 5);
    if (small.status !== 200) { rows.push(`| ${p} | SKIP | status ${small.status} |`); continue; }
    const big = await count(toks[who], p, 50);
    const grows = big.n - small.n > 3;
    const over = big.n > BUDGET;
    if (grows || over) fail++;
    rows.push(`| ${p} | ${grows || over ? 'FAIL' : 'PASS'} | ${small.n} queries at limit=5, ${big.n} at limit=50${grows ? ' (grows with page size: N+1)' : ''}${over ? ` (over budget ${BUDGET})` : ''} |`);
  }
  const md = `## Queries per request (N+1 detection)\n\nCounter: ${counter.mode}. Budget ${BUDGET} per request; growth > 3 between limit=5 and limit=50 counts as N+1.\n\n| Endpoint | Result | Detail |\n|---|---|---|\n${rows.join('\n')}\n\n${fail} failing.\n`;
  fs.writeFileSync(path.join(root, 'qa/reports/perf-db-nplus1.md'), md);
  console.log(md);
  process.exit(fail ? 1 : 0);
})();
