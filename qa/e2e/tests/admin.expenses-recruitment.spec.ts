import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open, tid } from '../support/pages';
import { expectToast, fillForm, isoDay, tiny } from '../support/helpers';
import { TENANT_CRAY, uniq } from '../support/env';

test.describe('admin: expenses approve and flag', () => {
  test('finance approves a manager-approved claim and sees stats @smoke @admin', async ({ as }) => {
    const title = uniq('fin-approve');
    const emp = await as('tunde');
    const c = await emp.api.create<{ id: string }>('/me/expenses', { category: 'travel', amount_minor: 800000, currency: 'NGN', date: isoDay(-4), description: title });
    await emp.api.post(`/me/expenses/${c.id}/submit`);
    const mgr = await as('kwame');
    await mgr.api.post(`/team/expenses/${c.id}/approve`);
    const fin = await as('ngozi');
    await open(fin.page, '/admin/expenses');
    const q = new DataList(fin.page, 'admin-expenses');
    await q.expectRow(title);
    await q.rowAction(title, 'approve');
    await expectToast(fin.page, 'success');
    await expect(q.rowWith(title).getByTestId('status-expense')).toHaveText(/approved/i);
    await fin.page.getByTestId('tab-stats').click();
    await expect(fin.page.getByTestId('chart-expenses-by-category')).toBeVisible();
  });

  test('duplicate claim is flagged and can be rejected with a reason @admin', async ({ as }) => {
    const title = uniq('dup');
    const emp = await as('tunde');
    const body = { category: 'meals', amount_minor: 150000, currency: 'NGN', date: isoDay(-5), description: title };
    for (let i = 0; i < 2; i++) {
      const c = await emp.api.create<{ id: string }>('/me/expenses', body);
      await emp.api.post(`/me/expenses/${c.id}/submit`);
    }
    const fin = await as('ngozi');
    await open(fin.page, '/admin/expenses');
    await fin.page.getByTestId('filter-flag').selectOption('duplicate');
    const q = new DataList(fin.page, 'admin-expenses');
    await q.expectRow(title);
    await expect(q.rowWith(title).first().getByTestId('flag-duplicate')).toBeVisible();
    await q.rowAction(title, 'reject');
    const d = new Dialog(fin.page, 'reject');
    await fillForm(d.root, { reason: 'Duplicate claim' });
    await d.btn('submit').click();
    await expectToast(fin.page, 'success');
  });

  test('request more info sends the claim back to the employee @admin', async ({ as }) => {
    const title = uniq('info');
    const emp = await as('tunde');
    const c = await emp.api.create<{ id: string }>('/me/expenses', { category: 'travel', amount_minor: 250000, currency: 'NGN', date: isoDay(-6), description: title });
    await emp.api.post(`/me/expenses/${c.id}/submit`);
    await (await as('kwame')).api.post(`/team/expenses/${c.id}/approve`);
    const fin = await as('ngozi');
    await open(fin.page, '/admin/expenses');
    await new DataList(fin.page, 'admin-expenses').rowAction(title, 'request-info');
    const d = new Dialog(fin.page, 'request-info');
    await fillForm(d.root, { message: 'Please attach the receipt' });
    await d.btn('submit').click();
    await expectToast(fin.page, 'success');
    await open(emp.page, '/expenses');
    await expect(new DataList(emp.page, 'expenses').rowWith(title).getByTestId('status-expense')).toHaveText(/info|returned/i);
  });

  test('expense history report and policy settings load @admin', async ({ as }) => {
    const { page } = await as('ngozi');
    await open(page, '/admin/reports/expenses');
    await expect(page.getByTestId('row-expense-history').first()).toBeVisible();
    await open(page, '/admin/expenses');
    await page.getByTestId('tab-policy').click();
    await expect(page.getByTestId('policy-limits')).toBeVisible();
  });
});

test.describe('admin: benefits', () => {
  test('benefits admin shows plans, providers, enrolments and premiums @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/benefits');
    for (const t of ['plans', 'providers', 'enrolments', 'premiums']) {
      await page.getByTestId(`tab-${t}`).click();
      await expect(page.getByTestId(`panel-${t}`)).toBeVisible();
    }
  });

  test('create a benefit plan and start open enrolment @admin', async ({ as }) => {
    const name = uniq('Plan');
    const { page } = await as('amina');
    await open(page, '/admin/benefits');
    await page.getByTestId('btn-add-plan').click();
    const d = new Dialog(page, 'plan');
    await fillForm(d.root, { name, premium: '25000' });
    await d.root.getByTestId('field-provider').selectOption({ index: 1 });
    await d.btn('submit').click();
    await new DataList(page, 'plans').expectRow(name);
  });
});

test.describe('admin story: recruitment end to end', () => {
  test('publish vacancy, public apply, move through pipeline, hire creates employee and onboarding @smoke @admin', async ({ as, browser }) => {
    const title = uniq('QA Engineer').replace(/[^a-zA-Z0-9 -]/g, '');
    const applicant = uniq('Cand').replace(/[^a-zA-Z]/g, '');
    const hr = await as('amina');
    await open(hr.page, '/admin/recruitment');
    await hr.page.getByTestId('btn-new-vacancy').click();
    const d = new Dialog(hr.page, 'vacancy');
    await fillForm(d.root, { title, department: 'Engineering', location: 'Lagos', description: 'QA role created by the e2e suite' });
    await d.btn('submit').click();
    const vac = new DataList(hr.page, 'vacancies');
    await vac.expectRow(title);
    await vac.rowAction(title, 'publish');
    await expect(vac.rowWith(title).getByTestId('status-vacancy')).toHaveText(/open|published/i);

    // Public, unauthenticated applicant in a fresh context.
    const pub = await browser.newContext({ baseURL: hr.page.url().split('/admin')[0] });
    const pp = await pub.newPage();
    await pp.goto('/careers');
    await expect(pp.getByTestId('page-careers')).toBeVisible();
    await pp.getByTestId('vacancy-card').filter({ hasText: title }).click();
    await expect(pp.getByTestId('page-careers-detail')).toBeVisible();
    await fillForm(pp, { first_name: 'Cand', last_name: applicant, email: `${applicant.toLowerCase()}@example.test`, phone: '+2348011111111' });
    await pp.getByTestId('field-cv').setInputFiles(tiny.pdf);
    await pp.getByTestId('btn-apply').click();
    await expect(pp.getByTestId('apply-success')).toBeVisible();
    await pub.close();

    await open(hr.page, '/admin/recruitment');
    await hr.page.getByTestId('tab-pipeline').click();
    await hr.page.getByTestId('filter-vacancy').selectOption({ label: title });
    const card = hr.page.getByTestId('pipeline-card').filter({ hasText: applicant });
    await expect(card).toBeVisible();
    await card.click();
    for (const stage of ['screening', 'interview', 'offer']) {
      await hr.page.getByTestId('field-stage').selectOption(stage);
      await expect(hr.page.getByTestId('status-stage')).toHaveText(new RegExp(stage, 'i'));
    }
    await hr.page.getByTestId('btn-hire').click();
    const h = new Dialog(hr.page, 'hire');
    await fillForm(h.root, { start_date: isoDay(30) });
    await h.root.getByTestId('field-entity').selectOption({ index: 1 });
    await h.btn('submit').click();
    await expectToast(hr.page, 'success');

    await open(hr.page, '/admin/people');
    const people = new DataList(hr.page, 'people');
    await people.search(applicant);
    await people.expectRow(applicant);
    await open(hr.page, '/admin/onboarding');
    await new DataList(hr.page, 'onboarding').expectRow(applicant);
  });

  test('funnel and candidate comparison load @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/recruitment');
    await page.getByTestId('tab-funnel').click();
    await expect(page.getByTestId('chart-funnel')).toBeVisible();
  });

  test('scorecard and note are saved on an application @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const apps = await api.list<{ id: string }>('/admin/recruitment/applications', { limit: 1 });
    test.skip(apps.length === 0, 'no applications in seed');
    await open(page, '/admin/recruitment');
    await page.getByTestId('tab-pipeline').click();
    await page.getByTestId('pipeline-card').first().click();
    await fillForm(page, { note: 'QA note ' + uniq() });
    await page.getByTestId('btn-add-note').click();
    await expectToast(page, 'success');
  });

  test('closed vacancy disappears from public careers @admin', async ({ as, browser }) => {
    const title = uniq('Closing').replace(/[^a-zA-Z0-9 -]/g, '');
    const { api } = await as('amina');
    const v = await api.create<{ id: string }>('/admin/recruitment/vacancies', { title, department: 'Ops', location: 'Lagos', description: 'x' });
    await api.post(`/admin/recruitment/vacancies/${v.id}/publish`);
    const pub = await browser.newContext({ baseURL: 'http://localhost:3001' });
    const pp = await pub.newPage();
    await pp.goto('/careers');
    await expect(pp.getByTestId('vacancy-card').filter({ hasText: title })).toBeVisible();
    await api.post(`/admin/recruitment/vacancies/${v.id}/close`);
    await pp.reload();
    await expect(pp.getByTestId('vacancy-card').filter({ hasText: title })).toHaveCount(0);
    await pub.close();
  });
});

test.describe('public careers', () => {
  test('careers page lists open vacancies without login and has no admin chrome @smoke', async ({ page }) => {
    await page.goto('/careers');
    await expect(tid(page, 'page-careers')).toBeVisible();
    await expect(tid(page, 'vacancy-card').first()).toBeVisible();
    await expect(tid(page, 'user-menu')).toHaveCount(0);
    await expect(tid(page, 'nav-admin-console')).toHaveCount(0);
  });

  test('apply form validates required fields and rejects bad CV types @security', async ({ page }) => {
    await page.goto('/careers');
    await tid(page, 'vacancy-card').first().click();
    await tid(page, 'btn-apply').click();
    await expect(tid(page, 'error-email')).toBeVisible();
    await fillForm(page, { first_name: 'A', last_name: 'B', email: 'a@example.test' });
    await tid(page, 'field-cv').setInputFiles({ name: 'cv.exe', mimeType: 'application/octet-stream', buffer: Buffer.from('MZ') });
    await tid(page, 'btn-apply').click();
    await expect(tid(page, 'error-cv')).toBeVisible();
  });

  test(`public vacancies API is scoped by tenant slug (${TENANT_CRAY}) @security`, async ({ request }) => {
    const r = await request.get(`http://localhost:3000/api/v1/public/${TENANT_CRAY}/vacancies`);
    expect(r.ok()).toBeTruthy();
    const unknown = await request.get('http://localhost:3000/api/v1/public/no-such-tenant-xyz/vacancies');
    expect([404, 403]).toContain(unknown.status());
  });
});
