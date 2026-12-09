import { test, expect } from '../support/fixtures';
import { Dialog, open } from '../support/pages';
import { expectToast, fillForm } from '../support/helpers';
import { expectNoDashes, resetTunde, shot, tundeEmployeeId, watchPage, withTundeLock } from '../support/career';
import { uniq } from '../support/env';

/** Career and growth, manager (Kwame) looking at his report Tunde. Shares Tunde's plan with employee.career, so it runs under the same lock. */

test.describe('manager Career', () => {
  test('team list shows the report with plan, check-in and readiness chips @manager', async ({ as }) => {
    await withTundeLock(async () => {
      const { page, api: kwame } = await as('kwame');
      const hr = (await as('amina')).api;
      const tunde = (await as('tunde')).api;
      const watch = watchPage(page);
      await resetTunde(hr, tunde, await tundeEmployeeId(kwame));

      await open(page, '/team/career');
      const list = page.getByTestId('list-team-career');
      await expect(list).toBeVisible();
      const row = page.getByTestId('row-team-career').filter({ hasText: 'Tunde Bello' });
      await expect(row).toHaveCount(1);
      await expect(row).toContainText('Associate');
      await expect(row.getByTestId('team-plan-status')).toContainText('Plan:');
      await expect(row.getByTestId('team-checkin')).toContainText('Check-in:');
      await expect(row.getByTestId('team-goals')).toContainText('goals done');
      await expect(row.getByTestId('readiness-chip')).toBeVisible();
      await expect(page.getByText('Readiness is advice only')).toBeVisible();
      await shot(page, 'manager-team-career');

      // The same list is the second tab on the Career page.
      await open(page, '/career');
      await page.getByTestId('tab-team').click();
      await expect(page.getByTestId('row-team-career').filter({ hasText: 'Tunde Bello' })).toBeVisible();
      await expectNoDashes(page);
      watch.assertClean();
    });
  });

  test('propose a goal, agree to an employee goal, comment and confirm the check-in @manager', async ({ as }) => {
    await withTundeLock(async () => {
      const { page, api: kwame } = await as('kwame');
      const hr = (await as('amina')).api;
      const tunde = (await as('tunde')).api;
      const watch = watchPage(page);
      await resetTunde(hr, tunde, await tundeEmployeeId(kwame));

      // The employee proposes a goal through the API, the manager has to agree to it.
      const theirs = uniq('Shadow a settlement run');
      const made = await tunde.post('/me/career/plan/goals', { title: theirs });
      expect(made.ok(), `add goal -> ${made.status()} ${await made.text()}`).toBeTruthy();

      await open(page, '/team/career');
      await page.getByTestId('row-team-career').filter({ hasText: 'Tunde Bello' }).getByTestId('btn-open-person').click();
      const detail = page.getByTestId('career-detail');
      await expect(detail).toBeVisible();
      await expect(detail).toContainText('Banking');
      await expect(page.getByTestId('readiness-chip')).toBeVisible();
      await expect(page.getByTestId('readiness-note')).toContainText('advice only');
      await shot(page, 'manager-person-career');

      // Propose a goal.
      await page.getByTestId('btn-add-career-goal').click();
      const d = new Dialog(page, 'career-goal');
      await d.expectOpen();
      await expect(d.root.getByTestId('field-perf-goal')).toHaveCount(0); // not for a proposal
      const mine = uniq('Present the quarter review');
      await fillForm(d.root, { title: mine, description: 'Walk the team through the numbers.' });
      await d.btn('submit').click();
      await expectToast(page, 'success', /Goal proposed/);
      await d.expectClosed();
      const proposed = page.getByTestId('row-career-goal').filter({ hasText: mine });
      await expect(proposed).toHaveCount(1);
      await expect(proposed.getByTestId('goal-agreement')).toContainText('Proposed by you');
      await expect(proposed.getByTestId('btn-agree')).toHaveCount(0);

      // Agree to the employee's goal.
      const row = page.getByTestId('row-career-goal').filter({ hasText: theirs });
      await expect(row.getByTestId('goal-agreement')).toContainText('Waiting for you');
      await row.getByTestId('btn-agree').click();
      await expectToast(page, 'success', /Goal agreed/);
      await expect(row.getByTestId('goal-agreement')).toContainText('Agreed by you');
      await expect(row.getByTestId('btn-agree')).toHaveCount(0);

      // Comment on it.
      await row.getByTestId('btn-comments').click();
      await row.getByTestId('field-comment').fill('Good goal, book it with the ops team.');
      await row.getByTestId('btn-post-comment').click();
      await expect(row.getByTestId('comment')).toContainText('Good goal, book it with the ops team.');
      await expect(row.getByTestId('btn-edit-goal')).toHaveCount(0); // managers do not edit the employee's goal

      // Confirm the quarter (or see it is final from an earlier run).
      const panel = page.getByTestId('checkin-panel');
      await expect(panel.getByTestId('checkin-current')).toBeVisible();
      const cur = await kwame.list<{ manager: { confirmed: boolean } }>(`/team/career/${await tundeEmployeeId(kwame)}/checkins`);
      if (cur[0]?.manager.confirmed) {
        await expect(panel.getByTestId('checkin-final')).toBeVisible();
        test.info().annotations.push({ type: 'note', description: 'check-in was already confirmed by an earlier run on this database' });
      } else {
        await panel.getByTestId('btn-confirm-quarter').click();
        await expect(page.getByTestId('checkin-confirm-copy')).toContainText('changes no pay or title');
        await page.getByTestId('btn-confirm').click();
        await expectToast(page, 'success', /Quarter confirmed/);
        await expect(panel.getByTestId('btn-confirm-quarter')).toHaveCount(0);
        await expect(panel.getByTestId('checkin-side-manager')).toContainText('Confirmed');
      }
      await shot(page, 'manager-person-career-bottom');

      // Back to the list: the report's goal count moved.
      await page.getByTestId('btn-back').click();
      await expect(page.getByTestId('row-team-career').filter({ hasText: 'Tunde Bello' }).getByTestId('team-goals')).toContainText('goals done');
      await expectNoDashes(page);
      watch.assertClean();
    });
  });
});
