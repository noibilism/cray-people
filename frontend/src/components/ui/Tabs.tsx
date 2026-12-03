'use client';

import Link from 'next/link';
import { useRef, type KeyboardEvent, type ReactNode } from 'react';
import { cn } from '@/lib/cn';

export interface TabItem {
  /** `tab-<id>` test id; defaults to the lowercase label */
  id?: string;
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
            data-testid={`tab-${t.id ?? t.label.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`}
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

export interface StateTabItem {
  id: string;
  label: string;
  count?: number;
}

/**
 * In-page tabs driven by state (buttons, not routes). `tab-<id>` on each tab and `panel-<id>` on the active panel
 * (see qa/TESTIDS.md). Arrow keys, Home and End move between tabs.
 */
export function StateTabs({
  tabs,
  active,
  onChange,
  label = 'Sections',
  className,
}: {
  tabs: StateTabItem[];
  active: string;
  onChange: (id: string) => void;
  label?: string;
  className?: string;
}) {
  const refs = useRef<Record<string, HTMLButtonElement | null>>({});
  const onKey = (e: KeyboardEvent, i: number) => {
    let n = -1;
    if (e.key === 'ArrowRight') n = (i + 1) % tabs.length;
    else if (e.key === 'ArrowLeft') n = (i - 1 + tabs.length) % tabs.length;
    else if (e.key === 'Home') n = 0;
    else if (e.key === 'End') n = tabs.length - 1;
    if (n < 0) return;
    e.preventDefault();
    const t = tabs[n];
    if (t) {
      onChange(t.id);
      refs.current[t.id]?.focus();
    }
  };
  return (
    <div role="tablist" aria-label={label} className={cn('flex flex-wrap gap-1.5 border-b border-line', className)}>
      {tabs.map((t, i) => {
        const on = t.id === active;
        return (
          <button
            key={t.id}
            ref={(el) => {
              refs.current[t.id] = el;
            }}
            type="button"
            role="tab"
            id={`tabbtn-${t.id}`}
            data-testid={`tab-${t.id}`}
            aria-selected={on}
            aria-controls={`panel-${t.id}`}
            tabIndex={on ? 0 : -1}
            onClick={() => onChange(t.id)}
            onKeyDown={(e) => onKey(e, i)}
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
          </button>
        );
      })}
    </div>
  );
}

/** Renders only the active panel of a <StateTabs>. */
export function TabPanel({ id, active, children }: { id: string; active: string; children: ReactNode }) {
  if (id !== active) return null;
  return (
    <div role="tabpanel" id={`panel-${id}`} data-testid={`panel-${id}`} aria-labelledby={`tabbtn-${id}`}>
      {children}
    </div>
  );
}
