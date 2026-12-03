'use client';

import { useMemo, useState, type DragEvent, type KeyboardEvent } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Avatar } from '@/components/ui/Avatar';
import { Select } from '@/components/ui/Form';
import { useToast } from '@/components/ui/Toast';
import { formatRelative } from '@/lib/format';
import { cn } from '@/lib/cn';
import { useApplications, useMoveStage, useVacancies } from '@/features/admin-recruitment/hooks';
import { candidateName, STAGES, stageKey, type Application } from '@/features/admin-recruitment/schemas';
import { QueryState } from '@/components/admin/workflow/QueryState';

const ORDER: string[] = STAGES.map((s) => s.key);

export function VacancyFilter({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const vacancies = useVacancies();
  return (
    <label className="flex items-center gap-2 text-[13px] font-bold">
      Vacancy
      <Select
        data-testid="filter-vacancy"
        className="w-64"
        value={value}
        onChange={(e) => onChange(e.target.value)}
      >
        <option value="">All vacancies</option>
        {(vacancies.data?.data ?? []).map((v) => (
          <option key={v.id} value={v.id}>
            {v.title}
          </option>
        ))}
      </Select>
    </label>
  );
}

/**
 * Kanban pipeline. Drag a card to another column, or focus a card and press Alt+Left / Alt+Right.
 * The candidate drawer's stage select is the third route and works on touch devices.
 */
export function PipelineBoard({
  vacancy,
  onOpen,
  picked,
  onPick,
}: {
  vacancy: string;
  onOpen: (id: string) => void;
  picked: Set<string>;
  onPick: (id: string) => void;
}) {
  const q = useApplications(vacancy);
  const move = useMoveStage();
  const toast = useToast();
  const [over, setOver] = useState<string | null>(null);
  const [announce, setAnnounce] = useState('');
  const rows = useMemo(() => q.data?.data ?? [], [q.data]);

  const byStage = useMemo(() => {
    const m: Record<string, Application[]> = {};
    for (const s of ORDER) m[s] = [];
    for (const a of rows) (m[stageKey(a.stage)] ??= []).push(a);
    return m;
  }, [rows]);

  const doMove = (a: Application, stage: string) => {
    if (stageKey(a.stage) === stage) return;
    if (stage === 'hired') {
      toast.info('Use Hire in the candidate panel', 'Hiring needs a start date and an entity.');
      return;
    }
    move.mutate(
      { id: a.id, stage },
      {
        onSuccess: () =>
          setAnnounce(`${candidateName(a)} moved to ${STAGES.find((s) => s.key === stage)?.label ?? stage}`),
      },
    );
  };

  const onKey = (e: KeyboardEvent, a: Application) => {
    if (!e.altKey || (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft')) return;
    e.preventDefault();
    const i = ORDER.indexOf(stageKey(a.stage));
    const next = ORDER[i + (e.key === 'ArrowRight' ? 1 : -1)];
    if (next) doMove(a, next);
  };

  const onDrop = (e: DragEvent, stage: string) => {
    e.preventDefault();
    setOver(null);
    const a = rows.find((r) => r.id === e.dataTransfer.getData('text/plain'));
    if (a) doMove(a, stage);
  };

  return (
    <QueryState
      query={q}
      isEmpty={rows.length === 0}
      empty={{ title: 'No candidates yet', description: 'Applications from the careers page appear here.' }}
    >
      <p className="mb-3 text-[13px] text-muted">
        Drag a card to change its stage, or focus it and press Alt with the left or right arrow.
      </p>
      <p className="sr-only" role="status" aria-live="polite">
        {announce}
      </p>
      <div
        data-testid="pipeline-board"
        className="grid auto-cols-[minmax(220px,1fr)] grid-flow-col gap-3 overflow-x-auto pb-2"
      >
        {STAGES.map((s) => {
          const list = byStage[s.key] ?? [];
          return (
            <section
              key={s.key}
              aria-label={`${s.label}, ${list.length} candidates`}
              data-testid={`column-${s.key}`}
              onDragOver={(e) => {
                e.preventDefault();
                setOver(s.key);
              }}
              onDragLeave={() => setOver((o) => (o === s.key ? null : o))}
              onDrop={(e) => onDrop(e, s.key)}
              className={cn('min-h-[200px] rounded-xl bg-page p-3', over === s.key && 'ring-2 ring-royal')}
            >
              <h3 className="mb-3 flex items-center justify-between text-sm font-extrabold">
                {s.label}
                <span className="rounded-full bg-white px-2 text-xs font-bold text-muted">{list.length}</span>
              </h3>
              <ul className="space-y-2">
                {list.map((a) => {
                  const name = candidateName(a);
                  return (
                    <li
                      key={a.id}
                      draggable
                      onDragStart={(e) => {
                        e.dataTransfer.setData('text/plain', a.id);
                        e.dataTransfer.effectAllowed = 'move';
                      }}
                      className="relative cursor-grab rounded-xl border border-line bg-white shadow-card active:cursor-grabbing"
                    >
                      <button
                        type="button"
                        data-testid="pipeline-card"
                        onClick={() => onOpen(a.id)}
                        onKeyDown={(e) => onKey(e, a)}
                        aria-label={`${name}, ${a.vacancy_title ?? 'candidate'}, stage ${s.label}. Press Alt and arrow keys to change stage.`}
                        className="flex w-full items-start gap-2.5 rounded-xl p-3 pr-9 text-left"
                      >
                        <Avatar name={name} size={32} />
                        <span className="min-w-0">
                          <span className="block truncate text-sm font-bold">{name}</span>
                          <span className="block truncate text-xs text-muted">{a.vacancy_title ?? ''}</span>
                          <span className="mt-1 block text-xs text-muted">
                            {a.next_step ?? (a.applied_at ? formatRelative(a.applied_at) : '')}
                          </span>
                          {a.scorecard_due ? (
                            <span className="mt-1 block">
                              <Chip kind="warn">Scorecard due</Chip>
                            </span>
                          ) : null}
                        </span>
                      </button>
                      <input
                        type="checkbox"
                        className="absolute right-2.5 top-2.5 h-4 w-4 accent-royal"
                        aria-label={`Compare ${name}`}
                        checked={picked.has(a.id)}
                        onChange={() => onPick(a.id)}
                        data-testid="compare-pick"
                      />
                    </li>
                  );
                })}
              </ul>
              {list.length === 0 ? (
                <p className="py-6 text-center text-xs text-muted">No candidates</p>
              ) : null}
            </section>
          );
        })}
      </div>
      {move.isPending ? <span className="sr-only">Moving candidate</span> : null}
      <div className="mt-3 flex justify-end">
        <Button variant="ghost" size="sm" onClick={() => q.refetch()} icon="refresh">
          Refresh
        </Button>
      </div>
    </QueryState>
  );
}
