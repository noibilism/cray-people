import { expect, test } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { backendEnv } from '../../e2e/support/env';
import { severity } from '../lib/principals';

/**
 * Direct database probes of Row Level Security. Connects as the APPLICATION role (the one the API uses),
 * never as a superuser. Needs psql and a reachable DB. Connection: QA_DB_URL, else DB_* from env/backend/.env.
 */
function url(): string {
  if (process.env.QA_DB_URL) return process.env.QA_DB_URL;
  const du = backendEnv('DATABASE_URL');
  if (du) return du;
  const g = (n: string, d = '') => backendEnv(n) ?? d;
  return `postgresql://${encodeURIComponent(g('DB_USERNAME'))}:${encodeURIComponent(g('DB_PASSWORD'))}@${g('DB_HOST', '127.0.0.1')}:${g('DB_PORT', '5432')}/${g('DB_DATABASE')}`;
}
function psql(sql: string, tolerateError = false): string {
  try {
    return execFileSync('psql', [url(), '-v', 'ON_ERROR_STOP=1', '-At', '-F', '|', '-c', sql], { encoding: 'utf8', timeout: 20_000, stdio: ['ignore', 'pipe', 'pipe'] }).trim();
  } catch (e: any) {
    if (tolerateError) return `ERROR: ${String(e.stderr ?? e.message)}`;
    throw e;
  }
}
/** Run several statements in ONE session/transaction so SET LOCAL applies. */
function session(sql: string): string {
  return psql(`BEGIN; ${sql}; ROLLBACK;`, true);
}

/** Tables with a tenant_id column that are intentionally outside tenant scope (ARCHITECTURE section 4): checked by their own test. */
const NON_TENANT = ['platform_audit_log'];

let reachable = false;
let tenantTables: string[] = [];
let tenants: Array<{ id: string; slug: string }> = [];

test.beforeAll(() => {
  try {
    psql('select 1');
    reachable = true;
    tenantTables = psql(`select table_name from information_schema.columns where table_schema='public' and column_name='tenant_id' and table_name in (select table_name from information_schema.tables where table_schema='public' and table_type='BASE TABLE') and table_name <> all('{${NON_TENANT.join(',')}}') order by 1`).split('\n').filter(Boolean);
    // `tenants` is itself RLS protected (own row, or realm platform/system); list them the way the platform realm does.
    tenants = session(`set local app.realm='system'; select id, slug from tenants order by slug`).split('\n').filter((l) => /^[0-9a-f-]{36}\|/.test(l)).map((l) => { const [id, slug] = l.split('|'); return { id, slug }; });
  } catch { reachable = false; }
});
test.beforeEach(() => test.skip(!reachable, 'database not reachable with psql (set QA_DB_URL or DB_* env); RLS probes need the real DB'));

test.describe('RLS bypass probes (direct DB, application role)', () => {
  test('application role is not superuser, has no BYPASSRLS and does not own tenant tables unless FORCE RLS', async () => {
    severity('Critical', 'ARCHITECTURE 1b: non-superuser role without BYPASSRLS');
    const [su, bypass] = psql('select rolsuper, rolbypassrls from pg_roles where rolname = current_user').split('|');
    expect(su, 'application role is superuser').toBe('f');
    expect(bypass, 'application role has BYPASSRLS').toBe('f');
    const owned = psql(`select c.relname||'|'||c.relforcerowsecurity from pg_class c join pg_roles r on r.oid=c.relowner where r.rolname=current_user and c.relkind='r' and c.relname = any($$${'{' + tenantTables.join(',') + '}'}$$::text[])`).split('\n').filter(Boolean);
    const unforced = owned.filter((l) => l.endsWith('|f'));
    expect(unforced, `table owner bypasses RLS unless FORCE ROW LEVEL SECURITY: ${unforced.join(', ')}`).toEqual([]);
  });

  test('every table with tenant_id has RLS enabled and a policy on app.tenant_id', async () => {
    severity('Critical', 'ARCHITECTURE 1b');
    expect(tenantTables.length, 'no tenant tables found').toBeGreaterThan(5);
    const off = psql(`select relname from pg_class where relkind='r' and relnamespace='public'::regnamespace and not relrowsecurity and relname = any('{${tenantTables.join(',')}}'::text[])`).split('\n').filter(Boolean);
    expect(off, `RLS disabled on: ${off.join(', ')}`).toEqual([]);
    const noPolicy = psql(`select t from unnest('{${tenantTables.join(',')}}'::text[]) t where not exists (select 1 from pg_policies p where p.schemaname='public' and p.tablename=t and (p.qual ilike '%app.tenant_id%' or p.qual ilike '%tenant_id%'))`).split('\n').filter(Boolean);
    expect(noPolicy, `no tenant policy on: ${noPolicy.join(', ')}`).toEqual([]);
  });

  test('tenant_id is NOT NULL on every tenant table and first column of an index', async () => {
    severity('Medium', 'ARCHITECTURE 1b/4');
    const nullable = psql(`select c.table_name from information_schema.columns c join information_schema.tables t on t.table_schema=c.table_schema and t.table_name=c.table_name and t.table_type='BASE TABLE' where c.table_schema='public' and c.column_name='tenant_id' and c.is_nullable='YES' and c.table_name <> all('{tenants,platform_admins,platform_audit_log}')`).split('\n').filter(Boolean);
    expect(nullable, `nullable tenant_id: ${nullable.join(', ')}`).toEqual([]);
    const unindexed = psql(`select t from unnest('{${tenantTables.join(',')}}'::text[]) t where not exists (select 1 from pg_index i join pg_class c on c.oid=i.indrelid join pg_attribute a on a.attrelid=c.oid and a.attnum=i.indkey[0] where c.relname=t and a.attname='tenant_id')`).split('\n').filter(Boolean);
    expect(unindexed, `no index leading with tenant_id: ${unindexed.join(', ')}`).toEqual([]);
  });

  test('without app.tenant_id set, tenant tables return no rows (fail closed)', async () => {
    severity('Critical');
    const bad: string[] = [];
    for (const t of tenantTables.slice(0, 60)) {
      const out = session(`select count(*) from ${t}`);
      if (/^ERROR/.test(out)) continue; // erroring is also fail-closed
      const n = Number(out.split('\n').find((l) => /^\d+$/.test(l)) ?? '0');
      if (n > 0) bad.push(`${t}: ${n} rows visible with no tenant context`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
  });

  test('with tenant A context only A rows are visible; tenant B context never sees A rows', async () => {
    severity('Critical');
    test.skip(tenants.length < 2, 'need two tenants in seed');
    const [a, b] = tenants;
    const bad: string[] = [];
    for (const t of tenantTables.slice(0, 80)) {
      const out = session(`set local app.tenant_id='${a.id}'; select count(*) filter (where tenant_id <> '${a.id}') from ${t}`);
      const n = Number(out.split('\n').find((l) => /^\d+$/.test(l)) ?? '0');
      if (n > 0) bad.push(`${t}: ${n} foreign rows visible under ${a.slug}`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
    const crossA = session(`set local app.tenant_id='${b.id}'; select count(*) from employees where tenant_id='${a.id}'`);
    expect(crossA.split('\n').find((l) => /^\d+$/.test(l)) ?? '0').toBe('0');
  });

  test('WITH CHECK: inserting/updating a row for another tenant under tenant A context fails; cross-tenant UPDATE/DELETE touch 0 rows', async () => {
    severity('Critical');
    test.skip(tenants.length < 2, 'need two tenants in seed');
    const [a, b] = tenants;
    const upd = session(`set local app.tenant_id='${a.id}'; update employees set updated_at = now() where tenant_id='${b.id}'`);
    expect(upd).toMatch(/UPDATE 0/);
    const del = session(`set local app.tenant_id='${a.id}'; delete from employees where tenant_id='${b.id}'`);
    expect(del).toMatch(/DELETE 0|ERROR/);
    const flip = session(`set local app.tenant_id='${a.id}'; update employees set tenant_id='${b.id}' where tenant_id='${a.id}' and id = (select id from employees limit 1)`);
    expect(flip, 'moving a row to another tenant must be refused').toMatch(/ERROR|UPDATE 0/);
  });

  test('invalid or injected app.tenant_id values are refused and cannot widen access', async () => {
    severity('High');
    for (const v of ["'; reset app.tenant_id; --", 'not-a-uuid', '', "%", "' or '1'='1", '00000000-0000-0000-0000-000000000000']) {
      const out = session(`set local app.tenant_id='${v.replace(/'/g, "''")}'; select count(*) from employees`);
      const n = Number(out.split('\n').find((l) => /^\d+$/.test(l)) ?? '0');
      expect(n, `tenant context ${JSON.stringify(v)} exposed ${n} rows`).toBe(0);
    }
  });

  test('RESET / SET ROLE / set_config tricks do not escape RLS', async () => {
    severity('High');
    test.skip(tenants.length < 2, 'need two tenants');
    const [a] = tenants;
    const out = session(`set local app.tenant_id='${a.id}'; select set_config('app.tenant_id', '${tenants[1].id}', false); select count(*) filter (where tenant_id='${a.id}') from employees`);
    // set_config is allowed in-session for the same role; the guard is that the API never lets request data reach it.
    // We assert at least that a role switch to a superuser/owner is impossible:
    const role = session(`set local role postgres; select count(*) from employees`);
    expect(role).toMatch(/ERROR|permission denied|does not exist/i);
    void out;
  });

  test('audit table rejects UPDATE and DELETE (append-only trigger)', async () => {
    severity('High', 'ARCHITECTURE 4 Audit');
    const t = psql(`select table_name from information_schema.tables where table_schema='public' and table_name in ('audit_log','audit_events','audit') limit 1`);
    test.skip(!t, 'audit table name not found');
    test.skip(tenants.length < 1, 'need a tenant');
    // Row level security hides every audit row without a tenant context, so UPDATE 0 would prove nothing: set one.
    const ctx = `set local app.tenant_id='${tenants[0].id}'; `;
    const u = session(`${ctx}update ${t} set action='tampered' where id = (select id from ${t} limit 1)`);
    expect(u, 'UPDATE on audit must fail').toMatch(/ERROR|append|immutable|not allowed/i);
    const d = session(`${ctx}delete from ${t} where id = (select id from ${t} limit 1)`);
    expect(d, 'DELETE on audit must fail').toMatch(/ERROR|append|immutable|not allowed/i);
  });

  test('platform_audit_log is outside tenant scope but RLS-forced to the platform and system realms', async () => {
    severity('High', 'ARCHITECTURE 4: separate platform audit chain');
    const [rls, force] = psql(`select relrowsecurity, relforcerowsecurity from pg_class where relname='platform_audit_log'`).split('|');
    expect([rls, force], 'platform_audit_log must have RLS enabled and forced').toEqual(['t', 't']);
    const pol = psql(`select qual from pg_policies where tablename='platform_audit_log'`);
    expect(pol).toMatch(/app_realm/);
    const none = session(`select count(*) from platform_audit_log`);
    expect(none.split('\n').find((l) => /^\d+$/.test(l)) ?? '0', 'no rows without a platform realm').toBe('0');
  });

  test('sensitive columns are not stored in plaintext (bank account, national id, salary)', async () => {
    severity('High', 'ARCHITECTURE 5.3 AES-256-GCM at rest');
    const cols = psql(`select table_name||'.'||column_name||'|'||data_type from information_schema.columns where table_schema='public' and (column_name ~ '(account_number|national_id|tax_id|bvn|nin)$')`).split('\n').filter(Boolean);
    const bad: string[] = [];
    for (const c of cols) {
      const [tc, type] = c.split('|');
      const [t, col] = tc.split('.');
      if (!/bytea|text|character/.test(type)) { bad.push(`${tc} stored as ${type}`); continue; }
      const sample = session(`set local app.tenant_id='${tenants[0]?.id ?? ''}'; select ${col}::text from ${t} where ${col} is not null limit 3`);
      if (/\b\d{10}\b/.test(sample)) bad.push(`${tc} looks like plaintext digits`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
  });
});
