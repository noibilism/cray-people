#!/usr/bin/env node
// Logs in the personas needed by the load test (Node: handles TOTP) and writes reports/perf-tokens.json for k6.
// Env: API_ORIGIN, QA_TENANT, QA_PASSWORD, QA_TOTP_SECRET (or read from backend/.env(.example)).
const fs = require('fs');
const path = require('path');
const { authenticator } = require('otplib');
const root = path.resolve(__dirname, '..');
const API = (process.env.API_ORIGIN || 'http://localhost:3000') + '/api/v1';
const TENANT = process.env.QA_TENANT || 'cray';

function dotenv(f) { try { return Object.fromEntries(fs.readFileSync(f, 'utf8').split(/\r?\n/).filter((l) => /^\s*[A-Z_]+=/.test(l)).map((l) => { const i = l.indexOf('='); return [l.slice(0, i).trim(), l.slice(i + 1).trim().replace(/^["']|["']$/g, '')]; })); } catch { return {}; } }
const env = { ...dotenv(path.join(root, '..', 'backend', '.env.example')), ...dotenv(path.join(root, '..', 'backend', '.env')), ...process.env };
const pick = (...n) => n.map((k) => env[k]).find(Boolean);
const devenv = require('../lib/devenv.js');
const lazy = (f) => { try { return f(); } catch { return undefined; } };
const secret = lazy(devenv.totpSecret);
const password = lazy(devenv.password);
const personas = { employee: 'tunde.bello@cray.test', hr: 'amina.okafor@cray.test', finance: 'ngozi.amadi@cray.test', manager: 'kwame.mensah@cray.test', owner: 'owner@cray.test' };

async function post(p, body, headers = {}) {
  const r = await fetch(API + p, { method: 'POST', headers: { 'content-type': 'application/json', 'x-tenant': TENANT, ...headers }, body: JSON.stringify({ ...body, token_delivery: 'body' }) });
  const t = await r.text(); let j = {}; try { j = JSON.parse(t); } catch {}
  return { status: r.status, body: j.data ?? j };
}
(async () => {
  if (!password) throw new Error('QA: demo password not found (set QA_PASSWORD or add SEED_DEMO_PASSWORD to backend/.env.example)');
  const out = { api: API, tenant: TENANT, tokens: {} };
  for (const [k, email] of Object.entries(personas)) {
    let r = await post('/auth/login', { email, password, tenant: TENANT });
    if (r.status !== 200) throw new Error(`login ${email} -> ${r.status}`);
    if (r.body.mfa_required) {
      if (!secret) throw new Error('QA: dev TOTP secret not found (set QA_TOTP_SECRET or add to backend/.env.example)');
      let code = authenticator.generate(secret);
      r = await post('/auth/mfa/verify', { mfa_token: r.body.mfa_token, code });
      if (r.status !== 200) throw new Error(`mfa ${email} -> ${r.status}`);
    }
    out.tokens[k] = r.body.access_token || r.body.token;
  }
  // platform super admin (separate realm and endpoints)
  {
    const pe = process.env.SEED_PLATFORM_EMAIL || 'super@cray-platform.test';
    let r = await post('/platform/auth/login', { email: pe, password }, { 'x-tenant': '' });
    if (r.status === 200 && r.body.mfa_required) r = await post('/platform/auth/mfa/verify', { mfa_token: r.body.mfa_token, code: authenticator.generate(secret) });
    out.tokens.platform = r.status === 200 ? (r.body.access_token || r.body.token) : undefined;
    if (!out.tokens.platform) console.warn('platform login failed', r.status);
  }
  const runs = await fetch(API + '/admin/payroll/runs?limit=200&status=paid', { headers: { authorization: 'Bearer ' + out.tokens.finance, 'x-tenant': TENANT } }).then((r) => r.json()).catch(() => ({}));
  out.payroll_run = ((runs.data || [])[0] || {}).id || '';
  const entities = await fetch(API + '/admin/entities', { headers: { authorization: 'Bearer ' + out.tokens.hr, 'x-tenant': TENANT } }).then((r) => r.json()).catch(() => ({}));
  out.entity = (entities.data || [])[0]?.id || '';
  const vac = await fetch(API + `/public/${TENANT}/vacancies`).then((r) => r.json()).catch(() => ({}));
  out.vacancy = (vac.data || [])[0]?.id || '';
  fs.mkdirSync(path.join(root, 'reports'), { recursive: true });
  fs.writeFileSync(path.join(root, 'reports', 'perf-tokens.json'), JSON.stringify(out));
  console.log('tokens written for', Object.keys(out.tokens).join(', '));
})().catch((e) => { console.error(e.message); process.exit(1); });
