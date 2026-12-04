import { expect, test } from '@playwright/test';
import { actor, idem, Principal, severity } from '../lib/principals';

const ID = '00000000-0000-4000-8000-0000000000aa';

/** SEC-003: Idempotency-Key is enforced where money moves, secrets rotate or accounts are provisioned. */
test.describe('idempotency keys', () => {
  const REQUIRED: [Principal, string][] = [
    ['finance', `/admin/payroll/runs/${ID}/pay`],
    ['finance', `/admin/payroll/runs/${ID}/approve`],
    ['finance', `/admin/payroll/runs/${ID}/reject`],
    ['tenant_owner', `/admin/payroll/runs/${ID}/reverse`],
    ['finance', '/admin/expenses/batch-pay'],
    ['it_admin', '/admin/integrations/apps/slack/webhook'],
    ['it_admin', '/admin/integrations/apps/slack/connect'],
    ['hr_admin', '/admin/offboarding'],
    ['hr_admin', `/admin/offboarding/${ID}/revoke-access`],
    ['hr_admin', `/admin/people/${ID}/invite`], // SEC2-003: rotates a login credential
    ['finance', `/admin/payroll/runs/${ID}/files/payslips/link`], // SEC2-003: mints a signed download link
  ];

  test('money moving, secret rotating and provisioning routes answer 400 without an Idempotency-Key', async () => {
    severity('Medium', 'SEC-003; OWASP A06:2025 insecure design (double submit)');
    const bad: string[] = [];
    for (const [who, p] of REQUIRED) {
      const r = await (await actor(who)).api.post(p, {}, { headers: { 'Idempotency-Key': '' } }); // '' = send none (the QA client adds a key otherwise)
      if (r.status() !== 400 || !/Idempotency-Key/.test(await r.text())) bad.push(`${who} POST ${p} -> ${r.status()}`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
  });

  test('a malformed key is rejected on every route that honours the header', async () => {
    severity('Medium', 'SEC-003');
    const cases: [Principal, string][] = [...REQUIRED, ['it_admin', '/admin/integrations/apps/slack/test'], ['hr_admin', '/admin/lifecycle/templates'], ['employee', '/me/goals']];
    const bad: string[] = [];
    for (const [who, p] of cases) {
      const r = await (await actor(who)).api.post(p, {}, { headers: { 'Idempotency-Key': 'bad key!' } });
      if (r.status() !== 400) bad.push(`${who} POST ${p} -> ${r.status()}`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
  });

  test('the same key and body replays the stored response, a different body is refused', async () => {
    severity('Medium', 'SEC-003');
    const emp = await actor('employee');
    const h = idem();
    const body = { title: `qa goal ${Date.now()}`, kind: 'objective' };
    const a = await emp.api.post('/me/goals', body, { headers: h });
    test.skip(a.status() >= 400, `goal create unavailable (${a.status()})`);
    const b = await emp.api.post('/me/goals', body, { headers: h });
    expect(b.status()).toBe(a.status());
    expect(b.headers()['idempotent-replayed']).toBe('true');
    const c = await emp.api.post('/me/goals', { ...body, title: body.title + ' changed' }, { headers: h });
    expect(c.status()).toBe(422);
  });
});
