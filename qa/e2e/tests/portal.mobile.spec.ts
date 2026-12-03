import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm, tiny, workday } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('mobile viewport (iPhone 13) and PWA @mobile', () => {
  test('bottom tab bar replaces the sidebar and navigates @smoke', async ({ as }) => {
    const { page, shell } = await as('tunde');
    await open(page, '/');
    await expect(page.getByTestId('tab-bar')).toBeVisible();
    await expect(page.getByTestId('sidebar')).toBeHidden();
    await shell.tab('time-off').click();
    await expect(page.getByTestId('page-time-off')).toBeVisible();
    await shell.tab('payslips').click();
    await expect(page.getByTestId('page-payslips')).toBeVisible();
  });

  test('no horizontal overflow on core routes @smoke', async ({ as }) => {
    const { page } = await as('tunde');
    for (const r of ['/', '/directory', '/time-off', '/payslips', '/expenses', '/benefits', '/learning', '/devices']) {
      await open(page, r);
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow, `${r} overflows horizontally by ${overflow}px`).toBeLessThanOrEqual(1);
    }
  });

  test('touch targets are at least 44px in the tab bar', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/');
    const boxes = await page.getByTestId('tab-bar').locator('a,button').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height));
    for (const h of boxes) expect(h).toBeGreaterThanOrEqual(44);
  });

  test('PWA manifest is valid and installable metadata is present @smoke', async ({ page, request }) => {
    await page.goto('/login');
    const href = await page.locator('link[rel="manifest"]').getAttribute('href');
    expect(href).toBeTruthy();
    const res = await request.get(new URL(href!, page.url()).toString());
    expect(res.ok()).toBeTruthy();
    const m = await res.json();
    expect(m.name || m.short_name).toBeTruthy();
    expect(m.display).toMatch(/standalone|fullscreen|minimal-ui/);
    expect(m.start_url).toBeTruthy();
    expect(m.icons.some((i: { sizes: string }) => /192/.test(i.sizes))).toBeTruthy();
    expect(m.icons.some((i: { sizes: string }) => /512/.test(i.sizes))).toBeTruthy();
    expect(await page.locator('meta[name="viewport"]').getAttribute('content')).toMatch(/width=device-width/);
  });

  test('service worker registers and the offline shell is served when offline', async ({ as }) => {
    const { page, context } = await as('tunde');
    await open(page, '/');
    await expect.poll(() => page.evaluate(async () => (await navigator.serviceWorker.getRegistration())?.active?.state ?? 'none'), { timeout: 20_000 }).toBe('activated');
    await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller), { timeout: 20_000 }).toBeTruthy().catch(async () => { await page.reload(); });
    await context.setOffline(true);
    await page.goto('/offline').catch(() => undefined);
    await expect(page.getByTestId('page-offline')).toBeVisible();
    await context.setOffline(false);
  });

  test('offline never serves cached private API data to a logged-out user @security', async ({ as }) => {
    const emp = await as('tunde', { fresh: true });
    await open(emp.page, '/payslips');
    await emp.shell.logout();
    await emp.context.setOffline(true);
    await emp.page.goto('/payslips').catch(() => undefined);
    await expect(emp.page.getByTestId('row-payslips')).toHaveCount(0);
    await emp.context.setOffline(false);
  });

  test('leave request flow works on a phone @smoke', async ({ as }) => {
    const note = uniq('mob-leave');
    const start = workday(100 + Math.floor(Math.random() * 30));
    const { page } = await as('tunde');
    await open(page, '/time-off');
    await page.getByTestId('btn-request-leave').click();
    const d = new Dialog(page, 'leave-request');
    await fillForm(d.root, { type: 'annual', start, end: start, reason: note });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await new DataList(page, 'leave-requests').expectRow(note);
  });

  test('expense with camera/receipt upload works on a phone', async ({ as }) => {
    const title = uniq('mob-exp');
    const { page } = await as('tunde');
    await open(page, '/expenses');
    await page.getByTestId('btn-new-claim').click();
    const d = new Dialog(page, 'expense-claim');
    await fillForm(d.root, { category: 'travel', amount: '4000', currency: 'NGN', date: new Date().toISOString().slice(0, 10), description: title });
    await d.root.getByTestId('field-receipt').setInputFiles(tiny.png);
    await d.btn('submit').click();
    await new DataList(page, 'expenses').expectRow(title);
  });

  test('payslip view is readable on a phone @smoke', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/payslips');
    await new DataList(page, 'payslips').rows.first().click();
    await expect(page.getByTestId('payslip-net')).toBeVisible();
  });

  test('admin console is not offered on mobile to employees @security', async ({ as }) => {
    const { page, shell } = await as('tunde');
    await open(page, '/');
    await expect(shell.adminLink).toHaveCount(0);
  });

  test('login works on a phone including MFA for admins @smoke', async ({ page }) => {
    const { uiLogin } = await import('../support/pages');
    await uiLogin(page, 'amina');
    await expect(page.getByTestId('user-menu')).toBeVisible();
  });
});
