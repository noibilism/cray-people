import { test, expect } from '../support/fixtures';
import type { Api } from '../support/api';
import { Dialog } from '../support/pages';
import { expectToast, fillForm, isoDay, pick, tiny } from '../support/helpers';
import { uniq } from '../support/env';

/** Every tab of the employee record has a button that opens a form, and the data shows up after saving. */

async function hire(api: Api): Promise<{ id: string; first: string; last: string }> {
  const last = uniq('Tab').replace(/[^a-zA-Z]/g, '') || 'Tabber';
  const first = 'Tabi';
  const ents = await api.list<{ id: string }>('/admin/entities', { limit: 5 });
  const p = await api.create<{ id: string }>('/admin/people', {
    first_name: first,
    last_name: last,
    email: `${last.toLowerCase()}@cray.test`,
    job_title: 'Tester',
    start_date: isoDay(-30),
    entity_id: ents[0]!.id,
  });
  return { id: p.id, first, last };
}

const tab = async (page: import('@playwright/test').Page, id: string, name: string) => {
  await page.getByTestId(`tab-${id}`).click();
  return page.getByTestId(`panel-${name}`);
};

test.describe('employee record: enter data on every tab', () => {
  test('Overview: add and edit the emergency contact, address and contact details @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const panel = page.getByTestId('panel-overview');
    await expect(panel).toBeVisible();

    await panel.getByTestId('btn-add-emergency').click();
    const d = new Dialog(page, 'emergency');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-emergency_contact_name')).toBeVisible();
    await fillForm(d.root, { emergency_contact_name: 'Ada Okoye', emergency_contact_relationship: 'Sister', emergency_contact_phone: 'not a phone' });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-emergency_contact_phone')).toBeVisible();
    await fillForm(d.root, { emergency_contact_phone: '+234 801 234 5678' });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel).toContainText('Ada Okoye');
    await expect(panel).toContainText('Sister');

    await panel.getByTestId('btn-edit-emergency').click();
    await fillForm(d.root, { emergency_contact_name: 'Ada Bello' });
    await d.btn('submit').click();
    await expect(panel).toContainText('Ada Bello');

    await panel.getByTestId('btn-add-address').click();
    const a = new Dialog(page, 'address');
    await fillForm(a.root, { address: '7 Admin Close, Lekki' });
    await a.btn('submit').click();
    await expect(panel.getByTestId('value-address')).toContainText('7 Admin Close');

    await panel.getByTestId('btn-edit-contact').click();
    const c = new Dialog(page, 'contact');
    await fillForm(c.root, { phone: '+234 802 111 2222', personal_email: `${p.last.toLowerCase()}@home.test` });
    await c.btn('submit').click();
    await expect(panel).toContainText('+234 802 111 2222');

    await panel.getByTestId('btn-edit-personal').click();
    const pd = new Dialog(page, 'personal');
    await fillForm(pd.root, { legal_name: `Tabi Chinedu ${p.last}`, date_of_birth: '1990-04-12' });
    await pd.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel).toContainText(`Tabi Chinedu ${p.last}`);

    await panel.getByTestId('btn-remove-emergency').click();
    await page.getByTestId('btn-confirm').click();
    await expect(panel.getByTestId('btn-add-emergency')).toBeVisible();
  });

  test('Job: edit title, department, grade, manager and employment type with searchable pickers @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const panel = await tab(page, 'job', 'job');
    await panel.getByTestId('btn-edit').click();
    const d = new Dialog(page, 'job');
    for (const f of ['department_id', 'grade_id', 'manager_id']) await expect(d.field(f)).toHaveAttribute('role', 'combobox');
    await d.field('job_title').fill('');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-job_title')).toBeVisible();
    await fillForm(d.root, { job_title: 'Staff QA Engineer', employment_type: 'contract' });
    await pick(d.field('department_id'), { index: 0 });
    await pick(d.field('grade_id'), { index: 0 });
    await pick(d.field('manager_id'), { index: 0 });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel).toContainText('Staff QA Engineer');
    await expect(panel).toContainText(/contract/i);
    await expect(panel.getByTestId('btn-job-promote')).toBeVisible();
    await expect(panel.getByTestId('btn-job-transfer')).toBeVisible();
    const h = await tab(page, 'history', 'history');
    await expect(h).toContainText(/job title|department|grade/i);
  });

  test('Pay: bank name check, hold notice, tax and pension, link to Payroll and no salary reveal @admin @security', async ({ as }) => {
    const { page, api } = await as('owner');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const panel = await tab(page, 'pay', 'pay');
    await expect(panel.getByTestId('link-payroll')).toHaveAttribute('href', new RegExp(`/admin/payroll\\?employee=${p.id}`));
    await expect(panel.getByTestId('btn-reveal-salary')).toHaveCount(0);

    await panel.getByTestId('btn-add-bank').first().click();
    const d = new Dialog(page, 'bank');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-bank_name')).toBeVisible();
    await fillForm(d.root, { bank_name: 'Zenith Bank', account_name: 'Somebody Else', account_number: '0011223344' });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-account_name')).toContainText(/must match the employee/i);
    await fillForm(d.root, { account_name: `${p.first} ${p.last}` });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel.getByTestId('bank-hold')).toContainText(/change pending until/i);
    await expect(panel.getByTestId('sensitive-bank_account')).toContainText('3344');
    await expect(panel).not.toContainText('0011223344');

    await panel.getByTestId('btn-edit-bank').click();
    await fillForm(d.root, { bank_name: 'GTBank', account_name: `${p.last} ${p.first}`, account_number: '0099887766' });
    await d.btn('submit').click();
    await expect(panel.getByTestId('row-bank-history')).toHaveCount(2);

    await panel.getByTestId('btn-edit-tax').click();
    const t = new Dialog(page, 'tax-pension');
    await fillForm(t.root, { tax_id: 'TIN-12345678', pension_pin: 'PEN100200300' });
    await t.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel.getByTestId('sensitive-tax_id')).toContainText('5678');
    await expect(panel.getByTestId('sensitive-pension_pin')).toContainText('0300');
  });

  test('Documents: upload with type and expiry, then delete @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const panel = await tab(page, 'documents', 'documents');
    await expect(panel).toContainText('No documents');
    await panel.getByTestId('btn-add-document-empty').click();
    const d = new Dialog(page, 'document');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-file')).toBeVisible();
    await d.field('file').setInputFiles(tiny.pdf);
    await fillForm(d.root, { type: 'government_id', name: 'Passport', expires_at: isoDay(400) });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    const row = panel.getByTestId('row-document').filter({ hasText: 'Passport' });
    await expect(row).toBeVisible();
    await expect(row).toContainText(/government id/i);
    await expect(row).toContainText(/verified/i);
    await row.getByTestId('btn-delete-document').click();
    await page.getByTestId('btn-confirm').click();
    await expect(panel.getByTestId('row-document')).toHaveCount(0);
    await expect(panel).toContainText('No documents');
  });

  test('Access: create the login, edit roles and revoke it @admin', async ({ as }) => {
    const { page, api } = await as('owner');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const panel = await tab(page, 'access', 'access');
    await expect(panel.getByTestId('status-login')).toBeVisible();
    await expect(panel.getByTestId('btn-edit-roles')).toBeVisible();
    await panel.getByTestId('btn-edit-roles').click();
    const d = new Dialog(page, 'roles');
    await d.root.getByTestId('role-it_admin').check();
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel.getByTestId('login-roles')).toContainText(/it admin/i);
    await panel.getByTestId('btn-revoke-login').click();
    await page.getByTestId('btn-confirm').click();
    await expect(panel.getByTestId('status-login')).toContainText('Disabled');
    await panel.getByTestId('btn-restore-login').click();
    await page.getByTestId('btn-confirm').click();
    await expect(panel.getByTestId('status-login')).not.toContainText('Disabled');
  });

  test('Access: HR resends the invite and gets a copyable link @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const panel = await tab(page, 'access', 'access');
    await expect(panel.getByTestId('status-login')).toContainText('Invited');
    await panel.getByTestId('btn-generate-invite').click();
    await expectToast(page, 'success');
    await expect(panel.getByTestId('invite-link')).toHaveValue(/accept-invite\?token=/);
  });

  test('History: add a note and see it listed @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const panel = await tab(page, 'history', 'history');
    await panel.getByTestId('btn-add-note').first().click();
    const d = new Dialog(page, 'history-note');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-note')).toBeVisible();
    await fillForm(d.root, { note: 'Agreed a flexible start time', effective: isoDay(2) });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-effective')).toContainText(/future/i);
    await fillForm(d.root, { effective: isoDay(-1) });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel.getByTestId('row-history').first()).toContainText('Agreed a flexible start time');
    await expect(panel.getByTestId('row-history').first()).toContainText('Note');
  });

  test('Time off, Devices, Learning and Performance expose their actions or say why not @admin', async ({ as }) => {
    const { page, api } = await as('owner');
    const p = await hire(api);
    await page.goto(`/admin/people/${p.id}`);
    const t = await tab(page, 'time-off', 'time-off');
    await expect(t.getByTestId('btn-adjust-leave').first()).toBeVisible();
    const dv = await tab(page, 'devices', 'devices');
    await expect(dv.getByTestId('btn-assign-device').first()).toBeVisible();
    const l = await tab(page, 'learning', 'learning');
    await expect(l.getByTestId('btn-assign-course').first()).toBeVisible();
    const pf = await tab(page, 'performance', 'performance');
    await expect(pf.getByTestId('readonly-reason')).toContainText(/review cycle/i);
  });

  test('action buttons are at least 44px high on a phone @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/admin/people/${p.id}`);
    const btn = page.getByTestId('panel-overview').getByTestId('btn-edit-personal');
    await expect(btn).toBeVisible();
    const box = await btn.boundingBox();
    expect(box!.height).toBeGreaterThanOrEqual(44);
  });
});
