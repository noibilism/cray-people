'use client';

import { Icon } from '@/components/ui/Icon';
import { cn } from '@/lib/cn';

/** List search field (same look as the design system SearchInput) with a data-testid on the real input. */
export function SearchBox({
  value,
  onChange,
  placeholder,
  label,
  testId,
  className,
}: {
  value: string;
  onChange: (v: string) => void;
  placeholder: string;
  label: string;
  testId: string;
  className?: string;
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
        aria-label={label}
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="min-w-0 flex-1 bg-transparent text-sm font-medium outline-none placeholder:text-faint"
      />
    </div>
  );
}
