'use client';

import { useState } from 'react';
import { Icon } from '@/components/ui';
import { cn } from '@/lib/cn';
import { parseYmd, ymd } from '@/features/selfservice/common';

export interface DayMark {
  date: string;
  kind: 'leave' | 'holiday' | 'team' | 'pending';
  label?: string;
}

const DOW = ['M', 'T', 'W', 'T', 'F', 'S', 'S'];

/** Monday-first month grid. Marks are colour plus a text label (never colour alone). */
export function MonthGrid({
  marks,
  initial,
  onMonthChange,
  testId,
  compact,
}: {
  marks: DayMark[];
  initial?: Date;
  onMonthChange?: (first: string, last: string) => void;
  testId?: string;
  compact?: boolean;
}) {
  const [cursor, setCursor] = useState(() => {
    const d = initial ?? new Date();
    return new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), 1));
  });
  const y = cursor.getUTCFullYear();
  const m = cursor.getUTCMonth();
  const lead = (cursor.getUTCDay() + 6) % 7;
  const days = new Date(Date.UTC(y, m + 1, 0)).getUTCDate();
  const cells: (string | null)[] = [...Array<null>(lead).fill(null)];
  for (let d = 1; d <= days; d++) cells.push(ymd(new Date(Date.UTC(y, m, d))));
  const byDate = new Map<string, DayMark[]>();
  for (const mk of marks) {
    const list = byDate.get(mk.date) ?? [];
    list.push(mk);
    byDate.set(mk.date, list);
  }
  const title = new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(
    cursor,
  );
  const move = (delta: number) => {
    const next = new Date(Date.UTC(y, m + delta, 1));
    setCursor(next);
    onMonthChange?.(ymd(next), ymd(new Date(Date.UTC(next.getUTCFullYear(), next.getUTCMonth() + 1, 0))));
  };
  const cls: Record<DayMark['kind'], string> = {
    leave: 'bg-royal text-white',
    pending: 'bg-yellow text-navy',
    holiday: 'bg-good-bg text-good',
    team: 'bg-tint text-royal',
  };
  return (
    <div data-testid={testId}>
      <div className="mb-2 flex items-center justify-between">
        <h3 className="text-[15px] font-extrabold" aria-live="polite">
          {title}
        </h3>
        <div className="flex gap-1">
          <button
            type="button"
            aria-label="Previous month"
            onClick={() => move(-1)}
            className="flex h-9 w-9 items-center justify-center rounded-ctl text-muted hover:bg-tint"
          >
            <Icon name="chevronLeft" size={16} />
          </button>
          <button
            type="button"
            aria-label="Next month"
            onClick={() => move(1)}
            className="flex h-9 w-9 items-center justify-center rounded-ctl text-muted hover:bg-tint"
          >
            <Icon name="chevronRight" size={16} />
          </button>
        </div>
      </div>
      <div role="grid" aria-label={title} className="grid grid-cols-7 gap-1 text-center text-xs">
        {DOW.map((d, i) => (
          <div key={i} role="columnheader" className="py-1 font-bold text-muted">
            {d}
          </div>
        ))}
        {cells.map((c, i) => {
          if (!c) return <div key={`b${i}`} role="gridcell" aria-hidden="true" />;
          const ms = byDate.get(c) ?? [];
          const top = ms[0];
          const weekend = [5, 6].includes(i % 7);
          const label = ms.map((x) => x.label ?? x.kind).join(', ');
          return (
            <div
              key={c}
              role="gridcell"
              data-testid="calendar-day"
              data-date={c}
              data-kind={top?.kind}
              title={label || undefined}
              aria-label={`${parseYmd(c).getUTCDate()} ${title}${label ? `: ${label}` : ''}`}
              className={cn(
                'relative flex items-center justify-center rounded-lg font-semibold',
                compact ? 'h-9' : 'h-11',
                top ? cls[top.kind] : weekend ? 'text-faint' : 'text-navy',
              )}
            >
              {parseYmd(c).getUTCDate()}
              {ms.length > 1 ? (
                <span className="absolute right-1 top-0.5 text-[9px] font-extrabold" aria-hidden="true">
                  +{ms.length - 1}
                </span>
              ) : null}
            </div>
          );
        })}
      </div>
    </div>
  );
}
