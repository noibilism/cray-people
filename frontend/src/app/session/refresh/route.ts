import { NextResponse, type NextRequest } from 'next/server';
import { safeNext } from '@/lib/auth/guards';
import { API_PREFIX, internalApiBase } from '@/lib/config';

/** Silent refresh for server navigations when the access cookie expired but the refresh cookie is alive. */
export async function GET(req: NextRequest) {
  const next = safeNext(req.nextUrl.searchParams.get('next'));
  const fail = NextResponse.redirect(new URL(`/login?next=${encodeURIComponent(next)}`, req.url));
  if (req.nextUrl.searchParams.get('r') === '1') return fail;
  try {
    const res = await fetch(`${internalApiBase()}${API_PREFIX}/auth/refresh`, {
      method: 'POST',
      headers: {
        Cookie: req.headers.get('cookie') ?? '',
        'X-CSRF-Token': req.cookies.get(process.env.CSRF_COOKIE ?? 'cray_csrf')?.value ?? '',
      },
      cache: 'no-store',
    });
    if (!res.ok) return fail;
    // Come back through this route once to avoid loops if the new cookies are rejected.
    const ok = NextResponse.redirect(new URL(`${next}`, req.url));
    for (const c of res.headers.getSetCookie()) ok.headers.append('Set-Cookie', c);
    return ok;
  } catch {
    return fail;
  }
}
