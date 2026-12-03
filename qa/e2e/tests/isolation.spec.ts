import { test, expect } from '../support/fixtures';
import { anonApi } from '../support/api';
import { DataList, open } from '../support/pages';
import { TENANT_CRAY, TENANT_ACME, uniq } from '../support/env';

const ADMIN_ROUTES = [
  '/admin', '/admin/people', '/admin/onboarding', '/admin/payroll', '/admin/benefits', '/admin/expenses', '/admin/recruitment',
  '/admin/performance', '/admin/courses', '/admin/surveys', '/admin/assets', '/admin/policies', '/admin/integrations',
  '/admin/integrations/access-packs', '/admin/integrations/activity', '/admin/reports', '/admin/reports/payroll-runs',
  '/admin/reports/expenses', '/admin/reports/builder', '/admin/reports/audit-log', '/admin/settings',
];

test.describe('role separation: employee vs admin console @security', () => {
  for (const route of ADMIN_ROUTES) {
    test(`employee cannot open ${route} @smoke`, async ({ as }) => {
      const { page } = await as('tunde');
      const resp = await page.goto(route);
      await expect(page.getByTestId('page-403').or(page.getByTestId('page-login')).or(page.getByTestId('page-home'))).toBeVisible();
      await expect(page.getByTestId('admin-audit-banner')).toHaveCount(0);
      await expect(page.getByTestId('list-people')).toHaveCount(0);
      expect(resp?.status() ?? 200).not.toBe(500);
    });
  }

  test('manager (non-admin) is also kept out of /admin', async ({ as }) => {
    const { page } = await as('kwame');
    await page.goto('/admin/people');
    await expect(page.getByTestId('page-403').or(page.getByTestId('page-home'))).toBeVisible();
    await expect(page.getByTestId('list-people')).toHaveCount(0);
  });

  test('admin UI is never rendered in the employee shell DOM @smoke', async ({ as }) => {
    const { page, shell } = await as('tunde');
    await open(page, '/');
    await expect(shell.adminLink).toHaveCount(0);
    await expect(page.locator('[data-testid^="nav-admin"]')).toHaveCount(0);
    const html = await page.content();
    expect(html).not.toMatch(/href="\/admin/);
  });

  test('admin sees the single Admin console link in the employee portal', async ({ as }) => {
    const { page, shell } = await as('amina');
    await open(page, '/');
    await expect(shell.adminLink).toHaveCount(1);
  });

  test('employee API calls to /admin return 403 for a sample of routes', async ({ as }) => {
    const { api } = await as('tunde');
    for (const p of ['/admin/people', '/admin/payroll/runs', '/admin/audit', '/admin/dashboard', '/admin/users', '/admin/expenses']) {
      expect((await api.get(p)).status(), p).toBe(403);
    }
  });

  test('tenant users cannot reach the platform console @smoke', async ({ as }) => {
    const { page, api } = await as('amina');
    await page.goto('/platform/tenants');
    await expect(page.getByTestId('page-platform-tenants')).toHaveCount(0);
    expect([401, 403, 404]).toContain((await api.get('/platform/tenants')).status());
  });

  test('platform admin cannot use tenant admin endpoints', async ({ as }) => {
    const { api } = await as('super');
    expect([401, 403, 404]).toContain((await api.get('/admin/people')).status());
    expect([401, 403, 404]).toContain((await api.get('/me/payslips')).status());
  });
});

test.describe('cross-tenant isolation (tenant A cray vs tenant B acme) @security', () => {
  test('directory search never returns another tenant people @smoke', async ({ as }) => {
    const cray = await as('tunde');
    const acme = await as('acmeEmployee');
    const mine = await acme.api.list<{ id: string; email?: string }>('/directory', { q: '' });
    const crayRows = await cray.api.list<{ id: string }>('/directory', { q: '', limit: 100 });
    const acmeIds = new Set(mine.map((p) => p.id));
    for (const r of crayRows) expect(acmeIds.has(r.id)).toBe(false);
    expect(mine.length).toBeLessThanOrEqual(12);
  });

  test('IDOR: tenant B admin cannot read tenant A employees, payroll runs, expenses or audit by id', async ({ as }) => {
    const a = await as('amina');
    const b = await as('acmeAdmin');
    const people = await a.api.list<{ id: string }>('/admin/people', { limit: 10 });
    for (const p of people) {
      const r = await b.api.get(`/admin/people/${p.id}`);
      expect([403, 404], `GET /admin/people/${p.id}`).toContain(r.status());
    }
    const fin = await as('ngozi'); // finance holds the payroll and expense permissions; hr_admin does not hold expenses
    const runs = await fin.api.list<{ id: string }>('/admin/payroll/runs', { limit: 5 });
    for (const r of runs) expect([403, 404]).toContain((await b.api.get(`/admin/payroll/runs/${r.id}`)).status());
    const exps = await fin.api.list<{ id: string }>('/admin/expenses', { limit: 5 });
    for (const e of exps) expect([403, 404]).toContain((await b.api.post(`/admin/expenses/${e.id}/approve`)).status());
  });

  test('a tenant A token is rejected on tenant B host/header', async ({ as }) => {
    const a = await as('amina');
    const wrongTenant = await anonApi(TENANT_ACME);
    wrongTenant.token = a.api.token;
    expect([401, 403]).toContain((await wrongTenant.get('/admin/people')).status());
    expect([401, 403]).toContain((await wrongTenant.get('/auth/me')).status());
  });

  test('tenant B cannot see tenant A in global search, reports, counts or exports', async ({ as }) => {
    const b = await as('acmeAdmin');
    const search = JSON.stringify(await (await b.api.get('/search', { params: { q: 'cray' } })).json());
    expect(search).not.toMatch(/@cray\.test/);
    // Tenant B's dashboard must report its own headcount, never tenant A's (derived from A's API, not hard-coded).
    const a = await as('amina');
    const headcountOf = async (api: typeof a.api): Promise<number> => {
      const body = await (await api.get('/admin/dashboard')).json();
      return Number((body.data ?? body).kpis.headcount.value);
    };
    const dash = await (await b.api.get('/admin/dashboard')).json();
    const hcA = await headcountOf(a.api);
    expect(Number((dash.data ?? dash).kpis.headcount.value)).not.toBe(hcA);
    expect(JSON.stringify(dash)).not.toMatch(/@cray\.test/);
    const exp = await b.api.get('/admin/people/export');
    expect(exp.ok()).toBeTruthy();
    expect(await exp.text()).not.toMatch(/@cray\.test/);
  });

  test('public careers is scoped by slug and does not leak other tenant vacancies', async () => {
    const anon = await anonApi();
    const c = await (await anon.get(`/public/${TENANT_CRAY}/vacancies`)).json();
    const a = await (await anon.get(`/public/${TENANT_ACME}/vacancies`)).json();
    const ids = new Set((c.data ?? c).map((v: { id: string }) => v.id));
    for (const v of a.data ?? a) expect(ids.has(v.id)).toBe(false);
  });

  test('UI: the same email in two tenants logs into the correct tenant only', async ({ as }) => {
    const acme = await as('acmeAdmin');
    await open(acme.page, '/admin/people');
    await expect(acme.page.getByTestId('tenant-name')).toContainText(/acme/i);
    await expect(acme.page.getByTestId('row-people').filter({ hasText: /@cray\.test/ })).toHaveCount(0);
  });

  test('file URLs and downloads from tenant A are not retrievable by tenant B', async ({ as }) => {
    const a = await as('ngozi');
    const b = await as('acmeAdmin');
    const runs = await a.api.list<{ id: string }>('/admin/payroll/runs', { limit: 1 });
    test.skip(runs.length === 0, 'no runs');
    const r = await b.api.get(`/admin/payroll/runs/${runs[0].id}/files/bank`);
    expect([403, 404]).toContain(r.status());
    const msg = await r.text();
    expect(msg).not.toMatch(/cray|tenants\/[0-9a-f-]{36}/i); // error messages must not leak tenant ids or names
  });

  test('searching by a unique string created in tenant A is invisible in B', async ({ as }) => {
    const marker = uniq('isolation').replace(/-/g, '');
    const a = await as('amina');
    await a.api.create('/admin/policies', { title: marker, body: 'x', requires_acknowledgement: false, publish: true });
    const b = await as('acmeEmployee');
    const res = JSON.stringify(await (await b.api.get('/search', { params: { q: marker } })).json());
    expect(res).not.toContain(marker);
    await open(b.page, '/policies');
    await new DataList(b.page, 'policies').expectNoRow(marker);
  });
});
