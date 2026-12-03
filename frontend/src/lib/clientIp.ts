/**
 * Client address for the API proxy (SEC-006). The browser can send any X-Forwarded-For, so it is never
 * forwarded as is: the middleware keeps only the entry that the trusted edge (Railway, Cloudflare)
 * appended, `hops` entries from the right. Next's rewrite then appends the edge address it saw, so the API
 * receives "<client>, <edge>" and trusts TRUSTED_PROXY_HOPS=2 behind this web tier (1 when called directly).
 */
export function trustedClientIp(xff: string | null | undefined, hops: number): string | null {
  const n = Number.isFinite(hops) && hops > 0 ? Math.floor(hops) : 1;
  const parts = (xff ?? '')
    .split(',')
    .map((p) => p.trim())
    .filter(Boolean);
  const ip = parts.length >= n ? parts[parts.length - n] : undefined;
  if (!ip) return null;
  // IPv4 or IPv6 literal only; anything else is dropped rather than forwarded.
  return /^[0-9a-fA-F:.]{2,45}$/.test(ip) ? ip : null;
}
