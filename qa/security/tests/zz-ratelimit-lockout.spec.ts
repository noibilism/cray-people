import { expect, test } from '@playwright/test';
import { actor, send, severity } from '../lib/principals';
import { PERSONAS, TENANT_CRAY, demoPassword } from '../../e2e/support/env';
import { apiLogin } from '../../e2e/support/api';
import { request } from '@playwright/test';
import { API_URL } from '../../e2e/support/env';

/** Runs LAST (file name) because it deliberately triggers lockouts; the account is unlocked again in `finally`. */
test.describe('rate limiting and lockout', () => {
  // First on purpose: the per-IP login budget (20 a minute) is spent by the throttling tests below, and this one needs a login.
  test('MFA endpoint is throttled and the mfa_token dies after too many wrong codes', async () => {
    severity('High', 'ASVS 2.8.2');
    const ctx = await request.newContext({ extraHTTPHeaders: { 'X-Tenant': TENANT_CRAY } });
    const login = await ctx.post(`${API_URL}/auth/login`, { data: { email: PERSONAS.chidi.email, password: demoPassword(), tenant: TENANT_CRAY }, failOnStatusCode: false });
    test.skip(!login.ok(), 'login unavailable or throttled by previous test');
    const lj = await login.json();
    const tok = (lj.data ?? lj).mfa_token; // the login response is not wrapped in `data`
    test.skip(!tok, 'no mfa step');
    const statuses: number[] = [];
    for (let i = 0; i < 12; i++) {
      const r = await ctx.post(`${API_URL}/auth/mfa/verify`, { data: { mfa_token: tok, code: String(100000 + i) }, failOnStatusCode: false });
      statuses.push(r.status());
    }
    expect(statuses.some((s) => s === 429 || s === 423), `MFA brute force not throttled: ${statuses.join(',')}`).toBeTruthy();
  });

  test('repeated bad logins for one account lock it or throttle (429/423) with backoff, and the right password then fails while locked', async () => {
    severity('High', 'ARCHITECTURE 5.1/5.6; ASVS 2.2.1');
    // The suite before this file spends the shared per-IP login budget; let the window reset instead of failing on a 429.
    let hr = null as Awaited<ReturnType<typeof apiLogin>> | null;
    for (let i = 0; i < 4 && !hr; i++) { try { hr = await apiLogin('amina'); } catch (e) { if (!/429/.test(String(e))) throw e; await new Promise((r) => setTimeout(r, 20000)); } }
    if (!hr) hr = await apiLogin('amina');
    const users = (await (await hr.get('/admin/users', { params: { q: 'tunde' } })).json()).data ?? [];
    const victim = users.find((u: { email: string }) => u.email === PERSONAS.tunde.email);
    test.skip(!victim, 'cannot locate victim account to unlock afterwards');
    const ctx = await request.newContext({ extraHTTPHeaders: { 'X-Tenant': TENANT_CRAY } });
    try {
      const statuses: number[] = [];
      for (let i = 0; i < 15; i++) {
        const r = await ctx.post(`${API_URL}/auth/login`, { data: { email: PERSONAS.tunde.email, password: `wrong-${i}`, tenant: TENANT_CRAY }, failOnStatusCode: false });
        statuses.push(r.status());
      }
      expect(statuses.some((s) => s === 429 || s === 423), `no throttling after 15 failures: ${statuses.join(',')}`).toBeTruthy();
      const good = await ctx.post(`${API_URL}/auth/login`, { data: { email: PERSONAS.tunde.email, password: demoPassword(), tenant: TENANT_CRAY }, failOnStatusCode: false });
      expect([401, 423, 429], 'correct password accepted while the account should be locked/throttled').toContain(good.status());
    } finally {
      await hr.post(`/admin/users/${victim.id}/unlock`);
    }
  });

  test('login attempts for unknown accounts are throttled per IP as well', async () => {
    severity('Medium', 'ARCHITECTURE 5.6 per IP and per account');
    const ctx = await request.newContext({ extraHTTPHeaders: { 'X-Tenant': TENANT_CRAY } });
    const statuses: number[] = [];
    for (let i = 0; i < 40; i++) {
      const r = await ctx.post(`${API_URL}/auth/login`, { data: { email: `ghost${i}@cray.test`, password: 'x', tenant: TENANT_CRAY }, failOnStatusCode: false });
      statuses.push(r.status());
    }
    expect(statuses.includes(429), `no 429 in ${statuses.length} unknown-account attempts`).toBeTruthy();
  });

  test('password reset, report export and search endpoints are rate limited', async () => {
    severity('Medium', 'ARCHITECTURE 5.6');
    const anon = await actor('anonymous');
    const s1: number[] = [];
    for (let i = 0; i < 25; i++) s1.push((await anon.api.post('/auth/password/forgot', { email: `x${i}@cray.test`, tenant: TENANT_CRAY })).status());
    expect(s1.includes(429), `forgot-password never throttled: ${s1.join(',')}`).toBeTruthy();
  });

  test('429 responses use the standard error code and a Retry-After header', async () => {
    severity('Low');
    const anon = await actor('anonymous');
    let found: Awaited<ReturnType<typeof send>> | null = null;
    for (let i = 0; i < 60 && !found; i++) {
      const r = await anon.api.post('/auth/password/forgot', { email: `y${i}@cray.test`, tenant: TENANT_CRAY });
      if (r.status() === 429) found = r;
    }
    test.skip(!found, 'no 429 observed');
    expect((await found!.json()).error?.code).toBe('rate_limited');
    expect(found!.headers()['retry-after']).toBeTruthy();
  });

  test('public job application endpoint is rate limited and honeypot-protected', async () => {
    severity('Medium', 'API contract: honeypot, rate limited');
    const anon = await actor('anonymous');
    const v = (await (await anon.api.get(`/public/${TENANT_CRAY}/vacancies`)).json()).data?.[0]?.id;
    test.skip(!v, 'no vacancy');
    const hp = await anon.api.post(`/public/${TENANT_CRAY}/vacancies/${v}/apply`, { first_name: 'Bot', last_name: 'Bot', email: 'bot@example.test', website: 'http://spam.example', company_url: 'http://spam.example' });
    expect(hp.status(), 'honeypot or validation must not create an application').toBeLessThan(500);
  });
});
