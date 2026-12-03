import 'server-only';
import { cookies, headers } from 'next/headers';
import { redirect } from 'next/navigation';
import { COOKIES } from '@/lib/config';
import { getPlatformSession, getSession } from './session';

async function currentPath(): Promise<string> {
  const h = await headers();
  return `${h.get('x-pathname') ?? '/'}${h.get('x-search') ?? ''}`;
}

/** Load the tenant session or redirect (via a silent refresh when only the refresh cookie remains). */
export async function requireSession() {
  const session = await getSession();
  if (session) return session;
  const jar = await cookies();
  const path = await currentPath();
  if (jar.get(COOKIES.refresh)) redirect(`/session/refresh?next=${encodeURIComponent(path)}`);
  redirect(`/login?next=${encodeURIComponent(path)}`);
}

export async function requirePlatformSession() {
  const session = await getPlatformSession();
  if (session) return session;
  redirect(`/platform/login?next=${encodeURIComponent(await currentPath())}`);
}
