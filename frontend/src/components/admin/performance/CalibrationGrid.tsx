'use client';

import { useMemo, useState, type DragEvent, type KeyboardEvent } from 'react';
import { Avatar, Chip, useToast } from '@/components/ui';
import { cn } from '@/lib/cn';
import { errorMessage } from '@/lib/errors';
import {
  DEFAULT_TARGETS,
  RATINGS,
  useSetRating,
  type CalibrationItem,
  type RatingKey,
} from '@/features/performance';

const COLS = [{ key: 'unrated', label: 'Not rated' }, ...RATINGS] as const;

function nameOf(i: CalibrationItem): string {
  return i.name ?? i.employee ?? i.id;
}

/** Calibration grid: drag a card to a column, or use the select / arrow keys. Ratings save immediately. */
export function CalibrationGrid({
  items,
  targets,
}: {
  items: CalibrationItem[];
  targets?: Record<string, number> | undefined;
}) {
  const set = useSetRating();
  const toast = useToast();
  const [over, setOver] = useState<string | null>(null);
  const [live, setLive] = useState('');

  const grouped = useMemo(() => {
    const g: Record<string, CalibrationItem[]> = {
      unrated: [],
      exceeds: [],
      meets: [],
      needs_improvement: [],
    };
    for (const i of items) (g[i.rating && g[i.rating] ? i.rating : 'unrated'] as CalibrationItem[]).push(i);
    return g;
  }, [items]);
  const rated = items.length - (grouped.unrated?.length ?? 0);

  function move(i: CalibrationItem, rating: RatingKey) {
    if (i.rating === rating) return;
    set.mutate(
      { id: i.id, rating },
      {
        onSuccess: () => setLive(`${nameOf(i)} moved to ${RATINGS.find((r) => r.key === rating)?.label}`),
        onError: (e) => toast.error('Could not save the rating', errorMessage(e)),
      },
    );
  }

  function onKey(e: KeyboardEvent, i: CalibrationItem) {
    if (e.target !== e.currentTarget) return;
    const order: RatingKey[] = RATINGS.map((r) => r.key);
    const idx = i.rating ? order.indexOf(i.rating as RatingKey) : -1;
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault();
      const next = e.key === 'ArrowRight' ? Math.min(order.length - 1, idx + 1) : Math.max(0, idx - 1);
      const r = order[idx === -1 && e.key === 'ArrowLeft' ? 1 : next];
      if (r) move(i, r);
    }
  }

  function onDrop(e: DragEvent, col: string) {
    e.preventDefault();
    setOver(null);
    if (col === 'unrated') return;
    const id = e.dataTransfer.getData('text/plain');
    const item = items.find((x) => x.id === id);
    if (item) move(item, col as RatingKey);
  }

  return (
    <div className="space-y-5">
      <div className="grid gap-3 sm:grid-cols-3" aria-label="Rating distribution against target">
        {RATINGS.map((r) => {
          const actual = rated ? Math.round(((grouped[r.key]?.length ?? 0) / rated) * 100) : 0;
          const target = targets?.[r.key] ?? DEFAULT_TARGETS[r.key];
          return (
            <div key={r.key} className="rounded-xl border border-line bg-page p-3">
              <p className="text-xs font-bold text-muted">{r.label}</p>
              <p className="mt-1 text-lg font-extrabold">
                {actual}% <span className="text-xs font-semibold text-muted">target {target}%</span>
              </p>
            </div>
          );
        })}
      </div>
      <p className="text-xs text-muted">
        Drag a card to a column, or focus it and press the left or right arrow key. You can also use the
        rating menu on each card.
      </p>
      <div
        data-testid="calibration-grid"
        role="list"
        aria-label="Calibration grid"
        className="grid gap-3 md:grid-cols-4"
      >
        {COLS.map((c) => (
          <section
            key={c.key}
            role="listitem"
            aria-label={`${c.label}, ${grouped[c.key]?.length ?? 0} people`}
            onDragOver={(e) => {
              if (c.key !== 'unrated') {
                e.preventDefault();
                setOver(c.key);
              }
            }}
            onDragLeave={() => setOver(null)}
            onDrop={(e) => onDrop(e, c.key)}
            className={cn(
              'min-h-[160px] rounded-xl border border-dashed border-line p-3',
              over === c.key ? 'bg-tint' : 'bg-white',
            )}
          >
            <h3 className="mb-2 flex items-center justify-between text-sm font-extrabold">
              {c.label}
              <Chip kind="neutral">{grouped[c.key]?.length ?? 0}</Chip>
            </h3>
            <ul className="space-y-2">
              {(grouped[c.key] ?? []).map((i) => (
                <li
                  key={i.id}
                  data-testid="calibration-card"
                  draggable
                  tabIndex={0}
                  aria-label={`${nameOf(i)}${i.department_path || i.department ? `, ${i.department_path || i.department}` : ''}. Press left or right arrow to change rating.`}
                  onDragStart={(e) => e.dataTransfer.setData('text/plain', i.id)}
                  onKeyDown={(e) => onKey(e, i)}
                  className="cursor-grab rounded-lg border border-line bg-white p-2.5 shadow-card"
                >
                  <div className="flex items-center gap-2">
                    <Avatar name={nameOf(i)} size={28} />
                    <div className="min-w-0">
                      <p className="truncate text-[13px] font-bold">{nameOf(i)}</p>
                      {i.department_path || i.department ? <p className="truncate text-xs text-muted" title={i.department_path ?? undefined}>{i.department_path || i.department}</p> : null}
                    </div>
                  </div>
                  <label className="mt-2 block text-xs font-semibold text-muted">
                    <span className="sr-only">Rating for {nameOf(i)}</span>
                    <select
                      data-testid="field-rating"
                      aria-label={`Rating for ${nameOf(i)}`}
                      value={i.rating ?? ''}
                      onChange={(e) => e.target.value && move(i, e.target.value as RatingKey)}
                      className="h-8 w-full rounded-ctl border border-[#D5E2F5] bg-white px-2 text-xs font-semibold"
                    >
                      {i.rating ? null : <option value="">Not rated</option>}
                      {RATINGS.map((r) => (
                        <option key={r.key} value={r.key}>
                          {r.label}
                        </option>
                      ))}
                    </select>
                  </label>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
      <p className="sr-only" role="status" aria-live="polite">
        {live}
      </p>
    </div>
  );
}
