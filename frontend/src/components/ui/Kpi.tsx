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
  flat = false,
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
  flat?: boolean;
  className?: string;
  'data-testid'?: string;
}) {
  return (
    <div
      data-testid={testId}
      className={cn(
        'flex min-w-0 flex-col gap-1.5',
        flat ? 'px-4 py-3.5' : 'rounded-card border border-line bg-white p-5 shadow-card',
        className,
      )}
    >
      <p className={flat ? 'text-[11px] font-bold uppercase tracking-wider text-muted' : 'text-[13px] font-semibold text-muted'}>{label}</p>
      <div className={flat ? 'flex flex-col gap-1.5' : 'flex items-end justify-between gap-2'}>
        <p className={flat ? 'text-[24px] font-extrabold leading-none tracking-[-0.5px]' : 'text-[30px] font-extrabold leading-none tracking-[-1px]'}>{value}</p>
        {spark && spark.length > 1 ? (
          <Sparkline values={spark} color={color} label={`${label} trend`} />
        ) : null}
      </div>
      <div className={flat ? 'flex min-h-[18px] items-center gap-1.5 text-xs text-muted' : 'flex items-center gap-2 text-[13px] text-muted'}>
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

/**
 * One connected strip of figures (ERP style). Cells share a single card and are divided by hairlines.
 * Cells wrap by width and each row stretches to fill, so the strip never leaves a gap or a lone card.
 */
export function KpiStrip({ children, className, min = 128 }: { children: ReactNode; className?: string; min?: number }) {
  return (
    <div
      data-testid="kpi-strip"
      className={cn('flex flex-wrap gap-px overflow-hidden rounded-card border border-line bg-line shadow-card', className)}
      style={{ ['--kpi-min' as string]: `${min}px` }}
    >
      {children}
    </div>
  );
}

/** A cell of a KpiStrip. Wrap each Kpi (flat) in one so it can grow with its row. */
export function KpiCell({ children, 'data-testid': testId }: { children: ReactNode; 'data-testid'?: string }) {
  return (
    <div data-testid={testId} className="min-w-0 flex-[1_1_var(--kpi-min)] bg-white">
      {children}
    </div>
  );
}
