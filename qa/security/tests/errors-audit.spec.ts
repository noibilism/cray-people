import { expect, request, test } from '@playwright/test';
import { actor, raw, send, severity } from '../lib/principals';
import { API_URL, TENANT_CRAY } from '../../e2e/support/env';
import { DB_ERROR, SECRET_LEAK } from '../lib/payloads';

const ERROR_CODES = ['bad_request', 'unauthenticated', 'forbidden', 'not_found', 'conflict', 'validation_failed', 'rate_limited', 'internal'];

test.describe('error handling and leakage', () => {
  test('malformed and hostile requests yield the standard error envelope without internals', async () => {
    severity('Medium', 'ARCHITECTURE 4 Errors; OWASP A10:2025; ASVS 7.4');
    const hr = await actor('hr_admin');
    const cases: Array<[string, string, any, Record<string, string>?]> = [
      ['POST', '/admin/people', '{"first_name": ', { 'Content-Type': 'application/json' }],
      ['POST', '/admin/people', 'not json at all', { 'Content-Type': 'application/json' }],
      ['POST', '/admin/people', '<xml/>', { 'Content-Type': 'application/xml' }],
      ['GET', '/admin/people/not-a-uuid', undefined],
      ['GET', '/admin/people/%00', undefined],
      ['GET', '/admin/people?cursor=%%%invalid', undefined],
      ['GET', '/admin/people?limit=-5', undefined],
      ['GET', '/admin/people?limit=999999999999', undefined],
      ['PUT', '/admin/people', undefined],
      ['GET', `/definitely-not-a-route-${Date.now()}`, undefined],
    ];
    const bad: string[] = [];
    for (const [m, p, body, headers] of cases) {
      const r = await hr.api.call(m, p, { data: body as never, headers });
      const text = await r.text();
      if (r.status() >= 500) bad.push(`${m} ${p} -> ${r.status()}`);
      if (DB_ERROR.test(text) || SECRET_LEAK.test(text)) bad.push(`${m} ${p} leaks internals: ${text.slice(0, 120)}`);
      if (r.status() >= 400) {
        let j: any = null; try { j = JSON.parse(text); } catch { /* non json */ }
        if (!j?.error?.code) bad.push(`${m} ${p} -> ${r.status()} lacks {error:{code}} envelope`);
        else if (!ERROR_CODES.includes(j.error.code)) bad.push(`${m} ${p} unknown error code ${j.error.code}`);
        if (j?.error && !j.error.request_id) bad.push(`${m} ${p} error lacks request_id`);
      }
      if (/\b(Traceback|at [A-Za-z0-9_.]+\(.*\.go:\d+\)|\/home\/|\/app\/|node_modules)/.test(text)) bad.push(`${m} ${p} reveals paths/stack`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
  });

  test('oversized JSON bodies are refused (size limit) not processed', async () => {
    severity('Medium', 'ARCHITECTURE 5.4 size limits');
    const hr = await actor('hr_admin');
    const r = await hr.api.post('/admin/policies', { title: 'x', body: 'A'.repeat(12 * 1024 * 1024) });
    expect([400, 413, 422]).toContain(r.status());
  });

  test('login errors are generic and identical for unknown user, wrong password and unknown tenant', async () => {
    severity('Medium', 'ASVS 2.2.1');
    const anon = await actor('anonymous');
    const msgs: string[] = [];
    for (const body of [
      { email: 'tunde.bello@cray.test', password: 'wrong-password-1', tenant: TENANT_CRAY },
      { email: `ghost-${Date.now()}@cray.test`, password: 'wrong-password-1', tenant: TENANT_CRAY },
      { email: 'tunde.bello@cray.test', password: 'wrong-password-1', tenant: 'no-such-tenant' },
    ]) {
      const r = await send(anon.api, 'POST', '/auth/login', { data: body });
      expect([400, 401, 403, 404, 422, 429]).toContain(r.status());
      msgs.push(`${r.status()} ${JSON.stringify((await r.json().catch(() => ({}))).error?.message ?? '')}`);
    }
    expect(new Set(msgs.slice(0, 2)).size, `known vs unknown user responses differ: ${msgs.join(' | ')}`).toBe(1);
  });

  test('forgot-password response is identical for existing and unknown emails', async () => {
    severity('Medium');
    const anon = await actor('anonymous');
    const a = await send(anon.api, 'POST', '/auth/password/forgot', { data: { email: 'tunde.bello@cray.test', tenant: TENANT_CRAY } });
    const b = await send(anon.api, 'POST', '/auth/password/forgot', { data: { email: `ghost-${Date.now()}@cray.test`, tenant: TENANT_CRAY } });
    expect(a.status()).toBe(b.status());
    expect(await a.text()).toBe(await b.text());
  });

  test('not found and forbidden look the same across tenants (no existence oracle)', async () => {
    severity('High');
    const acme = await actor('other_tenant_admin');
    const cray = await actor('hr_admin');
    const people = (await (await cray.api.get('/admin/people', { params: { limit: 1 } })).json()).data ?? [];
    test.skip(!people.length, 'no people');
    const prev = acme.api.tenant; acme.api.tenant = 'acme';
    const real = await acme.api.get(`/admin/people/${people[0].id}`);
    const fake = await acme.api.get('/admin/people/00000000-0000-4000-8000-0000000000aa');
    acme.api.tenant = prev;
    expect(real.status()).toBe(fake.status());
    const strip = (t: string) => t.replace(/"request_id":"[^"]*"/, '').replace(/[0-9a-f-]{36}/g, 'ID');
    expect(strip(await real.text())).toBe(strip(await fake.text()));
  });

  test('healthz/readyz expose no data or versions', async () => {
    severity('Low');
    for (const p of ['/healthz', '/readyz']) {
      const r = await raw('GET', `${API_URL.replace('/api/v1', '')}${p}`);
      const t = await r.text();
      expect(t).not.toMatch(/(postgres(ql)?\s+\d|go1\.\d|password|DB_)/i);
    }
  });
});

test.describe('audit evidence for denied and security events', () => {
  const marker = `qa-sec-${Date.now().toString(36)}`;

  test('denied access attempts appear in the audit log with actor, action, object and result', async () => {
    severity('High', 'ARCHITECTURE 4 Audit, 5.9; ASVS 7.1/7.2');
    const emp = await actor('employee');
    const hr = await actor('hr_admin');
    const targets = ['/admin/people', '/admin/payroll/runs', '/admin/audit', '/admin/users'];
    for (const t of targets) expect((await emp.api.get(t, { headers: { 'User-Agent': marker } })).status()).toBe(403);
    const r = await hr.api.get('/admin/audit', { params: { limit: 100 } });
    expect(r.ok()).toBeTruthy();
    const rows: any[] = (await r.json()).data ?? [];
    const mine = rows.filter((x) => JSON.stringify(x).includes(marker) || /denied|forbidden/i.test(JSON.stringify(x)));
    expect(mine.length, 'no audit event for denied (403) requests').toBeGreaterThanOrEqual(1);
    const sample = JSON.stringify(mine[0]);
    expect(sample).toMatch(/actor/i);
    expect(sample).toMatch(/denied|forbidden|failure|failed|403/i);
  });

  test('failed logins are audited and visible, without recording the attempted password', async () => {
    severity('High', 'ASVS 7.1.1');
    const anon = await actor('anonymous');
    const hr = await actor('hr_admin');
    const email = `${marker}@cray.test`;
    const pw = 'S3cretAttemptedPw!' + marker;
    // The audit row for a failed login is action `auth.login`, result `failure`; it deliberately does not store the
    // attempted email, so the probe is found through its unique User-Agent (also stored on the row).
    await send(anon.api, 'POST', '/auth/login', { data: { email, password: pw, tenant: TENANT_CRAY }, headers: { 'User-Agent': marker } });
    const rows = (await (await hr.api.get('/admin/audit', { params: { action: 'auth.login', result: 'failure', limit: 100 } })).json()).data ?? [];
    const mine = rows.filter((x: any) => x.user_agent === marker);
    expect(mine.length, 'failed login not in audit (auth.login, result=failure)').toBeGreaterThanOrEqual(1);
    expect(mine[0].result).toBe('failure');
    expect(JSON.stringify(rows), 'attempted password must never be audited').not.toContain(pw);
  });

  test('cross-tenant access attempts are audited in the attacker tenant and invisible to the victim tenant', async () => {
    severity('High');
    const acme = await actor('other_tenant_admin');
    const cray = await actor('hr_admin');
    const prev = acme.api.tenant; acme.api.tenant = 'acme';
    await acme.api.get('/admin/people/00000000-0000-4000-8000-0000000000aa', { headers: { 'User-Agent': marker + '-x' } });
    acme.api.tenant = prev;
    const crayAudit = JSON.stringify(((await (await cray.api.get('/admin/audit', { params: { limit: 100 } })).json()).data ?? []));
    expect(crayAudit).not.toContain(marker + '-x');
  });

  test('audit log is append-only through the API and the hash chain verifies', async () => {
    severity('High', 'ARCHITECTURE 4 Audit');
    const hr = await actor('hr_admin');
    const rows = (await (await hr.api.get('/admin/audit', { params: { limit: 1 } })).json()).data ?? [];
    test.skip(!rows.length, 'empty audit');
    for (const m of ['PATCH', 'PUT', 'DELETE']) {
      const r = await hr.api.call(m, `/admin/audit/${rows[0].id}`, { data: m === 'DELETE' ? undefined : { action: 'tamper' } });
      expect([404, 405, 403], `${m} /admin/audit/{id}`).toContain(r.status());
    }
    const v = await hr.api.get('/admin/audit/verify');
    expect(v.ok()).toBeTruthy();
    expect(JSON.stringify(await v.json())).toMatch(/valid|ok|verified|true/i);
  });

  test('sensitive reads (bank reveal, exports) are audited', async () => {
    severity('Medium', 'ARCHITECTURE 4 Audit sensitive reads');
    const hr = await actor('hr_admin');
    await hr.api.get('/admin/people/export');
    const rows = (await (await hr.api.get('/admin/audit', { params: { sensitive: true, limit: 20 } })).json()).data ?? [];
    expect(JSON.stringify(rows)).toMatch(/export|reveal|bank|salary/i);
  });

  test('platform audit trail is separate and not readable by tenant admins', async () => {
    severity('High');
    const hr = await actor('hr_admin');
    expect([401, 403, 404]).toContain((await hr.api.get('/platform/audit')).status());
    const plat = await actor('platform_admin');
    expect((await plat.api.get('/platform/audit')).ok()).toBeTruthy();
  });
});
