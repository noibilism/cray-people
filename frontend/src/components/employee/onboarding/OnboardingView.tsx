'use client';

import Link from 'next/link';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader } from '@/components/ui/Card';
import { Chip } from '@/components/ui/Chip';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Icon } from '@/components/ui/Icon';
import { Progress } from '@/components/ui/Progress';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { useToast } from '@/components/ui/Toast';
import { cn } from '@/lib/cn';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { progressOf, useCompleteTask, useOnboarding } from '@/features/onboarding/hooks';
import { internalHref } from '@/features/shared';

export function OnboardingView() {
  const toast = useToast();
  const q = useOnboarding();
  const complete = useCompleteTask((e) => toast.error('Could not update that task', errorMessage(e)));
  const tasks = q.data?.tasks ?? [];
  const { total, done, pct } = progressOf(q.data);
  const today = new Date().toISOString().slice(0, 10);

  return (
    <div data-testid="page-onboarding" className="space-y-5">
      <PageHeader
        title="My onboarding"
        description="Your checklist for settling in. Tick tasks off as you finish them."
      />

      {q.isLoading ? (
        <Card>
          <SkeletonRows rows={5} />
        </Card>
      ) : q.isError ? (
        <Card padded={false}>
          <ErrorState
            message={isApiError(q.error) ? q.error.message : errorMessage(q.error)}
            requestId={isApiError(q.error) ? q.error.requestId : undefined}
            onRetry={() => q.refetch()}
          />
        </Card>
      ) : total === 0 ? (
        <Card padded={false}>
          <EmptyState
            icon="check"
            title="No onboarding tasks"
            description="When HR assigns you onboarding tasks they will show up here."
          />
        </Card>
      ) : (
        <>
          <Card>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <p className="text-[17px] font-extrabold" data-testid="onboarding-progress">
                  {done} of {total} tasks done
                </p>
                <p className="text-[13px] text-muted">
                  {done === total ? 'All done. Welcome aboard.' : `${total - done} to go.`}
                </p>
              </div>
              <span className="text-2xl font-extrabold tabular-nums">{pct}%</span>
            </div>
            <Progress value={pct} label="Onboarding progress" className="mt-3" />
          </Card>

          <ul data-testid="list-onboarding-tasks" aria-label="Onboarding tasks" className="space-y-3">
            {tasks.map((t) => {
              const overdue = !t.complete && t.due_date !== null && t.due_date.slice(0, 10) < today;
              const href = internalHref(t.href);
              return (
                <li
                  key={t.id}
                  data-testid="row-onboarding-tasks"
                  data-complete={t.complete ? 'true' : 'false'}
                  className="flex flex-wrap items-center gap-3.5 rounded-card border border-line bg-white p-4 shadow-card"
                >
                  <span
                    className={cn(
                      'flex h-8 w-8 flex-none items-center justify-center rounded-full border-2',
                      t.complete
                        ? 'border-good-dot bg-good-bg text-good'
                        : 'border-[#B9C6DC] text-transparent',
                    )}
                    aria-hidden="true"
                  >
                    <Icon name="check" size={16} strokeWidth={2.5} />
                  </span>
                  <div className="min-w-0 flex-1">
                    <p className={cn('text-sm font-extrabold', t.complete && 'text-muted line-through')}>
                      {t.title}
                      <span className="sr-only">{t.complete ? ' (done)' : ' (to do)'}</span>
                    </p>
                    {t.description ? <p className="mt-0.5 text-[13px] text-muted">{t.description}</p> : null}
                    <p className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted">
                      {t.category ? <span>{t.category}</span> : null}
                      {t.owner ? <span>With {t.owner}</span> : null}
                      {t.due_date ? (
                        <Chip kind={overdue ? 'bad' : 'neutral'}>
                          {overdue ? 'Overdue ' : 'Due '}
                          {formatDate(t.due_date)}
                        </Chip>
                      ) : null}
                    </p>
                  </div>
                  {href ? (
                    <Link href={href} className="text-[13px] font-bold text-royal hover:underline">
                      Open
                    </Link>
                  ) : null}
                  {!t.complete ? (
                    <Button
                      size="sm"
                      variant="outline"
                      data-testid="btn-complete-task"
                      loading={complete.isPending && complete.variables === t.id}
                      onClick={() => complete.mutate(t.id)}
                    >
                      Mark done
                    </Button>
                  ) : null}
                </li>
              );
            })}
          </ul>
        </>
      )}
    </div>
  );
}
