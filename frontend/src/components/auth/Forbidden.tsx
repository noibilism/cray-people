import Link from 'next/link';
import { BrandLogo } from './BrandLogo';

export function Forbidden({ home = '/' }: { home?: string }) {
  return (
    <main id="main" data-testid="page-403" className="flex min-h-dvh items-center justify-center bg-page px-4">
      <div className="w-full max-w-md rounded-card border border-line bg-white p-8 text-center shadow-card">
        <div className="mb-6 flex justify-center">
          <BrandLogo />
        </div>
        <p className="text-sm font-extrabold tracking-wider text-coral">403</p>
        <h1 className="mt-1 text-2xl font-extrabold">You do not have access</h1>
        <p className="mt-2 text-sm text-muted">
          Your role does not include this area. If you think this is a mistake, ask an administrator to review
          your permissions.
        </p>
        <Link
          href={home}
          className="mt-6 inline-flex h-10 items-center rounded-ctl bg-navy px-5 text-sm font-bold text-white"
        >
          Back to Happy People
        </Link>
      </div>
    </main>
  );
}
