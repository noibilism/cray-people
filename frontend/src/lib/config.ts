/** Cookie names and endpoints. Server-only values come from env with safe defaults. */
export const COOKIES = {
  session: process.env.SESSION_COOKIE ?? 'cray_at',
  refresh: process.env.REFRESH_COOKIE ?? 'cray_rt',
  platform: process.env.PLATFORM_SESSION_COOKIE ?? 'cray_pat',
  csrf: process.env.CSRF_COOKIE ?? 'cray_csrf',
} as const;

export const API_PREFIX = '/api/v1';
export const DEV_TENANT = process.env.NEXT_PUBLIC_DEV_TENANT ?? '';
/** Mock mode exists only outside production builds (SEC-012). */
export const MOCKING = process.env.NODE_ENV !== 'production' && process.env.NEXT_PUBLIC_API_MOCKING === 'enabled';

/** Where server components reach the API. */
export function internalApiBase(): string {
  return (process.env.API_INTERNAL_URL ?? 'http://localhost:8080').replace(/\/$/, '');
}
