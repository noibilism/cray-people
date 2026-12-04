import 'server-only';
import { cache } from 'react';
import { cookies, headers } from 'next/headers';
import { COOKIES, internalApiBase, API_PREFIX } from '@/lib/config';
import {
  platformSessionSchema,
  sessionSchema,
  type PlatformSessionData,
  type SessionData,
} from '@/lib/schemas';

/** Fetch from a server component, forwarding the browser's cookies. Returns null on any non-2xx. */
export async function serverFetch<T>(path: string, parse: (json: unknown) => T): Promise<T | null> {
  const jar = await cookies();
  const cookieHeader = jar
    .getAll()
    .map((c) => `${c.name}=${c.value}`)
    .join('; ');
  if (!cookieHeader) return null;
  const h = await headers();
  try {
    const res = await fetch(`${internalApiBase()}${API_PREFIX}${path}`, {
      headers: {
        Cookie: cookieHeader,
        Accept: 'application/json',
        ...(h.get('host') ? { 'X-Forwarded-Host': h.get('host') as string } : {}),
        // No X-Tenant here: the session cookie is the authority and the API cross-checks any tenant hint against the token,
        // so a fixed dev tenant would make every login to another workspace (acme) look like a tenant mismatch.
      },
      cache: 'no-store',
      // A slow API must not hang the render of every page that prefetches: give up and let the client fetch.
      signal: AbortSignal.timeout(4000),
    });
    if (!res.ok) return null;
    return parse(await res.json());
  } catch {
    return null;
  }
}

export const getSession = cache(async (): Promise<SessionData | null> => {
  const jar = await cookies();
  if (!jar.get(COOKIES.session) && !jar.get(COOKIES.refresh)) return null;
  return serverFetch('/auth/me', (j) => sessionSchema.parse(j));
});

export const getPlatformSession = cache(async (): Promise<PlatformSessionData | null> => {
  const jar = await cookies();
  if (!jar.get(COOKIES.platform)) return null;
  return serverFetch('/platform/auth/me', (j) => platformSessionSchema.parse(j));
});
