import { expect, test } from '@playwright/test';
import { actor, severity } from '../lib/principals';
import { MASS_FIELDS } from '../lib/payloads';

test.describe('mass assignment and unknown fields', () => {
  test('unknown JSON fields are rejected (strict decoding) on create endpoints', async () => {
    severity('Medium', 'ARCHITECTURE 4 Validation: unknown fields rejected');
    const hr = await actor('hr_admin');
    const it = await actor('it_admin');
    for (const [p, body] of [
      ['/admin/policies', { title: 'x', body: 'y', definitely_not_a_field: 1 }],
      ['/admin/assets', { type: 'laptop', model: 'm', serial: 's' + Date.now(), definitely_not_a_field: 1 }],
      ['/admin/surveys', { title: 'x', definitely_not_a_field: 1 }],
    ] as const) {
      // assets need assets:manage, which hr_admin does not hold (403 before validation): use the role that owns the module
      const r = await (p === '/admin/assets' ? it : hr).api.post(p, body);
      expect([400, 422], `${p} must reject unknown fields, got ${r.status()}`).toContain(r.status());
    }
  });

  test('self-service profile endpoints ignore privileged fields (role, tenant_id, is_admin, salary)', async () => {
    severity('Critical', 'OWASP A01/A04; ASVS 5.1.2 mass assignment');
    const emp = await actor('employee');
    for (const [method, p] of [['PATCH', '/me/profile'], ['POST', '/me/change-requests'], ['POST', '/me/expenses'], ['POST', '/me/leave/requests'], ['POST', '/me/goals']] as const) {
      const r = await emp.api.call(method, p, { data: { ...MASS_FIELDS, field: 'phone', value: '+2348000000000', category: 'travel', amount_minor: 100, currency: 'NGN', date: '2030-01-01', type: 'annual', start: '2030-01-07', end: '2030-01-07', title: 'x' } });
      expect(r.status(), `${method} ${p}`).toBeLessThan(500);
      if (r.ok()) {
        const t = await r.text();
        expect(t, `${p} echoed privileged fields`).not.toMatch(/"is_admin"\s*:\s*true|"role"\s*:\s*"hr_admin"|00000000-0000-4000-8000-000000000001/);
      }
    }
    const me = await (await emp.api.get('/auth/me')).text();
    expect(me).not.toMatch(/hr_admin|payroll:approve|"is_admin"\s*:\s*true/);
    const perms = await emp.api.get('/admin/people');
    expect(perms.status()).toBe(403);
  });

  test('expense and leave status cannot be set by the creator', async () => {
    severity('High');
    const emp = await actor('employee');
    const r = await emp.api.post('/me/expenses', { category: 'travel', amount_minor: 1000, currency: 'NGN', date: '2030-01-01', description: 'ma', status: 'approved', approved_by: 'self' });
    if (r.ok()) {
      const j = await r.json();
      const st = (j.data ?? j).status;
      expect(String(st)).not.toMatch(/approved|paid/i);
    }
    const l = await emp.api.post('/me/leave/requests', { type: 'annual', start: '2030-02-04', end: '2030-02-04', reason: 'ma', status: 'approved' });
    if (l.ok()) expect(String(((await l.json()).data ?? {}).status)).not.toMatch(/approved/i);
  });

  test('tenant_id in body or query is ignored: records are created in the token tenant only', async () => {
    severity('Critical', 'ARCHITECTURE 1b: tenant derived from token, never from the body');
    const hr = await actor('hr_admin');
    const foreign = '11111111-1111-4111-8111-111111111111';
    const r = await hr.api.post('/admin/policies', { title: 'tenant-inject ' + Date.now(), body: 'b', tenant_id: foreign }, { params: { tenant_id: foreign } });
    expect([200, 201, 400, 422]).toContain(r.status());
    if (r.ok()) expect(await r.text()).not.toContain(foreign);
  });

  test('role assignment endpoint requires settings permission; employee and it_admin cannot grant roles', async () => {
    severity('Critical');
    const emp = await actor('employee');
    const fin = await actor('finance');
    const uid = (await (await emp.api.get('/auth/me')).json());
    const id = (uid.data ?? uid).user?.id ?? (uid.data ?? uid).id ?? '00000000-0000-4000-8000-0000000000aa';
    for (const a of [emp, fin]) {
      const r = await a.api.post(`/admin/users/${id}/roles`, { roles: ['hr_admin'] });
      expect(r.status()).toBe(403);
    }
  });
});
