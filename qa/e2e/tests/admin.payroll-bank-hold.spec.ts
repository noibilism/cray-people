import { execFileSync } from 'node:child_process';
import { test, expect } from '../support/fixtures';
import type { Api } from '../support/api';
import { Dialog, open } from '../support/pages';
import { backendEnv, uniq, PAYROLL_CHECKER, PAYROLL_MAKER, TENANT_CRAY } from '../support/env';
import { expectToast, fillForm, isoDay } from '../support/helpers';

/**
 * Payroll bank hold in the UI (payment-fraud control): a changed account waits 3 working days, a run lists the
 * exceptions, approval needs an acknowledgement, and a pay with held lines pays the rest and can be repeated.
 * Needs psql: the last step moves an account's effective date into the past, which the API deliberately cannot do.
 */

function dbUrl(): string {
  if (process.env.QA_DB_URL) return process.env.QA_DB_URL;
  const g = (n: string, d = '') => backendEnv(n) ?? d;
  return `postgresql://${encodeURIComponent(g('DB_USERNAME'))}:${encodeURIComponent(g('DB_PASSWORD'))}@${g('DB_HOST', '127.0.0.1')}:${g('DB_PORT', '5432')}/${g('DB_DATABASE')}`;
}
function psql(sql: string): string {
  return execFileSync('psql', [dbUrl(), '-v', 'ON_ERROR_STOP=1', '-At', '-c', sql], { encoding: 'utf8', timeout: 20_000, stdio: ['ignore', 'pipe', 'pipe'] }).trim();
}
/** Make every account of an employee effective yesterday (what three working days later looks like). */
function releaseBank(tenantSlug: string, employeeId: string): void {
  psql(`BEGIN; select set_config('app.realm','system',true); select set_config('app.tenant_id',(select id::text from tenants where slug='${tenantSlug}'),true); update employee_bank_accounts set effective_from = current_date - 1 where employee_id='${employeeId}'; COMMIT`);
}

let dbOk = false;
test.beforeAll(() => {
  try {
    psql('select 1');
    dbOk = true;
  } catch {
    dbOk = false;
  }
});
test.beforeEach(() => test.skip(!dbOk, 'database not reachable with psql (set QA_DB_URL or DB_* env)'));

interface Staff {
  id: string;
  first: string;
  last: string;
  full: string;
}

async function hire(api: Api, entity: string, label: string): Promise<Staff> {
  const last = (uniq(label).replace(/[^a-zA-Z]/g, '') || label).slice(0, 14);
  const first = 'Hold';
  const p = await api.create<{ id: string }>('/admin/people', {
    first_name: first,
    last_name: last,
    email: `${last.toLowerCase()}@cray.test`,
    job_title: 'Tester',
    start_date: isoDay(-60),
    entity_id: entity,
  });
  return { id: p.id, first, last, full: `${first} ${last}` };
}

/** Pay group whose pay day is the 1st: this month's run has a pay date in the past, so the reference day is today. */
async function groupAndRun(api: Api, entity: string, staff: Staff[]) {
  const group = await api.create<{ id: string }>('/admin/payroll/pay-groups', { name: uniq('Hold group'), entity, frequency: 'monthly', pay_day: 1 });
  for (const s of staff) {
    const r = await api.call('PUT', `/admin/payroll/profiles/${s.id}`, { data: { pay_group: group.id, gross_minor: 30_000_000 } });
    expect(r.ok(), `profile ${s.full} -> ${r.status()} ${await r.text()}`).toBeTruthy();
  }
  return group.id;
}

async function putBank(api: Api, s: Staff, number: string, bankCode?: string) {
  const r = await api.call('PUT', `/admin/people/${s.id}/bank`, {
    data: { bank_name: 'Access Bank', account_name: `${s.first} ${s.last}`, account_number: number, ...(bankCode ? { bank_code: bankCode } : {}) },
  });
  expect(r.ok(), `bank ${s.full} -> ${r.status()} ${await r.text()}`).toBeTruthy();
}

test.describe('payroll bank hold in the UI', () => {
  test('People: changing a bank shows the pending state and a wrong account name is explained @admin', async ({ as }) => {
    const { page, api } = await as(PAYROLL_MAKER);
    const ent = (await api.list<{ id: string }>('/admin/entities', { limit: 5 }))[0]!;
    const s = await hire(api, ent.id, 'Bk');
    await page.goto(`/admin/people/${s.id}`);
    await page.getByTestId('tab-pay').click();
    const panel = page.getByTestId('panel-pay');
    await panel.getByTestId('btn-add-bank').first().click();
    const d = new Dialog(page, 'bank');
    await expect(d.field('bank_code')).toBeVisible();
    await fillForm(d.root, { bank_name: 'Zenith Bank', bank_code: '057', account_name: 'Somebody Else', account_number: '0011223344' });
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-account_name')).toHaveText("Account name must match the employee's name");
    await fillForm(d.root, { account_name: s.full });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await expect(panel.getByTestId('bank-hold')).toContainText(/change pending until/i);
    await expect(panel.getByTestId('sensitive-bank_account')).toContainText('3344');
    await expect(panel).not.toContainText('0011223344');
  });

  test('a run lists the bank exceptions, approval needs an acknowledgement, pay is partial and repeatable @admin @smoke', async ({ as }) => {
    test.setTimeout(180_000);
    const maker = await as(PAYROLL_MAKER);
    const ent = (await maker.api.list<{ id: string }>('/admin/entities', { limit: 5 }))[0]!;
    const held = await hire(maker.api, ent.id, 'Held'); // first account on hold, no earlier one: not paid
    const paid = await hire(maker.api, ent.id, 'Paid'); // long standing account, then a change: previous account paid
    const group = await groupAndRun(maker.api, ent.id, [held, paid]);
    await putBank(maker.api, paid, '1111111111');
    releaseBank(TENANT_CRAY, paid.id);
    await putBank(maker.api, paid, '2222222222'); // a change: held, 1111 still paid
    await putBank(maker.api, held, '3333333333', '058'); // first account: held, nothing to fall back on

    const period = isoDay(0).slice(0, 7);
    const run = await maker.api.create<{ id: string }>('/admin/payroll/runs', { entity: ent.id, period, pay_group: group });
    for (const step of ['calculate', 'submit']) {
      const r = await maker.api.post(`/admin/payroll/runs/${run.id}/${step}`);
      expect(r.ok(), `${step} -> ${r.status()} ${await r.text()}`).toBeTruthy();
    }

    const checker = await as(PAYROLL_CHECKER);
    const { page } = checker;
    await open(page, `/admin/payroll/runs/${run.id}`);

    // Exceptions panel
    const panel = page.getByTestId('bank-exceptions');
    await expect(panel.getByTestId('exception-headline')).toContainText(/1 line not paid, total .* held/);
    const heldRow = panel.getByTestId('row-bank-exception').filter({ hasText: held.last });
    await expect(heldRow).toHaveAttribute('data-severity', 'blocks_payment');
    await expect(heldRow.getByTestId('exception-severity')).toContainText(/bank on hold/i);
    await expect(heldRow.getByTestId('exception-pending')).toContainText(/3333/);
    await expect(heldRow.getByTestId('exception-paying')).toContainText(/None/);
    const warnRow = panel.getByTestId('row-bank-exception').filter({ hasText: paid.last });
    await expect(warnRow).toHaveAttribute('data-severity', 'warning');
    await expect(warnRow.getByTestId('exception-paying')).toContainText('1111');
    await expect(warnRow.getByTestId('exception-pending')).toContainText('2222');
    await expect(panel).not.toContainText('3333333333');

    // Lines table
    await page.getByRole('searchbox', { name: 'Search employees' }).fill(held.last);
    await expect(page.getByTestId('row-run-line')).toHaveCount(1);
    await expect(page.getByTestId('cell-bank-status')).toContainText('On hold, not paid');
    await page.getByRole('searchbox', { name: 'Search employees' }).fill(paid.last);
    await expect(page.getByTestId('cell-bank-status')).toContainText(/Previous account in use until/);

    // The server refuses an approval without acknowledgement
    const direct = await checker.api.post(`/admin/payroll/runs/${run.id}/approve`);
    expect(direct.status()).toBe(409);
    expect((await direct.json()).error.details.code).toBe('exceptions_unacknowledged');

    // Phone: no sideways scroll, and the controls of the acknowledgement are at least 44px high
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await page.getByTestId('btn-approve').click();
    const ack = new Dialog(page, 'approve-exceptions');
    await ack.expectOpen();
    for (const el of [ack.root.getByLabel('I have reviewed these bank exceptions').locator('xpath=..'), ack.btn('submit'), ack.btn('cancel')]) {
      const box = await el.boundingBox();
      expect(box!.height, 'touch target height').toBeGreaterThanOrEqual(43.5);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await page.setViewportSize({ width: 1440, height: 900 });

    // Approve needs the checkbox
    await expect(ack.root.getByTestId('row-bank-exception')).toHaveCount(2);
    await ack.btn('submit').click();
    await expect(ack.root.getByTestId('error-acknowledge')).toBeVisible();
    await expect(page.getByTestId('status-run')).toHaveText(/pending approval/i);
    await ack.root.getByLabel('I have reviewed these bank exceptions').check();
    await ack.field('note').fill('Checked the new accounts with the employees');
    await ack.btn('submit').click();
    await expect(page.getByTestId('status-run')).toHaveText(/approved/i);
    await expect(page.getByTestId('run-timeline').locator('[data-action="exceptions_acknowledged"]')).toBeVisible();
    await expect(heldRow.getByTestId('exception-ack')).toContainText(/Acknowledged by/);

    // Pay: the payable line is paid, the held one stays
    await page.getByTestId('btn-pay').click();
    await expect(page.getByTestId('pay-held-warning')).toContainText(/1 line/);
    await page.getByTestId('btn-confirm').click();
    await expect(page.getByTestId('held-lines-notice')).toContainText('1 line held; pay again when the account is effective');
    await expect(page.getByTestId('status-run')).toHaveText(/approved/i);
    await expect(page.getByTestId('run-timeline').locator('[data-action="payment_held"]')).toBeVisible();
    await expect(page.getByTestId('btn-pay')).toHaveText(/Pay again/);

    // The account takes effect, pay again
    releaseBank(TENANT_CRAY, held.id);
    await page.getByTestId('btn-pay').click();
    await page.getByTestId('btn-confirm').click();
    await expect(page.getByTestId('status-run')).toHaveText(/paid/i);
    await expect(page.getByTestId('held-lines-notice')).toHaveCount(0);
  });

  test('Pay profiles tab shows what payroll pays today and the pending change @admin', async ({ as }) => {
    const maker = await as(PAYROLL_MAKER);
    const ent = (await maker.api.list<{ id: string }>('/admin/entities', { limit: 5 }))[0]!;
    const s = await hire(maker.api, ent.id, 'Prof');
    await groupAndRun(maker.api, ent.id, [s]);
    await putBank(maker.api, s, '1111111111');
    releaseBank(TENANT_CRAY, s.id);
    await putBank(maker.api, s, '2222222222');
    const { page } = maker;
    await open(page, '/admin/payroll');
    await page.getByTestId('tab-profiles').click();
    await page.getByTestId('list-pay-profiles').or(page.getByTestId('panel-profiles')).first().waitFor();
    await page.getByRole('searchbox', { name: 'Search pay profiles' }).fill(s.last);
    const row = page.getByTestId('row-pay-profile').filter({ hasText: s.last });
    await expect(row.getByTestId('profile-bank-account')).toHaveText('****1111');
    await expect(row.getByTestId('profile-bank-status')).toContainText(/Change pending until .*; payroll still pays \*\*\*\*1111/);
  });
});
