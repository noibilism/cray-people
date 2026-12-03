export function buildCsp(nonce: string, opts: { dev?: boolean; apiOrigin?: string } = {}): string {
  const connect = [
    "'self'",
    ...(opts.apiOrigin ? [opts.apiOrigin] : []),
    ...(opts.dev ? ['ws:', 'http://localhost:*'] : []),
  ];
  const directives: Record<string, string[]> = {
    'default-src': ["'self'"],
    'script-src': ["'self'", `'nonce-${nonce}'`, "'strict-dynamic'", ...(opts.dev ? ["'unsafe-eval'"] : [])],
    'style-src': ["'self'", `'nonce-${nonce}'`, ...(opts.dev ? ["'unsafe-inline'"] : [])],
    // React inline style attributes (charts, progress bars) need this; scripts stay nonce-only.
    'style-src-attr': ["'unsafe-inline'"],
    'img-src': ["'self'", 'data:', 'blob:'],
    // Course videos and policy files are served same-origin through /api/v1/public/... (signed, 15 min), so media
    // needs no external storage origin. If the API ever signs URLs on another origin, proxy them instead of widening this.
    'media-src': ["'self'", 'blob:'],
    'font-src': ["'self'"],
    'connect-src': connect,
    'worker-src': ["'self'"],
    'manifest-src': ["'self'"],
    'frame-ancestors': ["'none'"],
    'base-uri': ["'self'"],
    'form-action': ["'self'"],
    'object-src': ["'none'"],
  };
  const parts = Object.entries(directives).map(([k, v]) => `${k} ${v.join(' ')}`);
  // CSP_UPGRADE_INSECURE=0 turns this off for plain-http local runs (an absolute http://localhost URL in API data would otherwise be upgraded to https and fail).
  if (!opts.dev && process.env.CSP_UPGRADE_INSECURE !== '0') parts.push('upgrade-insecure-requests');
  return parts.join('; ');
}

export function newNonce(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  let s = '';
  bytes.forEach((b) => (s += String.fromCharCode(b)));
  return btoa(s);
}
