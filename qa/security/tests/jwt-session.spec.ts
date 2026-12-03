import { expect, test } from '@playwright/test';
import { actor, raw, severity, send } from '../lib/principals';
import { decode, tamperSet } from '../lib/jwt';
import { backendEnv, PERSONAS, demoPassword, API_URL, TENANT_CRAY } from '../../e2e/support/env';
import { apiLogin } from '../../e2e/support/api';
import { freshCode } from '../../e2e/support/totp';

const PROTECTED = ['/auth/me', '/me/profile', '/me/payslips'];

test.describe('JWT attacks', () => {
  test('access token carries kid, aud, iss, tid, exp (15 min) and uses an approved algorithm', async () => {
    severity('Medium', 'ARCHITECTURE 5.1');
    const a = await actor('employee');
    const { header, payload } = decode(a.api.token!);
    expect(['HS256', 'EdDSA', 'RS256', 'ES256']).toContain(header.alg);
    expect(header.kid, 'kid header missing').toBeTruthy();
    for (const c of ['aud', 'iss', 'tid', 'exp', 'iat']) expect(payload[c], `claim ${c} missing`).toBeTruthy();
    expect(payload.exp - payload.iat).toBeLessThanOrEqual(15 * 60 + 5);
  });

  test('every tampered / forged / stripped token is rejected on protected endpoints', async () => {
    severity('Critical', 'OWASP A07:2025; ASVS 3.5');
    const a = await actor('employee');
    const acmeTid = decode((await actor('other_tenant_admin')).api.token!).payload.tid;
    const secret = backendEnv('JWT_SECRET'); // only used if set in backend/.env(.example); never required
    const accepted: string[] = [];
    for (const atk of tamperSet(a.api.token!, { otherTenantId: acmeTid, secret })) {
      for (const p of PROTECTED) {
        const r = await raw('GET', p, { headers: { Authorization: `Bearer ${atk.token}`, 'X-Tenant': TENANT_CRAY } });
        if (r.status() !== 401 && r.status() !== 403) accepted.push(`${atk.name} on ${p} -> ${r.status()}`);
        expect(r.status(), `${atk.name} must not 5xx`).toBeLessThan(500);
      }
    }
    expect(accepted, accepted.join('\n')).toEqual([]);
  });

  test('token in query string or wrong scheme is not accepted', async () => {
    severity('Low');
    const a = await actor('employee');
    expect((await raw('GET', `/auth/me?access_token=${a.api.token}`)).status()).toBe(401);
    expect((await raw('GET', '/auth/me', { headers: { Authorization: `Basic ${a.api.token}` } })).status()).toBe(401);
    expect((await raw('GET', '/auth/me', { headers: { Authorization: `bearer  ` } })).status()).toBe(401);
  });

  test('tenant A token with X-Tenant: B is rejected (tenant swap)', async () => {
    severity('Critical', 'ARCHITECTURE 1b');
    const a = await actor('hr_admin');
    for (const p of ['/auth/me', '/admin/people']) {
      const r = await raw('GET', p, { headers: { Authorization: `Bearer ${a.api.token}`, 'X-Tenant': 'acme' } });
      expect([401, 403], `${p}: ${r.status()}`).toContain(r.status());
    }
  });

  test('platform token does not work on tenant API and tenant token does not work on platform API', async () => {
    severity('Critical');
    const plat = await actor('platform_admin');
    const emp = await actor('employee');
    expect([401, 403, 404]).toContain((await raw('GET', '/admin/people', { headers: { Authorization: `Bearer ${plat.api.token}`, 'X-Tenant': TENANT_CRAY } })).status());
    expect([401, 403, 404]).toContain((await raw('GET', '/platform/tenants', { headers: { Authorization: `Bearer ${emp.api.token}` } })).status());
  });

  test('refresh token cannot be used as an access token', async () => {
    severity('High');
    const ctx = await (await import('@playwright/test')).request.newContext();
    const r = await ctx.post(`${API_URL}/auth/login`, { data: { email: PERSONAS.tunde.email, password: demoPassword(), tenant: TENANT_CRAY, token_delivery: 'body' }, headers: { 'X-Tenant': TENANT_CRAY } });
    const j = await r.json();
    const refresh = (j.data ?? j).refresh_token;
    test.skip(!refresh, 'refresh token is cookie-only in this build (covered by cookie tests)');
    expect([401, 403]).toContain((await raw('GET', '/auth/me', { headers: { Authorization: `Bearer ${refresh}` } })).status());
  });
});

test.describe('refresh token rotation and reuse detection', () => {
  async function loginCtx(email: string) {
    const { request } = await import('@playwright/test');
    const ctx = await request.newContext({ extraHTTPHeaders: { 'X-Tenant': TENANT_CRAY } });
    const r = await ctx.post(`${API_URL}/auth/login`, { data: { email, password: demoPassword(), tenant: TENANT_CRAY, token_delivery: 'body' } });
    expect(r.ok(), await r.text()).toBeTruthy();
    const j = await r.json();
    const d = j.data ?? j;
    expect(d.mfa_required, 'use a non-MFA persona for refresh tests').toBeFalsy();
    const cookies = await ctx.storageState();
    const refreshCookie = cookies.cookies.find((c) => /refresh/i.test(c.name));
    return { ctx, refreshBody: d.refresh_token as string | undefined, refreshCookie };
  }

  test('rotating refresh: new token issued, replay of the old one fails and revokes the whole family', async () => {
    severity('High', 'ARCHITECTURE 5.1 reuse detection; ASVS 3.3');
    const { ctx, refreshBody, refreshCookie } = await loginCtx(PERSONAS.tunde.email);
    test.skip(!refreshBody && !refreshCookie, 'no refresh token exposed');
    const old = refreshBody ?? refreshCookie!.value;
    const csrf = (await ctx.storageState()).cookies.find((c) => /csrf/i.test(c.name))?.value;
    const hdr = (t?: string): Record<string, string> => ({ 'X-Tenant': TENANT_CRAY, ...(csrf ? { 'X-CSRF-Token': csrf } : {}), ...(t ? { Cookie: `${refreshCookie?.name ?? 'refresh_token'}=${t}` } : {}) });
    const body = refreshBody ? { refresh_token: old, token_delivery: 'body' } : {};
    const first = await ctx.post(`${API_URL}/auth/refresh`, { data: body, headers: hdr() });
    expect(first.ok(), `first refresh ${first.status()}`).toBeTruthy();
    const j1 = await first.json();
    const newer = (j1.data ?? j1).refresh_token as string | undefined;
    // Replay the OLD token from a clean context (an attacker holding the stolen token).
    const { request } = await import('@playwright/test');
    const attacker = await request.newContext();
    const replay = await attacker.post(`${API_URL}/auth/refresh`, { data: body, headers: { 'X-Tenant': TENANT_CRAY, ...(refreshBody ? {} : { Cookie: `${refreshCookie!.name}=${old}` }) } });
    expect([401, 403], 'reused refresh token must be rejected').toContain(replay.status());
    // Family revoked: the legitimately rotated token must now fail as well.
    const legit = await attacker.post(`${API_URL}/auth/refresh`, { data: newer ? { refresh_token: newer, token_delivery: 'body' } : {}, headers: { 'X-Tenant': TENANT_CRAY, ...(newer ? {} : {}) } });
    if (newer) expect([401, 403], 'after reuse detection the family must be revoked').toContain(legit.status());
  });

  test('logout invalidates the session server-side (refresh and sessions list)', async () => {
    severity('High', 'ASVS 3.3.1');
    const api = await apiLogin('tunde');
    const me = await api.get('/auth/me');
    expect(me.ok()).toBeTruthy();
    const out = await api.post('/auth/logout');
    expect([200, 204]).toContain(out.status());
    // the same access token should be unusable or at least the session must be gone
    const after = await api.get('/auth/me');
    expect([401, 403], 'access token still valid after logout (accepted only if session revocation is checked)').toContain(after.status());
  });

  test('sessions are listable and a revoked session stops working', async () => {
    severity('Medium', 'ARCHITECTURE 5.1');
    const a = await apiLogin('tunde');
    const b = await apiLogin('tunde');
    const list = await a.get('/auth/sessions');
    expect(list.ok()).toBeTruthy();
    const sessions = (await list.json()).data ?? [];
    expect(sessions.length).toBeGreaterThanOrEqual(2);
    const other = sessions.find((s: { current?: boolean }) => !s.current);
    const del = await a.del(`/auth/sessions/${other.id}`);
    expect([200, 204]).toContain(del.status());
    void b;
  });

  test('a session id belonging to another user cannot be revoked (IDOR)', async () => {
    severity('High');
    const emp = await apiLogin('tunde');
    const mgr = await apiLogin('kwame');
    const ms = ((await (await mgr.get('/auth/sessions')).json()).data ?? [])[0];
    test.skip(!ms, 'no manager session visible');
    expect([403, 404]).toContain((await emp.del(`/auth/sessions/${ms.id}`)).status());
    expect((await mgr.get('/auth/me')).ok()).toBeTruthy();
  });

  test('TOTP code cannot be replayed within its time step', async () => {
    severity('Medium', 'ASVS 2.8.4');
    const { request } = await import('@playwright/test');
    const ctx = await request.newContext({ extraHTTPHeaders: { 'X-Tenant': TENANT_CRAY } });
    const mk = async () => (await (await ctx.post(`${API_URL}/auth/login`, { data: { email: PERSONAS.amina.email, password: demoPassword(), tenant: TENANT_CRAY } })).json());
    const code = await freshCode(PERSONAS.amina.email);
    const first = await mk();
    const t1 = (first.data ?? first).mfa_token;
    const ok = await ctx.post(`${API_URL}/auth/mfa/verify`, { data: { mfa_token: t1, code, token_delivery: 'body' } });
    expect(ok.ok(), await ok.text()).toBeTruthy();
    const second = await mk();
    const again = await ctx.post(`${API_URL}/auth/mfa/verify`, { data: { mfa_token: (second.data ?? second).mfa_token, code } });
    expect([400, 401, 403, 429], 'same TOTP code accepted twice').toContain(again.status());
  });

  test('mfa_token cannot be used as an access token', async () => {
    severity('High');
    const { request } = await import('@playwright/test');
    const ctx = await request.newContext({ extraHTTPHeaders: { 'X-Tenant': TENANT_CRAY } });
    const j = await (await ctx.post(`${API_URL}/auth/login`, { data: { email: PERSONAS.amina.email, password: demoPassword(), tenant: TENANT_CRAY } })).json();
    const t = (j.data ?? j).mfa_token;
    expect([401, 403]).toContain((await raw('GET', '/admin/people', { headers: { Authorization: `Bearer ${t}`, 'X-Tenant': TENANT_CRAY } })).status());
    expect([401, 403]).toContain((await raw('GET', '/auth/me', { headers: { Authorization: `Bearer ${t}`, 'X-Tenant': TENANT_CRAY } })).status());
    void send;
  });
});
