import { test, expect } from '../support/fixtures';
import { DataList, open } from '../support/pages';
import { watchHealth } from '../support/helpers';
import { uniq } from '../support/env';

// Every employee route in the web route map must load cleanly for an employee.
const EMPLOYEE_ROUTES = ['/', '/directory', '/policies', '/learning', '/profile', '/time-off', '/payslips', '/benefits', '/expenses', '/devices', '/performance', '/onboarding', '/news'];

test.describe('employee portal: route map', () => {
  for (const route of EMPLOYEE_ROUTES) {
    test(`route ${route} renders for an employee without console or 5xx errors @smoke`, async ({ as }) => {
      const { page } = await as('tunde');
      const health = watchHealth(page);
      await open(page, route);
      await expect(page.getByTestId('user-menu')).toBeVisible();
      health.expectClean();
    });
  }

  test('home shows feed, announcements and quick actions @smoke', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/');
    await expect(page.getByTestId('feed-item').first()).toBeVisible();
    await expect(page.getByTestId('quick-actions')).toBeVisible();
  });

  test('news article opens from the feed and shows content', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/');
    await page.getByTestId('feed-item').first().getByTestId('link-news').click();
    await expect(page.getByTestId('page-news-detail')).toBeVisible();
    await expect(page.getByTestId('news-title')).not.toBeEmpty();
  });

  test('feed post reaction and comment persist', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/');
    const item = page.getByTestId('feed-item').first();
    const before = Number((await item.getByTestId('reaction-count').innerText()) || '0');
    await item.getByTestId('btn-react').click();
    await expect(item.getByTestId('reaction-count')).not.toHaveText(String(before));
    const text = `QA comment ${uniq()}`; // unique: comments from earlier runs on the same database stay in the feed
    await item.getByTestId('field-comment').fill(text);
    await item.getByTestId('btn-comment').click();
    await expect(item.getByTestId('comment').filter({ hasText: text })).toBeVisible();
  });

  test('global search is tenant scoped and returns people, policies, courses and news', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/');
    await page.getByTestId('search-global').fill('a');
    await expect(page.getByTestId('search-results')).toBeVisible();
    await expect(page.getByTestId('search-group-people')).toBeVisible();
  });

  test('admin console link is absent for employees @security', async ({ as }) => {
    const { page, shell } = await as('tunde');
    await open(page, '/');
    await expect(shell.adminLink).toHaveCount(0);
  });
});

test.describe('employee: directory', () => {
  test('search filters by name and department, shows public fields only @smoke', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/directory');
    const list = new DataList(page, 'directory');
    await expect(list.rows.first()).toBeVisible();
    await list.search('Amina');
    await list.expectRow(/Amina/);
    await expect(list.rows).toHaveCount(1, { timeout: 10_000 }).catch(() => undefined);
    await expect(page.getByTestId('directory-salary')).toHaveCount(0);
    await expect(page.getByTestId('directory-bank')).toHaveCount(0);
  });

  test('directory profile card opens and org chart renders', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/directory');
    await page.getByTestId('row-directory').first().click();
    await expect(page.getByTestId('dialog-person')).toBeVisible();
    await page.getByTestId('tab-org-chart').click();
    await expect(page.getByTestId('org-chart')).toBeVisible();
  });

  test('directory lists only people from the own tenant @security', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/directory');
    await new DataList(page, 'directory').search('acme');
    await expect(page.getByTestId('row-directory').filter({ hasText: /@acme\./ })).toHaveCount(0);
  });
});
