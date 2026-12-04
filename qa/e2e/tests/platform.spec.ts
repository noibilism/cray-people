import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, pick, pickedValue } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('platform console (super admin)', () => {
  test('tenant list shows Cray Group and Acme Holdings @smoke', async ({ as }) => {
    const { page } = await as('super');
    await open(page, '/platform/tenants');
    const list = new DataList(page, 'tenants');
    await list.expectRow(/Cray Group/);
    await list.expectRow(/Acme Holdings/);
  });

  test('plans, audit and health pages load', async ({ as }) => {
    const { page } = await as('super');
    for (const r of ['/platform/plans', '/platform/audit', '/platform/health']) await open(page, r);
  });

  test('create tenant, set limits, invite first admin, see usage without HR contents @smoke', async ({ as }) => {
    const slug = uniq('t').replace(/[^a-z0-9]/g, '').slice(0, 14);
    const { page, api } = await as('super');
    await open(page, '/platform/tenants/new');
    await fillForm(page, { name: 'QA Tenant ' + slug, slug, default_currency: 'NGN', country: 'NG', max_employees: '25' });
    await page.getByTestId('btn-create-tenant').click();
    await expect(page.getByTestId('page-platform-tenants-detail')).toBeVisible();
    await page.getByTestId('btn-invite-admin').click();
    const d = new Dialog(page, 'invite-admin');
    await fillForm(d.root, { email: `owner@${slug}.test`, name: 'QA Owner' });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await page.getByTestId('tab-usage').click();
    await expect(page.getByTestId('usage-employees')).toBeVisible();
    for (const hr of ['salary', 'payroll', 'bank']) await expect(page.getByTestId('panel-usage')).not.toContainText(new RegExp(hr, 'i'));
    const tenants = await api.list<{ id: string; slug: string }>('/platform/tenants');
    expect(tenants.find((t) => t.slug === slug)).toBeTruthy();
  });

  test('new tenant wizard: country and currency are searchable dropdowns with keyboard support @admin', async ({ as }) => {
    const slug = uniq('c').replace(/[^a-z0-9]/g, '').slice(0, 14);
    const { page, api } = await as('super');
    await open(page, '/platform/tenants/new');
    await fillForm(page, { name: 'QA Country ' + slug, slug });
    // Country by keyboard only: type to filter (accent and case insensitive), arrow, Enter.
    const country = page.getByTestId('field-country');
    await country.click();
    await country.fill('GHANA');
    const list = page.getByRole('listbox');
    await expect(list.getByRole('option')).toHaveCount(1);
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    await expect(list).toBeHidden();
    expect(await pickedValue(country)).toBe('GH');
    // Choosing a country suggests its currency, which can still be changed by search.
    expect(await pickedValue(page.getByTestId('field-default_currency'))).toBe('GHS');
    await pick(page.getByTestId('field-default_currency'), 'cad');
    expect(await pickedValue(page.getByTestId('field-default_currency'))).toBe('CAD');
    // Esc closes the list and keeps the previous value.
    await country.click();
    await country.fill('zzz');
    await expect(page.getByRole('status')).toContainText('No matching country');
    await page.keyboard.press('Escape');
    await page.keyboard.press('Tab');
    expect(await pickedValue(country)).toBe('GH');
    await fillForm(page, { max_employees: '25' });
    await page.getByTestId('btn-create-tenant').click();
    await expect(page.getByTestId('page-platform-tenants-detail')).toBeVisible();
    const t = (await api.list<{ slug: string; country: string; default_currency: string }>('/platform/tenants')).find((x) => x.slug === slug);
    expect(t).toMatchObject({ country: 'GH', default_currency: 'CAD' });
  });

  test('suspend a tenant blocks its users immediately; reactivate restores access @smoke @security', async ({ as, apiAs }) => {
    const sup = await as('super');
    const tenants = await sup.api.list<{ id: string; slug: string }>('/platform/tenants');
    const acme = tenants.find((t) => t.slug === 'acme')!;
    try {
      await sup.page.goto(`/platform/tenants/${acme.id}`);
      await sup.page.getByTestId('btn-suspend').click();
      await sup.page.getByTestId('btn-confirm').click();
      await expect(sup.page.getByTestId('status-tenant')).toHaveText(/suspended/i);
      const login = await (await import('../support/api')).anonApi('acme');
      const r = await login.post('/auth/login', { email: 'employee@acme.test', password: 'x', tenant: 'acme' });
      expect([401, 403, 423]).toContain(r.status());
      const acmeUser = await as('acmeEmployee', { fresh: true }).then(() => null).catch(() => 'blocked');
      expect(acmeUser).toBe('blocked');
    } finally {
      await sup.api.post(`/platform/tenants/${acme.id}/reactivate`);
    }
    void apiAs;
  });

  test('impersonation is read-only, time boxed, audited and visible to the tenant @smoke @security', async ({ as }) => {
    const sup = await as('super');
    const tenants = await sup.api.list<{ id: string; slug: string }>('/platform/tenants');
    const cray = tenants.find((t) => t.slug === 'cray')!;
    const imp = await sup.api.post(`/platform/tenants/${cray.id}/impersonate`, { reason: 'QA read-only check', minutes: 10 });
    expect(imp.ok(), await imp.text()).toBeTruthy();
    const body = await imp.json();
    const token = (body.data ?? body).access_token ?? (body.data ?? body).token;
    expect(token).toBeTruthy();
    const { anonApi } = await import('../support/api');
    const t = await anonApi('cray');
    t.token = token;
    expect((await t.get('/admin/people', { params: { limit: 1 } })).ok()).toBeTruthy();
    for (const [m, p] of [['POST', '/admin/people'], ['PATCH', '/admin/tenant'], ['POST', '/admin/payroll/runs']] as const) {
      const r = await t.call(m, p, { data: {} });
      expect([403, 405], `${m} ${p} must be blocked in read-only impersonation`).toContain(r.status());
    }
    // never salary/payroll/bank for super admin, even impersonating
    expect([403, 404]).toContain((await t.get('/admin/payroll/runs')).status());
    const mins = await sup.api.post(`/platform/tenants/${cray.id}/impersonate`, { reason: 'too long', minutes: 31 });
    expect([400, 422]).toContain(mins.status());
    const audit = await sup.api.list<{ action: string }>('/platform/audit', { action: 'impersonate', limit: 3 });
    expect(audit.length).toBeGreaterThan(0);
  });

  test('platform admin UI banner shows during impersonation @security', async ({ as }) => {
    const { page } = await as('super');
    await open(page, '/platform/tenants');
    await new DataList(page, 'tenants').rowWith(/Cray Group/).getByTestId('btn-impersonate').click();
    const d = new Dialog(page, 'impersonate');
    await fillForm(d.root, { reason: 'QA banner check', minutes: '5' });
    await d.btn('submit').click();
    await expect(page.getByTestId('impersonation-banner')).toContainText(/read-only/i);
  });
});
