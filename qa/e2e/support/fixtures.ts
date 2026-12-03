import { test as base, expect, Browser, BrowserContext, Page } from '@playwright/test';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { Api, apiLogin, cachedApiLogin } from './api';
import { PERSONAS, PersonaKey, authRoot } from './env';
import { Shell, uiLogin } from './pages';
import { withLock } from './lock';

export interface Session {
  key: PersonaKey;
  page: Page;
  context: BrowserContext;
  shell: Shell;
  /** API client authenticated as the same persona (Bearer) for setup and out-of-band assertions. */
  api: Api;
}

interface Fixtures {
  /** Open a browser session as a persona. Default reuses a per-worker cached login; `{fresh:true}` logs in again. */
  as: (key: PersonaKey, opts?: { fresh?: boolean }) => Promise<Session>;
  /** Cached API login for a persona, no browser. */
  apiAs: (key: PersonaKey) => Promise<Api>;
}

interface WorkerFixtures {
  authDir: string;
}

/**
 * A cached browser login is reused only while its 15 min access cookie is still good. After that the web client would
 * refresh, and refresh tokens rotate (a second context replaying the same token revokes the session family, by design),
 * so the cache is rebuilt with a real login instead of letting many contexts refresh one shared token.
 */
const STATE_MAX_AGE_MS = 9 * 60_000;
function isUsable(file: string): boolean {
  try {
    return Date.now() - fs.statSync(file).mtimeMs < STATE_MAX_AGE_MS;
  } catch {
    return false;
  }
}

export const test = base.extend<Fixtures, WorkerFixtures>({
  // Shared per project (not per worker): Playwright restarts workers after failures and MFA codes cannot be replayed,
  // so a persona logs in through the UI once per project run. Cleared by global-setup.
  authDir: [
    async ({}, use, workerInfo) => {
      const dir = path.join(authRoot(), workerInfo.project.name);
      fs.mkdirSync(dir, { recursive: true });
      await use(dir);
    },
    { scope: 'worker' },
  ],

  as: async ({ browser, authDir, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, userAgent }, use) => {
    const opened: BrowserContext[] = [];
    const ctxOpts = { baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, userAgent };

    async function stateFor(b: Browser, key: PersonaKey, fresh: boolean): Promise<string> {
      const file = path.join(authDir, `${key}.json`);
      if (!fresh && isUsable(file)) return file;
      return withLock(`auth-${path.basename(authDir)}-${key}`, async () => {
        if (!fresh && isUsable(file)) return file; // another worker created it while we waited
        const ctx = await b.newContext(ctxOpts);
        const page = await ctx.newPage();
        await uiLogin(page, key);
        const out = fresh ? path.join(authDir, `${key}-${Date.now()}.json`) : `${file}.tmp`;
        await ctx.storageState({ path: out });
        await ctx.close();
        if (!fresh) fs.renameSync(out, file);
        return fresh ? out : file;
      });
    }

    await use(async (key, opts = {}) => {
      const state = await stateFor(browser, key, !!opts.fresh);
      const context = await browser.newContext({ ...ctxOpts, storageState: state });
      opened.push(context);
      const page = await context.newPage();
      const api = await cachedApiLogin(key, authDir, context.request);
      return { key, page, context, shell: new Shell(page), api };
    });
    for (const c of opened) await c.close();
  },

  apiAs: async ({}, use) => {
    const cache = new Map<PersonaKey, Api>();
    await use(async (key) => {
      let a = cache.get(key);
      if (!a) {
        a = await cachedApiLogin(key, path.join(authRoot(), 'api'));
        cache.set(key, a);
      }
      return a;
    });
  },
});

export { expect, PERSONAS };
export type { PersonaKey };
