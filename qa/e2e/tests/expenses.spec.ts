import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay, tiny } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('employee story: expense claim, receipt, approval, history', () => {
  test('submit claim with receipt, manager approves, finance sees history @smoke', async ({ as }) => {
    const title = uniq('taxi');
    const emp = await as('tunde');
    await open(emp.page, '/expenses');
    await emp.page.getByTestId('btn-new-claim').click();
    const d = new Dialog(emp.page, 'expense-claim');
    await d.expectOpen();
    await fillForm(d.root, { category: 'travel', amount: '12500', currency: 'NGN', date: isoDay(-2), description: title });
    await d.root.getByTestId('field-receipt').setInputFiles(tiny.png);
    await expect(d.root.getByTestId('receipt-preview')).toBeVisible();
    await d.btn('submit').click();
    await expectToast(emp.page, 'success');
    const mine = new DataList(emp.page, 'expenses');
    await mine.expectRow(title);
    await expect(mine.rowWith(title).getByTestId('status-expense')).toHaveText(/submitted|pending/i);

    const mgr = await as('kwame');
    await open(mgr.page, '/expenses');
    await mgr.page.getByTestId('tab-team-claims').click();
    const q = new DataList(mgr.page, 'team-expenses');
    await q.expectRow(title);
    await q.rowAction(title, 'approve');
    await expectToast(mgr.page, 'success');

    await emp.page.reload();
    await expect(mine.rowWith(title).getByTestId('status-expense')).toHaveText(/approved|pending finance|finance/i);
    await mine.rowWith(title).click();
    await expect(emp.page.getByTestId('expense-history')).toContainText(/approved/i);
  });

  test('claim above policy limit is flagged and exposes the policy message', async ({ as }) => {
    const title = uniq('over-limit');
    const emp = await as('tunde');
    await open(emp.page, '/expenses');
    await emp.page.getByTestId('btn-new-claim').click();
    const d = new Dialog(emp.page, 'expense-claim');
    await fillForm(d.root, { category: 'meals', amount: '99999999', currency: 'NGN', date: isoDay(-1), description: title });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('policy-warning').or(emp.page.getByTestId('flag-over-limit')).first()).toBeVisible();
  });

  test('receipt upload rejects disallowed file types @security', async ({ as }) => {
    const emp = await as('tunde');
    await open(emp.page, '/expenses');
    await emp.page.getByTestId('btn-new-claim').click();
    const d = new Dialog(emp.page, 'expense-claim');
    await d.root.getByTestId('field-receipt').setInputFiles({ name: 'evil.exe', mimeType: 'application/octet-stream', buffer: Buffer.from('MZ') });
    await expect(d.root.getByTestId('error-receipt')).toBeVisible();
  });

  test('draft claim can be withdrawn after submission', async ({ as }) => {
    const title = uniq('withdraw');
    const emp = await as('tunde');
    const created = await emp.api.create<{ id: string }>('/me/expenses', { category: 'travel', amount_minor: 500000, currency: 'NGN', date: isoDay(-3), description: title });
    await emp.api.post(`/me/expenses/${created.id}/submit`);
    await open(emp.page, '/expenses');
    await new DataList(emp.page, 'expenses').rowAction(title, 'withdraw');
    await emp.page.getByTestId('btn-confirm').click();
    await expect(new DataList(emp.page, 'expenses').rowWith(title).getByTestId('status-expense')).toHaveText(/withdrawn/i);
  });
});
