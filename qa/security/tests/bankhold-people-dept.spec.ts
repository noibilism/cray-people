import { expect, test } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { backendEnv } from '../../e2e/support/env';
import { actor, idem, send, severity } from '../lib/principals';
import type { Actor } from '../lib/principals';

/**
 * Sign-off 2 probes for the new code: payroll bank hold (no way around it, maker-checker on the acknowledgement,
 * replay), new people endpoints (IDOR, permission gating, input checks), department roll-up filters (never widen access).
 */

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
const day = (n: number) => new Date(Date.now() + n * 86400000).toISOString().slice(0, 10);

async function hire(hr: Actor, label: string) {
  const last = (label + Math.random().toString(36).replace(/[^a-z]/g, '')).slice(0, 14);
  const ents = (await (await hr.api.get('/admin/entities', { params: { limit: 5 } })).json()).data;
  const r = await hr.api.post('/admin/people', { first_name: 'Probe', last_name: last, email: `${last.toLowerCase()}@cray.test`, job_title: 'Tester', start_date: day(-60), entity_id: ents[0].id });
  expect(r.ok(), `hire ${r.status()} ${await r.text()}`).toBeTruthy();
  return { id: (await r.json()).data.id as string, name: `Probe ${last}`, entity: ents[0].id as string };
}

function dbUrl(): string {
  if (process.env.QA_DB_URL) return process.env.QA_DB_URL;
  const g = (n: string, d = '') => backendEnv(n) ?? d;
  return `postgresql://${encodeURIComponent(g('DB_USERNAME'))}:${encodeURIComponent(g('DB_PASSWORD'))}@${g('DB_HOST', '127.0.0.1')}:${g('DB_PORT', '5432')}/${process.env.DB_DATABASE ?? g('DB_DATABASE')}`;
}
function psql(sql: string): string {
  return execFileSync('psql', [dbUrl(), '-v', 'ON_ERROR_STOP=1', '-At', '-c', sql], { encoding: 'utf8', timeout: 20_000, stdio: ['ignore', 'pipe', 'pipe'] }).trim();
}

test.describe('Payroll bank hold: no way around it', () => {
  test('concurrent approve and pay: one approval, one payout per employee, a held change is never paid', async () => {
    severity('High', 'double payment; race between calculate, approve and release');
    test.setTimeout(180_000);
    let db = true;
    try { psql('select 1'); } catch { db = false; }
    test.skip(!db, 'psql not reachable');
    const maker = await actor('tenant_owner');
    const checker = await actor('finance');
    const s = await hire(maker, 'Race');
    const group = await maker.api.post('/admin/payroll/pay-groups', { name: 'Probe race ' + Date.now(), entity: s.entity, frequency: 'monthly', pay_day: 1 });
    const gid = (await group.json()).data.id;
    const prof = await maker.api.call('PUT', `/admin/payroll/profiles/${s.id}`, { data: { pay_group: gid, gross_minor: 30_000_000 } });
    expect(prof.ok(), await prof.text()).toBeTruthy();
    const bank = (n: string) => maker.api.call('PUT', `/admin/people/${s.id}/bank`, { data: { bank_name: 'Access Bank', bank_code: '044', account_name: s.name, account_number: n } });
    expect((await bank('1111111111')).ok()).toBeTruthy();
    // what three working days later looks like: the first account is effective
    psql(`BEGIN; select set_config('app.realm','system',true); select set_config('app.tenant_id',(select id::text from tenants where slug='cray'),true); update employee_bank_accounts set effective_from = current_date - 1 where employee_id='${s.id}'; COMMIT`);
    expect((await bank('2222222222')).ok()).toBeTruthy(); // a change after: held, 1111 stays the paying account
    const run = await maker.api.post('/admin/payroll/runs', { entity: s.entity, period: day(0).slice(0, 7), pay_group: gid });
    const rid = (await run.json()).data.id;
    for (const step of ['calculate', 'submit']) expect((await maker.api.post(`/admin/payroll/runs/${rid}/${step}`)).ok()).toBeTruthy();
    const detail = (await (await checker.api.get(`/admin/payroll/runs/${rid}`)).json()).data;
    expect(detail.exception_summary.count).toBe(1); // warning: change pending, paid to the previous account
    expect(detail.exception_summary.excluded_count).toBe(0);
    // five concurrent approvals (each with its own idempotency key): exactly one wins
    const ap = await Promise.all([1, 2, 3, 4, 5].map(() => checker.api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledge_exceptions: true })));
    expect(ap.filter((r) => r.status() === 200).length, ap.map((r) => r.status()).join(',')).toBe(1);
    // the employee changes the account again after approval: the line still pays the calculated, effective account
    expect((await bank('3333333333')).ok()).toBeTruthy();
    // five concurrent pays
    const pay = await Promise.all([1, 2, 3, 4, 5].map(() => checker.api.post(`/admin/payroll/runs/${rid}/pay`, {})));
    expect(pay.filter((r) => r.status() === 200).length, pay.map((r) => r.status()).join(',')).toBe(1);
    const payouts = psql(`BEGIN; select set_config('app.realm','system',true); select set_config('app.tenant_id',(select id::text from tenants where slug='cray'),true); select count(*) from payroll_payouts where run_id='${rid}'; COMMIT`).split('\n').filter((l) => /^\d+$/.test(l));
    expect(payouts[0], 'exactly one payout batch').toBe('1');
    const used = psql(`BEGIN; select set_config('app.realm','system',true); select set_config('app.tenant_id',(select id::text from tenants where slug='cray'),true); select bank_last4 || ':' || pay_status from payroll_lines where run_id='${rid}'; COMMIT`).split('\n').filter((l) => l.includes(':'));
    expect(used, 'the line pays the account effective at calculation, never one still on hold').toEqual(['1111:success']);
    // paying again must not pay again
    const more = await checker.api.post(`/admin/payroll/runs/${rid}/pay`, {});
    expect(more.status()).not.toBe(200);
  });

  test('a first or changed account set through every path is held, approval needs the checker to acknowledge, nothing is paid twice', async () => {
    severity('High', 'payment fraud control; OWASP A01/A04:2025; maker-checker');
    test.setTimeout(180_000);
    const maker = await actor('tenant_owner');
    const checker = await actor('finance');
    const hr = await actor('hr_admin');
    const s = await hire(maker, 'Hold');
    const group = await maker.api.post('/admin/payroll/pay-groups', { name: 'Probe hold ' + Date.now(), entity: s.entity, frequency: 'monthly', pay_day: 1 });
    expect(group.ok(), await group.text()).toBeTruthy();
    const gid = (await group.json()).data.id;

    // 1. the account name check applies on the payroll profile path
    const bad = await maker.api.call('PUT', `/admin/payroll/profiles/${s.id}`, { data: { pay_group: gid, gross_minor: 30_000_000, bank: { bank_name: 'Access Bank', account_name: 'Somebody Else', account_number: '0011223344' } } });
    expect(bad.status(), await bad.text()).toBe(422);

    // 2. a good account through the payroll profile is held (no shortcut around the 3 working days)
    const ok = await maker.api.call('PUT', `/admin/payroll/profiles/${s.id}`, { data: { pay_group: gid, gross_minor: 30_000_000, bank: { bank_name: 'Access Bank', account_name: s.name, account_number: '0011223344' } } });
    expect([200, 201], await ok.text()).toContain(ok.status());
    const prof = (await ok.json()).data;
    expect(prof.bank_on_hold, 'the account written by the payroll profile must be on hold').toBe(true);
    expect(prof.bank_account, 'payroll must not show a held account as the paying account').toBe('');
    expect(JSON.stringify(prof)).not.toContain('0011223344');

    // 3. the same through HR and through the people record: still held, still no number back
    const hrb = await hr.api.call('PUT', `/admin/people/${s.id}/bank`, { data: { bank_name: 'Zenith Bank', account_name: s.name, account_number: '5566778899' } });
    expect(hrb.status(), await hrb.text()).toBe(200);
    const hb = (await hrb.json()).data;
    expect(hb.on_hold).toBe(true);
    expect(JSON.stringify(hb)).not.toContain('5566778899');

    // 4. a run: the held employee is excluded, the checker must acknowledge, the maker can never approve
    const run = await maker.api.post('/admin/payroll/runs', { entity: s.entity, period: day(0).slice(0, 7), pay_group: gid });
    expect(run.ok(), await run.text()).toBeTruthy();
    const rid = (await run.json()).data.id;
    for (const step of ['calculate', 'submit']) {
      const r = await maker.api.post(`/admin/payroll/runs/${rid}/${step}`);
      expect(r.ok(), `${step} ${r.status()} ${await r.text()}`).toBeTruthy();
    }
    const detail = (await (await checker.api.get(`/admin/payroll/runs/${rid}`)).json()).data;
    expect(detail.exception_summary.excluded_count).toBe(1);
    expect(JSON.stringify(detail)).not.toMatch(/0011223344|5566778899/);

    const selfAck = await maker.api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledge_exceptions: true });
    expect([403, 409], 'the maker must not approve even with an acknowledgement: ' + (await selfAck.text())).toContain(selfAck.status());
    expect(selfAck.status()).toBe(403);
    const noAck = await checker.api.post(`/admin/payroll/runs/${rid}/approve`, {});
    expect(noAck.status(), await noAck.text()).toBe(409);
    expect(await noAck.text()).toContain('exceptions_unacknowledged');
    const noAck2 = await checker.api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledge_exceptions: false, note: 'x' });
    expect(noAck2.status()).toBe(409);
    // a user without payroll:approve cannot acknowledge
    const hrApprove = await hr.api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledge_exceptions: true });
    expect(hrApprove.status()).toBe(403);
    const empApprove = await (await actor('employee')).api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledge_exceptions: true });
    expect(empApprove.status()).toBe(403);
    // a forged acknowledgement field is ignored (mass assignment)
    const forged = await checker.api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledged_by: 'x', exceptions: [], acknowledged: true });
    expect([400, 409, 422]).toContain(forged.status());

    const approve = await checker.api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledge_exceptions: true, note: 'probe' });
    expect(approve.status(), await approve.text()).toBe(200);
    // replay: a second approve is refused, no second acknowledgement
    const again = await checker.api.post(`/admin/payroll/runs/${rid}/approve`, { acknowledge_exceptions: true });
    expect(again.status()).toBe(409);

    // 5. pay: the held line is not paid, however often pay is called, and no payout row is created for it
    for (let i = 0; i < 3; i++) {
      const pay = await checker.api.post(`/admin/payroll/runs/${rid}/pay`, {});
      expect(pay.status(), `attempt ${i}: ${await pay.text()}`).toBe(409);
    }
    const after = (await (await checker.api.get(`/admin/payroll/runs/${rid}`)).json()).data;
    expect(after.status).toBe('approved');
    expect(after.payout_status ?? 'none').not.toMatch(/paid|success/);

    // 6. the held account cannot be revealed as if it were the paying one
    const reveal = await maker.api.post(`/admin/payroll/profiles/${s.id}/reveal`, { field: 'bank_account' });
    if (reveal.ok()) expect(JSON.stringify(await reveal.json())).not.toMatch(/0011223344|5566778899/);
  });
});

test.describe('New people endpoints', () => {
  test('document delete, history notes and bank PUT: permission gating, IDOR across tenants, input checks', async () => {
    severity('High', 'OWASP A01:2025 IDOR; function level access control');
    const hr = await actor('hr_admin');
    const owner = await actor('tenant_owner');
    const other = await actor('other_tenant_admin');
    const emp = await actor('employee');
    const fin = await actor('finance');
    const it = await actor('it_admin');
    const a = await hire(owner, 'Idor');
    const b = await hire(owner, 'Idorb');
    const up = await hr.api.call('POST', `/admin/people/${a.id}/documents`, { multipart: { file: { name: 'probe.png', mimeType: 'image/png', buffer: PNG }, type: 'other' } });
    expect(up.status(), await up.text()).toBeLessThan(300);
    const docId = (await up.json()).data.id as string;

    // an employee, finance and IT cannot delete a document, add a note or change a bank
    for (const who of [emp, fin, it]) {
      expect((await send(who.api, 'DELETE', `/admin/people/${a.id}/documents/${docId}`, { headers: idem() })).status(), `${who.name} delete doc`).toBe(403);
      expect((await send(who.api, 'POST', `/admin/people/${a.id}/history`, { data: { note: 'x' }, headers: idem() })).status(), `${who.name} note`).toBe(403);
      expect((await send(who.api, 'PUT', `/admin/people/${a.id}/bank`, { data: { bank_name: 'X Bank', account_name: a.name, account_number: '123456789' }, headers: idem() })).status(), `${who.name} bank`).toBe(403);
    }
    // another tenant, on either host header, cannot touch it
    for (const tenant of ['cray', 'acme']) {
      const prev = other.api.tenant; other.api.tenant = tenant;
      for (const [m, p, d] of [['DELETE', `/admin/people/${a.id}/documents/${docId}`, undefined], ['POST', `/admin/people/${a.id}/history`, { note: 'pwn' }],
        ['PUT', `/admin/people/${a.id}/bank`, { bank_name: 'X Bank', account_name: a.name, account_number: '123456789' }]] as const) {
        const r = await send(other.api, m, p, { data: d, headers: idem() });
        expect([401, 403, 404], `[${tenant}] ${m} ${p} -> ${r.status()}`).toContain(r.status());
      }
      other.api.tenant = prev;
    }
    // the document id is bound to its employee: the wrong employee in the path is a 404 and the document survives
    const wrong = await send(hr.api, 'DELETE', `/admin/people/${b.id}/documents/${docId}`, { headers: idem() });
    expect(wrong.status()).toBe(404);
    expect((await send(hr.api, 'DELETE', `/admin/people/${a.id}/documents/00000000-0000-4000-8000-000000000000`, { headers: idem() })).status()).toBe(404);
    expect((await send(hr.api, 'DELETE', `/admin/people/${a.id}/documents/not-a-uuid`, { headers: idem() })).status()).toBeGreaterThanOrEqual(400);

    // history note input checks
    const note = (data: unknown) => send(hr.api, 'POST', `/admin/people/${a.id}/history`, { data, headers: idem() });
    expect((await note({ note: '' })).status()).toBe(422);
    expect((await note({ note: 'x'.repeat(1001) })).status()).toBe(422);
    expect((await note({ note: 'future', effective: day(5) })).status()).toBe(422);
    expect((await note({ note: 'ancient', effective: '1900-01-01' })).status()).toBe(422);
    expect((await note({ note: 'bad date', effective: '2020-13-45' })).status()).toBe(422);
    const unknown = await note({ note: 'x', kind: 'termination', actor_name: 'Someone Else', state: 'scheduled' });
    expect(unknown.status(), 'unknown fields are refused, a note cannot choose its kind or actor').toBe(422);
    const good = await note({ note: '<img src=x onerror=alert(1)> probe note' });
    expect(good.status(), await good.text()).toBe(201);
    const gj = (await good.json()).data;
    expect(gj.kind, 'a note cannot choose its own kind').toBe('note');
    expect(JSON.stringify(gj)).not.toContain('Someone Else');

    // bank PUT: name check, unknown fields, no number echoed
    const bk = (data: Record<string, unknown>) => send(hr.api, 'PUT', `/admin/people/${a.id}/bank`, { data, headers: idem() });
    expect((await bk({ bank_name: 'Access Bank', account_name: 'Not The Employee', account_number: '1234567890' })).status()).toBe(422);
    expect((await bk({ bank_name: 'Access Bank', account_name: a.name, account_number: '12-34' })).status()).toBe(422);
    const set = await bk({ bank_name: 'Access Bank', account_name: a.name, account_number: '1234567890', effective_from: day(-30), status: 'active', source: 'seed', employee_id: b.id });
    expect([200, 400, 422]).toContain(set.status());
    if (set.status() === 200) {
      const sj = (await set.json()).data;
      expect(sj.on_hold, 'effective_from in the request must not release the hold').toBe(true);
      expect(JSON.stringify(sj)).not.toContain('1234567890');
    }
    const detailB = (await (await hr.api.get(`/admin/people/${b.id}`)).json()).data;
    expect(detailB.pay?.bank_name ?? null, 'a body employee_id must not redirect the bank to another employee').toBeNull();
  });
});

test.describe('Department roll-up filters never widen access', () => {
  test('include_descendants only narrows within the caller scope and tenant', async () => {
    severity('High', 'OWASP A01:2025; roll-up filters are filters, not grants');
    const hr = await actor('hr_admin');
    const other = await actor('other_tenant_admin');
    const mgr = await actor('manager');
    const emp = await actor('employee');
    const tree = (await (await hr.api.get('/admin/departments', { params: { limit: 50 } })).json()).data as Array<{ id: string }>;
    test.skip(tree.length === 0, 'no departments');
    const rootId = tree[0].id;
    // bad values are validation errors, not silently true
    for (const v of ['banana', "1;drop table departments", '2']) {
      const r = await hr.api.get('/admin/people', { params: { department: rootId, include_descendants: v } });
      expect(r.status(), `include_descendants=${v}`).toBe(422);
    }
    // a foreign tenant id as the department filter gives nothing, with or without roll-up
    other.api.tenant = 'acme';
    for (const incl of ['true', 'false']) {
      const r = await other.api.get('/admin/people', { params: { department: rootId, include_descendants: incl } });
      expect(r.status()).toBe(200);
      expect((await r.json()).data, 'foreign department id must match nothing').toHaveLength(0);
    }
    other.api.tenant = 'cray';
    // the roll-up never returns more than the unfiltered list for the same caller
    const all: Array<{ id: string }> = [];
    for (let page = 1; page <= 20; page++) {
      const r = (await (await hr.api.get('/admin/people', { params: { limit: 100, page } })).json()).data as Array<{ id: string }>;
      all.push(...r);
      if (r.length < 100) break;
    }
    const rolled = (await (await hr.api.get('/admin/people', { params: { department: rootId, include_descendants: 'true', limit: 100 } })).json()).data as Array<{ id: string }>;
    const ids = new Set(all.map((x) => x.id));
    for (const r of rolled) expect(ids.has(r.id)).toBe(true);
    // people without people:read get the same refusal whatever the filter says
    for (const who of [mgr, emp]) {
      const r = await who.api.get('/admin/people', { params: { department: rootId, include_descendants: 'true' } });
      expect(r.status(), `${who.name}`).toBe(403);
    }
    // injection in the department filter is a parameter, never SQL
    const inj = await hr.api.get('/admin/people', { params: { department: "x' OR '1'='1", include_descendants: 'true' } });
    expect(inj.status()).toBe(200);
    expect((await inj.json()).data).toHaveLength(0);
    // other roll-up consumers
    for (const p of ['/admin/payroll/runs', '/admin/expenses', '/admin/recruitment/vacancies']) {
      const r = await (await actor('tenant_owner')).api.get(p, { params: { department: rootId, include_descendants: 'zzz' } });
      expect([200, 400, 422], `${p} -> ${r.status()}`).toContain(r.status());
      expect(r.status()).toBeLessThan(500);
    }
  });
});
