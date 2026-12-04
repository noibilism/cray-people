import { expect, request, test } from '@playwright/test';
import { actor, idem, severity } from '../lib/principals';
import { API_URL, demoPassword, PERSONAS, TENANT_CRAY, WEB_URL } from '../../e2e/support/env';

/**
 * Second security pass (SEC2-xxx): hire-to-login, invite and accept-invite hardening, login revocation when employment
 * ends, dashboard cache scoping, server side prefetch (no cross user leakage, nonce CSP intact) and proxy trust.
 */

const PW = 'Pass2-Strong-9xQ!longer';
const uniq = () => `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
const day = (offset: number) => new Date(Date.now() + offset * 864e5).toISOString().slice(0, 10);

async function hireEmployee(emailLocal: string, startOffsetDays = -45): Promise<{ id: string; email: string }> {
  const hr = (await actor('hr_admin')).api;
  const ents = await hr.list<{ id: string }>('/admin/entities');
  const email = `${emailLocal}@cray.test`;
  const r = await hr.post('/admin/people', {
    first_name: 'Pass', last_name: 'Two', email, entity_id: ents[0]!.id, job_title: 'Analyst', department: 'Operations', start_date: day(startOffsetDays),
  });
  expect(r.status(), await r.text()).toBe(201);
  return { id: (await r.json()).data.id as string, email };
}

async function inviteToken(id: string): Promise<{ token: string; link: string }> {
  const hr = (await actor('hr_admin')).api;
  const r = await hr.post(`/admin/people/${id}/invite`, {});
  expect(r.status(), await r.text()).toBe(200);
  const link = (await r.json()).data.invite_link as string;
  expect(link, 'dev stack uses the log mailer, so the link is returned').toBeTruthy();
  return { link, token: new URL(link).searchParams.get('token')! };
}

async function login(email: string, password = PW) {
  const ctx = await request.newContext();
  const r = await ctx.post(`${API_URL}/auth/login`, { data: { email, password, tenant: TENANT_CRAY, token_delivery: 'body' }, failOnStatusCode: false });
  return { r, ctx };
}

test.describe('SEC2-001 ending employment ends the login', () => {
  test('terminating with a last day of today kills the live session, refresh and sign-in', async () => {
    severity('High', 'SEC2-001; OWASP A07:2025, A01:2025');
    const { id, email } = await hireEmployee(`p2term${uniq()}`);
    const { token } = await inviteToken(id);
    const ctx = await request.newContext();
    const acc = await resetPost(ctx, { data: { token, password: PW }, headers: { 'X-Tenant': TENANT_CRAY }, failOnStatusCode: false });
    expect(acc.status(), await acc.text()).toBe(200);
    const { r } = await login(email);
    expect(r.status(), await r.text()).toBe(200);
    const sess = (await r.json()) as { access_token: string; refresh_token: string };
    const me = await ctx.get(`${API_URL}/auth/me`, { headers: { Authorization: `Bearer ${sess.access_token}`, 'X-Tenant': TENANT_CRAY } });
    expect(me.status()).toBe(200);

    const hr = (await actor('hr_admin')).api;
    const t = await hr.post(`/admin/people/${id}/terminate`, { last_day: day(0), reason: 'resignation' });
    expect(t.status(), await t.text()).toBe(200);

    const me2 = await ctx.get(`${API_URL}/auth/me`, { headers: { Authorization: `Bearer ${sess.access_token}`, 'X-Tenant': TENANT_CRAY } });
    expect(me2.status(), 'the access token of a person who left must stop working at once').toBe(401);
    const rf = await ctx.post(`${API_URL}/auth/refresh`, { data: { refresh_token: sess.refresh_token, token_delivery: 'body' }, headers: { 'X-Tenant': TENANT_CRAY }, failOnStatusCode: false });
    expect(rf.status()).toBe(401);
    expect((await login(email)).r.status()).toBe(401);
  });
});


/** POST /auth/password/reset has a budget of 20 per hour per IP (core/auth.go); this spec uses about a dozen, so run it on a fresh API process. */
async function resetPost(ctx: import('@playwright/test').APIRequestContext, opts: Parameters<import('@playwright/test').APIRequestContext['post']>[1]) {
  return ctx.post(`${API_URL}/auth/password/reset`, opts);
}

test.describe('invite and accept-invite hardening', () => {
  test('every failure of the accept call looks the same (no oracle for ids, secrets or used links)', async () => {
    severity('Medium', 'SEC2-003; OWASP A07:2025 enumeration');
    const { id } = await hireEmployee(`p2oracle${uniq()}`, 5);
    const { token } = await inviteToken(id);
    const [v, tid, uid, secret] = token.split('.');
    const ctx = await request.newContext();
    const post = async (tok: string) => {
      const r = await resetPost(ctx, { data: { token: tok, password: PW }, headers: { 'X-Tenant': TENANT_CRAY }, failOnStatusCode: false });
      const b = await r.json().catch(() => ({}));
      return { status: r.status(), message: b?.error?.message, code: b?.error?.code };
    };
    const unknownId = await post([v, tid, '00000000-0000-4000-8000-000000000001', secret].join('.'));
    const wrongSecret = await post([v, tid, uid, 'A'.repeat(secret!.length)].join('.'));
    const unknownTenant = await post([v, '00000000-0000-4000-8000-000000000002', uid, secret].join('.'));
    const garbage = await post('not-a-token');
    for (const x of [unknownId, wrongSecret, unknownTenant, garbage]) expect(x.status).toBe(400);
    expect(new Set([unknownId, wrongSecret, unknownTenant, garbage].map((x) => x.message)).size, 'identical message for every failure').toBe(1);

    const ok = await post(token);
    expect(ok.status).toBe(200);
    const again = await post(token);
    expect(again).toEqual(wrongSecret); // a used link is indistinguishable from a wrong one
  });

  test('the invite token is long and random, and the previous link dies on rotation', async () => {
    severity('Medium', 'SEC2-003');
    const { id } = await hireEmployee(`p2rot${uniq()}`, 5);
    const a = await inviteToken(id);
    const b = await inviteToken(id);
    expect(a.token.split('.')[3]!.length).toBeGreaterThanOrEqual(40); // 32 random bytes, base64url
    expect(a.token).not.toEqual(b.token);
    const ctx = await request.newContext();
    const old = await resetPost(ctx, { data: { token: a.token, password: PW }, headers: { 'X-Tenant': TENANT_CRAY }, failOnStatusCode: false });
    expect(old.status()).toBe(400);
    const cur = await resetPost(ctx, { data: { token: b.token, password: PW }, headers: { 'X-Tenant': TENANT_CRAY }, failOnStatusCode: false });
    expect(cur.status()).toBe(200);
  });

  test('a weak password does not burn the single-use link', async () => {
    severity('Low', 'SEC2-003');
    const { id } = await hireEmployee(`p2weak${uniq()}`, 5);
    const { token } = await inviteToken(id);
    const ctx = await request.newContext();
    const weak = await resetPost(ctx, { data: { token, password: 'short' }, headers: { 'X-Tenant': TENANT_CRAY }, failOnStatusCode: false });
    expect(weak.status()).toBe(422);
    const ok = await resetPost(ctx, { data: { token, password: PW }, headers: { 'X-Tenant': TENANT_CRAY }, failOnStatusCode: false });
    expect(ok.status()).toBe(200);
  });

  test('inviting needs people:write, an Idempotency-Key, and never crosses tenants', async () => {
    severity('High', 'SEC2-003; OWASP A01:2025');
    const { id } = await hireEmployee(`p2authz${uniq()}`, 5);
    const noKey = await (await actor('hr_admin')).api.post(`/admin/people/${id}/invite`, {}, { headers: { 'Idempotency-Key': '' } });
    expect(noKey.status()).toBe(400);
    for (const who of ['employee', 'manager', 'finance', 'it_admin'] as const) {
      const r = await (await actor(who)).api.post(`/admin/people/${id}/invite`, {});
      expect(r.status(), who).toBe(403);
    }
    const acmeAdmin = (await actor('other_tenant_admin')).api;
    const prevTenant = acmeAdmin.tenant; acmeAdmin.tenant = 'acme';
    const other = await acmeAdmin.post(`/admin/people/${id}/invite`, {}, { headers: { 'Idempotency-Key': `pass2-x-${Date.now()}` } });
    acmeAdmin.tenant = prevTenant;
    expect([403, 404]).toContain(other.status());
    const anon = await (await actor('anonymous')).api.post(`/admin/people/${id}/invite`, {});
    expect(anon.status()).toBe(401);
  });

  test('HR cannot attach an admin login of higher privilege to a new employee record, nor invite it', async () => {
    severity('Medium', 'SEC2-004; OWASP A01:2025');
    // ngozi (finance) holds payroll:approve and payroll:pay, which HR does not
    const hr = (await actor('hr_admin')).api;
    const ents = await hr.list<{ id: string }>('/admin/entities');
    const r = await hr.post('/admin/people', { first_name: 'Dup', last_name: 'Finance', email: PERSONAS.ngozi.email, entity_id: ents[0]!.id, job_title: 'Analyst', department: 'Operations', start_date: day(5) });
    // the people module may reject the duplicate work email outright; either way no link may exist
    if (r.status() === 201) {
      const id = (await r.json()).data.id as string;
      const inv = await hr.post(`/admin/people/${id}/invite`, {});
      expect(inv.status(), await inv.text()).toBe(409);
      const d = await (await hr.get(`/admin/people/${id}`)).json();
      expect(d.data.login.status).toBe('none');
    } else {
      expect([409, 422]).toContain(r.status());
    }
  });
});

test.describe('dashboard cache is audience scoped', () => {
  test('payroll blocks never reach roles without payroll:read, across repeated (cached) requests', async () => {
    severity('High', 'SEC2-005; OWASP A01:2025 cross-user cache leakage');
    const get = async (who: 'hr_admin' | 'finance' | 'tenant_owner' | 'it_admin') => {
      const r = await (await actor(who)).api.get('/admin/dashboard');
      expect(r.status(), who).toBe(200);
      return (await r.json()).data as Record<string, unknown>;
    };
    for (let i = 0; i < 3; i++) {
      // interleave so a cache keyed too coarsely would hand finance's block to HR or the reverse
      const fin = await get('finance');
      const hr = await get('hr_admin');
      const it = await get('it_admin');
      const own = await get('tenant_owner');
      expect(fin.payroll_by_entity, 'finance sees payroll').toBeTruthy();
      expect(own.payroll_by_entity, 'owner sees payroll').toBeTruthy();
      expect(hr.payroll_by_entity, 'hr_admin has no payroll:read').toBeFalsy();
      expect(hr.payroll_run).toBeFalsy();
      expect(it.payroll_by_entity).toBeFalsy();
      expect(it.headcount, 'it_admin has no people:read').toBeFalsy();
      expect(hr.headcount, 'hr_admin has people:read').toBeTruthy();
    }
  });

  test('another tenant admin gets their own organisation, employees and anonymous callers get nothing', async () => {
    severity('Critical', 'SEC2-005; cross tenant');
    const cray = await (await (await actor('tenant_owner')).api.get('/admin/dashboard')).json();
    const acmeApi = (await actor('other_tenant_admin')).api;
    const prevT = acmeApi.tenant; acmeApi.tenant = 'acme';
    const acme = await (await acmeApi.get('/admin/dashboard')).json();
    acmeApi.tenant = prevT;
    const crayIds = new Set((cray.data.entities as { id: string }[]).map((e) => e.id));
    for (const e of acme.data.entities as { id: string }[]) expect(crayIds.has(e.id), 'entity of the other tenant').toBeFalsy();
    expect((await (await actor('employee')).api.get('/admin/dashboard')).status()).toBe(403);
    expect((await (await actor('anonymous')).api.get('/admin/dashboard')).status()).toBe(401);
  });

  test('a different entity filter or date range is a different cache entry', async () => {
    severity('Medium', 'SEC2-005');
    const api = (await actor('hr_admin')).api;
    const ents = (await (await api.get('/admin/dashboard')).json()).data.entities as { id: string }[];
    if (ents.length < 2) test.skip(true, 'needs two entities');
    const a = (await (await api.get(`/admin/dashboard?entity=${ents[0]!.id}`)).json()).data.headcount;
    const b = (await (await api.get(`/admin/dashboard?entity=${ents[1]!.id}`)).json()).data.headcount;
    expect(JSON.stringify(a)).not.toEqual(JSON.stringify(b));
  });
});

test.describe('server side prefetch and the web tier', () => {
  async function webLogin(email: string, pw: string) {
    const ctx = await request.newContext({ baseURL: WEB_URL });
    const r = await ctx.post('/api/v1/auth/login', { data: { email, password: pw, tenant: TENANT_CRAY }, failOnStatusCode: false });
    expect(r.status(), await r.text()).toBe(200);
    return ctx;
  }

  test('pages prefetched with one user session never carry another user data (interleaved requests)', async () => {
    severity('High', 'SEC2-006; cache poisoning across users');
    const a = await webLogin(PERSONAS.tunde.email, demoPassword());
    const b = await webLogin(PERSONAS.kwame.email, demoPassword());
    const paths = ['/', '/payslips', '/time-off'];
    for (let round = 0; round < 3; round++) {
      const jobs: Promise<void>[] = [];
      for (const p of paths) {
        for (const [ctx, mine, theirs] of [[a, PERSONAS.tunde.email, PERSONAS.kwame.email], [b, PERSONAS.kwame.email, PERSONAS.tunde.email]] as const) {
          jobs.push((async () => {
            const r = await ctx.get(p, { maxRedirects: 0, failOnStatusCode: false });
            expect([200, 307, 308], `${p} -> ${r.status()}`).toContain(r.status());
            if (r.status() !== 200) return;
            const html = await r.text();
            expect(html.toLowerCase(), `${p} for ${mine} must not mention ${theirs}`).not.toContain(theirs.toLowerCase());
            const cc = (r.headers()['cache-control'] ?? '').toLowerCase();
            expect(cc, `${p} cache-control`).toMatch(/no-store|private|no-cache/);
            expect(cc).not.toMatch(/\bpublic\b|s-maxage/);
          })());
        }
      }
      await Promise.all(jobs);
    }
  });

  test('every HTML response carries a fresh nonce CSP without unsafe-inline scripts, including prefetched pages', async () => {
    severity('Medium', 'SEC2-006; ASVS 14.4');
    const a = await webLogin(PERSONAS.tunde.email, demoPassword());
    const seen = new Set<string>();
    for (const p of ['/', '/payslips', '/login']) {
      const r = await a.get(p, { maxRedirects: 0, failOnStatusCode: false });
      const csp = r.headers()['content-security-policy'] ?? '';
      if (!csp) { expect([307, 308]).toContain(r.status()); continue; }
      const script = csp.split(';').map((s) => s.trim()).find((s) => s.startsWith('script-src')) ?? '';
      const m = /'nonce-([^']+)'/.exec(script);
      expect(m, `${p} script-src nonce`).toBeTruthy();
      expect(script).not.toContain("'unsafe-inline'");
      expect(script).not.toContain("'unsafe-eval'");
      expect(seen.has(m![1]!), 'nonce reused across responses').toBeFalsy();
      seen.add(m![1]!);
      if (r.status() === 200) {
        const html = await r.text();
        // every inline script tag must carry the same nonce as the header
        const inline = [...html.matchAll(/<script(?![^>]*\bsrc=)([^>]*)>/g)].map((x) => x[1]!);
        for (const attrs of inline) expect(attrs, `inline script without nonce on ${p}`).toContain(`nonce="${m![1]}"`);
      }
    }
  });

  test('a request that skips the middleware with a prefetch header still cannot read protected data', async () => {
    severity('Low', 'SEC2-006; middleware matcher excludes next-router-prefetch');
    const anon = await request.newContext({ baseURL: WEB_URL });
    for (const p of ['/admin', '/payslips', '/admin/people']) {
      const r = await anon.get(p, { headers: { 'next-router-prefetch': '1', rsc: '1', 'x-nonce': 'attacker' }, maxRedirects: 0, failOnStatusCode: false });
      const body = await r.text();
      expect(body.toLowerCase()).not.toMatch(/@cray\.test|@acme\.test/);
      expect(r.headers()['set-cookie'] ?? '').not.toMatch(/cray_at=[^;]+/);
    }
  });

  test('the post-login return path cannot point to another host (whitespace the URL parser strips)', async () => {
    severity('Medium', 'SEC2-008; CWE-601 open redirect');
    const anon = await request.newContext({ baseURL: WEB_URL });
    for (const evil of ['/%09/evil.example', '/%0a/evil.example', '/%0d/evil.example', '/%5cevil.example', '//evil.example', '/%00/evil.example']) {
      const r = await anon.get(`/session/refresh?next=${evil}`, { maxRedirects: 0, failOnStatusCode: false });
      expect([302, 307, 308]).toContain(r.status());
      const loc = new URL(r.headers()['location']!, WEB_URL);
      expect(loc.origin, `${evil} -> ${loc.href}`).toBe(new URL(WEB_URL).origin);
      const carried = loc.searchParams.get('next') ?? '/';
      // Whatever is carried must itself resolve to this origin (the refresh route re-validates it on use).
      expect(new URL(carried, WEB_URL).origin, `${evil} carried as ${carried}`).toBe(new URL(WEB_URL).origin);
      expect(carried.startsWith('//'), evil).toBeFalsy();
      const login = await anon.get(`/login?next=${evil}`, { maxRedirects: 0, failOnStatusCode: false });
      expect(login.status()).toBe(200);
    }
  });

  test('a browser supplied X-Forwarded-For is never what the API records', async () => {
    severity('Medium', 'SEC-006 / SEC2-007; trusted proxy handling');
    const victim = `p2xff${uniq()}@cray.test`;
    const spoof = '203.0.113.77';
    const viaWeb = await request.newContext({ baseURL: WEB_URL });
    await viaWeb.post('/api/v1/auth/login', { data: { email: victim, password: 'wrong-Password-1!', tenant: TENANT_CRAY }, headers: { 'X-Forwarded-For': spoof, 'X-Real-IP': spoof }, failOnStatusCode: false });
    const direct = await request.newContext();
    await direct.post(`${API_URL}/auth/login`, { data: { email: victim, password: 'wrong-Password-1!', tenant: TENANT_CRAY }, headers: { 'X-Forwarded-For': spoof, 'X-Real-IP': spoof }, failOnStatusCode: false });
    const owner = (await actor('tenant_owner')).api;
    const r = await owner.get('/admin/audit', { params: { action: 'auth.login', result: 'failure', limit: 50 } });
    expect(r.status()).toBe(200);
    const rows = ((await r.json()).data as { ip: string; actor_label: string }[]).filter((x) => x.actor_label === victim || true).slice(0, 20);
    for (const row of rows) expect(row.ip, 'recorded client address').not.toEqual(spoof);
  });
});

test.describe('idempotency and secrets', () => {
  test('a replayed reply is byte identical, flagged, and a different body with the same key is refused', async () => {
    severity('Medium', 'SEC2-002');
    const { id } = await hireEmployee(`p2idem${uniq()}`, 5);
    const hr = (await actor('hr_admin')).api;
    const h = idem();
    const first = await hr.post(`/admin/people/${id}/invite`, {}, { headers: h });
    const second = await hr.post(`/admin/people/${id}/invite`, {}, { headers: h });
    expect(first.status()).toBe(200);
    expect(second.headers()['idempotent-replayed']).toBe('true');
    expect(await second.text()).toEqual(await first.text());
    const other = await hr.post(`/admin/people/${id}/invite`, { x: 1 }, { headers: h });
    expect(other.status()).toBe(422);
  });
});
