import { expect, request, test } from '@playwright/test';
import { raw, severity } from '../lib/principals';
import { API_ORIGIN, API_URL, demoPassword, PERSONAS, TENANT_CRAY, WEB_URL } from '../../e2e/support/env';

const EVIL = 'https://evil.example';

function cspHasUnsafeScript(csp: string): boolean {
  const script = csp.split(';').map((d) => d.trim()).find((d) => /^script-src/.test(d)) ?? csp.split(';').map((d) => d.trim()).find((d) => /^default-src/.test(d)) ?? '';
  if (/\*(?!\.)/.test(script.replace(/https?:\/\/\*\./g, ''))) return true;
  if (/'unsafe-eval'/.test(script)) return true;
  return /'unsafe-inline'/.test(script) && !/'nonce-|'strict-dynamic'|'sha256-/.test(script);
}

const TARGETS: Array<[string, string]> = [
  ['API /healthz', `${API_ORIGIN}/healthz`],
  ['API 401 response', `${API_URL}/auth/me`],
  ['API 404 response', `${API_URL}/nope-${Date.now()}`],
  ['WEB /login', `${WEB_URL}/login`],
  ['WEB /careers', `${WEB_URL}/careers`],
  ['WEB /admin (unauth)', `${WEB_URL}/admin`],
];

test.describe('security headers', () => {
  for (const [name, url] of TARGETS) {
    test(`${name}: required headers present`, async () => {
      severity('Medium', 'ARCHITECTURE 5.5; ASVS 14.4/14.5');
      const r = await raw('GET', url, { headers: { 'X-Forwarded-Proto': 'https' }, maxRedirects: 0 });
      const h = r.headers();
      const miss: string[] = [];
      if (!/max-age=\d{6,}/.test(h['strict-transport-security'] ?? '')) miss.push('Strict-Transport-Security (max-age >= 1y expected when X-Forwarded-Proto=https)');
      if (!h['content-security-policy']) miss.push('Content-Security-Policy');
      else if (cspHasUnsafeScript(h['content-security-policy'])) miss.push(`CSP allows unsafe script: ${h['content-security-policy']}`);
      if ((h['x-content-type-options'] ?? '').toLowerCase() !== 'nosniff') miss.push('X-Content-Type-Options: nosniff');
      if (!h['referrer-policy']) miss.push('Referrer-Policy');
      if (!h['permissions-policy']) miss.push('Permissions-Policy');
      if (!/deny/i.test(h['x-frame-options'] ?? '') && !/frame-ancestors\s+'none'/.test(h['content-security-policy'] ?? '')) miss.push('X-Frame-Options: DENY');
      if (/\d/.test(h['server'] ?? '')) miss.push(`Server header leaks version: ${h['server']}`);
      if (h['x-powered-by']) miss.push(`X-Powered-By present: ${h['x-powered-by']}`);
      expect(miss, `${url}\n${miss.join('\n')}`).toEqual([]);
    });
  }

  test('API JSON responses are not cacheable when authenticated and carry a request id', async () => {
    severity('Low');
    const r = await raw('GET', '/auth/me');
    const h = r.headers();
    expect(h['x-request-id'] ?? (await r.json()).error?.request_id).toBeTruthy();
    const cc = h['cache-control'] ?? '';
    expect(cc).toMatch(/no-store|no-cache|private/);
  });
});

test.describe('CORS', () => {
  test('hostile origin gets no CORS grant (no wildcard, no reflection) @preflight', async () => {
    severity('High', 'ARCHITECTURE 5.5 strict CORS allowlist; ASVS 14.5.3');
    for (const origin of [EVIL, 'null', `${WEB_URL}.evil.example`, 'http://localhost:3001@evil.example']) {
      for (const [m, p] of [['OPTIONS', '/auth/login'], ['GET', '/auth/me'], ['OPTIONS', '/admin/people']] as const) {
        const r = await raw(m, p, { headers: { Origin: origin, 'Access-Control-Request-Method': 'POST', 'Access-Control-Request-Headers': 'authorization,content-type,x-csrf-token' } });
        const acao = r.headers()['access-control-allow-origin'];
        expect(acao, `${m} ${p} Origin ${origin}`).not.toBe(origin);
        expect(acao).not.toBe('*');
      }
    }
  });

  test('allowlisted web origin is granted exactly (not wildcard) and credentials only with that origin', async () => {
    severity('Medium');
    const r = await raw('OPTIONS', '/auth/login', { headers: { Origin: WEB_URL, 'Access-Control-Request-Method': 'POST' } });
    const acao = r.headers()['access-control-allow-origin'];
    expect(acao, 'web origin should be allowed').toBe(WEB_URL);
    if (r.headers()['access-control-allow-credentials'] === 'true') expect(acao).not.toBe('*');
    expect(r.headers()['vary'] ?? '').toMatch(/origin/i);
  });

  test('TRACE and unexpected methods are not enabled', async () => {
    severity('Low');
    const r = await raw('TRACE', '/auth/me');
    expect([404, 405, 400, 401]).toContain(r.status());
    expect((await r.text()).toLowerCase()).not.toContain('trace /');
  });
});

test.describe('cookies and CSRF', () => {
  async function cookieLogin() {
    const ctx = await request.newContext({ extraHTTPHeaders: { 'X-Tenant': TENANT_CRAY } });
    const r = await ctx.post(`${API_URL}/auth/login`, { data: { email: PERSONAS.tunde.email, password: demoPassword(), tenant: TENANT_CRAY } });
    expect(r.ok(), await r.text()).toBeTruthy();
    return { ctx, res: r };
  }

  test('session cookies are HttpOnly, SameSite=Lax/Strict, scoped, Secure when served over https', async () => {
    severity('High', 'ARCHITECTURE 5.1; ASVS 3.4');
    const { res } = await cookieLogin();
    const set = res.headersArray().filter((h) => h.name.toLowerCase() === 'set-cookie').map((h) => h.value);
    test.skip(set.length === 0, 'API does not set cookies in this mode');
    const sessionCookies = set.filter((c) => /(cray_(at|rt)|access|refresh|session|token)/i.test(c.split('=')[0]));
    expect(sessionCookies.length).toBeGreaterThan(0);
    const bad: string[] = [];
    for (const c of sessionCookies) {
      const name = c.split('=')[0];
      if (!/;\s*HttpOnly/i.test(c)) bad.push(`${name}: missing HttpOnly`);
      if (!/;\s*SameSite=(Lax|Strict)/i.test(c)) bad.push(`${name}: SameSite must be Lax or Strict (got ${/SameSite=(\w+)/i.exec(c)?.[1] ?? 'unset'})`);
      if (/SameSite=None/i.test(c)) bad.push(`${name}: SameSite=None`);
      if (/;\s*Domain=/i.test(c) && /Domain=\.?(localhost|com)\b/i.test(c)) bad.push(`${name}: Domain too broad`);
      if (!/;\s*Path=/i.test(c)) bad.push(`${name}: Path unset`);
      if ((API_URL.startsWith('https') || process.env.QA_REQUIRE_SECURE_COOKIE === '1') && !/;\s*Secure/i.test(c)) bad.push(`${name}: missing Secure`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
  });

  test('cookie-authenticated unsafe requests without a valid CSRF token are rejected (403), Bearer calls are not affected', async () => {
    severity('High', 'ARCHITECTURE 5.1 CSRF double submit; ASVS 4.2.2');
    const { ctx } = await cookieLogin();
    const state = await ctx.storageState();
    const hasCookieAuth = state.cookies.some((c) => /(cray_at|access|session)/i.test(c.name));
    test.skip(!hasCookieAuth, 'no cookie session set');
    const csrf = state.cookies.find((c) => /csrf/i.test(c.name))?.value;
    const body = { phone: '+2348000000001' };
    const none = await ctx.patch(`${API_URL}/me/profile`, { data: body });
    expect(none.status(), 'PATCH with cookie auth and no CSRF header').toBe(403);
    const wrong = await ctx.patch(`${API_URL}/me/profile`, { data: body, headers: { 'X-CSRF-Token': 'attacker-value' } });
    expect(wrong.status(), 'wrong CSRF token').toBe(403);
    const crossOrigin = await ctx.patch(`${API_URL}/me/profile`, { data: body, headers: { Origin: EVIL, 'X-CSRF-Token': csrf ?? '' } });
    expect([403], 'cross-origin request with copied token').toContain(crossOrigin.status());
    for (const [m, p] of [['POST', '/auth/logout'], ['POST', '/me/expenses'], ['DELETE', '/me/dependants/00000000-0000-4000-8000-0000000000aa'], ['POST', '/me/goals']] as const) {
      const r = await ctx.fetch(`${API_URL}${p}`, { method: m, data: {}, failOnStatusCode: false });
      expect(r.status(), `${m} ${p} without CSRF`).toBe(403);
    }
    if (csrf) {
      const ok = await ctx.patch(`${API_URL}/me/profile`, { data: body, headers: { 'X-CSRF-Token': csrf } });
      expect(ok.status(), 'valid CSRF token must work').toBeLessThan(400);
    }
  });

  test('GET requests never change state (safe methods)', async () => {
    severity('Medium');
    const { ctx } = await cookieLogin();
    for (const p of ['/auth/logout', '/me/notifications/123/read', '/admin/payroll/runs/123/approve']) {
      const r = await ctx.get(`${API_URL}${p}`, { failOnStatusCode: false });
      expect([404, 405, 401, 403]).toContain(r.status());
    }
  });

  test('login does not allow open redirect via next/redirect parameters', async () => {
    severity('Low');
    for (const q of [`next=${EVIL}`, `redirect=//evil.example`, `returnTo=https://evil.example`]) {
      const r = await raw('GET', `${WEB_URL}/login?${q}`, { maxRedirects: 0 });
      const loc = r.headers()['location'] ?? '';
      expect(loc).not.toMatch(/evil\.example/);
    }
  });
});
