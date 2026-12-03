import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

export type ChipKind = 'good' | 'warn' | 'bad' | 'info' | 'neutral' | 'navy' | 'yellow';

const styles: Record<ChipKind, { box: string; dot: string | null }> = {
  info: { box: 'bg-tint text-royal', dot: 'bg-royal' },
  warn: { box: 'bg-warn-bg text-warn', dot: 'bg-warn-dot' },
  bad: { box: 'bg-bad-bg text-bad', dot: 'bg-bad-dot' },
  good: { box: 'bg-good-bg text-good', dot: 'bg-good-dot' },
  neutral: { box: 'bg-soft text-[#3F5680]', dot: 'bg-[#8EA0C0]' },
  navy: { box: 'bg-navy text-white', dot: null },
  yellow: { box: 'bg-yellow text-navy', dot: null },
};

export function Chip({
  kind = 'info',
  children,
  className,
  'data-testid': testId,
}: {
  kind?: ChipKind;
  children: ReactNode;
  className?: string;
  /** e.g. `status-tenant` (qa/TESTIDS.md) */
  'data-testid'?: string;
}) {
  const s = styles[kind];
  return (
    <span
      data-testid={testId}
      className={cn(
        'inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-[3px] text-xs font-bold leading-[18px]',
        s.box,
        className,
      )}
    >
      {s.dot ? <span className={cn('h-1.5 w-1.5 flex-none rounded-full', s.dot)} aria-hidden="true" /> : null}
      {children}
    </span>
  );
}

export function DeltaPill({
  value,
  suffix = '%',
  invert = false,
}: {
  value: number;
  suffix?: string;
  invert?: boolean;
}) {
  const up = value > 0;
  const flat = value === 0;
  const goodDir = invert ? !up : up;
  const kind = flat ? 'bg-soft text-[#3F5680]' : goodDir ? 'bg-good-bg text-good' : 'bg-bad-bg text-bad';
  return (
    <span className={cn('inline-flex items-center rounded-full px-2 py-0.5 text-xs font-bold', kind)}>
      <span aria-hidden="true">{flat ? '' : up ? '▲ ' : '▼ '}</span>
      <span className="sr-only">{flat ? 'No change' : up ? 'Up' : 'Down'} </span>
      {Math.abs(value)}
      {suffix}
    </span>
  );
}
