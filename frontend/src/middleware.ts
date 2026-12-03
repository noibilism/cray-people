import { NextResponse, type NextRequest } from 'next/server';
import { decideAccess } from '@/lib/auth/guards';
import { COOKIES } from '@/lib/config';
import { buildCsp, newNonce } from '@/lib/csp';
import { trustedClientIp } from '@/lib/clientIp';

export function middleware(req: NextRequest) {
  if (req.nextUrl.pathname.startsWith('/api/')) {
    // SEC-006: never pass the browser's X-Forwarded-For to the API; forward only what the trusted edge appended.
    const headers = new Headers(req.headers);
    const ip = trustedClientIp(req.headers.get('x-forwarded-for'), Number(process.env.WEB_TRUSTED_PROXY_HOPS ?? 1));
    if (ip) headers.set('x-forwarded-for', ip);
    else headers.delete('x-forwarded-for');
    headers.delete('x-real-ip');
    return NextResponse.next({ request: { headers } });
  }
  const nonce = newNonce();
  const csp = buildCsp(nonce, {
    dev: process.env.NODE_ENV !== 'production',
    apiOrigin: process.env.NEXT_PUBLIC_API_URL || undefined,
  });

  const { pathname, search } = req.nextUrl;
  const decision = decideAccess({
    pathname,
    search,
    hasSession: Boolean(req.cookies.get(COOKIES.session)?.value || req.cookies.get(COOKIES.refresh)?.value),
    hasPlatformSession: Boolean(req.cookies.get(COOKIES.platform)?.value),
    // Permissions are checked in the admin layout, which has the session loaded.
  });

  const secure = (res: NextResponse) => {
    res.headers.set('Content-Security-Policy', csp);
    return res;
  };

  if (decision.action === 'redirect') return secure(NextResponse.redirect(new URL(decision.to, req.url)));
  if (decision.action === 'forbidden') {
    const url = req.nextUrl.clone();
    url.pathname = '/403';
    return secure(NextResponse.rewrite(url, { status: 403 }));
  }

  const headers = new Headers(req.headers);
  headers.set('x-nonce', nonce);
  headers.set('x-pathname', pathname);
  headers.set('x-search', search);
  headers.set('Content-Security-Policy', csp);
  return secure(NextResponse.next({ request: { headers } }));
}

export const config = {
  matcher: [
    '/api/:path*',
    {
      source:
        '/((?!api/|_next/static|_next/image|favicon.ico|brand/|icons/|manifest.webmanifest|sw.js|mockServiceWorker.js).*)',
      missing: [
        { type: 'header', key: 'next-router-prefetch' },
        { type: 'header', key: 'purpose', value: 'prefetch' },
      ],
    },
  ],
};
