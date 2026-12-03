'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Avatar, Button, Chip, EmptyState, ErrorState, PageHeader, Panel, Skeleton, useToast } from '@/components/ui';
import { useOffboarding, useRetryProvision, useReturnAsset, useRevokeAccess } from '@/features/lifecycle/hooks';
import { ACCESS_DONE } from '@/features/lifecycle/schemas';
import { Can, useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate, formatMoney } from '@/lib/format';
import { ConfirmDialog } from '../people/form';
import { StatusChip } from '../people/status';
import { Checklist, humanStatus, ProvisionList, provisionKind } from './shared';

export function OffboardingView({ id }: { id: string }) {
  const q = useOffboarding(id);
  const revoke = useRevokeAccess(id);
  const retry = useRetryProvision();
  const ret = useReturnAsset(id);
  const toast = useToast();
  const { can } = useSession();
  const [confirm, setConfirm] = useState(false);

  if (q.isLoading)
    return (
      <div data-testid="page-admin-offboarding-detail" className="flex flex-col gap-4" role="status" aria-label="Loading offboarding">
        <Skeleton className="h-24" />
        <Skeleton className="h-64" />
      </div>
    );
  if (q.isError || !q.data)
    return (
      <div data-testid="page-admin-offboarding-detail">
        {isApiError(q.error) && q.error.status === 404 ? (
          <EmptyState icon="flag" title="Offboarding case not found" action={<Link href="/admin/offboarding" className="font-bold text-royal">Back to offboarding</Link>} />
        ) : (
          <ErrorState message={errorMessage(q.error)} {...(isApiError(q.error) && q.error.requestId ? { requestId: q.error.requestId } : {})} onRetry={() => void q.refetch()} />
        )}
      </div>
    );

  const o = q.data;
  const revoked = ACCESS_DONE.test(o.access_status);
  const fp = o.final_pay;
  const ei = o.exit_interview;
  const unreturned = o.assets.filter((a) => !/return/i.test(a.status ?? '')).length;

  return (
    <div data-testid="page-admin-offboarding-detail" className="flex flex-col gap-5">
      <PageHeader
        title={
          <span className="flex items-center gap-3">
            <Avatar name={o.employee_name || '?'} size={48} />
            {o.employee_name}
          </span>
        }
        description={
          <span className="flex flex-wrap items-center gap-2">
            {[o.job_title, o.entity_name, o.reason ? humanStatus(o.reason) : null, o.last_day ? `last day ${formatDate(o.last_day)}` : null].filter(Boolean).join(' · ')}
            {o.status ? <Chip kind="warn">{humanStatus(o.status)}</Chip> : null}
          </span>
        }
        actions={o.employee_id ? <Link href={`/admin/people/${o.employee_id}`} className="inline-flex h-10 items-center text-sm font-bold text-royal hover:underline">Open record</Link> : null}
      />

      <Panel
        title="Access revocation plan"
        description="Runs automatically at 17:00 on the last day. Nothing is deleted at first, so data can be recovered."
        actions={
          <>
            <StatusChip thing="access" kind={provisionKind(o.access_status)} label={humanStatus(o.access_status)} />
            <Can permission="lifecycle:manage">
              <Button variant="danger" size="sm" data-testid="btn-revoke-access" disabled={revoked} onClick={() => setConfirm(true)}>
                Revoke all access now
              </Button>
            </Can>
          </>
        }
      >
        <div data-testid="access-panel">
          <ProvisionList
            items={o.access}
            empty="No app accounts to remove"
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

      <div className="grid gap-5 lg:grid-cols-2">
        <Panel title="Data handover">
          {o.handover.length === 0 ? (
            <EmptyState icon="people" title="No handover set" />
          ) : (
            <dl className="divide-y divide-soft text-sm" data-testid="handover">
              {o.handover.map((h) => (
                <div key={h.label} className="flex justify-between gap-4 py-2.5">
                  <dt className="font-semibold text-muted">{h.label}</dt>
                  <dd className="font-bold">{h.value}</dd>
                </div>
              ))}
            </dl>
          )}
        </Panel>
        <Panel title="Asset recovery" description={o.assets.length ? `${unreturned} of ${o.assets.length} still to return` : undefined}>
          <div data-testid="asset-recovery">
            {o.assets.length === 0 ? (
              <EmptyState icon="laptop" title="No devices assigned" />
            ) : (
              <ul className="divide-y divide-soft">
                {o.assets.map((a) => {
                  const returned = /return/i.test(a.status ?? '');
                  return (
                    <li key={a.id} data-testid="row-asset" className="flex items-center gap-3 py-2.5 text-sm">
                      <div className="flex-1">
                        <p className="font-bold">{a.name}</p>
                        {a.tag ? <p className="text-xs text-muted">{a.tag}</p> : null}
                      </div>
                      <StatusChip thing="asset" kind={returned ? 'good' : 'warn'} label={returned ? 'Returned' : 'Outstanding'} />
                      {!returned && can('assets:manage') ? (
                        <Button
                          size="sm"
                          variant="outline"
                          data-testid="btn-return"
                          loading={ret.isPending && ret.variables === a.id}
                          onClick={() =>
                            ret.mutate(a.id, {
                              onSuccess: () => toast.success('Device marked as returned', a.name),
                              onError: (e) => toast.error('Could not update the device', errorMessage(e)),
                            })
                          }
                        >
                          Mark returned
                        </Button>
                      ) : null}
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        </Panel>
        <Panel title="Final pay">
          <div data-testid="final-pay" className="text-sm">
            {fp ? (
              <>
                <p className="flex items-center gap-2">
                  <Chip kind={/paid|done|ready/i.test(fp.status ?? '') ? 'good' : 'warn'}>{humanStatus(fp.status ?? 'pending')}</Chip>
                  {fp.amount != null && fp.currency ? <span className="font-extrabold">{formatMoney(fp.amount, fp.currency)}</span> : null}
                </p>
                {fp.notes ? <p className="mt-2 text-muted">{fp.notes}</p> : null}
              </>
            ) : (
              <p className="text-muted">Final pay and leave payout are calculated in the next payroll run after the last day.</p>
            )}
            <Can permission="payroll:read">
              <Link href="/admin/payroll" className="mt-3 inline-block font-bold text-royal hover:underline">
                Open payroll
              </Link>
            </Can>
          </div>
        </Panel>
        <Panel title="Exit interview">
          <div data-testid="exit-interview" className="text-sm">
            {ei ? (
              <>
                <Chip kind={/done|complete/i.test(ei.status ?? '') ? 'good' : 'info'}>{humanStatus(ei.status ?? 'Not booked')}</Chip>
                {ei.scheduled_at ? <p className="mt-2 text-muted">{formatDate(ei.scheduled_at)}</p> : null}
                {ei.notes ? <p className="mt-2">{ei.notes}</p> : null}
              </>
            ) : (
              <p className="text-muted">No exit interview booked yet. Add it to the checklist below.</p>
            )}
          </div>
        </Panel>
      </div>

      <Panel title="Other exit tasks">
        <Checklist kind="offboarding" caseId={o.id} tasks={o.tasks} title="Exit checklist" />
      </Panel>

      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        title="Revoke all access now?"
        description="Every account and session for this person is removed immediately. This is audited and cannot be undone from here."
        confirmLabel="Revoke all access"
        danger
        loading={revoke.isPending}
        onConfirm={() =>
          revoke.mutate(undefined, {
            onSuccess: () => {
              toast.success('Access revoked', `${o.employee_name} can no longer sign in.`);
              setConfirm(false);
            },
            onError: (e) => toast.error('Could not revoke access', errorMessage(e)),
          })
        }
      />
    </div>
  );
}
