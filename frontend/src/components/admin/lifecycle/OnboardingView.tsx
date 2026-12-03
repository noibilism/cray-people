'use client';

import Link from 'next/link';
import { useEffect, useMemo, useState } from 'react';
import { Avatar, Button, ButtonLink, EmptyState, ErrorState, PageHeader, Panel, Progress, Skeleton, SkeletonRows, useToast } from '@/components/ui';
import { joinerSchedule, startLabel } from '@/features/lifecycle/dates';
import { useOnboarding, useOnboardingList, useRetryProvision } from '@/features/lifecycle/hooks';
import type { OnboardingCase } from '@/features/lifecycle/schemas';
import { Can } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { PersonDialog } from '../people/PersonDialog';
import { Checklist, ProvisionList } from './shared';

export function OnboardingView() {
  const list = useOnboardingList();
  const [selected, setSelected] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const rows = useMemo(() => list.data ?? [], [list.data]);

  useEffect(() => {
    if (!selected && rows[0]) setSelected(rows[0].id);
  }, [rows, selected]);

  return (
    <div data-testid="page-admin-onboarding" className="flex flex-col gap-5">
      <PageHeader
        title="Onboarding"
        description={list.data ? `${rows.length} joiner${rows.length === 1 ? '' : 's'} in progress` : 'New joiners'}
        actions={
          <>
            <Can permission="integrations:manage">
              <ButtonLink href="/admin/integrations/activity" variant="outline">
                Provisioning activity
              </ButtonLink>
            </Can>
            <Can permission="people:write">
              <Button icon="plus" data-testid="btn-new-joiner" onClick={() => setAdding(true)}>
                New joiner
              </Button>
            </Can>
          </>
        }
      />
      <div data-testid="onboarding-board" className="grid items-start gap-5 lg:grid-cols-[minmax(280px,360px)_1fr]">
        <div data-testid="list-onboarding" className="flex flex-col gap-3">
          {list.isLoading ? (
            <SkeletonRows rows={4} />
          ) : list.isError ? (
            <ErrorState message={errorMessage(list.error)} {...(isApiError(list.error) && list.error.requestId ? { requestId: list.error.requestId } : {})} onRetry={() => void list.refetch()} />
          ) : rows.length === 0 ? (
            <EmptyState icon="check" title="No joiners right now" description="Add an employee with a future start date to begin onboarding." />
          ) : (
            rows.map((c) => <CaseRow key={c.id} c={c} active={c.id === selected} onSelect={() => setSelected(c.id)} />)
          )}
        </div>
        <div>{selected ? <CaseDetail id={selected} /> : null}</div>
      </div>
      <PersonDialog open={adding} onClose={() => setAdding(false)} />
    </div>
  );
}

function CaseRow({ c, active, onSelect }: { c: OnboardingCase; active: boolean; onSelect: () => void }) {
  return (
    <button
      type="button"
      data-testid="row-onboarding"
      aria-pressed={active}
      onClick={onSelect}
      className={`flex w-full flex-col gap-2 rounded-card border bg-white p-4 text-left shadow-card hover:bg-page ${active ? 'border-royal' : 'border-line'}`}
    >
      <span className="flex items-center gap-3">
        <Avatar name={c.employee_name || '?'} size={36} />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-extrabold">{c.employee_name}</span>
          <span className="block truncate text-xs text-muted">
            {[c.job_title, c.entity_name].filter(Boolean).join(' · ')}
          </span>
        </span>
      </span>
      <span className="flex items-center justify-between text-xs font-semibold text-muted">
        <span>{startLabel(c.start_date)}</span>
        <span>
          {c.tasks_done} of {c.tasks_total} tasks
        </span>
      </span>
      <Progress value={c.tasks_done} max={c.tasks_total || 1} label={`${c.employee_name} onboarding progress`} height={6} />
    </button>
  );
}

function CaseDetail({ id }: { id: string }) {
  const q = useOnboarding(id);
  const retry = useRetryProvision();
  const toast = useToast();
  if (q.isLoading)
    return (
      <div className="flex flex-col gap-4" role="status" aria-label="Loading joiner">
        <Skeleton className="h-40" />
        <Skeleton className="h-64" />
      </div>
    );
  if (q.isError || !q.data) return <ErrorState message={errorMessage(q.error)} onRetry={() => void q.refetch()} />;
  const c = q.data;
  const sched = joinerSchedule(c.start_date);
  return (
    <div className="flex flex-col gap-5">
      <Panel
        title={`Accounts for ${c.employee_name}`}
        description={
          sched
            ? `Accounts are created on ${formatDate(sched.createOn)} (3 days before the start date), suspended, and switch on at ${sched.activateAt} on ${formatDate(sched.activateOn)}.`
            : 'Set a start date to schedule account creation.'
        }
        actions={c.employee_id ? <Link href={`/admin/people/${c.employee_id}`} className="text-[13px] font-bold text-royal hover:underline">Open record</Link> : null}
      >
        {c.pack ? <p className="mb-2 text-xs font-bold text-muted">Access pack: {c.pack}</p> : null}
        <div data-testid="provisioning-panel">
          <ProvisionList
            items={c.provisioning}
            empty="No accounts scheduled"
            retrying={retry.isPending ? (retry.variables ?? null) : null}
            onRetry={(aid) =>
              retry.mutate(aid, {
                onSuccess: () => toast.success('Retry queued'),
                onError: (e) => toast.error('Could not retry', errorMessage(e)),
              })
            }
          />
        </div>
      </Panel>
      <Panel title={`Checklist: ${c.employee_name}`}>
        <Checklist kind="onboarding" caseId={c.id} tasks={c.tasks} title="Onboarding tasks" />
      </Panel>
    </div>
  );
}
