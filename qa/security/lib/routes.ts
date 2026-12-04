import * as fs from 'node:fs';
import * as path from 'node:path';

export type Guard =
  | { kind: 'public' } // reachable by anyone (incl. anonymous)
  | { kind: 'auth' } // any authenticated tenant user [E]
  | { kind: 'manager' } // [M]
  | { kind: 'admin'; perm: string } // [A:perm]
  | { kind: 'anyadmin' } // any admin role (reference data readable by every admin, SEC-009)
  | { kind: 'token' } // authenticated and gated by a signed one-time token (payroll file download)
  | { kind: 'platform' }; // [P]

export interface RouteDef {
  method: string;
  /** Path with `{id}` style placeholders kept. */
  path: string;
  guard: Guard;
  section: string;
}

const CONTRACT = path.resolve(__dirname, '..', '..', '..', 'docs', 'API-CONTRACT.md');
const METHODS = 'GET|POST|PATCH|PUT|DELETE';

// Auth endpoints that are intentionally reachable without a session.
const OPEN_AUTH = [/^\/auth\/login$/, /^\/auth\/mfa\/(verify|confirm)$/, /^\/auth\/refresh$/, /^\/auth\/password\/(forgot|reset)$/, /^\/platform\/auth\/(login|mfa\/verify)$/];

const TAG_RE = /\[(E|M|P|pub|M:[a-z:_-]+|A:[a-z:_-]+)\]/g;

function guardOf(v: string): Guard {
  if (v === 'E') return { kind: 'auth' };
  if (v === 'M' || v.startsWith('M:')) return { kind: 'manager' };
  if (v === 'P') return { kind: 'platform' };
  if (v === 'pub') return { kind: 'public' };
  const perm = v.slice(2);
  if (perm === 'me:access') return { kind: 'auth' }; // every employee holds me:access
  return { kind: 'admin', perm };
}

function parseTag(s: string): Guard | null {
  const t = /\[(E|M|P|pub|M:[a-z:_-]+|A:[a-z:_-]+)\]/.exec(s);
  return t ? guardOf(t[1]) : null;
}

/** All tags on a line with their offsets: a route takes the nearest tag before it (a line can mix [E] and [M] clauses). */
function lineTags(line: string): { at: number; guard: Guard }[] {
  return [...line.matchAll(TAG_RE)].map((m) => ({ at: m.index ?? 0, guard: guardOf(m[1]) }));
}

/** Expand `a|b` alternatives in the last path segment and `{x|y}` groups. */
function expand(p: string): string[] {
  const brace = /\{([a-z|]+\|[a-z|]+)\}/i.exec(p);
  if (brace) return brace[1].split('|').flatMap((alt) => expand(p.replace(brace[0], alt)));
  const segs = p.split('/');
  const last = segs[segs.length - 1];
  if (last.includes('|') && !last.includes('{')) return last.split('|').map((alt) => [...segs.slice(0, -1), alt].join('/'));
  const mid = segs.findIndex((s) => s.includes('|') && !s.includes('{'));
  if (mid >= 0) return segs[mid].split('|').flatMap((alt) => expand([...segs.slice(0, mid), alt, ...segs.slice(mid + 1)].join('/')));
  return [p];
}

export function parseContract(file = CONTRACT): RouteDef[] {
  const text = fs.readFileSync(file, 'utf8');
  const routes: RouteDef[] = [];
  let section = '';
  let sectionGuard: Guard | null = null;
  const seen = new Set<string>();
  for (const raw of text.split(/\r?\n/)) {
    const h = /^##\s+(.*)$/.exec(raw);
    if (h) {
      section = h[1];
      sectionGuard = parseTag(h[1]);
      if (/^Health/.test(section)) sectionGuard = { kind: 'public' };
      if (/^Auth and session/.test(section)) sectionGuard = { kind: 'auth' };
      if (/^Web route map/.test(section)) break;
      continue;
    }
    if (!raw.startsWith('- ')) continue;
    if (/^- (Providers|Triggers|Money lines)/.test(raw)) continue;
    const line = raw.replace(/\(([^()]*(\([^)]*\))?[^()]*)\)/g, (m) => m.replace(/`/g, "'")); // keep paths, drop prose backticks inside parens
    const tags = lineTags(line);
    let guard = parseTag(line) ?? sectionGuard;
    if (!guard) guard = { kind: 'admin', perm: inferPerm(section) };
    let methods: string[] = [];
    const re = new RegExp(`(?:((?:${METHODS})(?:/(?:${METHODS}))*)\\s*)?\`(/[^\`\\s]*)\``, 'g');
    let m: RegExpExecArray | null;
    while ((m = re.exec(line))) {
      if (m[1]) methods = m[1].split('/');
      if (!methods.length) continue;
      const clause = [...tags].reverse().find((t) => t.at < m!.index)?.guard ?? guard;
      const p = m[2].split('?')[0].replace(/\/$/, '') || '/';
      for (const ep of expand(p)) {
        for (const method of methods) {
          // "GET/POST/PATCH `/admin/x`" documents PATCH on the item route: call it with an id, otherwise the router
          // answers 404 before auth runs and the cell proves nothing. Singleton PATCH routes (no POST) keep their path.
          const itemRoute = (method === 'PATCH' || method === 'PUT') && methods.includes('POST') && !/\{[^}]+\}$/.test(ep);
          const target = itemRoute ? `${ep}/{id}` : ep;
          const key = `${method} ${target}`;
          if (seen.has(key)) continue;
          seen.add(key);
          const g = OPEN_AUTH.some((r) => r.test(target)) ? ({ kind: 'public' } as Guard) : clause;
          routes.push({ method, path: target, guard: g, section });
        }
      }
    }
  }
  return applyOverrides(routes);
}

function inferPerm(section: string): string {
  const s = section.toLowerCase();
  if (s.startsWith('integrations')) return 'integrations:manage';
  if (s.startsWith('tenant admin')) return 'settings';
  return 'unknown';
}

/** Replace `{id}`-style placeholders with a random well-formed UUID that does not exist. */
export function materialize(p: string): string {
  return p.replace(/\{[^}]+\}/g, () => '00000000-0000-4000-8000-0000000000aa');
}

if (require.main === module) {
  const r = parseContract();
  console.log(JSON.stringify(r, null, 1));
  console.error(`${r.length} routes`);
}

/**
 * Where the contract text is shorthand or has drifted from the implementation, the harness follows the
 * implementation (backend/app/core/rbac.go and each module's routes), because the matrix proves enforcement, not wording.
 * Every entry says why. Reviewed 2026-12-03 against the code; add to this list only after checking the route.
 */
function applyOverrides(routes: RouteDef[]): RouteDef[] {
  const out: RouteDef[] = [];
  for (const r of routes) {
    const key = `${r.method} ${r.path}`;
    // Reference data is readable by every admin (forms in other modules need it); writes need `settings` (SEC-009, accepted).
    if (r.method === 'GET' && /^\/admin\/(entities|departments|grades|locations|cost-centres)$/.test(r.path)) {
      out.push({ ...r, guard: { kind: 'anyadmin' } });
      continue;
    }
    // Department hierarchy reads (tree, one department) are readable by every admin like the list; writes need `settings`.
    if (r.method === 'GET' && /^\/admin\/departments\/(tree|\{id\})$/.test(r.path)) {
      out.push({ ...r, guard: { kind: 'anyadmin' } });
      continue;
    }
    // Creating or changing payroll configuration needs payroll:run (finance approves and pays, it does not prepare): rbac.go, payroll/module.go.
    if (/^(POST|PATCH)$/.test(r.method) && /^\/admin\/payroll\/(structures|pay-groups|bonuses|loans|deductions)(\/\{id\})?$/.test(r.path)) {
      out.push({ ...r, guard: { kind: 'admin', perm: 'payroll:run' } });
      continue;
    }
    // Contract prose abbreviates this path ("DELETE /runs/{id}/inputs/{input_id}" under /admin/payroll).
    if (key === 'DELETE /runs/{id}/inputs/{input_id}') {
      out.push({ ...r, path: '/admin/payroll/runs/{id}/inputs/{input_id}', guard: { kind: 'admin', perm: 'payroll:run' } });
      continue;
    }
    // The download needs the one-time signed token from the link route on top of payroll:read.
    if (key === 'GET /admin/payroll/files/{file_id}/download') {
      out.push({ ...r, guard: { kind: 'token' } });
      continue;
    }
    // Notes are returned with GET /one-on-ones/{id}; only POST exists on /notes (performance/module.go).
    if (key === 'GET /one-on-ones/{id}/notes') continue;
    // `/accept-invite` is the web page that calls POST /auth/password/reset (docs/API-CONTRACT.md hire-to-login prose); it is not an API route.
    if (key === 'POST /accept-invite') continue;
    out.push(r);
  }
  return out;
}
