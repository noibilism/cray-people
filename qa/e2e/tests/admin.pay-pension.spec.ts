import { test, expect } from '../support/fixtures';
import type { Api } from '../support/api';
import { Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay } from '../support/helpers';
import { uniq } from '../support/env';

/** Per employee pension override on the Pay tab: own rates, minimum check, opt out, back to the country default. */

async function hireWithPay(api: Api): Promise<string> {
  const last = uniq('Pen').replace(/[^a-zA-Z]/g, '') || 'Penner';
  const ents = await api.list<{ id: string }>('/admin/entities', { limit: 5 });
  const p = await api.create<{ id: string }>('/admin/people', {
    first_name: 'Peni',
    last_name: last,
    email: `${last.toLowerCase()}@cray.test`,
    job_title: 'Tester',
    start_date: isoDay(-30),
    entity_id: ents[0]!.id,
  });
  const r = await api.call('PUT', `/admin/payroll/profiles/${p.id}`, { data: { gross_minor: 40_000_000 } });
  expect(r.ok(), await r.text()).toBeTruthy();
  return p.id;
}

test('set own pension rates, opt out and clear the override @admin', async ({ as }) => {
  const { page, api } = await as('owner');
  const id = await hireWithPay(api);
  await open(page, `/admin/people/${id}`);
  await page.getByTestId('tab-pay').click();
  const panel = page.getByTestId('panel-pay');
  await expect(panel.getByTestId('pay-pension')).toContainText('Country default');

  await panel.getByTestId('btn-edit-pension').click();
  const d = new Dialog(page, 'pension');
  await fillForm(d.root, { 'pension-mode': 'rates', employee_bp: '5' });
  await d.btn('submit').click();
  await expect(d.root.getByTestId('error-employee_bp')).toContainText(/minimum/i);
  await fillForm(d.root, { employee_bp: '10', employer_bp: '12' });
  await d.btn('submit').click();
  await expectToast(page, 'success', /Pension saved/);
  await expect(panel.getByTestId('pay-pension')).toContainText('employee 10%, employer 12%');

  await panel.getByTestId('btn-edit-pension').click();
  await fillForm(d.root, { 'pension-mode': 'opt_out' });
  await d.btn('submit').click();
  await expect(panel.getByTestId('pay-pension')).toContainText('Opted out');

  await panel.getByTestId('btn-edit-pension').click();
  await fillForm(d.root, { 'pension-mode': 'default' });
  await d.btn('submit').click();
  await expect(panel.getByTestId('pay-pension')).toContainText('Country default');
  const prof = (await (await api.get(`/admin/payroll/profiles/${id}`)).json()).data;
  expect(prof.pension).toEqual({ employee_bp: null, employer_bp: null, opt_out: false });
});

test('HR without payroll:run cannot change pension @admin @security', async ({ as }) => {
  const owner = await as('owner');
  const id = await hireWithPay(owner.api);
  const { api } = await as('amina');
  const r = await api.call('PUT', `/admin/payroll/profiles/${id}/pension`, { data: { opt_out: true } });
  expect([403, 404]).toContain(r.status());
});
