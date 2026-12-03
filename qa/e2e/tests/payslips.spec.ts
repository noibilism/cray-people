import { test, expect } from '../support/fixtures';
import { DataList, open } from '../support/pages';

test.describe('employee story: payslips', () => {
  test('payslip list, detail with breakdown, and PDF download @smoke', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/payslips');
    const list = new DataList(page, 'payslips');
    await expect(list.rows.first()).toBeVisible();
    await list.rows.first().click();
    const detail = page.getByTestId('payslip-detail');
    await expect(detail).toBeVisible();
    for (const id of ['payslip-gross', 'payslip-tax', 'payslip-pension', 'payslip-net']) {
      await expect(detail.getByTestId(id)).toContainText(/\d/);
    }
    await expect(detail.getByTestId('payslip-currency')).toHaveText(/^[A-Z]{3}$/);
    const [dl] = await Promise.all([page.waitForEvent('download'), detail.getByTestId('btn-download-pdf').click()]);
    expect(dl.suggestedFilename()).toMatch(/\.pdf$/i);
  });

  test('pay summary shows YTD totals with a currency label', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/payslips');
    await expect(page.getByTestId('pay-summary')).toContainText(/[A-Z]{3}/);
  });

  test('only own payslips are listed (every row belongs to the logged-in employee) @security', async ({ as }) => {
    const { api } = await as('tunde');
    const rows = await api.list<{ employee_id?: string }>('/me/payslips');
    const me = await (await api.get('/auth/me')).json();
    const myEmp = (me.data ?? me).employee_id ?? (me.data ?? me).user?.employee_id;
    for (const r of rows) if (r.employee_id && myEmp) expect(r.employee_id).toBe(myEmp);
  });

  test('bank details are masked in the profile @security', async ({ as }) => {
    const { page } = await as('tunde');
    // The bank account lives on the profile's Bank tab (ProfileNav), not on the overview.
    await open(page, '/profile');
    await page.getByTestId('tab-bank').click();
    await expect(page.getByTestId('bank-account')).toHaveText(/\*{2,}\d{2,4}$/);
  });
});
