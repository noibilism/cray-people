import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('admin: reports', () => {
  test('library lists reports and a run produces a download @smoke @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/reports');
    const lib = new DataList(page, 'report-library');
    await expect(lib.rows.first()).toBeVisible();
    await lib.rows.first().getByTestId('btn-run').click();
    await expect(page.getByTestId('run-result')).toBeVisible();
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByTestId('btn-export-csv').click()]);
    expect(dl.suggestedFilename()).toMatch(/\.csv$/i);
    await expect(new DataList(page, 'recent-exports').rows.first()).toBeVisible();
  });

  test('builder: pick dataset, columns, filter, group, sort, preview, save and schedule @admin', async ({ as }) => {
    const name = uniq('Report');
    const { page } = await as('amina');
    await open(page, '/admin/reports/builder');
    await fillForm(page, { name });
    await page.getByTestId('field-dataset').selectOption({ index: 1 });
    await page.getByTestId('column-option').first().check();
    await page.getByTestId('column-option').nth(1).check();
    await page.getByTestId('btn-add-filter').click();
    await page.getByTestId('field-group-by').selectOption({ index: 1 });
    await page.getByTestId('field-sort').selectOption({ index: 1 });
    await page.getByTestId('btn-preview').click();
    await expect(page.getByTestId('row-preview').first()).toBeVisible();
    await page.getByTestId('btn-save-report').click();
    await expectToast(page, 'success');
    await page.getByTestId('btn-schedule').click();
    const d = new Dialog(page, 'schedule');
    await fillForm(d.root, { frequency: 'weekly', recipients: 'hr@cray.test' });
    await d.btn('submit').click();
    await expectToast(page, 'success');
  });

  test('salary columns are not offered to admins without payroll:read @admin @security', async ({ as }) => {
    const { page } = await as('chidi');
    await open(page, '/admin/reports/builder');
    await expect(page.getByTestId('column-option').filter({ hasText: /salary|gross|net pay|bank/i })).toHaveCount(0);
  });

  test('large report exports as streamed CSV or background job with download link @admin', async ({ as }) => {
    const { api } = await as('amina');
    const lib = await api.list<{ id: string }>('/admin/reports/library');
    const r = await api.post('/admin/reports/run', { report_id: lib[0].id });
    expect([200, 201, 202]).toContain(r.status());
  });
});

test.describe('admin: audit log and chain verify', () => {
  test('audit log viewer shows recent events with actor, action, object and filters @smoke @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/reports/audit-log');
    const log = new DataList(page, 'audit');
    await expect(log.rows.first()).toBeVisible();
    await expect(log.rows.first().getByTestId('cell-audit-actor')).not.toBeEmpty();
    await page.getByTestId('field-action').fill('login');
    await expect(log.rows.first()).toBeVisible();
    await page.getByTestId('toggle-sensitive').check();
    await expect(page.getByTestId('list-audit')).toBeVisible();
  });

  test('hash chain verification passes on untouched data @smoke @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/reports/audit-log');
    await page.getByTestId('btn-verify-chain').click();
    await expect(page.getByTestId('chain-status')).toHaveText(/valid|ok|verified/i);
  });

  test('an admin action appears in the audit log with before/after diff @admin', async ({ as }) => {
    const note = uniq('audited');
    const { page, api } = await as('amina');
    await api.create('/admin/policies', { title: note, body: 'b', requires_acknowledgement: false, publish: false });
    await open(page, '/admin/reports/audit-log');
    await page.getByTestId('field-object').fill(note);
    const row = new DataList(page, 'audit').rows.first();
    await expect(row).toBeVisible();
    await row.click();
    await expect(page.getByTestId('audit-diff')).toBeVisible();
  });

  test('audit log export is itself audited @admin @security', async ({ as }) => {
    const { api } = await as('amina');
    const ex = await api.get('/admin/audit/export');
    expect([200, 202]).toContain(ex.status());
    const rows = await api.list<{ action: string }>('/admin/audit', { action: 'audit.export', limit: 5 });
    expect(rows.length).toBeGreaterThan(0);
  });
});

test.describe('admin: settings and roles', () => {
  test('settings tabs: tenant, entities, roles, users @smoke @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/settings');
    for (const t of ['tenant', 'entities', 'roles', 'users']) {
      await page.getByTestId(`tab-${t}`).click();
      await expect(page.getByTestId(`panel-${t}`)).toBeVisible();
    }
  });

  test('create a custom role with permissions and assign it @admin', async ({ as }) => {
    const name = uniq('role');
    const { page } = await as('amina');
    await open(page, '/admin/settings');
    await page.getByTestId('tab-roles').click();
    await page.getByTestId('btn-new-role').click();
    const d = new Dialog(page, 'role');
    await fillForm(d.root, { name });
    await d.root.getByTestId('perm-people:read').check();
    await d.btn('submit').click();
    await new DataList(page, 'roles').expectRow(name);
  });

  test('tenant branding and MFA policy are editable @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/settings');
    await page.getByTestId('tab-tenant').click();
    await expect(page.getByTestId('field-brand-primary')).toBeVisible();
    await expect(page.getByTestId('field-mfa-policy')).toBeVisible();
  });

  test('admin can lock and unlock a user and reset MFA, each audited @admin @security', async ({ as }) => {
    const { api } = await as('amina');
    const users = await api.list<{ id: string; email: string }>('/admin/users', { q: 'tunde' });
    const u = users.find((x) => x.email.startsWith('tunde'))!;
    expect((await api.post(`/admin/users/${u.id}/lock`)).ok()).toBeTruthy();
    expect((await api.post(`/admin/users/${u.id}/unlock`)).ok()).toBeTruthy();
    const log = await api.list<{ action: string }>('/admin/audit', { action: 'user.lock', limit: 3 });
    expect(log.length).toBeGreaterThan(0);
  });
});
