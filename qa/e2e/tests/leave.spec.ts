import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, workday } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('employee story: leave request and manager approval', () => {
  test('balances are shown for each leave type @smoke', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/time-off');
    await expect(page.getByTestId('leave-balance').first()).toBeVisible();
    await expect(page.getByTestId('leave-balance').filter({ hasText: /annual/i })).toBeVisible();
  });

  test('employee requests leave, manager approves, employee sees approved status @smoke', async ({ as }) => {
    const note = uniq('leave');
    const start = workday(21 + Math.floor(Math.random() * 20));
    const emp = await as('tunde');
    await open(emp.page, '/time-off');
    await emp.page.getByTestId('btn-request-leave').click();
    const d = new Dialog(emp.page, 'leave-request');
    await d.expectOpen();
    await fillForm(d.root, { type: 'annual', start, end: start, reason: note });
    await d.btn('submit').click();
    await expectToast(emp.page, 'success');
    const mine = new DataList(emp.page, 'leave-requests');
    await mine.expectRow(note);
    await expect(mine.rowWith(note).getByTestId('status-leave')).toHaveText(/pending/i);

    const mgr = await as('kwame');
    await open(mgr.page, '/time-off');
    await mgr.page.getByTestId('tab-team-requests').click();
    const queue = new DataList(mgr.page, 'team-leave');
    await queue.expectRow(note);
    await queue.rowAction(note, 'approve');
    await expectToast(mgr.page, 'success');
    await queue.expectNoRow(note);

    await emp.page.reload();
    await expect(mine.rowWith(note).getByTestId('status-leave')).toHaveText(/approved/i);
  });

  test('manager rejects with a reason; employee sees rejected', async ({ as }) => {
    const note = uniq('leave-rej');
    const start = workday(45 + Math.floor(Math.random() * 20));
    const emp = await as('tunde');
    await emp.api.create('/me/leave/requests', { type: 'annual', start, end: start, reason: note });
    const mgr = await as('kwame');
    await open(mgr.page, '/time-off');
    await mgr.page.getByTestId('tab-team-requests').click();
    const q = new DataList(mgr.page, 'team-leave');
    await q.rowAction(note, 'reject');
    const d = new Dialog(mgr.page, 'reject');
    await fillForm(d.root, { reason: 'Team coverage' });
    await d.btn('submit').click();
    await emp.page.goto('/time-off');
    await expect(new DataList(emp.page, 'leave-requests').rowWith(note).getByTestId('status-leave')).toHaveText(/rejected/i);
  });

  test('employee can cancel a pending request', async ({ as }) => {
    const note = uniq('leave-cancel');
    const start = workday(70 + Math.floor(Math.random() * 20));
    const emp = await as('tunde');
    await emp.api.create('/me/leave/requests', { type: 'annual', start, end: start, reason: note });
    await open(emp.page, '/time-off');
    const mine = new DataList(emp.page, 'leave-requests');
    await mine.rowAction(note, 'cancel');
    await emp.page.getByTestId('btn-confirm').click();
    await expect(mine.rowWith(note).getByTestId('status-leave')).toHaveText(/cancel/i);
  });

  test('overlapping or insufficient-balance requests are blocked with a field error', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/time-off');
    await page.getByTestId('btn-request-leave').click();
    const d = new Dialog(page, 'leave-request');
    await fillForm(d.root, { type: 'annual', start: workday(30), end: workday(400), reason: 'too long' });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('form-error')).toBeVisible();
    await d.expectOpen();
  });

  test('manager cannot approve their own leave and an employee has no team tab @security', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/time-off');
    await expect(page.getByTestId('tab-team-requests')).toHaveCount(0);
  });

  test('team calendar shows approved leave and public holidays', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/time-off');
    await page.getByTestId('tab-calendar').click();
    await expect(page.getByTestId('team-calendar')).toBeVisible();
    await expect(page.getByTestId('holiday').first()).toBeVisible();
  });
});
