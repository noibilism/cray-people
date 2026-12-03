import { Locator, Page, expect } from '@playwright/test';
import { PERSONAS, PersonaKey, demoPassword } from './env';
import { freshCode } from './totp';

export const tid = (page: Page, id: string): Locator => page.getByTestId(id);

/** Navigate and wait for the route's root marker `page-<slug>` (see qa/TESTIDS.md). */
export async function open(page: Page, route: string): Promise<void> {
  await page.goto(route);
  await expect(page.getByTestId(pageId(route))).toBeVisible();
}

/** `/admin/payroll/runs/123` -> `page-admin-payroll-runs-detail`; `/` -> `page-home`. See TESTIDS.md. */
export function pageId(route: string): string {
  const clean = route.split('?')[0].replace(/^\/+|\/+$/g, '');
  if (!clean) return 'page-home';
  const parts = clean.split('/').map((s) => (/^[0-9a-f-]{8,}$|^\d+$/i.test(s) ? 'detail' : s));
  return `page-${parts.join('-').replace(/-detail-detail/g, '-detail')}`;
}

export class LoginPage {
  constructor(private page: Page) {}
  async goto(platform = false) {
    await this.page.goto(platform ? '/platform/login' : '/login');
    await expect(this.page.getByTestId(platform ? 'page-platform-login' : 'page-login')).toBeVisible();
  }
  async submit(key: PersonaKey) {
    const p = PERSONAS[key];
    const tenant = this.page.getByTestId('field-tenant');
    if (p.tenant && (await tenant.isVisible())) await tenant.fill(p.tenant);
    await this.page.getByTestId('field-email').fill(p.email);
    await this.page.getByTestId('field-password').fill(demoPassword());
    await this.page.getByTestId('btn-login').click();
  }
  async mfa(key: PersonaKey, code?: string) {
    await expect(this.page.getByTestId('field-mfa-code')).toBeVisible();
    const field = this.page.getByTestId('field-mfa-code');
    await field.fill(code ?? (await freshCode(PERSONAS[key].email)));
    await this.page.getByTestId('btn-mfa-verify').click();
    if (code === undefined) {
      // The server may remember a step this process never used (previous run, restart). Replay protection stays on:
      // when the first code is refused, wait for the next TOTP step and submit once more.
      const refused = this.page.getByTestId('form-error').filter({ hasText: /not correct|expired/i });
      const shell = this.page.getByTestId('user-menu');
      const outcome = await Promise.race([
        refused.waitFor({ state: 'visible', timeout: 8_000 }).then(() => 'refused' as const).catch(() => 'pending' as const),
        shell.waitFor({ state: 'visible', timeout: 8_000 }).then(() => 'ok' as const).catch(() => 'pending' as const),
      ]);
      if (outcome === 'refused') {
        await field.fill(await freshCode(PERSONAS[key].email));
        await this.page.getByTestId('btn-mfa-verify').click();
      }
    }
  }
  async error(): Promise<Locator> {
    return this.page.getByTestId('form-error');
  }
}

/** Log in through the real UI, handling MFA when the persona needs it. */
export async function uiLogin(page: Page, key: PersonaKey): Promise<void> {
  const p = PERSONAS[key];
  const lp = new LoginPage(page);
  await lp.goto(p.realm === 'platform');
  await lp.submit(key);
  if (p.mfa) await lp.mfa(key);
  await expect(page.getByTestId('user-menu')).toBeVisible();
}

export class Shell {
  constructor(public page: Page) {}
  nav(slug: string) { return this.page.getByTestId(`nav-${slug}`); }
  tab(slug: string) { return this.page.getByTestId(`tab-${slug}`); }
  get userMenu() { return this.page.getByTestId('user-menu'); }
  get adminLink() { return this.page.getByTestId('nav-admin-console'); }
  get toast() { return this.page.getByTestId('toast'); }
  async expectToast(kind: 'success' | 'error' = 'success', text?: string | RegExp) {
    const t = this.page.locator(`[data-testid="toast"][data-kind="${kind}"]`).first();
    await expect(t).toBeVisible();
    if (text) await expect(t).toContainText(text);
  }
  async logout() {
    await this.userMenu.click();
    await this.page.getByTestId('user-menu-logout').click();
    await expect(this.page.getByTestId('page-login')).toBeVisible();
  }
}

/** Generic list/table helper: `list-<name>`, rows `row-<name>`, search `search-<name>`. */
export class DataList {
  constructor(private page: Page, public name: string) {}
  get root() { return this.page.getByTestId(`list-${this.name}`); }
  get rows() { return this.page.getByTestId(`row-${this.name}`); }
  rowWith(text: string | RegExp) { return this.rows.filter({ hasText: text }); }
  async search(q: string) {
    await this.page.getByTestId(`search-${this.name}`).fill(q);
  }
  async expectRow(text: string | RegExp) { await expect(this.rowWith(text).first()).toBeVisible(); }
  async expectNoRow(text: string | RegExp) { await expect(this.rowWith(text)).toHaveCount(0); }
  async rowAction(text: string | RegExp, action: string) {
    await this.rowWith(text).first().getByTestId(`btn-${action}`).click();
  }
}

export class Dialog {
  constructor(private page: Page, public name: string) {}
  get root() { return this.page.getByTestId(`dialog-${this.name}`); }
  async expectOpen() { await expect(this.root).toBeVisible(); }
  async expectClosed() { await expect(this.root).toBeHidden(); }
  field(n: string) { return this.root.getByTestId(`field-${n}`); }
  btn(n: string) { return this.root.getByTestId(`btn-${n}`); }
}

export const status = (scope: Page | Locator, name: string) => scope.getByTestId(`status-${name}`);
