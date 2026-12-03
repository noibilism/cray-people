import * as fs from 'node:fs';
import * as path from 'node:path';

export type Guard =
  | { kind: 'public' } // reachable by anyone (incl. anonymous)
  | { kind: 'auth' } // any authenticated tenant user [E]
  | { kind: 'manager' } // [M]
  | { kind: 'admin'; perm: string } // [A:perm]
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
const OPEN_AUTH = [/^\/auth\/login$/, /^\/auth\/mfa\/verify$/, /^\/auth\/refresh$/, /^\/auth\/password\/(forgot|reset)$/, /^\/platform\/auth\/(login|mfa\/verify)$/];

function parseTag(s: string): Guard | null {
  const t = /\[(E|M|P|pub|A:[a-z:_-]+)\]/.exec(s);
  if (!t) return null;
  const v = t[1];
  if (v === 'E') return { kind: 'auth' };
  if (v === 'M') return { kind: 'manager' };
  if (v === 'P') return { kind: 'platform' };
  if (v === 'pub') return { kind: 'public' };
  return { kind: 'admin', perm: v.slice(2) };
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
    let guard = parseTag(line) ?? sectionGuard;
    if (!guard) guard = { kind: 'admin', perm: inferPerm(section) };
    let methods: string[] = [];
    const re = new RegExp(`(?:((?:${METHODS})(?:/(?:${METHODS}))*)\\s*)?\`(/[^\`\\s]*)\``, 'g');
    let m: RegExpExecArray | null;
    while ((m = re.exec(line))) {
      if (m[1]) methods = m[1].split('/');
      if (!methods.length) continue;
      const p = m[2].split('?')[0].replace(/\/$/, '') || '/';
      for (const ep of expand(p)) {
        for (const method of methods) {
          const key = `${method} ${ep}`;
          if (seen.has(key)) continue;
          seen.add(key);
          const g = OPEN_AUTH.some((r) => r.test(ep)) ? ({ kind: 'public' } as Guard) : guard;
          routes.push({ method, path: ep, guard: g, section });
        }
      }
    }
  }
  return routes;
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
