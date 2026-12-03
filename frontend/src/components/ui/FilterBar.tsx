'use client';

import { useEffect, useState, type ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './Icon';

export function useDebounced<T>(value: T, ms = 300): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return v;
}

export function SearchInput({
  value,
  onChange,
  placeholder = 'Search',
  label,
  className,
  'data-testid': testId,
}: {
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  label?: string;
  className?: string;
  /** Put on the <input>, e.g. `search-people` */
  'data-testid'?: string;
}) {
  return (
    <div
      role="search"
      className={cn(
        'flex h-10 min-w-[220px] flex-1 items-center gap-2.5 rounded-ctl border border-[#D5E2F5] bg-white px-3 focus-within:outline focus-within:outline-[3px] focus-within:outline-offset-2 focus-within:outline-royal',
        className,
      )}
    >
      <Icon name="search" size={16} className="text-faint" />
      <input
        type="search"
        data-testid={testId}
        aria-label={label ?? placeholder}
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="min-w-0 flex-1 bg-transparent text-sm font-medium outline-none placeholder:text-faint"
      />
    </div>
  );
}

/** Row of search + filter controls + trailing actions. */
export function FilterBar({
  children,
  actions,
  className,
}: {
  children: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn('flex flex-wrap items-center gap-3', className)}>
      {children}
      {actions ? <div className="ml-auto flex items-center gap-2">{actions}</div> : null}
    </div>
  );
}

export function FilterChip({
  active,
  onClick,
  children,
}: {
  active: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={cn(
        'h-9 rounded-full border px-3.5 text-[13px] font-bold',
        active ? 'border-navy bg-navy text-white' : 'border-[#D5E2F5] bg-white text-muted hover:bg-tint',
      )}
    >
      {children}
    </button>
  );
}
