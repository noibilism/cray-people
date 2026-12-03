import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay } from '../support/helpers';
import { uniq } from '../support/env';
import { anonApi } from '../support/api';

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

  test('the profile Access tab shows the sign-in state and a copyable invite link @admin', async ({ as }) => {
    const tag = uniq('Access').replace(/[^a-zA-Z]/g, '');
    const hr = await as('amina');
    const person = await createHire(hr.api, tag);
    await open(hr.page, `/admin/people/${person.id}`);
    await hr.page.getByTestId('tab-access').click();
    await expect(hr.page.getByTestId('status-login')).toHaveText(/invited/i);
    await hr.page.getByTestId('btn-generate-invite').click();
    await expect(hr.page.getByTestId('invite-link')).toHaveValue(/\/accept-invite\?token=v1\./);
    await expect(hr.page.getByTestId('invite-expiry')).toContainText(/expires/i);
  });

  test('hire, accept invite, sign in, then revoking access blocks login and ends sessions @admin @security', async ({ as, browser }) => {
    test.setTimeout(120_000);
    const tag = uniq('Blocked').replace(/[^a-zA-Z]/g, '');
    const email = `${tag.toLowerCase()}@cray.test`;
    const password = 'Welcome-Aboard-2026!x'; // must not contain the email name (password policy)
    const hr = await as('amina');
    const person = await createHire(hr.api, tag);

    // 1. the hire got an invited login linked to the person; no password yet
    const detail = await (await hr.api.get(`/admin/people/${person.id}`)).json();
    expect((detail.data ?? detail).login.status).toBe('invited');
    const invite = await hr.api.create<{ invite_link: string; expires_at: string }>(`/admin/people/${person.id}/invite`, {});
    expect(new Date(invite.expires_at).getTime()).toBeGreaterThan(Date.now() + 6 * 24 * 3600_000);

    // 2. the person opens the link in a clean browser and sets a password
    const ctx = await browser.newContext({ baseURL: process.env.WEB_URL });
    const page = await ctx.newPage();
    await page.goto(new URL(invite.invite_link).pathname + new URL(invite.invite_link).search);
    await page.getByLabel('Choose a password').fill(password);
    await page.getByLabel('Confirm new password').fill(password);
    await page.getByTestId('btn-submit').click();
    await expect(page.getByTestId('form-success')).toBeVisible();
    await ctx.close();

    // the link is single use
    const anon = await anonApi('cray');
    const reuse = await anon.post('/auth/password/reset', { token: new URL(invite.invite_link).searchParams.get('token'), password });
    expect(reuse.status()).toBe(400);

    // 3. the new employee can sign in
    const login = await anon.post('/auth/login', { email, password, token_delivery: 'body', tenant: 'cray' });
    expect(login.ok(), await login.text()).toBeTruthy();
    const session = (await login.json()).data ?? (await login.json());
    const token = session.access_token as string;
    expect(token).toBeTruthy();
    const me = await anon.get('/auth/me', { headers: { Authorization: `Bearer ${token}` } });
    expect(me.ok()).toBeTruthy();
    expect(((await me.json()).data ?? (await me.json())).user.employee_id).toBe(person.id);

    // 4. offboard and revoke access
    const off = await hr.api.create<{ id: string }>('/admin/offboarding', { employee_id: person.id, last_day: isoDay(0), reason: 'dismissal' });
    expect((await hr.api.post(`/admin/offboarding/${off.id}/revoke-access`)).ok()).toBeTruthy();

    // the live session is gone, a new login is refused, and the profile says so
    expect((await anon.get('/auth/me', { headers: { Authorization: `Bearer ${token}` } })).status()).toBe(401);
    const again = await anon.post('/auth/login', { email, password, token_delivery: 'body', tenant: 'cray' });
    expect(again.status()).toBe(401);
    const users = await hr.api.list<{ id: string; email: string; status: string }>('/admin/users', { q: tag });
    expect(users.find((x) => x.email === email)?.status).toBe('disabled');
    const after = await (await hr.api.get(`/admin/people/${person.id}`)).json();
    expect((after.data ?? after).login.status).toBe('disabled');

    // 5. the audit trail has the provisioning, invite and revoke entries
    const owner = await as('owner');
    for (const action of ['core.user.provision', 'core.user.invite', 'core.user.access_revoked']) {
      const rows = await owner.api.list<Record<string, unknown>>('/admin/audit', { action, limit: 100 });
      expect(JSON.stringify(rows), action).toContain(users.find((x) => x.email === email)!.id);
    }

    // 6. an old invite cannot bring the access back
    const dead = await anon.post('/auth/password/reset', { token: new URL(invite.invite_link).searchParams.get('token'), password: password + '2' });
    expect(dead.status()).toBe(400);
  });
});
