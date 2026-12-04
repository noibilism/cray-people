import { hasAdminPermission } from './permissions';

export type AccessDecision =
  { action: 'allow' } | { action: 'redirect'; to: string } | { action: 'forbidden' };

export interface AccessInput {
  pathname: string;
  search?: string;
  hasSession: boolean;
  hasPlatformSession: boolean;
  /** Known only where the session was loaded (server layouts). Middleware passes undefined. */
  permissions?: readonly string[] | null;
}

export const PUBLIC_PREFIXES = [
  '/login',
  '/mfa',
  '/forgot-password',
  '/reset-password',
  '/accept-invite',
  '/careers',
  '/403',
  '/offline',
  '/platform/login',
  '/session/impersonate',
];
const PUBLIC_FILES = [
  '/manifest.webmanifest',
  '/sw.js',
  '/favicon.ico',
  '/robots.txt',
  '/mockServiceWorker.js',
];

export type RouteArea = 'public' | 'platform' | 'admin' | 'employee';

export function areaOf(pathname: string): RouteArea {
  const p = pathname.replace(/\/+$/, '') || '/';
  if (PUBLIC_FILES.includes(p) || p.startsWith('/icons/') || p.startsWith('/brand/')) return 'public';
  if (p === '/platform/login' || p.startsWith('/platform/login/')) return 'public';
  if (p === '/platform' || p.startsWith('/platform/')) return 'platform';
  if (PUBLIC_PREFIXES.some((x) => p === x || p.startsWith(`${x}/`))) return 'public';
  if (p === '/admin' || p.startsWith('/admin/')) return 'admin';
  return 'employee';
}

/**
 * A same-origin path to return to after sign-in, or the fallback.
 * SEC2-008: URL parsers drop tab, CR and LF anywhere in the input, so "/\t/evil.test" resolves to "//evil.test" (another
 * host). Any control character, space or backslash is therefore refused, and the result must still resolve to a path on
 * this origin.
 */
export function safeNext(next: string | null | undefined, fallback = '/'): string {
  if (!next || next.length > 2048 || !next.startsWith('/') || next.startsWith('//')) return fallback;
  if (/[\u0000-\u0020\u007f-\u009f\\]/.test(next)) return fallback;
  try {
    const u = new URL(next, 'http://origin.invalid');
    if (u.origin !== 'http://origin.invalid' || u.pathname.startsWith('//')) return fallback;
  } catch {
    return fallback;
  }
  return next;
}

export function decideAccess(input: AccessInput): AccessDecision {
  const { pathname, hasSession, hasPlatformSession, permissions } = input;
  const area = areaOf(pathname);
  const nextParam = encodeURIComponent(`${pathname}${input.search ?? ''}`);

  if (area === 'public') {
    if (pathname === '/platform/login' && hasPlatformSession)
      return { action: 'redirect', to: '/platform/tenants' };
    if ((pathname === '/login' || pathname === '/mfa') && hasSession && permissions !== undefined)
      return { action: 'redirect', to: '/' };
    return { action: 'allow' };
  }
  if (area === 'platform') {
    return hasPlatformSession
      ? { action: 'allow' }
      : { action: 'redirect', to: `/platform/login?next=${nextParam}` };
  }
  if (!hasSession) return { action: 'redirect', to: `/login?next=${nextParam}` };
  if (area === 'admin' && permissions !== undefined && !hasAdminPermission(permissions))
    return { action: 'forbidden' };
  return { action: 'allow' };
}
