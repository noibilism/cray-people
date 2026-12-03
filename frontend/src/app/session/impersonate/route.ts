import { NextResponse, type NextRequest } from 'next/server';
import { COOKIES } from '@/lib/config';

/**
 * Opens the tenant console with a read-only support token issued by POST /platform/tenants/{id}/impersonate.
 * The browser cannot set an httpOnly cookie, so the platform page hands the token to this route once.
 * The token is the tenant realm's own access token: the API enforces read-only, the 30 minute cap and the audit trail.
 * DELETE ends the session locally (the API token also expires on its own).
 */
export async function POST(req: NextRequest) {
  const origin = req.headers.get('origin');
  if (origin && new URL(origin).host !== req.nextUrl.host)
    return NextResponse.json({ error: 'bad origin' }, { status: 403 });
  let body: { token?: unknown; expires_at?: unknown };
  try {
    body = (await req.json()) as typeof body;
  } catch {
    return NextResponse.json({ error: 'bad request' }, { status: 400 });
  }
  const token = typeof body.token === 'string' ? body.token : '';
  const expires = typeof body.expires_at === 'string' ? Date.parse(body.expires_at) : NaN;
  const seconds = Math.floor((expires - Date.now()) / 1000);
  if (!/^[\w-]+\.[\w-]+\.[\w-]+$/.test(token) || !(seconds > 0) || seconds > 31 * 60)
    return NextResponse.json({ error: 'invalid session' }, { status: 400 });
  const res = NextResponse.json({ ok: true });
  res.cookies.set(COOKIES.session, token, {
    httpOnly: true,
    sameSite: 'lax',
    secure: req.nextUrl.protocol === 'https:',
    path: '/',
    maxAge: seconds,
  });
  // A support session must not ride on someone's refresh token.
  res.cookies.delete({ name: COOKIES.refresh, path: '/api/v1/auth' });
  return res;
}

export async function DELETE(req: NextRequest) {
  const res = NextResponse.json({ ok: true });
  res.cookies.delete(COOKIES.session);
  res.cookies.delete({ name: COOKIES.refresh, path: '/api/v1/auth' });
  res.cookies.delete(COOKIES.csrf);
  void req;
  return res;
}
