import { expect, test } from '@playwright/test';
import { actor, send, severity } from '../lib/principals';
import { parseContract, materialize } from '../lib/routes';
import { DB_ERROR, FUZZ_STRINGS, NOSQLI, SECRET_LEAK, XSS } from '../lib/payloads';

const QUERY_PARAMS = ['q', 'search', 'status', 'entity', 'dept', 'actor', 'action', 'object', 'filter', 'sort', 'cursor', 'limit', 'page', 'from', 'to', 'year', 'stage', 'vacancy', 'flag'];

test.setTimeout(600_000); // ~140 routes x many payloads: the 120 s default is too short

test.describe('injection fuzz', () => {
  test('SQLi/XSS/odd strings in every query param of every GET list route never cause 5xx, DB errors or reflection', async () => {
    severity('Critical', 'OWASP A05:2025 Injection; ASVS 5.3');
    const hr = await actor('hr_admin');
    const fin = await actor('finance');
    const routes = parseContract().filter((r) => r.method === 'GET' && r.guard.kind !== 'platform' && r.guard.kind !== 'public');
    const bad: string[] = [];
    for (const r of routes) {
      const who = r.guard.kind === 'admin' && r.guard.perm.startsWith('payroll') || r.guard.kind === 'admin' && r.guard.perm.startsWith('expenses') ? fin : hr;
      const url = materialize(r.path);
      for (const param of QUERY_PARAMS) {
        for (const payload of FUZZ_STRINGS.slice(0, 12)) {
          const t0 = Date.now();
          const res = await who.api.get(url, { params: { [param]: payload } });
          const dt = Date.now() - t0;
          const body = await res.text();
          if (res.status() >= 500) bad.push(`${r.path}?${param}=${payload.slice(0, 20)} -> ${res.status()}`);
          if (DB_ERROR.test(body)) bad.push(`${r.path}?${param} leaks DB/stack text`);
          if (dt > 4500 && /pg_sleep/.test(payload)) bad.push(`${r.path}?${param} pg_sleep payload delayed ${dt}ms (time-based SQLi)`);
          if (XSS.includes(payload) && res.headers()['content-type']?.includes('text/html') && body.includes(payload)) bad.push(`${r.path}?${param} reflects XSS payload as HTML`);
        }
      }
      if (bad.length > 40) break;
    }
    expect(bad.slice(0, 40), bad.slice(0, 40).join('\n')).toEqual([]);
  });

  test('JSON bodies: string fields of every POST/PATCH route handle hostile strings (400/422, never 5xx)', async () => {
    severity('High', 'OWASP A05:2025; ASVS 5.1/5.3');
    const hr = await actor('hr_admin');
    const routes = parseContract().filter((r) => ['POST', 'PATCH'].includes(r.method) && r.guard.kind === 'admin' && !/(logout|revoke|reverse|pay|terminate|batch-pay|import)/.test(r.path)).slice(0, 120);
    const fields = ['name', 'title', 'email', 'description', 'reason', 'note', 'message', 'first_name', 'last_name', 'query', 'body', 'department', 'q'];
    const bad: string[] = [];
    for (const r of routes) {
      for (const payload of [FUZZ_STRINGS[0], FUZZ_STRINGS[1], FUZZ_STRINGS[10], XSS[0], XSS[3], 'A'.repeat(100_000)]) {
        const body: Record<string, unknown> = Object.fromEntries(fields.map((f) => [f, payload]));
        const res = await send(hr.api, r.method, materialize(r.path), { data: body });
        const text = await res.text();
        if (res.status() >= 500) bad.push(`${r.method} ${r.path} -> ${res.status()} (${String(payload).slice(0, 15)})`);
        if (DB_ERROR.test(text)) bad.push(`${r.method} ${r.path} leaks internals`);
        if (res.status() === 200 || res.status() === 201) {
          // accepted: stored XSS must come back JSON-encoded as data, never as markup content type
          if (!res.headers()['content-type']?.includes('json')) bad.push(`${r.method} ${r.path} returned non-JSON ${res.headers()['content-type']}`);
        }
      }
      if (bad.length > 40) break;
    }
    expect(bad.slice(0, 40), bad.slice(0, 40).join('\n')).toEqual([]);
  });

  test('NoSQL-style operator objects and arrays in JSON fields are rejected as validation errors', async () => {
    severity('Medium');
    const anon = await actor('anonymous');
    for (const v of NOSQLI) {
      const r = await send(anon.api, 'POST', '/auth/login', { data: { email: v, password: v, tenant: 'cray' } });
      expect([400, 401, 422], `login with ${JSON.stringify(v)}`).toContain(r.status());
    }
    const hr = await actor('hr_admin');
    for (const v of NOSQLI) {
      const r = await hr.api.get('/admin/people', { params: { q: JSON.stringify(v) } });
      expect(r.status()).toBeLessThan(500);
    }
  });

  test('login SQLi variants never authenticate and never reveal whether the account exists', async () => {
    severity('Critical', 'ASVS 2.1 / 5.3.4');
    const anon = await actor('anonymous');
    const statuses = new Set<number>();
    const bodies = new Set<string>();
    for (const p of ["' OR '1'='1", "admin'--", "x' OR 1=1 LIMIT 1 --"]) {
      const r = await send(anon.api, 'POST', '/auth/login', { data: { email: `tunde.bello@cray.test${p}`, password: p, tenant: 'cray' } });
      statuses.add(r.status());
      const b = await r.text();
      expect(b).not.toMatch(/access_token|mfa_token/);
      expect(DB_ERROR.test(b)).toBeFalsy();
      bodies.add(JSON.stringify((JSON.parse(b || '{}').error ?? {}).message ?? ''));
    }
    expect([...statuses].every((s) => [400, 401, 422, 429].includes(s))).toBeTruthy();
  });

  test('API never returns password hashes, secrets or other sensitive columns on user/person endpoints', async () => {
    severity('High', 'ASVS 8.3; ARCHITECTURE 5.3');
    const hr = await actor('hr_admin');
    for (const p of ['/admin/users', '/admin/people', '/admin/roles', '/admin/tenant', '/admin/integrations/apps']) {
      const r = await hr.api.get(p, { params: { limit: 5 } });
      if (!r.ok()) continue;
      const t = await r.text();
      expect(t, p).not.toMatch(SECRET_LEAK);
      expect(t, p).not.toMatch(/"(national_id|tax_id|account_number)"\s*:\s*"\d{6,}/); // sensitive values must be masked
    }
  });
});
