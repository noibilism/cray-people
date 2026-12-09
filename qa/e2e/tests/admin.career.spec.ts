import { test, expect } from '../support/fixtures';
import { Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay } from '../support/helpers';
import { expectNoDashes, ladderIds, shot, watchPage } from '../support/career';
import { uniq } from '../support/env';

/** Career and growth, HR admin: ladders, mapping people, coverage and the plan due date. */

test.describe('admin Career and growth', () => {
  test('Ladders tab shows the four families and grade bands with levels, and a competency can be added @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const watch = watchPage(page);
    await open(page, '/admin/career');
    await expect(page.getByRole('heading', { name: 'Career and growth' })).toBeVisible();
    await expect(page.getByTestId('panel-ladders-body')).toBeVisible();

    const families = page.getByTestId('row-family');
    for (const name of ['Payin', 'Payout', 'Banking', 'Treasury']) {
      await expect(families.filter({ hasText: name }).first()).toBeVisible();
    }

    // Choose Banking and look at the ladder: grade bands with levels inside.
    const banking = families.filter({ hasText: 'Banking' });
    await banking.getByTestId('btn-select-family').click();
    await expect(banking).toContainText('Editing ladder');
    await expect(page.getByRole('heading', { name: 'Banking ladder' })).toBeVisible();
    const assoc = page.locator('[data-testid="grade-band"][data-grade="Associate"]');
    await expect(assoc).toBeVisible();
    for (const t of ['Junior Associate', 'Associate', 'Senior Associate']) {
      await expect(assoc.getByTestId('row-level').filter({ hasText: new RegExp(`^\\s*\\d+\\s*${t}`) }).first()).toBeVisible();
    }
    await shot(page, 'admin-ladders');

    // Add a competency to the Associate grade.
    const title = uniq('Owns delivery');
    await assoc.getByTestId('btn-add-competency').click();
    const d = new Dialog(page, 'career-competency');
    await d.expectOpen();
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-title')).toBeVisible(); // title is required
    await fillForm(d.root, { title, description: 'Takes work from plan to done.', example_behaviour: 'Flags a risk before the date moves.' });
    await shot(page, 'admin-competency-dialog');
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await d.expectClosed();
    const row = assoc.getByTestId('row-competency').filter({ hasText: title });
    await expect(row).toHaveCount(1);
    await expect(row).toContainText('Flags a risk before the date moves.');

    // It is stored on the right family and grade.
    const ids = await ladderIds(api, 'Banking', 'Associate');
    const stored = await api.list<{ title: string }>('/admin/career/competencies', { family_id: ids.familyId });
    expect(stored.map((c) => c.title)).toContain(title);

    // And can be deleted again.
    await row.getByTestId('btn-delete-competency').click();
    await page.getByTestId('btn-confirm').click();
    await expectToast(page, 'success', /deleted/i);
    await expect(row).toHaveCount(0);
    await expectNoDashes(page);
    watch.assertClean();
  });

  test('People tab: map two unmapped employees to a ladder and see the grade warning @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const watch = watchPage(page);
    await open(page, '/admin/career');
    await page.getByTestId('tab-people').click();
    const panel = page.getByTestId('panel-people-body');
    await expect(panel).toBeVisible();
    await shot(page, 'admin-people');

    await panel.getByTestId('filter-unmapped').check();
    const rows = panel.getByTestId('row-career-people');
    await expect(rows.first()).toBeVisible();
    await expect(panel.getByTestId('btn-map')).toBeDisabled();

    // Pick the last two rows of the page so parallel specs that touch the first rows do not collide.
    const n = await rows.count();
    expect(n).toBeGreaterThanOrEqual(2);
    const chosen = [rows.nth(n - 1), rows.nth(n - 2)];
    const names: string[] = [];
    for (const r of chosen) {
      names.push((await r.getByTestId('link-career-person').innerText()).trim());
      await expect(r).toContainText('Not mapped');
      await r.getByTestId('select-row').check();
    }
    await expect(panel.getByTestId('selected-count')).toContainText('2 selected');
    await panel.getByTestId('btn-map').click();

    const d = new Dialog(page, 'career-map');
    await d.expectOpen();
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-family_id')).toBeVisible();
    await expect(d.root.getByTestId('error-level_id')).toBeVisible();

    const ids = await ladderIds(api, 'Payout', 'Senior Associate');
    await d.field('family_id').selectOption(ids.familyId);
    await d.field('level_id').selectOption(ids.levelId);
    // The demo people sit in Grades 1 to 8, the level is in Associate: the dialog warns before it maps.
    const warn = d.root.getByTestId('map-grade-warning');
    await expect(warn).toBeVisible();
    await expect(warn).toContainText('not in grade Associate');
    await shot(page, 'admin-map-dialog');
    await d.btn('submit').click();
    await expectToast(page, 'success', /2 of 2 mapped/);
    const results = d.root.getByTestId('row-map-result');
    await expect(results).toHaveCount(2);
    for (const nm of names) await expect(results.filter({ hasText: nm })).toHaveCount(1);
    await shot(page, 'admin-map-results');
    await d.btn('submit').click(); // "Done"
    await d.expectClosed();

    // They are now mapped to Payout: the person page shows the ladder.
    await panel.getByTestId('filter-unmapped').uncheck();
    await panel.getByTestId('search-career-people').fill(names[0]!);
    const mapped = panel.getByTestId('row-career-people').filter({ hasText: names[0]! }).first();
    await expect(mapped).toContainText('Payout');
    await expect(mapped).toContainText('Senior Associate');
    await mapped.getByTestId('link-career-person').click();
    await expect(page.getByTestId('page-admin-person-career')).toBeVisible();
    await expect(page.getByTestId('career-detail')).toContainText('Payout');
    await expect(page.getByTestId('readiness-note')).toContainText('advice only');
    await shot(page, 'admin-person-career');
    await expectNoDashes(page);
    watch.assertClean();
  });

  test('Coverage tab: set Plans due by and see the overdue KPI @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const watch = watchPage(page);
    // Setup: make sure somebody is on a ladder without a goal, so the date below makes a plan overdue.
    const ids = await ladderIds(api, 'Treasury', 'Associate');
    const unmapped = await api.list<{ employee_id: string }>('/admin/career/people', { unmapped: true, limit: 5 });
    const first = unmapped[0];
    if (first) {
      const m = await api.post('/admin/career/map', { employee_ids: [first.employee_id], family_id: ids.familyId, level_id: ids.levelId });
      expect(m.ok(), `map -> ${m.status()} ${await m.text()}`).toBeTruthy();
    }
    await open(page, '/admin/career');
    await page.getByTestId('tab-coverage').click();
    const panel = page.getByTestId('panel-coverage-body');
    await expect(panel).toBeVisible();
    await expect(panel.getByTestId('plan-due-control')).toBeVisible();

    // Clear any date from an earlier run first, then set one in the past: mapped people with no goal become overdue.
    const clear = panel.getByTestId('btn-clear-plan-due');
    if (await clear.isVisible()) {
      await clear.click();
      await expectToast(page, 'success', /cleared/i);
    }
    await expect(panel.getByTestId('btn-save-plan-due')).toBeDisabled();
    await panel.getByTestId('field-plan-due-date').fill(isoDay(-3));
    await panel.getByTestId('btn-save-plan-due').click();
    await expectToast(page, 'success', /due date saved/i);
    await expect(panel.getByTestId('plan-due-who')).toContainText(/Currently/);

    // At least the two people mapped by the People test (or any other mapped person without a goal) are overdue.
    const cov = await api.list<{ with_plan_overdue: number; mapped: number }>('/admin/career/coverage');
    const overdue = cov.reduce((s, r) => s + r.with_plan_overdue, 0);
    const mapped = cov.reduce((s, r) => s + r.mapped, 0);
    await page.reload();
    await page.getByTestId('tab-coverage').click();
    await expect(page.getByTestId('kpi-mapped')).toContainText(String(mapped));
    await expect(page.getByTestId('kpi-overdue')).toContainText(String(overdue));
    await expect(page.getByTestId('kpi-overdue')).toContainText('Plans overdue');
    await shot(page, 'admin-coverage');
    // the entity table fits its card: no clipped last column
    const grid = page.getByTestId('list-career-coverage');
    const [sw, cw] = await grid.evaluate((el) => {
      const sc = [el, ...Array.from(el.querySelectorAll('*'))].find((n) => n.clientWidth > 100 && n.scrollWidth > n.clientWidth + 1 && getComputedStyle(n).overflowX !== 'visible');
      return [sc ? sc.scrollWidth : 0, sc ? sc.clientWidth : 0];
    });
    expect(sw, `table scrolls (${sw} > ${cw})`).toBe(0);
    expect(overdue).toBeGreaterThan(0);

    // The People tab flags the same people.
    await page.getByTestId('tab-people').click();
    if (overdue > 0) await expect(page.getByTestId('chip-plan-overdue').first()).toBeVisible();

    // Leave the tenant without a deadline so later specs see the neutral state.
    await page.getByTestId('tab-coverage').click();
    await page.getByTestId('btn-clear-plan-due').click();
    await expectToast(page, 'success', /cleared/i);
    await expect(page.getByTestId('plan-due-who')).toContainText('No date set');
    await expectNoDashes(page);
    watch.assertClean();
  });
});
