import Link from 'next/link';
import { Fragment } from 'react';
import { cn } from '@/lib/cn';

export interface Crumb {
  label: string;
  href?: string;
}

export function Breadcrumb({ items, className }: { items: Crumb[]; className?: string }) {
  return (
    <nav aria-label="Breadcrumb" className={cn('min-w-0 text-[13px] text-muted', className)}>
      <ol className="flex min-w-0 items-center gap-1.5 whitespace-nowrap">
        {items.map((c, i) => {
          const last = i === items.length - 1;
          return (
            <Fragment key={`${c.label}-${i}`}>
              <li
                className={cn('min-w-0 truncate', last && 'font-extrabold text-navy')}
                aria-current={last ? 'page' : undefined}
              >
                {c.href && !last ? (
                  <Link href={c.href} className="font-bold text-royal hover:underline">
                    {c.label}
                  </Link>
                ) : (
                  c.label
                )}
              </li>
              {!last ? (
                <li aria-hidden="true" className="px-0.5">
                  /
                </li>
              ) : null}
            </Fragment>
          );
        })}
      </ol>
    </nav>
  );
}
