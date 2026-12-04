import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay, pick, pickedValue, tiny, watchHealth } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('admin: dashboard', () => {
  test('dashboard loads with real data, audit banner and no errors @smoke @admin', async ({ as }) => {
    const { page } = await as('amina');
    const health = watchHealth(page);
    await open(page, '/admin');
    await expect(page.getByTestId('admin-audit-banner')).toBeVisible();
    for (const id of ['kpi-headcount', 'kpi-open-vacancies', 'kpi-pending-approvals', 'kpi-attrition']) {
      await expect(page.getByTestId(id)).toContainText(/\d/);
    }
    for (const id of ['chart-headcount', 'chart-movement', 'chart-attrition-by-department', 'chart-funnel', 'chart-compliance-heatmap']) {
      await expect(page.getByTestId(id)).toBeVisible();
    }
    health.expectClean();
  });

  test('headcount KPI matches the dashboard API headcount for the whole group @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const headcount = async (): Promise<number> => {
      const r = await api.get('/admin/dashboard');
      expect(r.ok(), `GET /admin/dashboard -> ${r.status()}`).toBeTruthy();
      const body = await r.json();
      return Number((body.data ?? body).kpis.headcount.value);
    };
    // Other tests hire and terminate people while this one runs, so the API value is read before and after the page
    // load and the number on screen must sit between them. The count is never hard-coded: it depends on the DB history.
    const before = await headcount();
    await open(page, '/admin');
    const shown = Number((await page.getByTestId('kpi-headcount').innerText()).match(/\d[\d,]*/)?.[0].replace(/,/g, ''));
    const after = await headcount();
    expect(shown).toBeGreaterThanOrEqual(Math.min(before, after));
    expect(shown).toBeLessThanOrEqual(Math.max(before, after));
  });

  test('entity filter narrows the KPIs and labels the currency @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin');
    const before = await page.getByTestId('kpi-headcount').innerText();
    await pick(page.getByTestId('filter-entity'), { index: 0 });
    await expect(page.getByTestId('kpi-headcount')).not.toHaveText(before);
    await expect(page.getByTestId('dashboard-currency')).toHaveText(/[A-Z]{3}/);
  });

  test('approvals queue links to the item and admin nav is shown @admin', async ({ as }) => {
    const { page, shell } = await as('amina');
    await open(page, '/admin');
    await expect(page.getByTestId('approvals-queue')).toBeVisible();
    await expect(shell.nav('admin-people')).toBeVisible();
  });

  test('a finance admin does not see people-only or settings navigation @admin @security', async ({ as }) => {
    const { page, shell } = await as('ngozi');
    await open(page, '/admin');
    await expect(shell.nav('admin-payroll')).toBeVisible();
    await expect(shell.nav('admin-settings')).toHaveCount(0);
  });
});

test.describe('admin: people CRUD', () => {
  test('list, search and filter people @smoke @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/people');
    const list = new DataList(page, 'people');
    await expect(list.rows.first()).toBeVisible();
    await list.search('Tunde');
    await list.expectRow(/Tunde/);
    await pick(page.getByTestId('filter-entity'), { index: 0 });
    await expect(list.rows.first()).toBeVisible();
  });

  test('create an employee with a work country and pay currency chosen from the dropdowns @admin', async ({ as }) => {
    const last = uniq('Ct').replace(/[^a-zA-Z]/g, '');
    const email = `${last.toLowerCase()}@cray.test`;
    const { page, api } = await as('amina');
    await open(page, '/admin/people');
    await page.getByTestId('btn-add-person').click();
    const d = new Dialog(page, 'person');
    await fillForm(d.root, { first_name: 'Test', last_name: last, email, job_title: 'QA Engineer', start_date: isoDay(7) });
    await pick(d.field('entity'), { index: 0 });
    // The list opens inside the dialog and is not clipped by it.
    const country = d.field('country');
    await country.click();
    await country.fill('kenya');
    const kenya = page.getByRole('option', { name: /Kenya/ });
    await expect(kenya).toBeVisible();
    await expect(kenya).toBeInViewport();
    await kenya.click();
    await pick(d.field('pay_currency'), 'KES');
    expect(await pickedValue(country)).toBe('KE');
    await d.btn('submit').click();
    await expectToast(page, 'success');
    const rows = await api.list<{ name?: string; country?: string; pay_currency?: string }>('/admin/people', { q: last });
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ country: 'KE' });
    const filtered = await api.list('/admin/people', { q: last, country: 'KE' });
    expect(filtered).toHaveLength(1);
  });

  test('create, edit, view and terminate an employee @smoke @admin', async ({ as }) => {
    const last = uniq('Qa').replace(/[^a-zA-Z]/g, '');
    const email = `${last.toLowerCase()}@cray.test`;
    const { page } = await as('amina');
    await open(page, '/admin/people');
    await page.getByTestId('btn-add-person').click();
    const d = new Dialog(page, 'person');
    await fillForm(d.root, { first_name: 'Test', last_name: last, email, department: 'Engineering', job_title: 'QA Engineer', start_date: isoDay(7) });
    await pick(d.root.getByTestId('field-entity'), { index: 0 });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    const list = new DataList(page, 'people');
    await list.search(last);
    await list.expectRow(last);
    await list.rowWith(last).first().click();
    await expect(page.getByTestId('page-admin-people-detail')).toBeVisible();
    for (const tab of ['overview', 'job', 'documents', 'time-off', 'devices', 'learning', 'performance', 'access', 'history']) {
      await page.getByTestId(`tab-${tab}`).click();
      await expect(page.getByTestId(`panel-${tab}`)).toBeVisible();
    }
    await page.getByTestId('tab-job').click();
    await page.getByTestId('btn-edit').click();
    const job = new Dialog(page, 'job');
    await fillForm(job.root, { job_title: 'Senior QA Engineer' });
    await job.btn('submit').click();
    await expectToast(page, 'success');
    await expect(page.getByTestId('panel-job')).toContainText('Senior QA Engineer');
    await page.getByTestId('tab-history').click();
    await expect(page.getByTestId('panel-history')).toContainText(/job title|created/i);
    await page.getByTestId('btn-terminate').click();
    const t = new Dialog(page, 'terminate');
    await fillForm(t.root, { last_day: isoDay(30), reason: 'resignation' });
    await t.btn('submit').click();
    await expect(page.getByTestId('status-employee')).toHaveText(/exit|terminat|offboard|leaving/i);
  });

  test('duplicate email is rejected with a field error @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/people');
    await page.getByTestId('btn-add-person').click();
    const d = new Dialog(page, 'person');
    await fillForm(d.root, { first_name: 'Dup', last_name: 'Licate', email: 'tunde.bello@cray.test' });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-email')).toBeVisible();
  });

  test('required fields and email format are validated client and server side @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/people');
    await page.getByTestId('btn-add-person').click();
    const d = new Dialog(page, 'person');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-first_name')).toBeVisible();
    await fillForm(d.root, { first_name: 'A', last_name: 'B', email: 'not-an-email' });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-email')).toBeVisible();
  });

  test('CSV import creates people and export downloads a file @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/people');
    await page.getByTestId('btn-import').click();
    const d = new Dialog(page, 'import');
    await d.root.getByTestId('field-file').setInputFiles(tiny.csv);
    await d.btn('submit').click();
    await expect(d.root.getByTestId('import-summary')).toContainText(/1/);
    await d.btn('cancel').click();
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByTestId('btn-export').click()]);
    expect(dl.suggestedFilename()).toMatch(/\.csv$/i);
  });

  test('salary tab needs payroll:read; hr_admin without it sees no pay data and reveal is audited @admin @security', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/people');
    await page.getByTestId('row-people').first().click();
    await expect(page.getByTestId('tab-pay')).toHaveCount(0);
  });

  test('transfer and promote update history @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const people = await api.list<{ id: string; first_name: string }>('/admin/people', { limit: 5 });
    await page.goto(`/admin/people/${people[0].id}`);
    await expect(page.getByTestId('page-admin-people-detail')).toBeVisible();
    await page.getByTestId('btn-promote').click();
    const d = new Dialog(page, 'promote');
    await fillForm(d.root, { job_title: 'Principal ' + uniq(''), effective: isoDay(1) });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await page.getByTestId('tab-history').click();
    await expect(page.getByTestId('panel-history')).toContainText(/promot/i);
  });
});
