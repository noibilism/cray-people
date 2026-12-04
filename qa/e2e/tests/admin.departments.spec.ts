import { Page, expect } from '@playwright/test';
import { test } from '../support/fixtures';
import { Api } from '../support/api';
import { Dialog, open } from '../support/pages';
import { expectToast, fillForm, pick } from '../support/helpers';
import { uniq } from '../support/env';

interface Dept {
  id: string;
  code: string;
  name: string;
  parent_id: string | null;
  path: string;
  depth: number;
  child_count: number;
  employee_count: number;
  employee_count_total: number;
}

const makeDept = (api: Api, name: string, parent?: string) =>
  api.create<Dept>('/admin/departments', { name, code: uniq('QD').toUpperCase().replace(/[^A-Z0-9]/g, ''), ...(parent ? { parent_id: parent } : {}) });
const getDept = async (api: Api, id: string) => {
  const r = await api.get(`/admin/departments/${id}`);
  return r.ok() ? ((await r.json()).data as Dept) : null;
};
const nodeRow = (page: Page, id: string) => page.locator(`[data-testid="row-departments"][data-id="${id}"]`);

async function openDepartments(page: Page) {
  await open(page, '/admin/settings');
  await page.getByTestId('tab-entities').click();
  await page.getByRole('button', { name: 'Departments' }).click();
  await expect(page.getByTestId('departments-tree')).toBeVisible();
}

test.describe('admin: departments hierarchy', () => {
  test('add a sub department under a selected department @admin', async ({ as }) => {
    const { page, api } = await as('owner');
    const parent = await makeDept(api, uniq('Parent'));
    const name = uniq('Child');
    const code = uniq('QC').toUpperCase().replace(/[^A-Z0-9]/g, '');
    try {
      await openDepartments(page);
      await page.getByTestId('search-departments').fill(parent.name);
      await nodeRow(page, parent.id).click();
      await expect(page.getByTestId('department-path')).toHaveText(parent.path);
      await page.getByTestId('btn-add-subdepartment').click();
      const d = new Dialog(page, 'department');
      await d.expectOpen();
      // The parent is preselected.
      expect(await d.field('parent_id').getAttribute('data-value')).toBe(parent.id);
      await fillForm(d.root, { name, code });
      await d.btn('submit').click();
      await expectToast(page, 'success');
      await expect(nodeRow(page, parent.id)).toHaveAttribute('aria-expanded', 'true');
      await expect(page.getByTestId('row-departments').filter({ hasText: name })).toHaveAttribute('aria-level', '2');
      const list = await api.list<Dept>('/admin/departments', { q: name });
      expect(list).toHaveLength(1);
      expect(list[0]).toMatchObject({ parent_id: parent.id, path: `${parent.name} / ${name}`, depth: 2 });
    } finally {
      const kids = await api.list<Dept>('/admin/departments', { parent_id: parent.id });
      for (const k of kids) await api.del(`/admin/departments/${k.id}`);
      await api.del(`/admin/departments/${parent.id}`);
    }
  });

  test('move a department with its whole subtree and keep invalid targets out of the picker @admin', async ({ as }) => {
    const { page, api } = await as('owner');
    const a = await makeDept(api, uniq('MoveA'));
    const a1 = await makeDept(api, uniq('MoveA1'), a.id);
    const a2 = await makeDept(api, uniq('MoveA2'), a1.id);
    const b = await makeDept(api, uniq('MoveB'));
    try {
      await openDepartments(page);
      await page.getByTestId('search-departments').fill(a.name);
      await nodeRow(page, a.id).click();
      await page.getByTestId('btn-move-department').click();
      const d = new Dialog(page, 'move-department');
      await d.expectOpen();
      const combo = d.field('parent_id');
      await combo.click();
      await combo.fill('Move');
      const offered = await page.getByRole('option').evaluateAll((els) => els.map((e) => e.getAttribute('data-value')));
      expect(offered).toContain(b.id);
      // Not itself, not anything below it.
      for (const bad of [a.id, a1.id, a2.id]) expect(offered).not.toContain(bad);
      await page.getByRole('option').filter({ hasText: b.name }).first().click();
      await d.btn('submit').click();
      await expectToast(page, 'success');
      await expect(d.root).toBeHidden();
      // The server moved the subtree: every path was rewritten.
      expect((await getDept(api, a.id))!.path).toBe(`${b.name} / ${a.name}`);
      expect((await getDept(api, a1.id))!.path).toBe(`${b.name} / ${a.name} / ${a1.name}`);
      expect((await getDept(api, a2.id))!.path).toBe(`${b.name} / ${a.name} / ${a1.name} / ${a2.name}`);
      // And the screen shows it without a reload.
      await page.getByTestId('search-departments').fill(a2.name);
      await expect(page.getByTestId('row-departments').filter({ hasText: a2.name })).toHaveAttribute('aria-level', '4');
    } finally {
      for (const id of [a2.id, a1.id, a.id, b.id]) await api.del(`/admin/departments/${id}`);
    }
  });

  test('delete a department that has sub departments by moving them to another one @admin', async ({ as }) => {
    const { page, api } = await as('owner');
    const doomed = await makeDept(api, uniq('Doomed'));
    const child = await makeDept(api, uniq('Orphan'), doomed.id);
    const target = await makeDept(api, uniq('Target'));
    try {
      await openDepartments(page);
      await page.getByTestId('search-departments').fill(doomed.name);
      await nodeRow(page, doomed.id).click();
      await page.getByTestId('btn-delete-department').click();
      const d = page.getByTestId('dialog-delete-department');
      await d.getByTestId('btn-confirm').click();
      // The server refuses (409): the dialog explains why and asks where they go.
      await expect(d.getByTestId('delete-blockers')).toContainText('1 sub department');
      // The department and its subtree are not offered as a destination.
      const combo = d.getByTestId('field-reassign_to');
      await combo.click();
      await combo.fill('Target');
      const offered = await page.getByRole('option').evaluateAll((els) => els.map((e) => e.getAttribute('data-value')));
      expect(offered).toContain(target.id);
      expect(offered).not.toContain(doomed.id);
      expect(offered).not.toContain(child.id);
      await page.getByRole('option').filter({ hasText: target.name }).first().click();
      await d.getByTestId('btn-confirm').click();
      await expectToast(page, 'success');
      expect(await getDept(api, doomed.id)).toBeNull();
      const moved = await getDept(api, child.id);
      expect(moved).toMatchObject({ parent_id: target.id, path: `${target.name} / ${child.name}` });
    } finally {
      for (const id of [child.id, doomed.id, target.id]) await api.del(`/admin/departments/${id}`);
    }
  });

  test('people filter by department includes sub departments and can switch to the exact match @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    // A seeded department that has people below it, so the two modes differ.
    const all = await api.list<Dept>('/admin/departments', { limit: 100, sort: 'path' });
    const root = all.find((d) => d.child_count > 0 && d.employee_count_total > d.employee_count);
    test.skip(!root, 'the seed has no department with people in its sub departments');
    const total = async (include: boolean) => {
      const r = await api.get('/admin/people', { params: { department: root!.id, include_descendants: include, limit: 1 } });
      expect(r.ok()).toBeTruthy();
      return (await r.json()).page.total as number;
    };
    const rolled = await total(true);
    const exact = await total(false);
    expect(rolled).toBeGreaterThan(exact);

    await open(page, '/admin/people');
    await pick(page.getByTestId('filter-department'), root!.path);
    await expect(page.getByTestId('toggle-include-sub')).toBeChecked();
    await expect(page.getByText(new RegExp(`Showing \\d+ of ${rolled}\\b`))).toBeVisible();
    // Rows show the department path of each person.
    await expect(page.getByTestId('row-people').first()).toContainText(root!.name);

    await page.getByTestId('toggle-include-sub').uncheck();
    if (exact > 0) await expect(page.getByText(new RegExp(`Showing \\d+ of ${exact}\\b`))).toBeVisible();
    else await expect(page.getByText('No one matches these filters')).toBeVisible();
  });

  test('directory department filter rolls up to sub departments @employee', async ({ as }) => {
    const { page, api } = await as('tunde');
    const dir = await api.get('/directory', { params: { limit: 1 } });
    const facets = ((await dir.json()).facets?.departments ?? []) as { id: string; name: string; path: string; depth: number; code: string; parent_id: string | null }[];
    expect(facets.length).toBeGreaterThan(0);
    expect(facets[0]).toMatchObject({ id: expect.any(String), name: expect.any(String), code: expect.any(String), path: expect.any(String), depth: expect.any(Number) });
    // The directory has no total: count by reading the page. Pick a department whose roll up fits one screen (50 rows).
    const count = async (id: string, include: boolean) =>
      ((await (await api.get('/directory', { params: { dept: id, include_descendants: include, limit: 100 } })).json()).data as unknown[]).length;
    let root: (typeof facets)[number] | undefined;
    let rolled = 0;
    let exact = 0;
    for (const f of facets.filter((x) => facets.some((g) => g.path.startsWith(`${x.path} / `)))) {
      rolled = await count(f.id, true);
      exact = await count(f.id, false);
      if (rolled > exact && rolled > 0 && rolled < 50) {
        root = f;
        break;
      }
    }
    test.skip(!root, 'no department with people in its sub departments in the directory');
    await open(page, '/directory');
    await pick(page.getByTestId('filter-dept'), root!.path);
    await expect(page.getByTestId('toggle-include-sub')).toBeChecked();
    await expect(page.getByTestId('row-directory')).toHaveCount(rolled);
    await page.getByTestId('toggle-include-sub').uncheck();
    if (exact > 0) await expect(page.getByTestId('row-directory')).toHaveCount(exact);
    else await expect(page.getByText('No one matches those filters')).toBeVisible();
  });
});
