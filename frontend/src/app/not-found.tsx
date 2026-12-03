import Link from 'next/link';
import { BrandLogo } from '@/components/auth/BrandLogo';

export default function NotFound() {
  return (
    <main id="main" className="flex min-h-dvh items-center justify-center bg-page px-4">
      <div className="w-full max-w-md rounded-card border border-line bg-white p-8 text-center shadow-card">
        <div className="mb-6 flex justify-center">
          <BrandLogo />
        </div>
        <p className="text-sm font-extrabold tracking-wider text-coral">404</p>
        <h1 className="mt-1 text-2xl font-extrabold">Page not found</h1>
        <p className="mt-2 text-sm text-muted">The page you are looking for does not exist or has moved.</p>
        <Link
          href="/"
          className="mt-6 inline-flex h-10 items-center rounded-ctl bg-navy px-5 text-sm font-bold text-white"
        >
          Go home
        </Link>
      </div>
    </main>
  );
}
