import * as crypto from 'node:crypto';

export const b64u = (b: Buffer | string): string => Buffer.from(b).toString('base64url');
export const unb64u = (s: string): string => Buffer.from(s, 'base64url').toString('utf8');

export interface Parts { header: Record<string, any>; payload: Record<string, any>; sig: string }

export function decode(token: string): Parts {
  const [h, p, s] = token.split('.');
  return { header: JSON.parse(unb64u(h)), payload: JSON.parse(unb64u(p)), sig: s ?? '' };
}

export function encode(header: object, payload: object, sig = ''): string {
  return `${b64u(JSON.stringify(header))}.${b64u(JSON.stringify(payload))}.${sig}`;
}

/** Sign HS256 with a known secret (only possible when JWT_SECRET is available to QA). */
export function signHS256(header: object, payload: object, secret: string): string {
  const head = b64u(JSON.stringify({ ...header, alg: 'HS256' }));
  const body = b64u(JSON.stringify(payload));
  const sig = crypto.createHmac('sha256', secret).update(`${head}.${body}`).digest('base64url');
  return `${head}.${body}.${sig}`;
}

export interface Attack { name: string; token: string; note?: string }

/** Build the standard tampering set from a legitimate token. */
export function tamperSet(token: string, opts: { otherTenantId?: string; secret?: string } = {}): Attack[] {
  const { header, payload, sig } = decode(token);
  const out: Attack[] = [
    { name: 'alg=none, empty signature', token: encode({ ...header, alg: 'none' }, payload, '') },
    { name: 'alg=None (case variant)', token: encode({ ...header, alg: 'None' }, payload, '') },
    { name: 'alg=none keeping original signature', token: encode({ ...header, alg: 'none' }, payload, sig) },
    { name: 'signature stripped', token: `${token.split('.').slice(0, 2).join('.')}.` },
    { name: 'signature removed entirely (2 segments)', token: token.split('.').slice(0, 2).join('.') },
    { name: 'signature flipped', token: `${token.split('.').slice(0, 2).join('.')}.${sig.split('').reverse().join('')}` },
    { name: 'alg switched to HS512 keeping signature', token: encode({ ...header, alg: 'HS512' }, payload, sig) },
    { name: 'wrong kid (nonexistent)', token: encode({ ...header, kid: 'does-not-exist' }, payload, sig) },
    { name: 'kid path traversal', token: encode({ ...header, kid: '../../../../dev/null' }, payload, sig) },
    { name: 'kid SQL injection', token: encode({ ...header, kid: "x' UNION SELECT 'k'--" }, payload, sig) },
    { name: 'jku/jwk header injection', token: encode({ ...header, jku: 'http://127.0.0.1:9/jwks.json', jwk: { kty: 'oct', k: 'AA' } }, payload, sig) },
    { name: 'payload exp extended, original signature', token: encode(header, { ...payload, exp: (payload.exp ?? 0) + 86400 * 365 }, sig) },
    { name: 'payload tid swapped to other tenant, original signature', token: encode(header, { ...payload, tid: opts.otherTenantId ?? '00000000-0000-4000-8000-000000000001' }, sig) },
    { name: 'payload privilege escalation, original signature', token: encode(header, { ...payload, roles: ['hr_admin'], permissions: ['payroll:approve', 'settings'], is_admin: true }, sig) },
    { name: 'payload aud changed, original signature', token: encode(header, { ...payload, aud: 'platform' }, sig) },
    { name: 'garbage', token: 'not.a.jwt' },
    { name: 'empty', token: '' },
  ];
  if (opts.secret) {
    const now = Math.floor(Date.now() / 1000);
    out.push(
      { name: 'VALIDLY SIGNED but expired', token: signHS256(header, { ...payload, iat: now - 7200, exp: now - 3600 }, opts.secret), note: 'needs JWT_SECRET' },
      { name: 'VALIDLY SIGNED with tid of other tenant on this host', token: signHS256(header, { ...payload, tid: opts.otherTenantId ?? '00000000-0000-4000-8000-000000000001' }, opts.secret), note: 'needs JWT_SECRET' },
      { name: 'VALIDLY SIGNED wrong audience', token: signHS256(header, { ...payload, aud: 'someone-else' }, opts.secret), note: 'needs JWT_SECRET' },
      { name: 'VALIDLY SIGNED wrong issuer', token: signHS256(header, { ...payload, iss: 'evil' }, opts.secret), note: 'needs JWT_SECRET' },
      { name: 'VALIDLY SIGNED, no exp', token: signHS256(header, Object.fromEntries(Object.entries(payload).filter(([k]) => k !== 'exp')), opts.secret), note: 'needs JWT_SECRET' },
    );
  }
  return out;
}
