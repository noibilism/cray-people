import { expect, Page } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as path from 'node:path';
import type { Api } from './api';
import { backendEnv } from './env';
import { stateDir } from './lock';

/**
 * Career and growth helpers. The demo seed maps nobody to a ladder, so specs map people through the admin API first.
 * Tunde (employee) and Kwame (his manager) are the only demo accounts on one reporting line that can log in, so the
 * employee and manager specs share Tunde's plan. `withTundeLock` serialises them across workers (with a heartbeat so a
 * long test never has its lock treated as stale).
 */

export async function withTundeLock<T>(fn: () => Promise<T>): Promise<T> {
  const dir = path.join(stateDir(), 'cray-qa-lock-career-tunde');
  await expect
    .poll(
      () => {
        try {
          fs.mkdirSync(dir);
          return true;
        } catch {
          try {
            if (Date.now() - fs.statSync(dir).mtimeMs > 30_000) fs.rmdirSync(dir);
          } catch { /* raced */ }
          return false;
        }
      },
      { timeout: 240_000, intervals: [100, 250, 500] },
    )
    .toBe(true);
  const beat = setInterval(() => {
    try { const t = new Date(); fs.utimesSync(dir, t, t); } catch { /* gone */ }
  }, 5_000);
  try {
    return await fn();
  } finally {
    clearInterval(beat);
    try { fs.rmdirSync(dir); } catch { /* already gone */ }
  }
}

interface FamilyRow { id: string; name: string; active: boolean }
interface GradeRow { grade_name: string; levels: { id: string; title: string; rank: number; active: boolean }[] }

export async function ladderIds(hr: Api, family = 'Banking', level = 'Associate'): Promise<{ familyId: string; levelId: string; levelTitle: string }> {
  const fams = await hr.list<FamilyRow>('/admin/career/families');
  const fam = fams.find((f) => f.name === family);
  expect(fam, `family ${family} in the demo seed`).toBeTruthy();
  const grades = await hr.list<GradeRow>('/admin/career/levels', { family_id: fam!.id });
  const lv = grades.flatMap((g) => g.levels).find((l) => l.title === level);
  expect(lv, `level ${level} in the demo seed`).toBeTruthy();
  return { familyId: fam!.id, levelId: lv!.id, levelTitle: lv!.title };
}

/** Tunde's employee id, read from his manager's team list (Tunde reports to Kwame in the demo seed). */
export async function tundeEmployeeId(kwame: Api): Promise<string> {
  const rows = await kwame.list<{ employee_id: string; name: string }>('/team/career');
  const hit = rows.find((r) => r.name === 'Tunde Bello');
  expect(hit, 'Tunde Bello in Kwame\'s team').toBeTruthy();
  return hit!.employee_id;
}

export async function mapEmployee(hr: Api, employeeId: string, family = 'Banking', level = 'Associate'): Promise<void> {
  const ids = await ladderIds(hr, family, level);
  const r = await hr.post('/admin/career/map', { employee_ids: [employeeId], family_id: ids.familyId, level_id: ids.levelId });
  expect(r.ok(), `map -> ${r.status()} ${await r.text()}`).toBeTruthy();
}

interface MyCareer { plan: { goals: { id: string }[] } | null }

function dbUrl(): string {
  if (process.env.QA_DB_URL) return process.env.QA_DB_URL;
  const g = (n: string, d = '') => backendEnv(n) ?? d;
  return `postgresql://${encodeURIComponent(g('DB_USERNAME'))}:${encodeURIComponent(g('DB_PASSWORD'))}@${g('DB_HOST', '127.0.0.1')}:${g('DB_PORT', '5432')}/${g('DB_DATABASE')}`;
}

/**
 * Agreed goals and confirmed check-ins are final through the API (by design), so a rerun on the same database cannot
 * clean them that way. With psql available the plan is dropped so the next call starts a fresh one; without it the
 * specs still run on a fresh database, and a rerun falls back to what the API allows.
 */
function dropPlanWithPsql(tenantSlug: string, employeeId: string): boolean {
  try {
    const sub = `(select id from career_plans where employee_id='${employeeId}')`;
    execFileSync(
      'psql',
      [dbUrl(), '-v', 'ON_ERROR_STOP=1', '-At', '-c',
        `BEGIN; select set_config('app.realm','system',true); select set_config('app.tenant_id',(select id::text from tenants where slug='${tenantSlug}'),true); ` +
        `delete from career_comments where plan_id in ${sub}; delete from career_checkins where plan_id in ${sub}; delete from career_goals where plan_id in ${sub}; ` +
        `delete from career_plans where employee_id='${employeeId}'; COMMIT`],
      { encoding: 'utf8', timeout: 20_000, stdio: ['ignore', 'pipe', 'pipe'] },
    );
    return true;
  } catch {
    return false;
  }
}

/** Put Tunde on a clean slate: mapped, plan started, no goals. Returns after the API agrees. */
export async function resetTunde(hr: Api, tunde: Api, tundeEmployeeId: string): Promise<void> {
  await mapEmployee(hr, tundeEmployeeId);
  dropPlanWithPsql(process.env.QA_TENANT ?? 'cray', tundeEmployeeId);
  let me = ((await (await tunde.get('/me/career')).json()).data ?? {}) as MyCareer;
  if (!me.plan) {
    const c = await tunde.post('/me/career/plan', { status: 'active' });
    expect(c.ok(), `create plan -> ${c.status()} ${await c.text()}`).toBeTruthy();
    me = ((await (await tunde.get('/me/career')).json()).data ?? {}) as MyCareer;
  }
  for (const g of me.plan?.goals ?? []) {
    const d = await tunde.del(`/me/career/plan/goals/${g.id}`);
    expect(d.ok(), `delete goal -> ${d.status()} ${await d.text()} (agreed goals need psql to reset)`).toBeTruthy();
  }
}

/** Collect console errors and failed API calls for the page; call `assertClean()` at the end of a test. */
export function watchPage(page: Page, allow: RegExp[] = []) {
  const problems: string[] = [];
  page.on('console', (m) => {
    if (m.type() !== 'error') return;
    const t = m.text();
    // The browser logs every 4xx/5xx fetch as a console error; failed requests are reported below with their URL.
    if (/Failed to load resource/.test(t)) return;
    if (!allow.some((a) => a.test(t))) problems.push(`console: ${t}`);
  });
  page.on('pageerror', (e) => problems.push(`pageerror: ${e.message}`));
  page.on('response', (r) => {
    const u = r.url();
    if (r.status() >= 400 && u.includes('/api/') && !allow.some((a) => a.test(`${r.status()} ${u}`))) problems.push(`${r.status()} ${r.request().method()} ${u}`);
  });
  return { assertClean: () => expect(problems, problems.join('\n')).toEqual([]) };
}

/** Save a full-page screenshot when CAREER_SHOTS names a directory (used for visual review, not an assertion). */
export async function shot(page: Page, name: string): Promise<void> {
  const dir = process.env.CAREER_SHOTS;
  if (!dir) return;
  fs.mkdirSync(dir, { recursive: true });
  await page.waitForTimeout(250);
  await page.screenshot({ path: path.join(dir, `${name}.png`), fullPage: true });
}

/** Em dashes and en dashes read as machine written; the contract bans them in copy. */
export async function expectNoDashes(page: Page): Promise<void> {
  const text = await page.locator('main').first().innerText().catch(() => page.locator('body').innerText());
  expect(text, 'no em or en dashes in visible copy').not.toMatch(/[–—]/);
}
