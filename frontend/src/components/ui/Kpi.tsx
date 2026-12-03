import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Sparkline } from '@/components/charts/Sparkline';
import { DeltaPill } from './Chip';

export function Kpi({
  label,
  value,
  sub,
  delta,
  deltaInvert,
  spark,
  color = '#1E498F',
  className,
  'data-testid': testId,
}: {
  label: string;
  value: ReactNode;
  sub?: ReactNode;
  delta?: number;
  deltaInvert?: boolean;
  spark?: number[];
  color?: string;
  className?: string;
  'data-testid'?: string;
}) {
  return (
    <div
      data-testid={testId}
      className={cn(
        'flex min-w-0 flex-col gap-2 rounded-card border border-line bg-white p-5 shadow-card',
        className,
      )}
    >
      <p className="text-[13px] font-semibold text-muted">{label}</p>
      <div className="flex items-end justify-between gap-2">
        <p className="text-[30px] font-extrabold leading-none tracking-[-1px]">{value}</p>
        {spark && spark.length > 1 ? (
          <Sparkline values={spark} color={color} label={`${label} trend`} />
        ) : null}
      </div>
      <div className="flex items-center gap-2 text-[13px] text-muted">
        {delta !== undefined ? <DeltaPill value={delta} invert={deltaInvert} /> : null}
        {sub}
      </div>
    </div>
  );
}

export function KpiGrid({
  children,
  min = 200,
  className,
}: {
  children: ReactNode;
  min?: number;
  className?: string;
}) {
  return (
    <div
      className={cn('grid gap-4', className)}
      style={{ gridTemplateColumns: `repeat(auto-fit, minmax(${min}px, 1fr))` }}
    >
      {children}
    </div>
  );
}
