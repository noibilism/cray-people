import type { NextConfig } from 'next';

const mock = process.env.NEXT_PUBLIC_API_MODE === 'mock' || process.env.NEXT_PUBLIC_API_MOCKING === 'enabled';
// Real mode targets the Goravel API (default port 3000); mock mode targets `npm run mock-api` (8080).
const apiInternal = (process.env.API_INTERNAL_URL ?? (mock ? 'http://localhost:8080' : 'http://localhost:3000')).replace(
  /\/$/,
  '',
);

const config: NextConfig = {
  output: 'standalone',
  reactStrictMode: true,
  poweredByHeader: false,
  eslint: { ignoreDuringBuilds: false },
  compress: true,
  // Optimised images (the logo) are content-addressed by URL and width; keep them a day instead of the 60 s default.
  images: { minimumCacheTTL: 86400 },
  // Same-origin proxy so auth cookies are first party. Browser calls /api/v1/*.
  async rewrites() {
    return [
      { source: '/api/v1/:path*', destination: `${apiInternal}/api/v1/:path*` },
      { source: '/healthz', destination: `${apiInternal}/healthz` },
    ];
  },
  // Links the API emits (search hits, notifications, widget tasks) that differ from the web route map.
  async redirects() {
    return [
      { source: '/policies/:id', destination: '/policies?doc=:id', permanent: false },
      { source: '/people/:id', destination: '/directory', permanent: false },
      // The link-invite notification points at /employee/apps; the employee area lives at the root.
      { source: '/employee/apps', destination: '/apps', permanent: false },
    ];
  },
  async headers() {
    // CSP is set per request with a nonce in middleware.ts.
    return [
      {
        source: '/:path*',
        headers: [
          { key: 'X-Frame-Options', value: 'DENY' },
          { key: 'X-Content-Type-Options', value: 'nosniff' },
          { key: 'Referrer-Policy', value: 'strict-origin-when-cross-origin' },
          { key: 'Permissions-Policy', value: 'camera=(), microphone=(), geolocation=(), payment=()' },
          { key: 'Strict-Transport-Security', value: 'max-age=63072000; includeSubDomains; preload' },
          { key: 'Cross-Origin-Opener-Policy', value: 'same-origin' },
        ],
      },
      {
        // Unversioned static assets: revalidate daily, serve stale while refreshing. (/_next/static is already immutable.)
        source: '/:dir(brand|icons)/:file*',
        headers: [{ key: 'Cache-Control', value: 'public, max-age=86400, stale-while-revalidate=604800' }],
      },
      {
        source: '/sw.js',
        headers: [
          { key: 'Cache-Control', value: 'no-cache' },
          { key: 'Service-Worker-Allowed', value: '/' },
        ],
      },
    ];
  },
};
export default config;
