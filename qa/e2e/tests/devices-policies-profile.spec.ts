import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('employee story: devices', () => {
  test('my devices lists assigned assets and acknowledges receipt @smoke', async ({ as }) => {
    const tag = uniq('acktag');
    const hr = await as('chidi');
    const asset = await hr.api.create<{ id: string }>('/admin/assets', { type: 'laptop', model: 'QA Book 14', serial: tag, asset_tag: tag });
    const me = await as('tunde');
    const meJson = await (await me.api.get('/auth/me')).json();
    const employeeId = (meJson.data ?? meJson).employee_id ?? (meJson.data ?? meJson).user?.employee_id;
    await hr.api.create(`/admin/assets/${asset.id}/assign`, { employee_id: employeeId });
    await open(me.page, '/devices');
    const list = new DataList(me.page, 'devices');
    await list.expectRow(tag);
    await expect(list.rowWith(tag).getByTestId('status-device')).toHaveText(/awaiting|pending/i);
    await list.rowAction(tag, 'acknowledge');
    await me.page.getByTestId('btn-confirm').click();
    await expect(list.rowWith(tag).getByTestId('status-device')).toHaveText(/acknowledged|confirmed/i);
  });

  test('report an issue on a device', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/devices');
    const list = new DataList(page, 'devices');
    test.skip((await list.rows.count()) === 0, 'tunde has no device in seed');
    await list.rows.first().getByTestId('btn-report-issue').click();
    const d = new Dialog(page, 'device-issue');
    await fillForm(d.root, { description: 'Screen flicker ' + uniq() });
    await d.btn('submit').click();
    await expectToast(page, 'success');
  });
});

test.describe('employee story: policies', () => {
  test('read a policy and acknowledge it; admin sees the acknowledgement @smoke', async ({ as }) => {
    const title = uniq('Policy');
    const hr = await as('amina');
    const pol = await hr.api.create<{ id: string }>('/admin/policies', { title, body: 'QA policy body', requires_acknowledgement: true, publish: true });
    const emp = await as('tunde');
    await open(emp.page, '/policies');
    const list = new DataList(emp.page, 'policies');
    await list.expectRow(title);
    await expect(list.rowWith(title).getByTestId('status-policy')).toHaveText(/unread|pending|acknowledg/i);
    await list.rowWith(title).click();
    await emp.page.getByTestId('btn-acknowledge').click();
    await expectToast(emp.page, 'success');
    await expect(emp.page.getByTestId('status-policy')).toHaveText(/acknowledged/i);
    const acks = await hr.api.list<{ employee_name?: string }>(`/admin/policies/${pol.id}/acknowledgements`);
    expect(acks.length).toBeGreaterThanOrEqual(1);
  });

  test('acknowledging twice is idempotent (no duplicate record)', async ({ as }) => {
    const title = uniq('PolicyIdem');
    const hr = await as('amina');
    const pol = await hr.api.create<{ id: string }>('/admin/policies', { title, body: 'x', requires_acknowledgement: true, publish: true });
    const emp = await as('tunde');
    expect((await emp.api.post(`/policies/${pol.id}/acknowledge`)).ok()).toBeTruthy();
    expect([200, 201, 204, 409]).toContain((await emp.api.post(`/policies/${pol.id}/acknowledge`)).status());
    const acks = await hr.api.list(`/admin/policies/${pol.id}/acknowledgements`);
    expect(acks).toHaveLength(1);
  });
});

test.describe('employee story: profile and change requests', () => {
  test('sensitive profile change creates a request; hr_admin approves; profile updates @smoke', async ({ as }) => {
    const newName = 'Kemi' + uniq('').slice(-4).replace(/[^a-z]/gi, 'x');
    const emp = await as('tunde');
    await open(emp.page, '/profile');
    await emp.page.getByTestId('btn-edit-profile').click();
    const d = new Dialog(emp.page, 'profile-change');
    await fillForm(d.root, { emergency_contact_name: newName });
    await d.btn('submit').click();
    await expect(emp.page.getByTestId('status-change-request')).toHaveText(/pending/i);

    const hr = await as('amina');
    await open(hr.page, '/admin/people');
    await hr.page.getByTestId('tab-change-requests').click();
    const q = new DataList(hr.page, 'change-requests');
    await q.expectRow(newName);
    await q.rowAction(newName, 'approve');
    await expectToast(hr.page, 'success');

    await emp.page.reload();
    await expect(emp.page.getByTestId('profile-emergency-contact')).toContainText(newName);
    await expect(emp.page.getByTestId('status-change-request')).toHaveCount(0);
  });

  test('rejected change request leaves the profile untouched', async ({ as }) => {
    const val = 'Rej' + Date.now().toString(36).replace(/\d/g, 'q');
    const emp = await as('tunde');
    await emp.api.create('/me/change-requests', { field: 'emergency_contact_name', value: val });
    const hr = await as('amina');
    await open(hr.page, '/admin/people');
    await hr.page.getByTestId('tab-change-requests').click();
    const q = new DataList(hr.page, 'change-requests');
    await q.rowAction(val, 'reject');
    const d = new Dialog(hr.page, 'reject');
    await fillForm(d.root, { reason: 'Invalid' });
    await d.btn('submit').click();
    await open(emp.page, '/profile');
    await expect(emp.page.getByTestId('profile-emergency-contact')).not.toContainText(val);
  });

  test('employee cannot edit salary, job title or manager fields from the profile @security', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/profile');
    await page.getByTestId('btn-edit-profile').click();
    for (const f of ['salary', 'job_title', 'manager', 'role', 'entity']) await expect(page.getByTestId(`field-${f}`)).toHaveCount(0);
  });

  test('PATCH /me/profile ignores privileged fields (mass assignment) @security', async ({ as }) => {
    const { api } = await as('tunde');
    const r = await api.patch('/me/profile', { phone: '+2348000000000', role: 'hr_admin', is_admin: true, tenant_id: '00000000-0000-0000-0000-000000000000', salary_minor: 99999999 });
    expect([200, 202, 400, 422]).toContain(r.status());
    const me = JSON.stringify(await (await api.get('/auth/me')).json());
    expect(me).not.toMatch(/hr_admin/);
  });
});

test.describe('employee story: performance and onboarding', () => {
  test('employee sets a goal and sees review status @smoke', async ({ as }) => {
    const goal = uniq('goal');
    const { page } = await as('tunde');
    await open(page, '/performance');
    await page.getByTestId('btn-add-goal').click();
    const d = new Dialog(page, 'goal');
    await fillForm(d.root, { title: goal, target: '100' });
    await d.btn('submit').click();
    await new DataList(page, 'goals').expectRow(goal);
    await expect(page.getByTestId('review-status')).toBeVisible();
  });

  test('give feedback to a colleague', async ({ as }) => {
    const text = uniq('fb');
    const { page } = await as('tunde');
    await open(page, '/performance');
    await page.getByTestId('btn-give-feedback').click();
    const d = new Dialog(page, 'feedback');
    await fillForm(d.root, { to: 'Kwame', message: text });
    await d.btn('submit').click();
    await expectToast(page, 'success');
  });

  test('my onboarding checklist lists tasks and ticking one persists', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/onboarding');
    const list = new DataList(page, 'onboarding-tasks');
    await expect(list.rows.first()).toBeVisible();
    const pending = list.root.locator('[data-testid="row-onboarding-tasks"][data-complete="false"]');
    const pendingBefore = await pending.count();
    if (pendingBefore === 0) {
      // The seeded checklist is already finished (a completed task has no action): it must read as complete, and stay so.
      await expect(list.rows.filter({ has: page.getByTestId('btn-complete-task') })).toHaveCount(0);
      await page.reload();
      await expect(list.rows.first()).toHaveAttribute('data-complete', 'true');
      return;
    }
    const first = pending.first();
    await first.getByTestId('btn-complete-task').click();
    await expect(first).toHaveAttribute('data-complete', 'true');
    await page.reload();
    await expect(pending).toHaveCount(pendingBefore - 1);
  });
});
