import { expect, test } from '@playwright/test';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { materialize, parseContract, RouteDef } from '../lib/routes';
import { Actor, actors, Principal, PRINCIPALS, rolePerm, send, severity } from '../lib/principals';
import { DB_ERROR } from '../lib/payloads';

type Expect = 'allow' | 'deny' | 'any';

/** Expected outcome for a route x principal cell. `any` = not asserted beyond "no 5xx". */
export function expected(r: RouteDef, p: Principal): Expect {
  const g = r.guard;
  const tenantUser = p !== 'anonymous' && p !== 'platform_admin' && p !== 'other_tenant_admin';
  if (g.kind === 'public') return p === 'anonymous' ? 'any' : 'any'; // reachability of public endpoints is covered elsewhere
  if (p === 'other_tenant_admin') return g.kind === 'platform' ? 'deny' : 'deny'; // Acme token on Cray host: always rejected
  if (g.kind === 'platform') return p === 'platform_admin' ? 'allow' : 'deny';
  if (p === 'platform_admin') return 'deny'; // separate realm: platform token never works on tenant routes
  if (p === 'anonymous') return 'deny';
  if (g.kind === 'auth') return 'allow';
  if (g.kind === 'anyadmin') return p === 'employee' || p === 'manager' ? 'deny' : 'allow';
  if (g.kind === 'token') return 'any'; // 403 without the signed token even for allowed roles; anonymous is still 401
  if (g.kind === 'manager') return p === 'manager' ? 'allow' : p === 'employee' ? 'deny' : 'any';
  if (g.kind === 'admin') {
    if (p === 'employee' || p === 'manager') return 'deny';
    if (tenantUser && g.perm !== 'unknown') {
      const v = rolePerm(p, g.perm);
      return v === 'unknown' ? 'any' : v;
    }
  }
  return 'any';
}

const ROUTES = parseContract();
const RATE_LIMITED = new Set(['POST /me/devices/{id}/report-issue']);
const SKIP = new Set(['POST /auth/logout']); // would kill the shared session of the principal
const EXTRA: RouteDef[] = [
  { method: 'POST', path: '/platform/auth/login', guard: { kind: 'public' }, section: 'Platform' },
  { method: 'POST', path: '/platform/auth/mfa/verify', guard: { kind: 'public' }, section: 'Platform' },
];

const SECTIONS = [...new Set([...ROUTES, ...EXTRA].map((r) => r.section))];
const OUT_DIR = path.resolve(__dirname, '..', '..', 'reports', 'authz-matrix');
const SHORT: Record<Principal, string> = { anonymous: 'anon', employee: 'emp', manager: 'mgr', hr_admin: 'hr', finance: 'fin', it_admin: 'it', tenant_owner: 'own', other_tenant_admin: 'acme', platform_admin: 'plat' };

test.describe('authz matrix', () => {
  test('route list parsed from API-CONTRACT.md is non-trivial', () => {
    severity('Info');
    expect(ROUTES.length).toBeGreaterThan(150);
    const kinds = new Set(ROUTES.map((r) => r.guard.kind));
    for (const k of ['auth', 'manager', 'admin', 'platform']) expect(kinds.has(k as never)).toBeTruthy();
  });

  // One test per contract section (not per route): a failing test restarts the Playwright worker, which would make
  // a 300-route matrix take minutes. Each section writes its observed status grid to reports/authz-matrix/.
  for (const section of SECTIONS) {
    test(`${section}`, async () => {
      severity('High', 'OWASP A01:2025 Broken Access Control; ASVS 4.1/4.2');
      fs.mkdirSync(OUT_DIR, { recursive: true });
      const actorsMap = await actors();
      const problems: string[] = [];
      const grid: string[] = [`### ${section}`, '', `| Route | Guard | ${PRINCIPALS.map((p) => SHORT[p]).join(' | ')} |`, `|---|---|${PRINCIPALS.map(() => '---').join('|')}|`];
      for (const r of [...ROUTES, ...EXTRA].filter((x) => x.section === section)) {
        if (SKIP.has(`${r.method} ${r.path}`)) continue;
        const url = materialize(r.path);
        const cells: string[] = [];
        for (const p of PRINCIPALS) {
          const a: Actor = actorsMap[p];
          const want = expected(r, p);
          const res = await send(a.api, r.method, url);
          const status = res.status();
          const body = await res.text();
          let bad = '';
          if (status === 429 && RATE_LIMITED.has(`${r.method} ${r.path}`)) bad = ''; // per-route limiter by design (matrix hits it with 9 principals)
          else if (status === 429) bad = '429 inconclusive (raise RATE_LIMIT_IP_PER_MIN for QA)';
          else if (status >= 500) bad = `${status} server error (fail closed expected)`;
          else if (DB_ERROR.test(body)) bad = 'response leaks internals';
          else if (want === 'deny' && ![401, 403, 404].includes(status)) bad = `expected denied, got ${status}`;
          else if (want === 'deny' && p === 'anonymous' && status !== 401) bad = `expected 401, got ${status}`;
          else if (want === 'deny' && !['anonymous', 'other_tenant_admin', 'platform_admin'].includes(p) && r.guard.kind !== 'platform' && status === 404) bad = 'expected 403 (deny by default), got 404 which hides missing authz';
          else if (want === 'allow' && [401, 403].includes(status)) bad = `expected allowed, got ${status}`;
          if (bad) problems.push(`${r.method} ${r.path} as ${p}: ${bad}`);
          cells.push(`${status}${bad ? ' **X**' : want === 'any' ? ' ?' : ''}`);
        }
        grid.push(`| ${r.method} ${r.path} | ${r.guard.kind}${'perm' in r.guard ? ':' + r.guard.perm : ''} | ${cells.join(' | ')} |`);
      }
      fs.writeFileSync(path.join(OUT_DIR, section.replace(/[^a-z0-9]+/gi, '_') + '.md'), grid.join('\n') + '\n');
      expect(problems, `${problems.length} authz violations in "${section}":\n${problems.slice(0, 60).join('\n')}`).toEqual([]);
    });
  }
});
