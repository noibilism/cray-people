'use client';

import { useEffect, useState } from 'react';
import { Button, Chip, EmptyState, ErrorState, Panel, Skeleton, useToast } from '@/components/ui';
import { Can } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatRelative } from '@/lib/format';
import { useAccountMutations, usePersonAccounts } from '@/features/app-linking/hooks';
import { STATE_CHIP, type PersonAccount } from '@/features/app-linking/schemas';
import { ConfirmDialog } from './form';

const MANAGE = ['people:write', 'integrations:manage'] as const;

/**
 * Work app accounts for one person. `prominent` (offboarding or terminated people) puts the
 * disable action front and centre.
 */
export function PersonAccountsPanel({
  personId,
  personName,
  prominent = false,
}: {
  personId: string;
  personName: string;
  prominent?: boolean;
}) {
  // A disable is queued and the worker runs it within about 15 seconds: poll until the state flips.
  const [queued, setQueued] = useState<string[]>([]);
  const q = usePersonAccounts(personId, queued.length > 0 ? 4000 : false);
  const { disable, decide } = useAccountMutations(personId);
  const toast = useToast();
  const [target, setTarget] = useState<PersonAccount | null>(null);
  const [error, setError] = useState('');

  const rows = q.data ?? [];
  const live = rows.filter((a) => a.state === 'active').length;
  const isQueued = (a: PersonAccount) => a.state === 'active' && queued.includes(a.provider);
  useEffect(() => {
    if (!q.data || queued.length === 0) return;
    const still = queued.filter((p) => q.data.some((a) => a.provider === p && a.state === 'active'));
    if (still.length !== queued.length) setQueued(still);
  }, [q.data, queued]);

  return (
    <div
      data-testid="panel-accounts"
      className={prominent ? 'rounded-card border-2 border-[#F2B8B5] bg-bad-bg/30' : undefined}
    >
      <Panel
        title="Accounts"
        description={
          prominent
            ? live > 0
              ? `${live} ${live === 1 ? 'account is' : 'accounts are'} still active. Disable access now if you do not want to wait for the last day.`
              : 'No active accounts left.'
            : 'Work apps this person is linked to. Disable an account to cut access immediately.'
        }
        headingLevel={2}
      >
        {q.isPending ? (
          <div className="space-y-2" role="status" aria-label="Loading accounts">
            <Skeleton className="h-12" />
            <Skeleton className="h-12" />
          </div>
        ) : q.isError ? (
          <ErrorState
            title="Could not load accounts"
            message={errorMessage(q.error)}
            requestId={isApiError(q.error) ? q.error.requestId : undefined}
            onRetry={() => void q.refetch()}
          />
        ) : rows.length === 0 ? (
          <EmptyState
            icon="link"
            title="No linked accounts"
            description="This person has not linked any work apps yet."
          />
        ) : (
          <ul data-testid="list-accounts" className="divide-y divide-soft">
            {rows.map((a) => {
              const chip = STATE_CHIP[a.state];
              return (
                <li key={a.id} data-testid="row-account" data-provider={a.provider} className="flex flex-wrap items-center gap-3 py-3 text-sm">
                  <div className="min-w-0 flex-1">
                    <p className="font-bold">{a.name}</p>
                    <p className="text-xs text-muted">
                      {a.externalId ?? 'No username yet'}
                      {a.lastActionAt ? ` · Last change ${formatRelative(a.lastActionAt)}` : ''}
                    </p>
                  </div>
                  <span data-testid="status-account">
                    {isQueued(a) ? <Chip kind="warn">Disabling</Chip> : <Chip kind={chip.kind}>{chip.label}</Chip>}
                  </span>
                  <Can anyOf={MANAGE}>
                    {a.state === 'pending' ? (
                      <>
                        <Button
                          size="sm"
                          variant="outline"
                          data-testid="btn-reject-account"
                          aria-label={`Reject ${a.name} username`}
                          disabled={decide.isPending}
                          onClick={() =>
                            decide.mutate(
                              { id: a.id, decision: 'reject' },
                              {
                                onSuccess: () => toast.success(`${a.name} username rejected`),
                                onError: (e) => toast.error('Could not reject', errorMessage(e)),
                              },
                            )
                          }
                        >
                          Reject
                        </Button>
                        <Button
                          size="sm"
                          data-testid="btn-confirm-account"
                          aria-label={`Confirm ${a.name} username`}
                          disabled={decide.isPending}
                          onClick={() =>
                            decide.mutate(
                              { id: a.id, decision: 'confirm' },
                              {
                                onSuccess: () => toast.success(`${a.name} username confirmed`),
                                onError: (e) => toast.error('Could not confirm', errorMessage(e)),
                              },
                            )
                          }
                        >
                          Confirm
                        </Button>
                      </>
                    ) : null}
                    {a.state === 'active' && a.canDisable && !isQueued(a) ? (
                      <Button
                        size="sm"
                        variant="danger"
                        data-testid="btn-disable-account"
                        aria-label={`Disable ${a.name} account`}
                        onClick={() => {
                          setError('');
                          setTarget(a);
                        }}
                      >
                        Disable now
                      </Button>
                    ) : null}
                  </Can>
                </li>
              );
            })}
          </ul>
        )}
      </Panel>
      <ConfirmDialog
        open={target !== null}
        onClose={() => setTarget(null)}
        title={`Disable ${target?.name ?? 'account'} now?`}
        confirmLabel="Disable now"
        danger
        loading={disable.isPending}
        onConfirm={() => {
          if (!target) return;
          disable.mutate(
            { personId, provider: target.provider },
            {
              onSuccess: () => {
                toast.success(`Disable queued for ${target.name}`, 'It takes effect within about a minute.');
                setQueued((x) => [...x, target.provider]);
                setTarget(null);
              },
              onError: (e) => {
                setError(errorMessage(e));
                toast.error('Could not disable the account', errorMessage(e));
              },
            },
          );
        }}
      >
        <p className="text-sm text-muted">
          This suspends the {target?.name} account{target?.externalId ? ` (${target.externalId})` : ''} for{' '}
          {personName}. It runs right away and usually finishes within a minute, after which they cannot use
          it. Disabling does not delete the account. If the app has no API, a manual task is created for IT.
          The action is written to the activity log.
        </p>
        {error ? (
          <p role="alert" className="rounded-ctl bg-bad-bg px-3 py-2 text-sm font-semibold text-bad">
            {error}
          </p>
        ) : null}
      </ConfirmDialog>
    </div>
  );
}
