import type { ReactNode } from 'react';
import { BrandLogo, TriBar } from './BrandLogo';

export function AuthShell({
  title,
  subtitle,
  children,
  footer,
  tag,
  testId,
}: {
  title: string;
  subtitle?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  tag?: string;
  testId?: string;
}) {
  return (
    <main id="main" data-testid={testId} className="flex min-h-dvh flex-col bg-page">
      <TriBar />
      <div className="flex flex-1 items-center justify-center px-4 py-10">
        <div className="w-full max-w-[440px]">
          <div className="mb-6 flex items-center justify-center gap-3">
            <BrandLogo height={30} />
            {tag ? (
              <span className="rounded-md bg-navy px-2 py-[3px] text-[11px] font-extrabold tracking-[1px] text-yellow">
                {tag}
              </span>
            ) : null}
          </div>
          <div className="rounded-card border border-line bg-white p-8 shadow-card">
            <h1 className="text-2xl font-extrabold tracking-tight">{title}</h1>
            {subtitle ? <p className="mt-1.5 text-sm text-muted">{subtitle}</p> : null}
            <div className="mt-6">{children}</div>
          </div>
          {footer ? <div className="mt-5 text-center text-[13px] text-muted">{footer}</div> : null}
        </div>
      </div>
    </main>
  );
}
