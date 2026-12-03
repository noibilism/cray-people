import Link from 'next/link';
import { cn } from '@/lib/cn';

export interface TabItem {
  label: string;
  href: string;
  count?: number;
}

/** Link-based tabs. Pass the active href (usually from usePathname) or `activeLabel`. */
export function Tabs({
  items,
  active,
  label = 'Sections',
  className,
}: {
  items: TabItem[];
  active: string;
  label?: string;
  className?: string;
}) {
  return (
    <nav aria-label={label} className={cn('flex flex-wrap gap-1.5 border-b border-line', className)}>
      {items.map((t) => {
        const on = t.href === active || t.label === active;
        return (
          <Link
            key={t.href}
            href={t.href}
            aria-current={on ? 'page' : undefined}
            className={cn(
              '-mb-px flex h-11 items-center gap-2 border-b-2 px-3.5 text-sm',
              on
                ? 'border-royal font-extrabold text-navy'
                : 'border-transparent font-semibold text-muted hover:text-navy',
            )}
          >
            {t.label}
            {t.count !== undefined ? (
              <span className="rounded-full bg-soft px-1.5 text-[11px] font-bold text-muted">{t.count}</span>
            ) : null}
          </Link>
        );
      })}
    </nav>
  );
}
