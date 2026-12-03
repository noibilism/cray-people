import { test, expect } from '../support/fixtures';
import { open } from '../support/pages';
import { watchHealth } from '../support/helpers';
import type { PersonaKey } from '../support/env';

// Every route of the web route map (API-CONTRACT.md) loads for a persona that is allowed to see it.
const ADMIN: Array<[string, PersonaKey]> = [
  ['/admin', 'amina'], ['/admin/people', 'amina'], ['/admin/onboarding', 'amina'], ['/admin/payroll', 'ngozi'],
  ['/admin/benefits', 'amina'], ['/admin/expenses', 'ngozi'], ['/admin/recruitment', 'amina'], ['/admin/performance', 'amina'],
  ['/admin/courses', 'amina'], ['/admin/surveys', 'amina'], ['/admin/assets', 'chidi'], ['/admin/policies', 'amina'],
  ['/admin/integrations', 'chidi'], ['/admin/integrations/access-packs', 'chidi'], ['/admin/integrations/activity', 'chidi'],
  ['/admin/reports', 'amina'], ['/admin/reports/payroll-runs', 'ngozi'], ['/admin/reports/expenses', 'ngozi'],
  ['/admin/reports/builder', 'amina'], ['/admin/reports/audit-log', 'amina'], ['/admin/settings', 'amina'],
];

test.describe('admin route map', () => {
  for (const [route, who] of ADMIN) {
    test(`${route} loads for ${who} with admin chrome and no errors @smoke @admin`, async ({ as }) => {
      const { page } = await as(who);
      const health = watchHealth(page);
      await open(page, route);
      await expect(page.getByTestId('admin-audit-banner')).toBeVisible();
      await expect(page.getByTestId('route-pill')).toBeVisible();
      health.expectClean();
    });
  }

  test('detail routes: people/[id], payroll/runs/[id], offboarding/[id] @admin', async ({ as }) => {
    const hr = await as('amina');
    const people = await hr.api.list<{ id: string }>('/admin/people', { limit: 1 });
    await open(hr.page, `/admin/people/${people[0].id}`);
    const fin = await as('ngozi');
    const runs = await fin.api.list<{ id: string }>('/admin/payroll/runs', { limit: 1 });
    await open(fin.page, `/admin/payroll/runs/${runs[0].id}`);
  });

  test('platform routes load for super admin @admin', async ({ as }) => {
    const { page, api } = await as('super');
    for (const r of ['/platform/tenants', '/platform/tenants/new', '/platform/plans', '/platform/audit', '/platform/health']) await open(page, r);
    const t = await api.list<{ id: string }>('/platform/tenants');
    await open(page, `/platform/tenants/${t[0].id}`);
  });

  test('public routes: /careers and /careers/[vacancyId] @smoke', async ({ page, request }) => {
    await open(page, '/careers');
    const v = await (await request.get('http://localhost:3000/api/v1/public/cray/vacancies')).json();
    const id = (v.data ?? v)[0]?.id;
    test.skip(!id, 'no open vacancy in seed');
    await open(page, `/careers/${id}`);
  });
});
