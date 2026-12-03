import Link from 'next/link';
import type { ReactNode } from 'react';
import { BrandLogo, TriBar } from '@/components/auth/BrandLogo';

/** Public careers site. No session, no app chrome. */
export default function CareersLayout({ children }: { children: ReactNode }) {
  return (
    <div className="min-h-dvh bg-page">
      <TriBar />
      <header className="border-b border-line bg-white">
        <div className="mx-auto flex h-16 max-w-[1120px] items-center justify-between px-4 md:px-8">
          <Link href="/careers" className="flex items-center gap-3" aria-label="Careers home">
            <BrandLogo height={26} />
            <span className="h-5 w-px bg-[#D5E2F5]" aria-hidden="true" />
            <span className="text-[13px] font-extrabold text-royal">Careers</span>
          </Link>
          <Link href="/login" className="text-[13px] font-bold text-muted hover:text-navy">
            Employee sign in
          </Link>
        </div>
      </header>
      <main id="main" tabIndex={-1} className="mx-auto w-full max-w-[1120px] px-4 py-8 outline-none md:px-8">
        {children}
      </main>
    </div>
  );
}
