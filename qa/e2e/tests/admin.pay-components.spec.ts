import { test, expect } from '../support/fixtures';
import type { Api } from '../support/api';
import { Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay } from '../support/helpers';
import { uniq } from '../support/env';

/**
 * Pay components: define an earning and a deduction under Payroll, then use them on an employee's pay and watch the
 * gross pay and the deductions figure move before and after saving.
 */

async function hire(api: Api): Promise<{ id: string; first: string; last: string }> {
  const last = uniq('Comp').replace(/[^a-zA-Z]/g, '') || 'Comper';
  const first = 'Coni';
  const ents = await api.list<{ id: string }>('/admin/entities', { limit: 5 });
  const p = await api.create<{ id: string }>('/admin/people', {
    first_name: first,
    last_name: last,
    email: `${last.toLowerCase()}@cray.test`,
    job_title: 'Tester',
    start_date: isoDay(-30),
    entity_id: ents[0]!.id,
  });
  return { id: p.id, first, last };
}

const code = (prefix: string) => `${prefix}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`.toUpperCase().slice(0, 24);

test.describe('pay components and employee pay', () => {
  test('add an earning and a deduction, use both on an employee and see gross and deductions update @admin', async ({ as }) => {
    const { page, api } = await as('owner');
    // the standard set gives basic pay; running it again is harmless
    await api.post('/admin/payroll/components/standard');
    const earn = { name: `E2E bonus ${uniq('e')}`, code: code('EB') };
    const ded = { name: `E2E levy ${uniq('d')}`, code: code('DL') };

    await open(page, '/admin/payroll');
    await page.getByTestId('tab-pay-components').click();
    await expect(page.getByTestId('list-components')).toBeVisible();

    // add an earning of a fixed amount
    await page.getByTestId('btn-add-component').click();
    const add = new Dialog(page, 'component');
    await add.btn('submit').click();
    await expect(add.root.getByTestId('error-name')).toBeVisible();
    await fillForm(add.root, { name: earn.name, code: earn.code, kind: 'earning', calc: 'fixed', default_value: '50000' });
    await add.btn('submit').click();
    await expectToast(page, 'success');
    await add.expectClosed();
    await expect(page.getByTestId('list-components')).toContainText(earn.name);

    // add a deduction
    await page.getByTestId('btn-add-component').click();
    await fillForm(add.root, { name: ded.name, code: ded.code, kind: 'deduction', calc: 'fixed', default_value: '10000' });
    await add.btn('submit').click();
    await expectToast(page, 'success');
    await expect(page.getByTestId('list-components')).toContainText(ded.name);

    // a second component with the same code is refused with the reason
    await page.getByTestId('btn-add-component').click();
    await fillForm(add.root, { name: 'Again', code: earn.code });
    await add.btn('submit').click();
    await expect(add.root.getByTestId('form-error').or(add.root.getByTestId('error-code'))).toBeVisible();
    await add.btn('cancel').click();

    // use them on an employee
    const p = await hire(api);
    await open(page, `/admin/people/${p.id}`);
    await page.getByTestId('tab-pay').click();
    const panel = page.getByTestId('panel-pay');
    await panel.getByTestId('btn-set-pay').click();
    const d = new Dialog(page, 'set-pay');
    await d.expectOpen();

    await d.root.getByTestId('line-BASIC').fill('300000');
    await expect(d.root.getByTestId('lines-gross')).toContainText('300,000');
    await expect(d.root.getByTestId('lines-deductions')).toHaveCount(0);

    await d.field('add_component').selectOption({ label: `${earn.name} (earning)` });
    await expect(d.root.getByTestId(`line-${earn.code}`)).toHaveValue(/50[, ]?000/);
    await expect(d.root.getByTestId('lines-gross')).toContainText('350,000');

    await d.field('add_component').selectOption({ label: `${ded.name} (deduction)` });
    await expect(d.root.getByTestId(`line-${ded.code}`)).toHaveValue(/10[, ]?000/);
    // a deduction does not change gross pay; it shows in its own figure
    await expect(d.root.getByTestId('lines-gross')).toContainText('350,000');
    await expect(d.root.getByTestId('lines-deductions')).toContainText('10,000');

    // changing the earning moves gross
    await d.root.getByTestId(`line-${earn.code}`).fill('75000');
    await expect(d.root.getByTestId('lines-gross')).toContainText('375,000');

    await d.btn('submit').click();
    await expectToast(page, 'success', /Pay saved/);
    await d.expectClosed();
    await expect(panel.getByTestId('pay-gross')).toContainText('375,000');
    await expect(panel.getByTestId(`pay-line-${earn.code}`)).toContainText('75,000');
    await expect(panel.getByTestId(`pay-line-${ded.code}`)).toContainText('10,000');

    // the saved pay agrees with the API
    const prof = await api.get(`/admin/payroll/profiles/${p.id}`);
    expect(prof.ok()).toBeTruthy();
    expect((await prof.json()).data.gross_minor).toBe(37_500_000);

    // removing the deduction line keeps gross and drops the deductions figure
    await panel.getByTestId('btn-set-pay').click();
    await d.root.getByTestId(`btn-remove-line-${ded.code}`).click();
    await expect(d.root.getByTestId('lines-deductions')).toHaveCount(0);
    await expect(d.root.getByTestId('lines-gross')).toContainText('375,000');
    await d.btn('submit').click();
    await expect(panel.getByTestId(`pay-line-${ded.code}`)).toHaveCount(0);
  });

  test('basic pay is required before pay can be saved @admin', async ({ as }) => {
    const { page, api } = await as('owner');
    await api.post('/admin/payroll/components/standard');
    const p = await hire(api);
    await open(page, `/admin/people/${p.id}`);
    await page.getByTestId('tab-pay').click();
    await page.getByTestId('panel-pay').getByTestId('btn-set-pay').click();
    const d = new Dialog(page, 'set-pay');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-lines')).toContainText(/basic pay/i);
  });
});
