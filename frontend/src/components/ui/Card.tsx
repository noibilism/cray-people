import type { HTMLAttributes, ReactNode } from 'react';
import { cn } from '@/lib/cn';

export function Card({
  className,
  padded = true,
  ...rest
}: HTMLAttributes<HTMLElement> & { padded?: boolean }) {
  return (
    <section
      className={cn(
        'min-w-0 rounded-card border border-line bg-white shadow-card',
        padded && 'p-6',
        className,
      )}
      {...rest}
    />
  );
}

/** Card with a title row (h2) and optional right-hand actions. */
export function Panel({
  title,
  description,
  actions,
  children,
  className,
  headingLevel = 2,
  padded = true,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  children?: ReactNode;
  className?: string;
  headingLevel?: 2 | 3;
  padded?: boolean;
}) {
  const H = `h${headingLevel}` as 'h2' | 'h3';
  return (
    <Card className={cn('overflow-hidden', className)} padded={false}>
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line bg-[#F3F7FD] px-5 py-3">
        <div className="min-w-0">
          <H className="text-[15px] font-extrabold tracking-tight">{title}</H>
          {description ? <p className="mt-0.5 text-xs text-muted">{description}</p> : null}
        </div>
        {actions ? <div className="flex items-center gap-2">{actions}</div> : null}
      </div>
      {padded ? <div className="p-5">{children}</div> : children}
    </Card>
  );
}

export function PageHeader({
  title,
  description,
  actions,
  className,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn('flex flex-wrap items-center justify-between gap-4', className)}>
      <div className="min-w-0">
        <h1 className="text-[26px] font-extrabold leading-tight tracking-[-0.6px]">{title}</h1>
        {description ? <p className="mt-1 text-sm text-muted">{description}</p> : null}
      </div>
      {actions ? <div className="flex flex-wrap gap-2.5">{actions}</div> : null}
    </div>
  );
}
