'use client';

import { useRef, type KeyboardEvent, type ReactNode } from 'react';
import { cn } from '@/lib/cn';

export interface TabDef {
  id: string;
  label: string;
  count?: number;
}

/** In-page tabs (state, not routes). `tab-<id>` on the tab, `panel-<id>` on the active panel. */
export function TabBar({
  tabs,
  active,
  onChange,
  label,
  className,
}: {
  tabs: TabDef[];
  active: string;
  onChange: (id: string) => void;
  label: string;
  className?: string;
}) {
  const refs = useRef<Record<string, HTMLButtonElement | null>>({});
  const onKey = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
    e.preventDefault();
    const next = tabs[(i + (e.key === 'ArrowRight' ? 1 : tabs.length - 1)) % tabs.length];
    if (!next) return;
    onChange(next.id);
    refs.current[next.id]?.focus();
  };
  return (
    <div
      role="tablist"
      aria-label={label}
      className={cn('flex gap-1.5 overflow-x-auto border-b border-line', className)}
    >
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
            id={`tab-${t.id}`}
            data-testid={`tab-${t.id}`}
            aria-selected={on}
            aria-controls={`panel-${t.id}`}
            tabIndex={on ? 0 : -1}
            onClick={() => onChange(t.id)}
            onKeyDown={(e) => onKey(e, i)}
            className={cn(
              '-mb-px flex h-11 flex-none items-center gap-2 whitespace-nowrap border-b-2 px-3.5 text-sm',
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

export function TabPanel({ id, active, children }: { id: string; active: string; children: ReactNode }) {
  if (id !== active) return null;
  return (
    <div role="tabpanel" id={`panel-${id}`} aria-labelledby={`tab-${id}`} data-testid={`panel-${id}`}>
      {children}
    </div>
  );
}
