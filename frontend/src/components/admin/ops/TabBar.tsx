'use client';

import { useRef, type KeyboardEvent, type ReactNode } from 'react';
import { cn } from '@/lib/cn';

export interface TabDef {
  key: string;
  label: string;
  count?: number | undefined;
}

/** Button tabs with roving focus. Test ids: `tab-<key>`; pair with <TabPanel name={key}>. */
export function TabBar({
  tabs,
  active,
  onChange,
  label = 'Sections',
  idPrefix = 'tabs',
}: {
  tabs: TabDef[];
  active: string;
  onChange: (key: string) => void;
  label?: string;
  idPrefix?: string;
}) {
  const refs = useRef<Record<string, HTMLButtonElement | null>>({});
  function onKey(e: KeyboardEvent, i: number) {
    let n = -1;
    if (e.key === 'ArrowRight') n = (i + 1) % tabs.length;
    else if (e.key === 'ArrowLeft') n = (i - 1 + tabs.length) % tabs.length;
    else if (e.key === 'Home') n = 0;
    else if (e.key === 'End') n = tabs.length - 1;
    if (n < 0) return;
    e.preventDefault();
    const t = tabs[n];
    if (!t) return;
    onChange(t.key);
    refs.current[t.key]?.focus();
  }
  return (
    <div role="tablist" aria-label={label} className="flex flex-wrap gap-1.5 border-b border-line">
      {tabs.map((t, i) => {
        const on = t.key === active;
        return (
          <button
            key={t.key}
            ref={(el) => {
              refs.current[t.key] = el;
            }}
            type="button"
            role="tab"
            id={`${idPrefix}-tab-${t.key}`}
            aria-selected={on}
            aria-controls={`${idPrefix}-panel-${t.key}`}
            tabIndex={on ? 0 : -1}
            data-testid={`tab-${t.key}`}
            onClick={() => onChange(t.key)}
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

/** Renders only the active panel. Test id `panel-<name>`. */
export function TabPanel({
  name,
  active,
  idPrefix = 'tabs',
  children,
  className,
}: {
  name: string;
  active: string;
  idPrefix?: string;
  children: ReactNode;
  className?: string;
}) {
  if (name !== active) return null;
  return (
    <div
      role="tabpanel"
      id={`${idPrefix}-panel-${name}`}
      aria-labelledby={`${idPrefix}-tab-${name}`}
      data-testid={`panel-${name}`}
      className={className}
    >
      {children}
    </div>
  );
}
