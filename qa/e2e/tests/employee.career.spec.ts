import { test, expect } from '../support/fixtures';
import { Dialog, open } from '../support/pages';
import { expectToast, fillForm } from '../support/helpers';
import { expectNoDashes, resetTunde, shot, tundeEmployeeId, watchPage, withTundeLock } from '../support/career';
import { uniq } from '../support/env';

/**
 * Career and growth, employee (Tunde). HR maps him through the admin API in setup, the demo seed maps nobody.
 * His plan is shared with manager.career, so both specs run under one lock. The quarterly check-in is final once
 * confirmed, so a rerun on the same database finds it done and checks the final state instead.
 */

test.describe('employee Career', () => {
  test('mapped employee sees family, level, ladder and next level asks @employee', async ({ as }) => {
    await withTundeLock(async () => {
      const { page, api: tunde } = await as('tunde');
      const hr = (await as('amina')).api;
      const kwame = (await as('kwame')).api;
      const watch = watchPage(page, [/^403 .*\/team\/career/]); // the shell probes /team/career to decide whether to show "My team"
      const id = await tundeEmployeeId(kwame);
      await resetTunde(hr, tunde, id);

      await open(page, '/career');
      await expect(page.getByRole('heading', { name: 'Career' }).first()).toBeVisible();
      const mapped = page.getByTestId('career-mapped');
      await expect(mapped).toBeVisible();
      await expect(page.getByTestId('career-family')).toHaveText('Banking');
      await expect(page.getByTestId('career-level')).toHaveText('Associate');
      await expect(page.getByTestId('career-grade')).not.toHaveText('Not set');

      const steps = page.getByTestId('ladder-step');
      await expect(steps.first()).toBeVisible();
      // the whole ladder across grades, lowest at the bottom
      expect(await steps.count()).toBeGreaterThan(3);
      await expect(steps.last()).toContainText('Junior Associate');
      await expect(page.locator('[data-testid="ladder-step"][data-current="true"]')).toHaveCount(1);
      await expect(page.locator('[data-testid="ladder-step"][data-current="true"]')).toContainText('Associate');
      await expect(page.locator('[data-testid="ladder-step"][data-current="true"]')).toContainText('You are here');

      const next = page.getByTestId('next-level');
      await expect(next).toBeVisible();
      await expect(page.getByText('Next level: Senior Associate')).toBeVisible();
      await shot(page, 'employee-career-top');

      // The employee never sees readiness, in any form.
      await expect(page.getByTestId('readiness')).toHaveCount(0);
      await expect(page.getByTestId('readiness-chip')).toHaveCount(0);
      await expect(page.locator('body')).not.toContainText(/readiness|ready for promotion|promotion ready/i);
      await expectNoDashes(page);
      watch.assertClean();
    });
  });

  test('start a plan, add goals with a course link, hit the goal cap, confirm the quarter @employee', async ({ as }) => {
    await withTundeLock(async () => {
      const { page, api: tunde } = await as('tunde');
      const hr = (await as('amina')).api;
      const kwame = (await as('kwame')).api;
      const watch = watchPage(page, [/^403 .*\/team\/career/]); // the shell probes /team/career to decide whether to show "My team"
      const id = await tundeEmployeeId(kwame);
      await resetTunde(hr, tunde, id);

      await open(page, '/career');
      await expect(page.getByTestId('plan-section')).toBeVisible();
      await expect(page.getByTestId('list-career-goals')).toHaveCount(0);

      // First goal, linked to a course from the library.
      await page.getByTestId('btn-add-career-goal').click();
      const d = new Dialog(page, 'career-goal');
      await d.expectOpen();
      await d.btn('submit').click();
      await expect(d.root.getByTestId('error-title')).toBeVisible();
      const first = uniq('Learn the settlement flow');
      await fillForm(d.root, { title: first, description: 'Can explain T+1 settlement to a new joiner.' });
      await d.field('course').click();
      const opt = page.getByRole('listbox').locator('[role="option"]:not([data-value=""])').first();
      await expect(opt).toBeVisible();
      const courseName = ((await opt.innerText()).split('\n')[0] ?? '').trim();
      await opt.click();
      await shot(page, 'employee-goal-dialog');
      await d.btn('submit').click();
      await expectToast(page, 'success', /Goal added/);
      await d.expectClosed();

      const rows = page.getByTestId('row-career-goal');
      await expect(rows).toHaveCount(1);
      await expect(rows.first()).toContainText(first);
      await expect(rows.first().getByTestId('goal-course')).toContainText(courseName);
      await expect(rows.first().getByTestId('goal-agreement')).toContainText('Waiting for your manager');

      // Fill to the cap of four.
      for (let i = 2; i <= 4; i++) {
        await page.getByTestId('btn-add-career-goal').click();
        await fillForm(d.root, { title: `${uniq('Goal')} number ${i}` });
        await d.btn('submit').click();
        await expectToast(page, 'success');
        await d.expectClosed();
        await expect(rows).toHaveCount(i);
      }
      await expect(page.getByTestId('goal-cap')).toContainText('up to 4 goals');
      await expect(page.getByTestId('btn-add-career-goal')).toBeDisabled();
      await shot(page, 'employee-career-cap');

      // The API refuses a fifth too.
      const fifth = await tunde.post('/me/career/plan/goals', { title: 'One too many' });
      expect(fifth.ok()).toBeFalsy();

      // Removing one frees a slot again.
      await rows.last().getByTestId('btn-remove-goal').click();
      await page.getByTestId('btn-confirm').click();
      await expect(rows).toHaveCount(3);
      await expect(page.getByTestId('btn-add-career-goal')).toBeEnabled();
      await expect(page.getByTestId('goal-cap')).toHaveCount(0);

      // Quarterly check-in.
      const panel = page.getByTestId('checkin-panel');
      await expect(panel.getByTestId('checkin-current')).toBeVisible();
      const mine = await tunde.list<{ status: string; employee: { confirmed: boolean } }>('/me/career/checkins');
      if (mine[0]?.employee.confirmed) {
        await expect(panel.getByTestId('checkin-final')).toBeVisible();
        await expect(panel.getByTestId('btn-confirm-quarter')).toHaveCount(0);
        test.info().annotations.push({ type: 'note', description: 'check-in was already confirmed by an earlier run on this database' });
      } else {
        await panel.getByTestId('field-checkin-note').fill('Reviewed all three goals.');
        await panel.getByTestId('btn-confirm-quarter').click();
        await expect(page.getByTestId('checkin-confirm-copy')).toContainText('cannot undo');
        await page.getByTestId('btn-confirm').click();
        await expectToast(page, 'success', /Quarter confirmed/);
        await expect(panel.getByTestId('btn-confirm-quarter')).toHaveCount(0);
        await expect(panel.getByTestId('checkin-final')).toBeVisible();
        await expect(panel.getByTestId('checkin-side-employee')).toContainText('Confirmed');
        await expect(panel.getByTestId('checkin-side-employee')).toContainText('Reviewed all three goals.');
        // It stays gone after a reload.
        await page.reload();
        await expect(page.getByTestId('checkin-panel').getByTestId('checkin-current')).toBeVisible();
        await expect(page.getByTestId('btn-confirm-quarter')).toHaveCount(0);
      }
      await shot(page, 'employee-career-bottom');
      await expect(page.locator('body')).not.toContainText(/readiness/i);
      await expectNoDashes(page);
      watch.assertClean();
    });
  });
});
