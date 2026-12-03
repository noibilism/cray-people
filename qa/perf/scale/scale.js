#!/usr/bin/env node
// Scale test: builds a synthetic tenant ("scale5k": 5,000 employees, three 5,000-line payroll runs), measures payroll calculate,
// directory/people search, list endpoints and reports against it, writes a markdown table, then drops every row of the tenant.
//   node qa/perf/scale/scale.js [--keep] [--out qa/reports/perf-scale.md] [--n 5000]
// Env: API_ORIGIN (http://127.0.0.1:18092), DB name PERF_DB (cray_perf), PG superuser access via `su postgres` (override PSQL),
//      SEED_DEMO_PASSWORD / SEED_TOTP_SECRET (documented dev values). Needs the API started with a long ACCESS_TOKEN_TTL (>= 30m).
const fs = require('fs');
const path = require('path');
const { execFileSync, execSync } = require('child_process');
const { authenticator } = require('otplib');
const QA = path.resolve(__dirname, '..', '..');
const BACKEND = path.resolve(QA, '..', 'backend');
process.env.QA_STACK_DEFAULTS = '1';
const devenv = require(path.join(QA, 'lib', 'devenv.js'));
const API = (process.env.API_ORIGIN || 'http://127.0.0.1:18092') + '/api/v1';
const DB = process.env.PERF_DB || 'cray_perf';
const SLUG = 'scale5k';
const argv = process.argv.slice(2);
const KEEP = argv.includes('--keep');
const N = argv.includes('--n') ? Number(argv[argv.indexOf('--n') + 1]) : 5000;
const OUT = argv.includes('--out') ? argv[argv.indexOf('--out') + 1] : path.join(QA, 'reports', 'perf-scale.md');
const PW = devenv.password(); const TOTP = devenv.totpSecret();
const shq = (x) => `'${String(x).replace(/'/g, `'\\''`)}'`;
const psql = (sql, file) => execFileSync('su', ['postgres', '-c', `psql -q -d ${DB} -v ON_ERROR_STOP=1 -At ${file ? '-f ' + shq(file) : '-c ' + shq(sql)}`], { encoding: 'utf8', maxBuffer: 1 << 28 }).trim();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function call(method, p, { token, body, tenant, raw } = {}) {
  const h = { 'content-type': 'application/json', accept: 'application/json', 'accept-encoding': 'gzip' };
  if (token) h.authorization = 'Bearer ' + token;
  if (tenant) h['x-tenant'] = tenant;
  if (method === 'POST') h['idempotency-key'] = `scale-${Date.now()}-${Math.random()}`;
  const t0 = process.hrtime.bigint();
  const r = await fetch(API + p, { method, headers: h, body: body ? JSON.stringify(body) : undefined });
  const buf = Buffer.from(await r.arrayBuffer());
  const ms = Number(process.hrtime.bigint() - t0) / 1e6;
  let j = null; if (!raw) { try { j = JSON.parse(buf.toString()); } catch {} }
  return { status: r.status, ms, bytes: buf.length, q: r.headers.get('x-db-query-count'), json: j, data: j && (j.data ?? j) };
}
async function totpLogin(loginPath, mfaPath, email, tenant) {
  const body = { email, password: PW, token_delivery: 'body', ...(tenant ? { tenant } : {}) };
  let r = await call('POST', loginPath, { body, tenant });
  if (r.status !== 200) throw new Error(`login ${email}: ${r.status} ${JSON.stringify(r.json)}`);
  if (r.data.mfa_required) {
    for (let i = 0; i < 3; i++) {
      r = await call('POST', mfaPath, { body: { mfa_token: r.data.mfa_token, code: authenticator.generate(TOTP), token_delivery: 'body' }, tenant });
      if (r.status === 200) break; await sleep(31000); // TOTP step replay protection
      const again = await call('POST', loginPath, { body, tenant }); r = again;
    }
    if (r.status !== 200) throw new Error(`mfa ${email}: ${r.status}`);
  }
  return r.data.access_token || r.data.token;
}
const pct = (a, p) => { const s = [...a].sort((x, y) => x - y); return s[Math.min(s.length - 1, Math.floor(p * s.length))]; };
const rows = [];
async function measure(name, fn, reps = 40, conc = 1) {
  const lat = []; let err = 0; let q = null; let bytes = 0; const t0 = Date.now();
  let i = 0;
  await Promise.all(Array.from({ length: conc }, async () => { while (i < reps) { i++; const r = await fn(); lat.push(r.ms); if (r.status >= 400) err++; q = r.q; bytes = r.bytes; } }));
  const wall = (Date.now() - t0) / 1000;
  const row = { name, conc, n: lat.length, p50: pct(lat, 0.5), p95: pct(lat, 0.95), p99: pct(lat, 0.99), max: Math.max(...lat), rps: lat.length / wall, err, q, kb: bytes / 1024 };
  rows.push(row); console.log(`${name.padEnd(46)} c=${conc} p50=${row.p50.toFixed(1)} p95=${row.p95.toFixed(1)} p99=${row.p99.toFixed(1)} err=${err} q=${q} ${row.kb.toFixed(1)}KB`);
  return row;
}

(async () => {
  console.log('platform login');
  const ptok = await totpLogin('/platform/auth/login', '/platform/auth/mfa/verify', process.env.SEED_PLATFORM_EMAIL || 'super@cray-platform.test');
  const exists = psql(`select id from tenants where slug='${SLUG}'`);
  if (exists) { console.log('dropping stale tenant'); teardown(exists); }
  const plans = await call('GET', '/platform/plans', { token: ptok });
  const plan = (plans.data || [])[0]; if (!plan) throw new Error('no plans');
  const ct = await call('POST', '/platform/tenants', { token: ptok, body: { slug: SLUG, name: 'Scale 5k Ltd', plan_id: plan.id, country: 'NG', default_currency: 'NGN' } });
  if (ct.status !== 201) throw new Error('create tenant ' + ct.status + JSON.stringify(ct.json));
  const tid = ct.data.id; console.log('tenant', tid);
  try {
    // ---- bulk build (superuser SQL, the only place RLS is bypassed: building fixtures, never on the request path) ----
    const gen = execFileSync('go', ['run', '../qa/perf/scale/gen/main.go', tid, String(N), TOTP], { cwd: BACKEND, encoding: 'utf8', maxBuffer: 1 << 29 });
    const lines = gen.trim().split('\n').map((l) => l.split('\t'));
    const mfaEnc = lines.find((l) => l[0] === 'MFA')[1];
    const emps = lines.filter((l) => l[0] === 'EMP');
    const tsv = '/tmp/scale_profiles.tsv'; fs.writeFileSync(tsv, emps.map((l) => l.slice(1).join('\t')).join('\n') + '\n'); fs.chmodSync(tsv, 0o644);
    const sql = `
set session_replication_role = replica;
insert into entities (id, tenant_id, code, name, country, currency, timezone) values ('aaaaaaaa-0000-4000-8000-000000000001','${tid}','SCALE','Scale entity','NG','NGN','Africa/Lagos');
insert into payroll_pay_groups (id, tenant_id, entity_id, code, name, currency) values ('aaaaaaaa-0000-4000-8000-000000000002','${tid}','aaaaaaaa-0000-4000-8000-000000000001','MONTHLY','Scale monthly','NGN');
insert into departments (tenant_id, id, code, name) select '${tid}', ('bbbbbbbb-0000-4000-8000-0000000000' || lpad(g::text,2,'0'))::uuid, 'D' || g, 'Dept ' || g from generate_series(1,12) g on conflict do nothing;
create temp table prof (i int, pay text, bank text, l4 text);
\\copy prof from '${tsv}'
insert into employees (id, tenant_id, entity_id, employee_number, first_name, last_name, work_email, job_title, start_date, country, pay_currency, department_id)
 select ('cccccccc-0000-4000-8000-' || lpad(i::text,12,'0'))::uuid, '${tid}', 'aaaaaaaa-0000-4000-8000-000000000001', 'SC-' || lpad(i::text,5,'0'),
  (array['Ade','Okoro','Belinda','Mensah','Amara','Ngozi','Chidi','Ezekiel','Tunde','Kwame','Fatima','Ibrahim'])[1 + i % 12],
  (array['Okafor','Bello','Adeyemi','Eze','Mensah','Nwosu','Danjuma','Balogun','Owusu','Kamau'])[1 + (i / 7) % 10] || i,
  'sc' || i || '@scale5k.test', (array['Engineer','Analyst','Manager','Designer','Accountant'])[1 + i % 5], date '2020-01-01' + (i % 1500), 'NG', 'NGN',
  ('bbbbbbbb-0000-4000-8000-0000000000' || lpad((1 + i % 12)::text,2,'0'))::uuid from prof;
insert into payroll_pay_profiles (tenant_id, employee_id, pay_group_id, currency, pay_enc, bank_code, bank_name, account_name, account_last4, bank_enc)
 select '${tid}', ('cccccccc-0000-4000-8000-' || lpad(i::text,12,'0'))::uuid, 'aaaaaaaa-0000-4000-8000-000000000002', 'NGN', pay, '044', 'Access Bank', 'Scale', l4, bank from prof;
insert into users (id, tenant_id, email, name, password_hash, status, mfa_enabled, mfa_secret_enc, mfa_enrolled_at, password_changed_at)
 select 'dddddddd-0000-4000-8000-000000000001', '${tid}', 'owner@scale5k.test', 'Scale Owner', password_hash, 'active', true, '${mfaEnc}', now(), now() from users where tenant_id=(select id from tenants where slug='cray') and email='owner@cray.test';
insert into user_roles (tenant_id, user_id, role_id) select '${tid}', 'dddddddd-0000-4000-8000-000000000001', id from roles where tenant_id='${tid}' and key in ('tenant_owner');
analyze;`;
    fs.writeFileSync('/tmp/scale_build.sql', sql); fs.chmodSync('/tmp/scale_build.sql', 0o644);
    console.log('bulk build'); psql('', '/tmp/scale_build.sql');
    console.log('employees', psql(`select count(*) from employees where tenant_id='${tid}'`));
    execSync('sleep 1');

    const tok = await totpLogin('/auth/login', '/auth/mfa/verify', 'owner@scale5k.test', SLUG);
    const A = { token: tok, tenant: SLUG };
    // ---- payroll runs: 3 periods, first one measured in detail ----
    const periods = ['2031-01', '2031-02', '2031-03'];
    const runIds = [];
    for (const p of periods) {
      const cr = await call('POST', '/admin/payroll/runs', { ...A, body: { entity: 'aaaaaaaa-0000-4000-8000-000000000001', pay_group: 'aaaaaaaa-0000-4000-8000-000000000002', period: p } });
      if (cr.status !== 201) throw new Error('create run ' + cr.status + JSON.stringify(cr.json)); runIds.push(cr.data.id);
    }
    for (let i = 0; i < runIds.length; i++) {
      const c = await call('POST', `/admin/payroll/runs/${runIds[i]}/calculate`, { ...A, body: {} });
      rows.push({ name: `payroll calculate ${N} employees (run ${i + 1}, ${i ? 'recalc-free first calc' : 'first calc'})`, conc: 1, n: 1, p50: c.ms, p95: c.ms, p99: c.ms, max: c.ms, rps: 1000 / c.ms, err: c.status >= 400 ? 1 : 0, q: c.q, kb: c.bytes / 1024 });
      console.log(`calculate run ${i + 1}: ${c.status} ${c.ms.toFixed(0)} ms, employees=${c.data && c.data.employee_count}`);
    }
    const rc = await call('POST', `/admin/payroll/runs/${runIds[0]}/calculate`, { ...A, body: {} });
    rows.push({ name: `payroll recalculate ${N} employees (replaces lines)`, conc: 1, n: 1, p50: rc.ms, p95: rc.ms, p99: rc.ms, max: rc.ms, rps: 1000 / rc.ms, err: rc.status >= 400 ? 1 : 0, q: rc.q, kb: rc.bytes / 1024 });
    console.log('recalculate', rc.status, rc.ms.toFixed(0));
    const R = runIds[0];
    // concurrency: 1 (steady) and 20 (burst) per endpoint
    const E = [
      ['people list limit=25', () => call('GET', '/admin/people?limit=25', A)],
      ['people list limit=100', () => call('GET', '/admin/people?limit=100', A)],
      ['people search q=ade', () => call('GET', '/admin/people?limit=25&q=ade', A)],
      ['people search q=Okafor12', () => call('GET', '/admin/people?limit=25&q=Okafor12', A)],
      ['people filter department', () => call('GET', '/admin/people?limit=25&department=bbbbbbbb-0000-4000-8000-000000000003', A)],
      ['directory search q=ade', () => call('GET', '/directory?q=ade&limit=25', A)],
      ['directory search q=sc4', () => call('GET', '/directory?q=sc4&limit=25', A)],
      ['global search q=ade', () => call('GET', '/search?q=ade', A)],
      ['payroll runs list', () => call('GET', '/admin/payroll/runs?limit=25', A)],
      ['payroll run lines limit=50', () => call('GET', `/admin/payroll/runs/${R}/lines?limit=50`, A)],
      ['payroll run lines limit=100 q', () => call('GET', `/admin/payroll/runs/${R}/lines?limit=100&q=ade`, A)],
      ['payroll run detail', () => call('GET', `/admin/payroll/runs/${R}`, A)],
      ['payroll run variance', () => call('GET', `/admin/payroll/runs/${R}/variance`, A)],
      ['admin dashboard', () => call('GET', '/admin/dashboard', A)],
      ['report headcount (data)', () => call('GET', '/admin/reports/library/headcount/data', A)],
      ['report payroll-runs (data)', () => call('GET', '/admin/reports/library/payroll-runs/data', A)],
      ['report payroll-cost-by-department (data)', () => call('GET', '/admin/reports/library/payroll-cost-by-department/data', A)],
      ['report leave-balances (data)', () => call('GET', '/admin/reports/library/leave-balances/data', A)],
      ['report asset-register / attrition (data)', () => call('GET', '/admin/reports/library/attrition/data', A)],
      ['audit page limit=50', () => call('GET', '/admin/reports/audit?limit=50', A)],
    ];
    for (const [name, fn] of E) { await measure(name, fn, 30, 1); }
    for (const [name, fn] of E) { await measure(name + ' [x20 concurrent]', fn, 100, 20); }
    // report run + download (5,000-row result)
    const reps = [];
    for (let i = 0; i < 5; i++) {
      const r = await call('POST', '/admin/reports/run', { ...A, body: { report_id: 'payroll-runs', params: {}, format: 'csv' } }); reps.push(r);
    }
    console.log('report run payroll-runs', reps.map((r) => r.status + ':' + r.ms.toFixed(0)).join(' '));
    rows.push({ name: 'report run payroll-runs (csv)', conc: 1, n: reps.length, p50: pct(reps.map((r) => r.ms), 0.5), p95: pct(reps.map((r) => r.ms), 0.95), p99: pct(reps.map((r) => r.ms), 0.99), max: Math.max(...reps.map((r) => r.ms)), rps: 0, err: reps.filter((r) => r.status >= 400).length, q: reps[0].q, kb: reps[0].bytes / 1024 });
    const dl = await call('GET', `/admin/people/export`, { ...A, raw: true });
    rows.push({ name: `people export (${N} rows)`, conc: 1, n: 1, p50: dl.ms, p95: dl.ms, p99: dl.ms, max: dl.ms, rps: 0, err: dl.status >= 400 ? 1 : 0, q: dl.q, kb: dl.bytes / 1024 });
    console.log('people export', dl.status, dl.ms.toFixed(0), dl.bytes);
    const run0 = reps[0].data;
    if (run0 && run0.id) {
      const d = await call('GET', `/admin/reports/runs/${run0.id}/download?format=csv`, { ...A, raw: true });
      rows.push({ name: 'report download csv', conc: 1, n: 1, p50: d.ms, p95: d.ms, p99: d.ms, max: d.ms, rps: 0, err: d.status >= 400 ? 1 : 0, q: d.q, kb: d.bytes / 1024 });
    }
    const bank = await call('GET', `/admin/payroll/runs/${R}/files/bank`, { ...A, raw: true });
    rows.push({ name: `payroll bank file ${N} rows`, conc: 1, n: 1, p50: bank.ms, p95: bank.ms, p99: bank.ms, max: bank.ms, rps: 0, err: bank.status >= 400 ? 1 : 0, q: bank.q, kb: bank.bytes / 1024 });
    // payroll lines at scale: page through all lines (N/100 pages) to check for deep-offset degradation
    const first = await call('GET', `/admin/payroll/runs/${R}/lines?limit=100`, A);
    const lastPage = [];
    const nc = (j) => j && ((j.page && j.page.next_cursor) || (j.meta && j.meta.next_cursor));
    let cursor = nc(first.json);
    let pages = 1; const pageLat = [first.ms];
    while (cursor && pages < 200) { const pg = await call('GET', `/admin/payroll/runs/${R}/lines?limit=100&cursor=${encodeURIComponent(cursor)}`, A); pageLat.push(pg.ms); cursor = nc(pg.json); pages++; }
    rows.push({ name: `payroll lines full walk (${pages} pages of 100)`, conc: 1, n: pages, p50: pct(pageLat, 0.5), p95: pct(pageLat, 0.95), p99: pct(pageLat, 0.99), max: Math.max(...pageLat), rps: 0, err: 0, q: first.q, kb: first.bytes / 1024 });
    console.log('lines pages', pages);
    // ---- write report ----
    const md = ['# Scale test (synthetic tenant, ' + N + ' employees, 3 payroll runs of ' + N + ' lines)', '',
      `Generated ${new Date().toISOString()} against ${API}. Single API process, 2 shared cores (k6/node client on the same host), Postgres 16 local.`, '',
      '| Endpoint | conc | n | p50 ms | p95 ms | p99 ms | max ms | rps | errors | queries | KB |', '|---|---|---|---|---|---|---|---|---|---|---|',
      ...rows.map((r) => `| ${r.name} | ${r.conc} | ${r.n} | ${r.p50.toFixed(1)} | ${r.p95.toFixed(1)} | ${r.p99.toFixed(1)} | ${r.max.toFixed(1)} | ${r.rps ? r.rps.toFixed(1) : '-'} | ${r.err} | ${r.q ?? '-'} | ${r.kb.toFixed(1)} |`), ''].join('\n');
    fs.writeFileSync(OUT, md); console.log('wrote', OUT);
    fs.writeFileSync(OUT.replace(/\.md$/, '.json'), JSON.stringify(rows, null, 1));
  } finally {
    if (!KEEP) teardown(tid);
  }
})().catch((e) => { console.error(e); process.exit(1); });

function teardown(tid) {
  console.log('teardown tenant', tid);
  const sql = `
set session_replication_role = replica;
do $$ declare r record; begin
  for r in select table_name from information_schema.columns where table_schema='public' and column_name='tenant_id' and table_name in (select table_name from information_schema.tables where table_schema='public' and table_type='BASE TABLE') loop
    execute format('delete from %I where tenant_id = %L', r.table_name, '${tid}');
  end loop;
  delete from tenants where id='${tid}';
end $$;`;
  fs.writeFileSync('/tmp/scale_drop.sql', sql); fs.chmodSync('/tmp/scale_drop.sql', 0o644);
  psql('', '/tmp/scale_drop.sql');
  console.log('tenants left:', psql(`select count(*) from tenants where slug='${SLUG}'`));
}
