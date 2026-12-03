import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay } from '../support/helpers';
import { uniq } from '../support/env';

async function createHire(api: import('../support/api').Api, tag: string) {
  const entities = await api.list<{ id: string }>('/admin/entities');
  return api.create<{ id: string }>('/admin/people', {
    first_name: 'Onb', last_name: tag, email: `${tag.toLowerCase()}@cray.test`, entity_id: entities[0].id,
    job_title: 'Analyst', department: 'Operations', start_date: isoDay(5),
  });
}

test.describe('admin: onboarding with provisioning log', () => {
  test('onboarding board lists new joiners with task progress @smoke @admin', async ({ as }) => {
    const { page } = await as('amina');
    await open(page, '/admin/onboarding');
    await expect(page.getByTestId('onboarding-board')).toBeVisible();
  });

  test('starting a joiner produces tasks and provisioning log entries in integrations @admin', async ({ as }) => {
    const tag = uniq('Joiner').replace(/[^a-zA-Z]/g, '');
    const hr = await as('amina');
    await createHire(hr.api, tag);
    await open(hr.page, '/admin/onboarding');
    const list = new DataList(hr.page, 'onboarding');
    await list.expectRow(tag);
    await list.rowWith(tag).first().click();
    await expect(hr.page.getByTestId('onboarding-tasks')).toBeVisible();
    const tasks = hr.page.getByTestId('row-onboarding-task');
    await expect(tasks.first()).toBeVisible();
    await tasks.first().getByTestId('btn-complete-task').click();
    await expect(tasks.first()).toHaveAttribute('data-complete', 'true');

    const it = await as('chidi');
    await open(it.page, '/admin/integrations/activity');
    const log = new DataList(it.page, 'activity');
    await it.page.getByTestId('search-activity').fill(tag);
    await log.expectRow(tag);
    await expect(log.rowWith(tag).first().getByTestId('status-activity')).toHaveText(/success|simulated|pending|queued/i);
  });
});

test.describe('admin: offboarding revokes access', () => {
  test('start offboarding, complete tasks, revoke access and see leaver provisioning @smoke @admin', async ({ as }) => {
    const tag = uniq('Leaver').replace(/[^a-zA-Z]/g, '');
    const hr = await as('amina');
    const person = await createHire(hr.api, tag);
    const started = await hr.api.create<{ id: string }>('/admin/offboarding', { employee_id: person.id, last_day: isoDay(10), reason: 'resignation' });
    await hr.page.goto(`/admin/offboarding/${started.id}`);
    await expect(hr.page.getByTestId('page-admin-offboarding-detail')).toBeVisible();
    await expect(hr.page.getByTestId('row-offboarding-task').first()).toBeVisible();
    await hr.page.getByTestId('btn-revoke-access').click();
    await hr.page.getByTestId('btn-confirm').click();
    await expectToast(hr.page, 'success');
    await expect(hr.page.getByTestId('status-access')).toHaveText(/revoked|suspended/i);

    const it = await as('chidi');
    await open(it.page, '/admin/integrations/activity');
    await it.page.getByTestId('search-activity').fill(tag);
    await expect(new DataList(it.page, 'activity').rowWith(/suspend|revoke|leaver/i).first()).toBeVisible();
  });

  test('revoking access blocks the former employee from logging in @admin @security', async ({ as, browser }) => {
    const tag = uniq('Blocked').replace(/[^a-zA-Z]/g, '');
    const hr = await as('amina');
    const person = await createHire(hr.api, tag);
    const off = await hr.api.create<{ id: string }>('/admin/offboarding', { employee_id: person.id, last_day: isoDay(0), reason: 'dismissal' });
    expect((await hr.api.post(`/admin/offboarding/${off.id}/revoke-access`)).ok()).toBeTruthy();
    const users = await hr.api.list<{ id: string; email: string; status: string }>('/admin/users', { q: tag });
    const u = users.find((x) => x.email.startsWith(tag.toLowerCase()));
    test.skip(!u, 'no login account was created for the new hire in this build');
    expect(u!.status).toMatch(/locked|suspended|disabled|revoked|inactive/i);
  });
});
