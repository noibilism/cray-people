'use client';

import Link from 'next/link';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Avatar, Button, Chip, EmptyState, ErrorState, PageHeader, Panel, Skeleton, useToast } from '@/components/ui';
import { useChangeRequests, useDecideChangeRequest, usePerson } from '@/features/people/hooks';
import { personName } from '@/features/people/schemas';
import { Can, useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { ConfirmDialog, TabList, TabPanel } from './form';
import { PromoteDialog, RevealDialog, TerminateDialog, TransferDialog } from './PersonDialogs';
import {
  AccessTab,
  DevicesTab,
  DocumentsTab,
  HistoryTab,
  JobTab,
  LearningTab,
  OverviewTab,
  PayTab,
  PerformanceTab,
  TimeOffTab,
} from './PersonTabs';
import { PersonAccountsPanel } from './PersonAccountsPanel';
import { EmployeeStatus } from './status';

const REVEAL_MS = 30_000;

export function PersonDetailView({ id }: { id: string }) {
  const { can } = useSession();
  const toast = useToast();
  const q = usePerson(id);
  const crs = useChangeRequests(id);
  const decide = useDecideChangeRequest();
  const [tab, setTab] = useState('overview');
  const [dialog, setDialog] = useState<'promote' | 'transfer' | 'terminate' | null>(null);
  const [revealField, setRevealField] = useState<{ field: string; label: string } | null>(null);
  const [revealed, setRevealed] = useState<Record<string, string>>({});
  const [pending, setPending] = useState<{ id: string; decision: 'approve' | 'reject'; label: string } | null>(null);
  const timers = useRef<number[]>([]);

  useEffect(() => {
    const t = timers.current;
    return () => t.forEach((x) => window.clearTimeout(x));
  }, []);

  const tabs = useMemo(() => {
    const t = [
      { id: 'overview', label: 'Overview' },
      { id: 'job', label: 'Job' },
      ...(can('payroll:read') ? [{ id: 'pay', label: 'Pay' }] : []),
      { id: 'documents', label: 'Documents' },
      { id: 'time-off', label: 'Time off' },
      { id: 'devices', label: 'Devices' },
      { id: 'learning', label: 'Learning' },
      { id: 'performance', label: 'Performance' },
      { id: 'access', label: 'Access' },
      { id: 'history', label: 'History' },
    ];
    return t;
  }, [can]);

  const onRevealed = useCallback((field: string, value: string) => {
    setRevealed((r) => ({ ...r, [field]: value }));
    const h = window.setTimeout(() => setRevealed((r) => Object.fromEntries(Object.entries(r).filter(([k]) => k !== field))), REVEAL_MS);
    timers.current.push(h);
  }, []);

  // Hide revealed values when leaving a tab.
  useEffect(() => setRevealed({}), [tab]);

  if (q.isLoading) {
    return (
      <div data-testid="page-admin-people-detail" className="flex flex-col gap-5" role="status" aria-label="Loading employee">
        <Skeleton className="h-24" />
        <Skeleton className="h-64" />
      </div>
    );
  }
  if (q.isError || !q.data) {
    const notFound = isApiError(q.error) && q.error.status === 404;
    return (
      <div data-testid="page-admin-people-detail">
        {notFound ? (
          <EmptyState icon="user" title="Employee not found" description="They may have been removed, or you may not have access." action={<Link href="/admin/people" className="font-bold text-royal">Back to people</Link>} />
        ) : (
          <ErrorState message={errorMessage(q.error)} {...(isApiError(q.error) && q.error.requestId ? { requestId: q.error.requestId } : {})} onRetry={() => void q.refetch()} />
        )}
      </div>
    );
  }

  const p = q.data;
  const name = personName(p);
  const sub = [p.job_title, p.department_path ?? p.department, p.manager_name ? `Reports to ${p.manager_name}` : null].filter(Boolean).join(' · ');
  const requests = crs.data ?? [];
  const exiting = /leav|exit|offboard|terminat/i.test(p.status ?? '');

  return (
    <div data-testid="page-admin-people-detail" className="flex flex-col gap-5">
      <PageHeader
        title={
          <span className="flex items-center gap-3">
            <Avatar name={name} src={p.avatar_url ?? null} size={48} />
            {name}
          </span>
        }
        description={
          <span className="flex flex-col gap-2">
            <span className="flex flex-wrap items-center gap-2">
              <EmployeeStatus status={p.status} lastDay={p.last_day ? formatDate(p.last_day) : null} />
              {p.entity_name ? <Chip kind="neutral">{p.entity_name}</Chip> : null}
              {p.employee_no ? <span>ID {p.employee_no}</span> : null}
            </span>
            {sub ? <span>{sub}</span> : null}
          </span>
        }
        actions={
          <Can permission="people:write">
            <Button variant="outline" data-testid="btn-transfer" onClick={() => setDialog('transfer')} disabled={exiting}>
              Transfer
            </Button>
            <Button variant="outline" data-testid="btn-promote" onClick={() => setDialog('promote')} disabled={exiting}>
              Promote
            </Button>
            <Button variant="danger" data-testid="btn-terminate" onClick={() => setDialog('terminate')} disabled={exiting}>
              Terminate
            </Button>
            {p.offboarding_id ? (
              <Link href={`/admin/offboarding/${p.offboarding_id}`} className="inline-flex h-10 items-center rounded-ctl px-3 text-sm font-bold text-royal hover:bg-tint">
                Open offboarding
              </Link>
            ) : null}
          </Can>
        }
      />

      {requests.length > 0 ? (
        <Panel title="Pending change requests" description="Requested by the employee. Sensitive changes need approval." headingLevel={2}>
          <ul data-testid="list-change-requests" className="divide-y divide-soft">
            {requests.map((r) => (
              <li key={r.id} data-testid="row-change-request" className="flex flex-wrap items-center gap-3 py-3 text-sm">
                <div className="min-w-0 flex-1">
                  <p className="font-bold">{r.label ?? r.field}</p>
                  <p className="text-xs text-muted">
                    {r.current ? `${r.current} to ` : ''}
                    {r.requested ?? '-'}
                  </p>
                </div>
                <Can permission="people:write">
                  <Button size="sm" variant="outline" data-testid="btn-reject" onClick={() => setPending({ id: r.id, decision: 'reject', label: r.label ?? r.field })}>
                    Reject
                  </Button>
                  <Button size="sm" data-testid="btn-approve" onClick={() => setPending({ id: r.id, decision: 'approve', label: r.label ?? r.field })}>
                    Approve
                  </Button>
                </Can>
              </li>
            ))}
          </ul>
        </Panel>
      ) : null}

      {exiting && can('integrations:manage') && can('people:read') ? <PersonAccountsPanel personId={p.id} personName={name} prominent /> : null}

      <TabList tabs={tabs} active={tab} onChange={setTab} label="Employee record sections" />
      <TabPanel id={tab}>
        {tab === 'overview' ? <OverviewTab p={p} revealed={revealed} onReveal={(field, label) => setRevealField({ field, label })} /> : null}
        {tab === 'job' ? <JobTab p={p} onPromote={() => setDialog('promote')} onTransfer={() => setDialog('transfer')} /> : null}
        {tab === 'pay' && can('payroll:read') ? <PayTab p={p} revealed={revealed} onReveal={(field, label) => setRevealField({ field, label })} /> : null}
        {tab === 'documents' ? <DocumentsTab p={p} /> : null}
        {tab === 'time-off' ? <TimeOffTab p={p} /> : null}
        {tab === 'devices' ? <DevicesTab p={p} /> : null}
        {tab === 'learning' ? <LearningTab p={p} /> : null}
        {tab === 'performance' ? <PerformanceTab p={p} /> : null}
        {tab === 'access' ? (
          <div className="flex flex-col gap-5">
            <AccessTab p={p} />
            {exiting || !can('integrations:manage') || !can('people:read') ? null : <PersonAccountsPanel personId={p.id} personName={name} />}
          </div>
        ) : null}
        {tab === 'history' ? <HistoryTab p={p} /> : null}
      </TabPanel>

      <PromoteDialog person={p} open={dialog === 'promote'} onClose={() => setDialog(null)} />
      <TransferDialog person={p} open={dialog === 'transfer'} onClose={() => setDialog(null)} />
      <TerminateDialog person={p} open={dialog === 'terminate'} onClose={() => setDialog(null)} onDone={() => undefined} />
      <RevealDialog
        personId={p.id}
        field={revealField?.field ?? null}
        label={revealField?.label ?? ''}
        onClose={() => setRevealField(null)}
        onRevealed={onRevealed}
      />
      <ConfirmDialog
        open={pending !== null}
        onClose={() => setPending(null)}
        title={pending?.decision === 'approve' ? 'Approve change' : 'Reject change'}
        description={pending ? `${pending.decision === 'approve' ? 'Apply' : 'Decline'} the requested change to ${pending.label}.` : undefined}
        confirmLabel={pending?.decision === 'approve' ? 'Approve' : 'Reject'}
        danger={pending?.decision === 'reject'}
        loading={decide.isPending}
        onConfirm={() => {
          if (!pending) return;
          decide.mutate(
            { id: pending.id, decision: pending.decision },
            {
              onSuccess: () => {
                toast.success(pending.decision === 'approve' ? 'Change approved' : 'Change rejected');
                setPending(null);
              },
              onError: (e) => toast.error('Could not update the request', errorMessage(e)),
            },
          );
        }}
      />
    </div>
  );
}
