// k6 load test for Happy People. Thresholds per ARCHITECTURE section 6.
//   reads:  p95 < 150 ms, p99 < 400 ms     writes: p95 < 300 ms   at 200 concurrent users (1 vCPU target)
// Run: qa/perf/run-perf.sh   (or: k6 run -e PROFILE=full qa/perf/k6/load.js)
import http from 'k6/http';
import { check, group } from 'k6';
import { Counter, Rate } from 'k6/metrics';

const PROFILE = __ENV.PROFILE || 'full'; // full (200 VUs) | smoke (3 VUs, 10 s)
const TOKENS = JSON.parse(open(__ENV.TOKENS_FILE || '../../reports/perf-tokens.json'));
const API = TOKENS.api;
const T = TOKENS.tokens;
const VUS = PROFILE === 'smoke' ? 3 : Number(__ENV.VUS || 200);

// Share of concurrent users per scenario (sums to 1). `login` is a write and is arrival-rate driven.
const SHARE = { dashboard: 0.14, people_list_search: 0.2, directory_search: 0.2, payslips: 0.1, expense_list: 0.1, report_run: 0.06, audit_log: 0.1, careers_apply: 0.1 };
const READ = ['dashboard', 'people_list_search', 'directory_search', 'payslips', 'expense_list', 'audit_log'];
const WRITE = ['login', 'report_run', 'careers_apply']; // report run and apply are POSTs

const errors = new Rate('app_errors'); // 5xx or unexpected 4xx
const throttled = new Counter('throttled_429');

function stages(target) {
  if (PROFILE === 'smoke') return [{ duration: '5s', target }, { duration: '5s', target }];
  return [{ duration: '60s', target: Math.max(1, Math.round(target / 2)) }, { duration: '60s', target }, { duration: '120s', target }, { duration: '15s', target: 0 }];
}

export const options = {
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
  scenarios: Object.assign(
    Object.fromEntries(Object.entries(SHARE).map(([name, s]) => [name, { executor: 'ramping-vus', exec: name, startVUs: 0, stages: stages(Math.max(1, Math.round(VUS * s))), gracefulRampDown: '10s' }])),
    { login: { executor: 'constant-arrival-rate', exec: 'login', rate: PROFILE === 'smoke' ? 1 : 5, timeUnit: '1s', duration: PROFILE === 'smoke' ? '10s' : '195s', preAllocatedVUs: 10, maxVUs: 40 } },
  ),
  thresholds: Object.assign(
    { app_errors: ['rate<0.01'] },
    ...READ.map((n) => ({ [`http_req_duration{scenario:${n}}`]: ['p(95)<150', 'p(99)<400'] })),
    ...WRITE.map((n) => ({ [`http_req_duration{scenario:${n}}`]: ['p(95)<300'] })),
  ),
};

const H = (tok, extra) => ({ headers: Object.assign({ Authorization: `Bearer ${tok}`, 'X-Tenant': TOKENS.tenant, Accept: 'application/json' }, extra || {}) });
const WORDS = ['ade', 'oka', 'bel', 'men', 'ama', 'ngo', 'chi', 'eze', 'tun', 'kwa', 'fat', 'ibr'];
const pick = (a) => a[Math.floor(Math.random() * a.length)];

function ok(res, name, accept) {
  const good = res.status === 200 || res.status === 201 || (accept || []).includes(res.status);
  if (res.status === 429) throttled.add(1);
  errors.add(!good && res.status !== 429);
  check(res, { [`${name} ok`]: () => good || res.status === 429 });
}

export function dashboard() { ok(http.get(`${API}/admin/dashboard`, H(T.hr, { tags: {} })), 'dashboard'); }
export function people_list_search() {
  group('people', () => {
    ok(http.get(`${API}/admin/people?limit=25`, H(T.hr)), 'people list');
    ok(http.get(`${API}/admin/people?limit=25&q=${pick(WORDS)}`, H(T.hr)), 'people search');
  });
}
export function directory_search() { ok(http.get(`${API}/directory?q=${pick(WORDS)}&limit=25`, H(T.employee)), 'directory'); }
export function payslips() {
  const r = http.get(`${API}/me/payslips`, H(T.employee));
  ok(r, 'payslips');
  const first = r.status === 200 && r.json('data') && r.json('data')[0];
  if (first) ok(http.get(`${API}/me/payslips/${first.id}`, H(T.employee)), 'payslip detail');
}
export function expense_list() { ok(http.get(`${API}/me/expenses?limit=25`, H(T.employee)), 'expenses'); }
export function report_run() {
  const lib = http.get(`${API}/admin/reports/library`, H(T.hr));
  const id = lib.status === 200 && lib.json('data') && lib.json('data')[0] && lib.json('data')[0].id;
  if (!id) { errors.add(lib.status >= 500); return; }
  ok(http.post(`${API}/admin/reports/run`, JSON.stringify({ report_id: id }), H(T.hr, { 'Content-Type': 'application/json' })), 'report run', [202]);
}
export function audit_log() { ok(http.get(`${API}/admin/audit?limit=50`, H(T.hr)), 'audit page'); }
export function careers_apply() {
  if (!TOKENS.vacancy) { ok(http.get(`${API}/public/${TOKENS.tenant}/vacancies`), 'careers list'); return; }
  const id = `${__VU}-${__ITER}-${Date.now()}`;
  const res = http.post(`${API}/public/${TOKENS.tenant}/vacancies/${TOKENS.vacancy}/apply`, {
    first_name: 'Load', last_name: `Test${id}`, email: `load.${id}@example.test`, phone: '+2348000000000',
    cv: http.file('%PDF-1.4\n%%EOF', 'cv.pdf', 'application/pdf'),
  }, { headers: { 'X-Tenant': TOKENS.tenant } });
  ok(res, 'careers apply', [202, 204]);
}
export function login() {
  const res = http.post(`${API}/auth/login`, JSON.stringify({ email: 'tunde.bello@cray.test', password: __ENV.QA_PASSWORD, tenant: TOKENS.tenant }), { headers: { 'Content-Type': 'application/json', 'X-Tenant': TOKENS.tenant } });
  ok(res, 'login', [401, 423]);
}

// ---------- report ----------
const ROWS = [...READ, ...WRITE];
function m(data, key) { return data.metrics[key]; }
export function handleSummary(data) {
  const lines = ['# Performance report', '', `Profile: **${PROFILE}**, target concurrency ${VUS} virtual users, tool k6, ${new Date().toISOString()}`, '',
    'Thresholds (ARCHITECTURE section 6): reads p95 < 150 ms and p99 < 400 ms; writes p95 < 300 ms; error rate < 1%.', '',
    '| Scenario | Kind | Requests | p50 ms | p95 ms | p99 ms | max ms | Threshold | Result |', '|---|---|---|---|---|---|---|---|---|'];
  const json = { profile: PROFILE, vus: VUS, scenarios: {}, overall: {} };
  let allPass = true;
  for (const n of ROWS) {
    const d = m(data, `http_req_duration{scenario:${n}}`);
    if (!d) { lines.push(`| ${n} | - | 0 | - | - | - | - | - | NO DATA |`); allPass = false; continue; }
    const v = d.values; const write = WRITE.includes(n);
    const pass = write ? v['p(95)'] < 300 : v['p(95)'] < 150 && v['p(99)'] < 400;
    allPass = allPass && pass;
    const cnt = (data.metrics['http_reqs{scenario:' + n + '}'] || { values: { count: 0 } }).values.count;
    lines.push(`| ${n} | ${write ? 'write' : 'read'} | ${cnt} | ${v.med.toFixed(1)} | ${v['p(95)'].toFixed(1)} | ${v['p(99)'].toFixed(1)} | ${v.max.toFixed(1)} | ${write ? 'p95<300' : 'p95<150, p99<400'} | ${pass ? 'PASS' : 'FAIL'} |`);
    json.scenarios[n] = { kind: write ? 'write' : 'read', requests: cnt, p50: v.med, p95: v['p(95)'], p99: v['p(99)'], max: v.max, pass };
  }
  const er = m(data, 'app_errors'); const rate = er ? er.values.rate : 0;
  const thr = m(data, 'throttled_429'); const t429 = thr ? thr.values.count : 0;
  const reqs = m(data, 'http_reqs');
  const errPass = rate < 0.01; allPass = allPass && errPass;
  lines.push('', `Error rate: **${(rate * 100).toFixed(2)}%** (${errPass ? 'PASS' : 'FAIL'}). Total requests: ${reqs ? reqs.values.count : 0} at ${reqs ? reqs.values.rate.toFixed(1) : 0} req/s. Throttled (429, excluded from latency failures but a sign limits are too low for the test): ${t429}.`,
    '', `**Overall: ${allPass ? 'PASS' : 'FAIL'}**`, '',
    'Note: login uses argon2id and is held to the write threshold. Run against the seeded dataset (268 employees, 3 years of payroll and expenses, ~50k audit rows) on a 1 vCPU instance for gate-quality numbers; a larger machine will flatter the results.');
  json.overall = { errorRate: rate, throttled429: t429, pass: allPass };
  return { [__ENV.OUT_MD || '../../reports/perf.md']: lines.join('\n') + '\n', [__ENV.OUT_JSON || '../../reports/perf.json']: JSON.stringify(json, null, 2) };
}
