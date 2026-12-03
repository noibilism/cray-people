'use client';

import { Button, Chip, EmptyState, Progress, useToast, type ChipKind } from '@/components/ui';
import { useCompleteTask } from '@/features/lifecycle/hooks';
import type { ProvisionItem, Task } from '@/features/lifecycle/schemas';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { formatDateTime } from '@/lib/format';
import { StatusChip } from '../people/status';

export function provisionKind(status: string): ChipKind {
  const s = status.toLowerCase();
  if (/fail|error/.test(s)) return 'bad';
  if (/approval|manual|task|needs/.test(s)) return 'warn';
  if (/created|active|success|revok|suspend|remov|deactiv|done|complete/.test(s)) return 'good';
  return 'info';
}

export const humanStatus = (s: string) => s.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase());

export function Checklist({ kind, caseId, tasks, title }: { kind: 'onboarding' | 'offboarding'; caseId: string; tasks: Task[]; title: string }) {
  const toast = useToast();
  const complete = useCompleteTask(kind, caseId);
  const done = tasks.filter((t) => t.done).length;
  return (
    <section data-testid={`${kind}-tasks`} aria-label={title} className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-base font-extrabold">{title}</h3>
        <span className="text-[13px] font-semibold text-muted">
          {done} of {tasks.length} done
        </span>
      </div>
      <Progress value={done} max={tasks.length || 1} label={`${title} progress`} />
      {tasks.length === 0 ? (
        <EmptyState icon="check" title="No tasks yet" description="Tasks come from the lifecycle template." />
      ) : (
        <ul className="divide-y divide-soft rounded-xl border border-line bg-white">
          {tasks.map((t) => (
            <li key={t.id} data-testid={`row-${kind}-task`} data-complete={t.done ? 'true' : 'false'} className="flex items-center gap-3 px-4 py-3 text-sm">
              <span
                aria-hidden="true"
                className={`flex h-5 w-5 flex-none items-center justify-center rounded-full border text-[11px] font-extrabold ${t.done ? 'border-good-dot bg-good-bg text-good' : 'border-[#B9C6DC] text-transparent'}`}
              >
                ✓
              </span>
              <div className="min-w-0 flex-1">
                <p className={t.done ? 'font-semibold text-muted line-through' : 'font-bold'}>{t.title}</p>
                <p className="text-xs text-muted">
                  {t.owner ?? 'Unassigned'}
                  {t.done && t.completed_at ? ` · done ${formatDateTime(t.completed_at)}` : ''}
                </p>
              </div>
              {t.done ? (
                <span className="text-xs font-bold text-good">Done</span>
              ) : (
                <Can permission="lifecycle:manage">
                  <Button
                    size="sm"
                    variant="outline"
                    data-testid="btn-complete-task"
                    aria-label={`Mark "${t.title}" complete`}
                    loading={complete.isPending && complete.variables === t.id}
                    onClick={() =>
                      complete.mutate(t.id, {
                        onSuccess: () => toast.success('Task completed', t.title),
                        onError: (e) => toast.error('Could not complete the task', errorMessage(e)),
                      })
                    }
                  >
                    Complete
                  </Button>
                </Can>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

export function ProvisionList({
  items,
  onRetry,
  retrying,
  empty,
}: {
  items: ProvisionItem[];
  onRetry?: (activityId: string) => void;
  retrying?: string | null;
  empty: string;
}) {
  if (items.length === 0) return <EmptyState icon="link" title={empty} />;
  return (
    <ul className="divide-y divide-soft">
      {items.map((a) => {
        const aid = a.activity_id ?? a.id;
        const failed = /fail/i.test(a.status);
        return (
          <li key={`${a.provider}-${a.id ?? ''}`} data-testid="row-provision" className="flex flex-wrap items-center gap-3 py-3 text-sm">
            <div className="min-w-0 flex-1">
              <p className="font-bold">{a.name ?? a.provider}</p>
              <p className="text-xs text-muted">{a.error && failed ? a.error : (a.detail ?? '')}</p>
              {a.scheduled_for ? <p className="text-xs text-muted">{formatDateTime(a.scheduled_for)}</p> : null}
            </div>
            <StatusChip thing="app" kind={provisionKind(a.status)} label={humanStatus(a.status)} />
            {failed && aid && onRetry ? (
              <Can permission="integrations:manage">
                <Button size="sm" variant="outline" data-testid="btn-retry" loading={retrying === aid} onClick={() => onRetry(aid)}>
                  Retry
                </Button>
              </Can>
            ) : null}
          </li>
        );
      })}
    </ul>
  );
}

export function CaseChip({ label, kind = 'neutral' }: { label: string; kind?: ChipKind }) {
  return <Chip kind={kind}>{label}</Chip>;
}
