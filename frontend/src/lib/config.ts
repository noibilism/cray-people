/** Cookie names and endpoints. Server-only values come from env with safe defaults. */
export const COOKIES = {
  session: process.env.SESSION_COOKIE ?? 'cray_at',
  refresh: process.env.REFRESH_COOKIE ?? 'cray_rt',
  platform: process.env.PLATFORM_SESSION_COOKIE ?? 'cray_pat',
  csrf: process.env.CSRF_COOKIE ?? 'cray_csrf',
  platformCsrf: process.env.PLATFORM_CSRF_COOKIE ?? 'cray_pcsrf',
} as const;

export const API_PREFIX = '/api/v1';
export const DEV_TENANT = process.env.NEXT_PUBLIC_DEV_TENANT ?? '';

/**
 * `real`: the browser calls same-origin `/api/v1/*`, Next proxies it to `API_INTERNAL_URL` (the Goravel service).
 * `mock`: same proxy, but the target is the MSW server (`npm run mock-api`) and, with `NEXT_PUBLIC_API_MOCKING=enabled`,
 * the browser worker answers client-side calls. Default is `real`; `NEXT_PUBLIC_API_MOCKING=enabled` implies `mock`.
 */
export type ApiMode = 'real' | 'mock';
export const API_MODE: ApiMode =
  process.env.NEXT_PUBLIC_API_MODE === 'mock' || process.env.NEXT_PUBLIC_API_MOCKING === 'enabled'
    ? 'mock'
    : 'real';
/** Mock mode exists only outside production builds (SEC-012); NODE_ENV is inlined so the MSW chunk is dead code in production. */
export const MOCKING = process.env.NODE_ENV !== 'production' && process.env.NEXT_PUBLIC_API_MOCKING === 'enabled';

const DEFAULT_INTERNAL: Record<ApiMode, string> = { real: 'http://localhost:3000', mock: 'http://localhost:8080' };

/** Where the Next server reaches the API (rewrites, server components, silent refresh). */
export function internalApiBase(): string {
  return (process.env.API_INTERNAL_URL ?? DEFAULT_INTERNAL[API_MODE]).replace(/\/$/, '');
}
