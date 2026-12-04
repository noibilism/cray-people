// k6 heavy-path load test for Happy People: every hot read plus the heavy writes, one tagged series per endpoint (tag ep).
//   qa/perf/run-heavy.sh            (200 VUs, ~4 min)       PROFILE=smoke for 3 VUs / 10 s
//   THINK=1  mean think time in seconds between iterations (users read the screen); THINK=0 = closed-loop hammering
// Writes qa/reports/perf-heavy.md / .json (or OUT_MD / OUT_JSON). Gate: reads p95<150 p99<400, writes p95<300, errors<1% (429 reported apart).
import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Rate } from 'k6/metrics';

const PROFILE = __ENV.PROFILE || 'full';
const TOKENS = JSON.parse(open(__ENV.TOKENS_FILE || '../../reports/perf-tokens.json'));
const API = TOKENS.api; const T = TOKENS.tokens;
const VUS = PROFILE === 'smoke' ? 3 : Number(__ENV.VUS || 200);
const THINK = Number(__ENV.THINK === undefined ? 1 : __ENV.THINK);
const errors = new Rate('app_errors');
const throttled = new Counter('throttled_429');

// scenario -> share of concurrent users
const SHARE = {
  auth_me: 0.08, dashboard: 0.10, me_dashboard: 0.05, people: 0.12, directory: 0.12, search: 0.06, payslips: 0.08, expenses: 0.07, expenses_admin: 0.04,
  payroll_runs: 0.03, payroll_lines: 0.05, audit: 0.06, leave_calendar: 0.04, careers_list: 0.03, platform_tenants: 0.01, reports_data: 0.04, report_run_export: 0.02,
};
function stages(n) {
  if (PROFILE === 'smoke') return [{ duration: '5s', target: n }, { duration: '5s', target: n }];
  return [{ duration: '45s', target: Math.max(1, Math.round(n / 2)) }, { duration: '45s', target: n }, { duration: '150s', target: n }, { duration: '10s', target: 0 }];
}
const READ_EP = ['auth_me', 'dashboard', 'me_dashboard', 'people_list', 'people_search', 'directory', 'search', 'payslips', 'payslip_detail', 'expenses', 'expenses_admin', 'payroll_runs', 'payroll_lines', 'audit', 'leave_calendar', 'careers_list', 'platform_tenants', 'report_data'];
const WRITE_EP = ['login', 'report_run', 'report_download', 'careers_apply'];
const DUR = PROFILE === 'smoke' ? 10 : 250;

export const options = {
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
  scenarios: Object.assign(
    Object.fromEntries(Object.entries(SHARE).map(([n, s]) => [n, { executor: 'ramping-vus', exec: n, startVUs: 0, stages: stages(Math.max(1, Math.round(VUS * s))), gracefulRampDown: '10s' }])),
    { login: { executor: 'constant-arrival-rate', exec: 'login', rate: PROFILE === 'smoke' ? 1 : Number(__ENV.LOGIN_RATE || 5), timeUnit: '1s', duration: PROFILE === 'smoke' ? '10s' : '240s', preAllocatedVUs: 10, maxVUs: 40 } },
    { careers_apply: { executor: 'constant-arrival-rate', exec: 'careers_apply', rate: PROFILE === 'smoke' ? 1 : 2, timeUnit: '1s', duration: PROFILE === 'smoke' ? '10s' : '240s', preAllocatedVUs: 5, maxVUs: 20 } },
  ),
  thresholds: Object.assign({ app_errors: ['rate<0.01'] },
    ...READ_EP.map((n) => ({ [`http_req_duration{ep:${n}}`]: ['p(95)<150', 'p(99)<400'] })),
    ...WRITE_EP.map((n) => ({ [`http_req_duration{ep:${n}}`]: ['p(95)<300'] })),
    ...[...READ_EP, ...WRITE_EP].map((n) => ({ [`http_reqs{ep:${n}}`]: ['count>=0'] }))), // forces k6 to emit a per-endpoint request counter
};

const H = (tok, ep, extra) => ({ headers: Object.assign({ Authorization: `Bearer ${tok}`, 'X-Tenant': TOKENS.tenant, Accept: 'application/json' }, extra || {}), tags: { ep } });
const WORDS = ['ade', 'oka', 'bel', 'men', 'ama', 'ngo', 'chi', 'eze', 'tun', 'kwa', 'fat', 'ibr'];
const pick = (a) => a[Math.floor(Math.random() * a.length)];
const think = () => { if (THINK > 0) sleep(THINK * (0.5 + Math.random())); };
function ok(res, name, accept) {
  const good = res.status === 200 || res.status === 201 || (accept || []).includes(res.status);
  if (res.status === 429) throttled.add(1);
  errors.add(!good && res.status !== 429);
  check(res, { [`${name} ok`]: () => good || res.status === 429 });
  return res;
}
const get = (p, tok, ep) => ok(http.get(`${API}${p}`, H(tok, ep)), ep);

export function auth_me() { get('/auth/me', T.employee, 'auth_me'); think(); }
export function dashboard() { get('/admin/dashboard', T.hr, 'dashboard'); think(); }
export function me_dashboard() { get('/me/dashboard', T.employee, 'me_dashboard'); think(); }
export function people() {
  get('/admin/people?limit=25', T.hr, 'people_list'); think();
  get(`/admin/people?limit=25&q=${pick(WORDS)}`, T.hr, 'people_search'); think();
}
export function directory() { get(`/directory?q=${pick(WORDS)}&limit=25`, T.employee, 'directory'); think(); }
export function search() { get(`/search?q=${pick(WORDS)}`, T.employee, 'search'); think(); }
export function payslips() {
  const r = get('/me/payslips', T.employee, 'payslips');
  const first = r.status === 200 && r.json('data') && r.json('data')[0];
  if (first) get(`/me/payslips/${first.id}`, T.employee, 'payslip_detail');
  think();
}
export function expenses() { get('/me/expenses?limit=25', T.employee, 'expenses'); think(); }
export function expenses_admin() { get('/admin/expenses/history?limit=25', T.finance, 'expenses_admin'); think(); }
export function payroll_runs() { get('/admin/payroll/runs?limit=25', T.finance, 'payroll_runs'); think(); }
export function payroll_lines() { if (TOKENS.payroll_run) get(`/admin/payroll/runs/${TOKENS.payroll_run}/lines?limit=50`, T.finance, 'payroll_lines'); think(); }
export function audit() { get('/admin/audit?limit=50', T.hr, 'audit'); think(); }
export function leave_calendar() { get('/calendar/team', T.employee, 'leave_calendar'); think(); }
export function careers_list() { ok(http.get(`${API}/public/${TOKENS.tenant}/vacancies`, { tags: { ep: 'careers_list' }, headers: { 'X-Tenant': TOKENS.tenant } }), 'careers list'); think(); }
export function platform_tenants() { if (T.platform) ok(http.get(`${API}/platform/tenants`, { tags: { ep: 'platform_tenants' }, headers: { Authorization: `Bearer ${T.platform}`, Accept: 'application/json' } }), 'platform tenants'); think(); }
export function reports_data() {
  const k = pick(['headcount', 'payroll-runs', 'expense-history', 'leave-balances', 'attrition']);
  get(`/admin/reports/library/${k}/data`, T.owner, 'report_data'); think();
}
// run the 3-year expense history report (the biggest catalogue report), then export it
export function report_run_export() {
  const res = ok(http.post(`${API}/admin/reports/run`, JSON.stringify({ report_id: 'expense-history', params: {}, format: 'csv' }), H(T.owner, 'report_run', { 'Content-Type': 'application/json', 'Idempotency-Key': `r-${__VU}-${__ITER}-${Date.now()}` })), 'report run', [202]);
  const id = res.status < 300 && res.json('data') && res.json('data').id;
  if (id) ok(http.get(`${API}/admin/reports/runs/${id}/download?format=csv`, H(T.owner, 'report_download')), 'report download');
  sleep(Math.max(THINK, 2) * (0.5 + Math.random()));
}
export function careers_apply() {
  if (!TOKENS.vacancy) return;
  const id = `${__VU}-${__ITER}-${Date.now()}`;
  ok(http.post(`${API}/public/${TOKENS.tenant}/vacancies/${TOKENS.vacancy}/apply`, { first_name: 'Load', last_name: `Test${id}`, email: `load.${id}@example.test`, phone: '+2348000000000', cv: http.file('%PDF-1.4\n%%EOF', 'cv.pdf', 'application/pdf') }, { headers: { 'X-Tenant': TOKENS.tenant }, tags: { ep: 'careers_apply' } }), 'careers apply', [202, 204]);
}
export function login() {
  const res = http.post(`${API}/auth/login`, JSON.stringify({ email: 'tunde.bello@cray.test', password: __ENV.QA_PASSWORD, tenant: TOKENS.tenant }), { headers: { 'Content-Type': 'application/json', 'X-Tenant': TOKENS.tenant }, tags: { ep: 'login' } });
  ok(res, 'login', [401, 423]);
}

export function handleSummary(data) {
  const lines = ['# Heavy-path load test', '', `Profile **${PROFILE}**, ${VUS} virtual users, think time ${THINK}s mean, k6, ${new Date().toISOString()}`, '',
    '| Endpoint | Kind | Requests | rps | p50 ms | p95 ms | p99 ms | max ms | Budget | Result |', '|---|---|---|---|---|---|---|---|---|---|'];
  const json = { profile: PROFILE, vus: VUS, think: THINK, endpoints: {}, overall: {} }; let allPass = true;
  for (const ep of [...READ_EP, ...WRITE_EP]) {
    const d = data.metrics[`http_req_duration{ep:${ep}}`]; const c = data.metrics[`http_reqs{ep:${ep}}`];
    const write = WRITE_EP.includes(ep);
    if (!d || !c) { lines.push(`| ${ep} | ${write ? 'write' : 'read'} | 0 | - | - | - | - | - | - | NO DATA |`); continue; }
    const v = d.values; const pass = write ? v['p(95)'] < 300 : v['p(95)'] < 150 && v['p(99)'] < 400; allPass = allPass && pass;
    const rps = c.values.count / DUR;
    lines.push(`| ${ep} | ${write ? 'write' : 'read'} | ${c.values.count} | ${rps.toFixed(1)} | ${v.med.toFixed(1)} | ${v['p(95)'].toFixed(1)} | ${v['p(99)'].toFixed(1)} | ${v.max.toFixed(1)} | ${write ? 'p95<300' : 'p95<150, p99<400'} | ${pass ? 'PASS' : 'FAIL'} |`);
    json.endpoints[ep] = { kind: write ? 'write' : 'read', requests: c.values.count, rps, p50: v.med, p95: v['p(95)'], p99: v['p(99)'], max: v.max, pass };
  }
  const er = data.metrics.app_errors; const rate = er ? er.values.rate : 0; const t429 = data.metrics.throttled_429 ? data.metrics.throttled_429.values.count : 0;
  const reqs = data.metrics.http_reqs; const failed = data.metrics.http_req_failed ? data.metrics.http_req_failed.values.rate : 0;
  allPass = allPass && rate < 0.01;
  lines.push('', `Error rate (5xx / unexpected 4xx, excluding 429): **${(rate * 100).toFixed(3)}%** (${rate < 0.01 ? 'PASS' : 'FAIL'}). Total ${reqs.values.count} requests at ${reqs.values.rate.toFixed(1)} req/s. 429 throttled: ${t429}. Non-2xx share (incl. expected 401 on login, 429): ${(failed * 100).toFixed(2)}%.`, '', `**Overall: ${allPass ? 'PASS' : 'FAIL'}**`);
  json.overall = { errorRate: rate, throttled429: t429, pass: allPass, totalRequests: reqs.values.count, rps: reqs.values.rate };
  return { [__ENV.OUT_MD || '../../reports/perf-heavy.md']: lines.join('\n') + '\n', [__ENV.OUT_JSON || '../../reports/perf-heavy.json']: JSON.stringify(json, null, 2) };
}
