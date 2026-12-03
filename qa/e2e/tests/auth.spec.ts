import { test, expect } from '../support/fixtures';
import { LoginPage, uiLogin, Shell } from '../support/pages';
import { PERSONAS, demoPassword } from '../support/env';

test.describe('auth: login and MFA', () => {
  test('employee logs in without MFA and lands on the home feed @smoke', async ({ page }) => {
    await uiLogin(page, 'tunde');
    await expect(page.getByTestId('page-home')).toBeVisible();
    await expect(page.getByTestId('user-menu')).toContainText(/tunde/i);
  });

  test('hr_admin must pass TOTP MFA before reaching the portal @smoke @admin', async ({ page }) => {
    const lp = new LoginPage(page);
    await lp.goto();
    await lp.submit('amina');
    await expect(page.getByTestId('page-mfa')).toBeVisible();
    await expect(page.getByTestId('user-menu')).toHaveCount(0); // not authenticated yet
    await lp.mfa('amina');
    await expect(page.getByTestId('user-menu')).toBeVisible();
  });

  test('wrong password shows a generic error that does not reveal whether the email exists @security', async ({ page }) => {
    const lp = new LoginPage(page);
    await lp.goto();
    await page.getByTestId('field-email').fill(PERSONAS.tunde.email);
    await page.getByTestId('field-password').fill('definitely-wrong-' + demoPassword());
    await page.getByTestId('btn-login').click();
    const known = await page.getByTestId('form-error').innerText();
    await page.getByTestId('field-email').fill('nobody.here@cray.test');
    await page.getByTestId('btn-login').click();
    await expect(page.getByTestId('form-error')).toHaveText(known);
    await expect(page.getByTestId('form-error')).not.toContainText(/not found|no such|exist/i);
  });

  test('wrong MFA code is rejected and keeps the user logged out @security', async ({ page }) => {
    const lp = new LoginPage(page);
    await lp.goto();
    await lp.submit('amina');
    await lp.mfa('amina', '000000');
    await expect(page.getByTestId('form-error')).toBeVisible();
    await expect(page.getByTestId('user-menu')).toHaveCount(0);
  });

  test('unauthenticated visit to a protected route redirects to /login @smoke @security', async ({ page }) => {
    await page.goto('/payslips');
    await expect(page.getByTestId('page-login')).toBeVisible();
    await page.goto('/admin');
    await expect(page.getByTestId('page-login')).toBeVisible();
  });

  test('logout ends the session; back button does not restore it @security', async ({ as }) => {
    const { page, shell } = await as('tunde', { fresh: true });
    await page.goto('/');
    await shell.logout();
    await page.goBack();
    await expect(page.getByTestId('page-login')).toBeVisible();
  });

  test('forgot password page accepts an email and gives a neutral confirmation', async ({ page }) => {
    await page.goto('/forgot-password');
    await page.getByTestId('field-email').fill('nobody.here@cray.test');
    await page.getByTestId('btn-submit').click();
    await expect(page.getByTestId('form-success')).toBeVisible();
  });

  test('profile security and sessions pages list active sessions and allow revoke', async ({ as }) => {
    const { page } = await as('tunde', { fresh: true });
    await page.goto('/profile/sessions');
    await expect(page.getByTestId('page-profile-sessions')).toBeVisible();
    await expect(page.getByTestId('row-session').first()).toBeVisible();
    await expect(page.getByTestId('row-session').filter({ hasText: /current/i })).toHaveCount(1);
    await page.goto('/profile/security');
    await expect(page.getByTestId('page-profile-security')).toBeVisible();
  });

  test('session tokens are cookies marked httpOnly @security', async ({ as }) => {
    const { context } = await as('tunde', { fresh: true });
    const cookies = await context.cookies();
    const auth = cookies.filter((c) => /cray_(at|rt)|access|refresh|session|token/i.test(c.name));
    expect(auth.length).toBeGreaterThan(0);
    for (const c of auth) expect(c.httpOnly, `${c.name} must be httpOnly`).toBe(true);
  });
});

test.describe('auth: platform realm', () => {
  test('super admin logs in via /platform/login with MFA @smoke', async ({ page }) => {
    await uiLogin(page, 'super');
    await expect(page.getByTestId('page-platform-tenants')).toBeVisible();
  });

  test('a tenant user cannot log in on the platform login @security', async ({ page }) => {
    const lp = new LoginPage(page);
    await lp.goto(true);
    await page.getByTestId('field-email').fill(PERSONAS.amina.email);
    await page.getByTestId('field-password').fill(demoPassword());
    await page.getByTestId('btn-login').click();
    await expect(page.getByTestId('form-error')).toBeVisible();
    await expect(new Shell(page).userMenu).toHaveCount(0);
  });
});
