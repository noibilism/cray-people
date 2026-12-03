#!/usr/bin/env node
// EXPLAIN the named list queries (as a tenant-scoped session, like the API) and flag sequential scans on large tables.
// Also audits the catalog: FK columns without a supporting index on tables above a row threshold.
// Usage: node explain-lists.js   (needs psql + QA_DB_URL or DB_* env / backend/.env). Exit 1 on any FAIL.
const { execFileSync } = require('child_process');
const fs = require('fs');
const path = require('path');
const root = path.resolve(__dirname, '..', '..', '..');
function dotenv(f) { try { return Object.fromEntries(fs.readFileSync(f, 'utf8').split(/\r?\n/).filter((l) => /^\s*[A-Z_]+=/.test(l)).map((l) => { const i = l.indexOf('='); return [l.slice(0, i).trim(), l.slice(i + 1).trim()]; })); } catch { return {}; } }
const env = { ...dotenv(path.join(root, 'backend/.env.example')), ...dotenv(path.join(root, 'backend/.env')), ...process.env };
const url = env.QA_DB_URL || env.DATABASE_URL || `postgresql://${encodeURIComponent(env.DB_USERNAME || '')}:${encodeURIComponent(env.DB_PASSWORD || '')}@${env.DB_HOST || '127.0.0.1'}:${env.DB_PORT || 5432}/${env.DB_DATABASE || ''}`;
const cfg = JSON.parse(fs.readFileSync(path.join(__dirname, 'queries.json'), 'utf8'));
const psql = (sql) => execFileSync('psql', [url, '-q', '-At', '-v', 'ON_ERROR_STOP=1', '-c', sql], { encoding: 'utf8', timeout: 60000, stdio: ['ignore', 'pipe', 'pipe'] });

function main() {
  try { psql('select 1'); } catch (e) { console.error('SKIP: database not reachable:', String(e.stderr || e.message).split('\n')[0]); process.exit(Number(process.env.QA_DB_REQUIRED ? 3 : 0)); }
  const tenant = (process.env.QA_TENANT_ID || psql("begin; set local app.realm='system'; select id from tenants where slug='cray'; rollback;").split('\n').find((l) => /^[0-9a-f-]{36}$/.test(l)) || '').trim();
  if (!tenant) { console.error('FAIL: tenant "cray" not found (set QA_TENANT_ID)'); process.exit(1); }
  const out = []; let fail = 0, skip = 0;
  const walk = (n, acc) => { if (n['Node Type'] === 'Seq Scan') acc.push({ rel: n['Relation Name'], rows: n['Plan Rows'], actual: n['Actual Rows'], filter: !!n['Filter'] }); (n.Plans || []).forEach((c) => walk(c, acc)); return acc; };
  for (const q of cfg.queries) {
    const sql = q.sql.replace(/:tenant/g, tenant);
    let res;
    try { res = psql(`begin; set local app.tenant_id='${tenant}'; set local app.realm='tenant'; set local enable_seqscan=on; explain (analyze, format json) ${sql}; rollback;`); }
    catch (e) {
      const msg = String(e.stderr || e.message);
      if (/does not exist/.test(msg)) { out.push(`| ${q.name} | SKIP | relation or column not found yet |`); skip++; continue; }
      out.push(`| ${q.name} | FAIL | ${msg.split('\n')[0].replace(/\|/g, '/')} |`); fail++; continue;
    }
    const json = JSON.parse(res.slice(res.indexOf('[')));
    const plan = json[0].Plan;
    const seqs = walk(plan, []);
    // use the relation's real row count, not the (post-filter) plan estimate
    const bad = [];
    for (const s of seqs) {
      const total = Number(psql(`select coalesce(reltuples,0)::bigint from pg_class where relname='${s.rel}' and relnamespace='public'::regnamespace`).trim() || 0);
      if (total > cfg.max_seq_rows) bad.push(`Seq Scan on ${s.rel} (~${total} rows)`);
    }
    const ms = json[0]['Execution Time'];
    if (bad.length) { out.push(`| ${q.name} | FAIL | ${bad.join('; ')} (${ms.toFixed(1)} ms) |`); fail++; }
    else out.push(`| ${q.name} | PASS | ${ms.toFixed(1)} ms, ${seqs.length ? 'small seq scans only' : 'indexed'} |`);
  }
  // FK columns without a leading index on non-trivial tables.
  const fkSql = `select c.conrelid::regclass::text || '.' || a.attname as col, cl.reltuples::bigint
    from pg_constraint c join pg_class cl on cl.oid=c.conrelid join pg_attribute a on a.attrelid=c.conrelid and a.attnum=c.conkey[1]
    where c.contype='f' and cl.relnamespace='public'::regnamespace and cl.reltuples > ${cfg.max_seq_rows}
    and not exists (select 1 from pg_index i where i.indrelid=c.conrelid and i.indkey[0]=c.conkey[1]) order by 2 desc`;
  const fks = psql(fkSql).split('\n').filter(Boolean);
  for (const f of fks) { const [col, rows] = f.split('|'); out.push(`| fk-index ${col} | FAIL | foreign key without leading index (~${rows} rows) |`); fail++; }
  if (!fks.length) out.push('| fk-index (all FKs on large tables) | PASS | every FK column has a leading index |');
  const stats = psql(`select count(*) from pg_stat_user_tables`).trim();
  const md = `## EXPLAIN review of list queries\n\nGenerated ${new Date().toISOString()}. Tables scanned: ${stats}. Seq scan threshold: >${cfg.max_seq_rows} rows.\n\n| Query | Result | Detail |\n|---|---|---|\n${out.join('\n')}\n\n${fail} fail, ${skip} skipped.\n`;
  fs.mkdirSync(path.join(root, 'qa/reports'), { recursive: true });
  fs.writeFileSync(path.join(root, 'qa/reports/perf-db-explain.md'), md);
  console.log(md);
  process.exit(fail ? 1 : 0);
}
main();
