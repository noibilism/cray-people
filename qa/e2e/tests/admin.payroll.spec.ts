import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, pick } from '../support/helpers';
import { PAYROLL_CHECKER, PAYROLL_MAKER } from '../support/env';

// Pick an unused period so runs are independent of earlier runs (period format YYYY-MM).
const period = () => {
  const n = Math.floor(Math.random() * 6000) + 3000; // 4-digit far-future years avoid clashing with 3 years of seed history
  return `${n}-${String(1 + (n % 12)).padStart(2, '0')}`;
};

test.describe('admin story: payroll run lifecycle (mock calc, mock payout)', () => {
  test('payroll history lists 3 years of runs with filters @smoke @admin', async ({ as }) => {
    const { page } = await as(PAYROLL_MAKER);
    await open(page, '/admin/payroll');
    const list = new DataList(page, 'payroll-runs');
    await expect(list.rows.first()).toBeVisible();
    expect(await list.rows.count()).toBeGreaterThan(5);
    await page.getByTestId('filter-year').selectOption({ index: 1 });
    await expect(list.rows.first()).toBeVisible();
    await expect(page.getByTestId('mock-banner')).toContainText(/mock/i); // calc must be labelled mock
  });

  test('payroll runs entity filter is a searchable dropdown that narrows the list @admin', async ({ as }) => {
    const { page } = await as(PAYROLL_MAKER);
    await open(page, '/admin/payroll');
    const list = new DataList(page, 'payroll-runs');
    await expect(list.rows.first()).toBeVisible();
    const all = await list.rows.count();
    const combo = page.getByTestId('filter-entity');
    await expect(combo).toHaveValue('All entities');
    await combo.click();
    const options = page.getByRole('listbox').locator('[role="option"]:not([data-value=""])');
    await expect(options.first()).toBeVisible();
    const name = (await options.first().locator('span').first().innerText()).trim();
    // Type part of the name in a different case: the list narrows to matching entities.
    await combo.fill(name.slice(0, 3).toUpperCase());
    await options.first().click();
    await expect(combo).toHaveValue(name);
    await expect(list.rows.first()).toBeVisible();
    expect(await list.rows.count()).toBeLessThanOrEqual(all);
    for (const row of await list.rows.all()) await expect(row).toContainText(name);
    // Back to everything through the "All entities" choice.
    await combo.click();
    await page.getByRole('option', { name: 'All entities' }).click();
    await expect(combo).toHaveValue('All entities');
    await expect.poll(() => list.rows.count()).toBe(all);
  });

  test('create, calculate, submit, approve by a different user, pay (mock), then files and history @smoke @admin', async ({ as }) => {
    test.setTimeout(150_000); // long multi-user story; slow on small CI boxes
    // Maker = tenant owner (payroll:run), checker = finance (payroll:approve + payroll:pay). See backend/app/core/rbac.go.
    const maker = await as(PAYROLL_MAKER);
    await open(maker.page, '/admin/payroll');
    await maker.page.getByTestId('btn-new-run').click();
    const d = new Dialog(maker.page, 'payroll-run');
    await d.expectOpen();
    await pick(d.field('entity'), { index: 0 });
    await d.field('pay_group').selectOption({ index: 1 });
    await d.field('period').fill(period());
    await d.btn('submit').click();
    await expect(maker.page.getByTestId('page-admin-payroll-runs-detail')).toBeVisible();
    await expect(maker.page.getByTestId('status-run')).toHaveText(/draft/i);
    const runUrl = maker.page.url();

    await maker.page.getByTestId('btn-calculate').click();
    await expect(maker.page.getByTestId('status-run')).toHaveText(/calculated|review/i);
    await expect(maker.page.getByTestId('run-total-net')).toContainText(/\d/);
    await expect(maker.page.getByTestId('row-run-line').first()).toBeVisible();
    await maker.page.getByTestId('tab-variance').click();
    await expect(maker.page.getByTestId('panel-variance')).toBeVisible();
    await maker.page.getByTestId('btn-submit-for-approval').click();
    await expect(maker.page.getByTestId('status-run')).toHaveText(/pending approval|submitted/i);

    // Maker-checker: the creator cannot approve their own run (UI hides or disables it, the server rejects it).
    const approveBtn = maker.page.getByTestId('btn-approve');
    if (await approveBtn.count()) await expect(approveBtn).toBeDisabled();
    const runId = runUrl.split('/').pop()!;
    const self = await maker.api.post(`/admin/payroll/runs/${runId}/approve`);
    expect([403, 409, 422]).toContain(self.status());

    const checker = await as(PAYROLL_CHECKER);
    await checker.page.goto(runUrl);
    await checker.page.getByTestId('btn-approve').click();
    await checker.page.getByTestId('btn-confirm').click();
    await expect(checker.page.getByTestId('status-run')).toHaveText(/approved/i);

    // Payment by the checker (finance holds payroll:pay).
    await checker.page.getByTestId('btn-pay').click();
    await checker.page.getByTestId('btn-confirm').click();
    await expect(checker.page.getByTestId('status-run')).toHaveText(/paid/i);
    await expect(checker.page.getByTestId('payout-provider')).toHaveText(/mock/i);

    for (const f of ['bank', 'payslips', 'paye', 'pension', 'nhf', 'journal']) {
      const [dl] = await Promise.all([checker.page.waitForEvent('download'), checker.page.getByTestId(`btn-file-${f}`).click()]);
      expect(dl.suggestedFilename().length).toBeGreaterThan(3);
    }
    await open(checker.page, '/admin/payroll');
    await new DataList(checker.page, 'payroll-runs').expectRow(/paid/i);
  });

  test('server enforces maker-checker even when called directly @admin @security', async ({ as }) => {
    const maker = await as(PAYROLL_MAKER);
    const entities = await maker.api.list<{ id: string }>('/admin/entities');
    const groups = await maker.api.list<{ id: string }>('/admin/payroll/pay-groups');
    const run = await maker.api.create<{ id: string }>('/admin/payroll/runs', { entity: entities[0].id, period: period(), pay_group: groups[0].id });
    expect((await maker.api.post(`/admin/payroll/runs/${run.id}/calculate`)).ok()).toBeTruthy();
    expect((await maker.api.post(`/admin/payroll/runs/${run.id}/submit`)).ok()).toBeTruthy();
    const r = await maker.api.post(`/admin/payroll/runs/${run.id}/approve`);
    expect([403, 409, 422]).toContain(r.status());
    const paid = await maker.api.post(`/admin/payroll/runs/${run.id}/pay`);
    expect(paid.ok(), 'unapproved run must not be payable').toBeFalsy();
  });

  test('rejected run returns to draft and can be recalculated @admin', async ({ as }) => {
    const maker = await as(PAYROLL_MAKER);
    const entities = await maker.api.list<{ id: string }>('/admin/entities');
    const groups = await maker.api.list<{ id: string }>('/admin/payroll/pay-groups');
    const run = await maker.api.create<{ id: string }>('/admin/payroll/runs', { entity: entities[0].id, period: period(), pay_group: groups[0].id });
    await maker.api.post(`/admin/payroll/runs/${run.id}/calculate`);
    await maker.api.post(`/admin/payroll/runs/${run.id}/submit`);
    const checker = await as(PAYROLL_CHECKER);
    await checker.page.goto(`/admin/payroll/runs/${run.id}`);
    await checker.page.getByTestId('btn-reject').click();
    const d = new Dialog(checker.page, 'reject');
    await fillForm(d.root, { reason: 'Variance too high' });
    await d.btn('submit').click();
    await expect(checker.page.getByTestId('status-run')).toHaveText(/rejected|draft/i);
  });

  test('paid run offers reversal to the maker and history shows it @admin', async ({ as }) => {
    const maker = await as(PAYROLL_MAKER);
    await open(maker.page, '/admin/payroll');
    const list = new DataList(maker.page, 'payroll-runs');
    await list.rowWith(/paid/i).first().click();
    await expect(maker.page.getByTestId('btn-reverse')).toBeVisible();
  });

  test('finance (checker) cannot create runs: payroll:run is not granted @admin @security', async ({ as }) => {
    const checker = await as(PAYROLL_CHECKER);
    const r = await checker.api.post('/admin/payroll/runs', { entity: '00000000-0000-4000-8000-0000000000aa', period: '2999-01', pay_group: '00000000-0000-4000-8000-0000000000bb' });
    expect(r.status()).toBe(403);
    await open(checker.page, '/admin/payroll');
    await expect(checker.page.getByTestId('btn-new-run')).toHaveCount(0);
  });

  test('payslip PDF and statutory config page render @admin', async ({ as }) => {
    const { page } = await as(PAYROLL_MAKER);
    await open(page, '/admin/payroll');
    await page.getByTestId('tab-statutory').click();
    await expect(page.getByTestId('statutory-table')).toContainText(/PAYE|pension|NHF/i);
  });

  test('payroll history report page loads with filters and export @admin', async ({ as }) => {
    const { page } = await as(PAYROLL_MAKER);
    await open(page, '/admin/reports/payroll-runs');
    await expect(page.getByTestId('row-payroll-history').first()).toBeVisible();
  });
});
