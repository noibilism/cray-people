#!/usr/bin/env node
// Trivial stand-in for the stack (API :3000, web :3001) used ONLY to prove the QA plumbing works before the real apps exist.
// Implements: /healthz, /readyz, POST /api/v1/auth/login (+mfa/verify), GET /auth/me, /me/payslips, a login page and a home page with the documented test ids.
const http = require('http');
const { authenticator } = require('otplib');
const SECRET = process.env.QA_TOTP_SECRET, PASSWORD = process.env.QA_PASSWORD;
const send = (res, code, body, type = 'application/json', extra = {}) => { res.writeHead(code, { 'content-type': type, 'x-content-type-options': 'nosniff', ...extra }); res.end(typeof body === 'string' ? body : JSON.stringify(body)); };
const body = (req) => new Promise((r) => { let b = ''; req.on('data', (c) => (b += c)); req.on('end', () => { try { r(JSON.parse(b || '{}')); } catch { r({}); } }); });
const mfaUsers = new Set(['amina.okafor@cray.test', 'ngozi.amadi@cray.test', 'chidi.eze@cray.test', 'owner@cray.test', 'admin@acme.test', 'super@cray-platform.test']);
const api = http.createServer(async (req, res) => {
  const origin = req.headers.origin; const cors = origin === 'http://localhost:3001' ? { 'access-control-allow-origin': origin, 'access-control-allow-credentials': 'true', 'access-control-allow-headers': 'content-type,x-tenant,authorization,x-csrf-token', 'access-control-allow-methods': 'GET,POST,PATCH,DELETE', vary: 'Origin' } : {};
  if (req.method === 'OPTIONS') return send(res, 204, '', 'text/plain', cors);
  const u = new URL(req.url, 'http://x');
  if (u.pathname === '/healthz' || u.pathname === '/readyz') return send(res, 200, { ok: true }, 'application/json', cors);
  const p = u.pathname.replace('/api/v1', '');
  if (p.endsWith('/auth/login') && req.method === 'POST') {
    const b = await body(req);
    if (b.password !== PASSWORD) return send(res, 401, { error: { code: 'unauthenticated', message: 'Invalid email or password', request_id: 'r1' } }, 'application/json', cors);
    if (mfaUsers.has(b.email)) return send(res, 200, { data: { mfa_required: true, mfa_token: Buffer.from(b.email).toString('base64') } }, 'application/json', cors);
    return send(res, 200, { data: { access_token: 'tok:' + b.email, user: { email: b.email } } }, 'application/json', { 'set-cookie': ['cray_at=x; HttpOnly; Path=/; SameSite=Lax'], ...cors });
  }
  if (p.endsWith('/auth/mfa/verify') && req.method === 'POST') {
    const b = await body(req); const email = Buffer.from(b.mfa_token || '', 'base64').toString();
    if (b.code !== authenticator.generate(SECRET)) return send(res, 401, { error: { code: 'unauthenticated', message: 'Invalid code', request_id: 'r2' } });
    return send(res, 200, { data: { access_token: 'tok:' + email } });
  }
  if (p === '/auth/me') return (req.headers.authorization || '').startsWith('Bearer tok:') ? send(res, 200, { data: { user: { email: 'x' } } }) : send(res, 401, { error: { code: 'unauthenticated', message: 'no', request_id: 'r3' } });
  return send(res, req.headers.authorization ? 200 : 401, { error: { code: 'unauthenticated', message: 'x', request_id: 'r4' } });
});
const page = (id, inner) => `<!doctype html><meta charset=utf-8><body data-testid="${id}">${inner}`;
const web = http.createServer((req, res) => {
  const u = new URL(req.url, 'http://x');
  if (u.pathname === '/login') return send(res, 200, page('page-login', `<form onsubmit="return false"><input data-testid=field-email><input type=password data-testid=field-password><button data-testid=btn-login onclick="go()">Sign in</button><div data-testid=form-error hidden></div></form>
<script>async function go(){const r=await fetch('http://localhost:3000/api/v1/auth/login',{method:'POST',credentials:'include',headers:{'content-type':'application/json','x-tenant':'cray'},body:JSON.stringify({email:document.querySelector('[data-testid=field-email]').value,password:document.querySelector('[data-testid=field-password]').value,tenant:'cray'})});if(r.ok){location.href='/'}else{const e=document.querySelector('[data-testid=form-error]');e.hidden=false;e.textContent='Invalid email or password'}}</script>`), 'text/html');
  if (u.pathname === '/') return send(res, 200, page('page-home', `<button data-testid=user-menu>Tunde Bello</button>`), 'text/html');
  return send(res, 404, page('page-404', 'not found'), 'text/html');
});
api.listen(3000, '127.0.0.1'); web.listen(3001, '127.0.0.1');
console.log('dummy stack up on :3000 and :3001');
