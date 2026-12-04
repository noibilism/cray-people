'use client';

import { useEffect, useState } from 'react';
import {
  Button,
  Chip,
  EmptyState,
  ErrorState,
  Modal,
  Panel,
  Skeleton,
  Table,
  TBody,
  Td,
  Th,
  THead,
  Tr,
  useToast,
} from '@/components/ui';
import { Progress } from '@/components/ui/Progress';
import { Can } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { useCoverage, useLinkExisting, useLinkInvites } from '@/features/app-linking/hooks';
import { LINK_RESULTS, RESULT_CHIP, type Coverage, type LinkExisting } from '@/features/app-linking/schemas';

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

export function CoveragePanel() {
  const q = useCoverage();
  const invites = useLinkInvites();
  const toast = useToast();
  const [preview, setPreview] = useState<{ app: Coverage; result: LinkExisting } | null>(null);
  const [findingFor, setFindingFor] = useState<string | null>(null);

  const find = useLinkExisting();

  function runPreview(app: Coverage) {
    setFindingFor(app.provider);
    find.mutate(
      { providers: [app.provider], dry_run: true },
      {
        onSuccess: (result) => setPreview({ app, result }),
        onError: (e) => toast.error('Could not check work emails', errorMessage(e)),
        onSettled: () => setFindingFor(null),
      },
    );
  }

  function invite() {
    invites.mutate(
      {},
      {
        onSuccess: (r) =>
          toast.success(
            `${plural(r.invited, 'employee', 'employees')} invited`,
            `${r.skipped} skipped: no login, nothing left to link, or invited in the last 7 days.`,
          ),
        onError: (e) => toast.error('Could not send invites', errorMessage(e)),
      },
    );
  }

  return (
    <Panel
      title="Coverage"
      description="How many people have linked their account in each connected app."
      headingLevel={2}
    >
      <div data-testid="panel-coverage">
        {q.isPending ? (
          <div className="space-y-2" role="status" aria-label="Loading coverage">
            <Skeleton className="h-16" />
            <Skeleton className="h-16" />
          </div>
        ) : q.isError ? (
          <ErrorState
            title="Could not load coverage"
            message={errorMessage(q.error)}
            requestId={isApiError(q.error) ? q.error.requestId : undefined}
            onRetry={() => void q.refetch()}
          />
        ) : q.data.length === 0 ? (
          <EmptyState
            icon="link"
            title="No connected apps yet"
            description="Connect an app above to see how many people are linked."
          />
        ) : (
          <ul className="divide-y divide-soft" aria-label="Coverage by app">
            {q.data.map((c) => (
              <li
                key={c.provider}
                data-testid="row-coverage"
                data-provider={c.provider}
                className="space-y-2 py-4"
              >
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <h3 className="text-[15px] font-extrabold">{c.name}</h3>
                  <Can permission="integrations:manage">
                    <div className="flex flex-wrap gap-2">
                      {c.mode === 'email' ? (
                        <Button
                          size="sm"
                          variant="outline"
                          data-testid="btn-find-accounts"
                          aria-label={`Find ${c.name} accounts by work email`}
                          loading={findingFor === c.provider}
                          onClick={() => runPreview(c)}
                        >
                          Find accounts by work email
                        </Button>
                      ) : null}
                      <Button
                        size="sm"
                        data-testid="btn-invite-connect"
                        aria-label={`Invite employees to connect ${c.name}`}
                        loading={invites.isPending}
                        onClick={invite}
                      >
                        Invite employees to connect
                      </Button>
                    </div>
                  </Can>
                </div>
                <Progress value={c.active} max={c.total} label={`${c.name} linked`} />
                <p className="flex flex-wrap gap-x-4 gap-y-1 text-[13px] text-muted">
                  <span data-testid="count-linked">
                    <strong className="text-navy">{c.active}</strong> linked
                  </span>
                  <span data-testid="count-pending">
                    <strong className="text-navy">{c.pending}</strong> pending
                  </span>
                  <span data-testid="count-not-linked">
                    <strong className="text-navy">{c.notLinked}</strong> not linked
                  </span>
                  <span data-testid="count-total">
                    <strong className="text-navy">{c.total}</strong> total
                  </span>
                </p>
                {c.pending > 0 ? (
                  <p className="text-xs text-muted">
                    Confirm or reject pending usernames on each person&apos;s Accounts panel.
                  </p>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </div>
      <PreviewDialog preview={preview} onClose={() => setPreview(null)} />
    </Panel>
  );
}

function PreviewDialog({
  preview,
  onClose,
}: {
  preview: { app: Coverage; result: LinkExisting } | null;
  onClose: () => void;
}) {
  const run = useLinkExisting();
  const toast = useToast();
  const [error, setError] = useState('');
  // A run that ran out of its time budget leaves a cursor: the next run continues after it.
  const [cont, setCont] = useState<{ after: string; linked: number; remaining: number } | null>(null);
  useEffect(() => setCont(null), [preview]);
  const s = preview?.result.summary;
  const left = cont ? cont.remaining : (preview?.result.remaining ?? 0);
  return (
    <Modal
      open={preview !== null}
      onClose={onClose}
      title={`Find ${preview?.app.name ?? ''} accounts`}
      description="This is a preview. Nothing is linked until you confirm."
      data-testid="dialog-link-preview"
    >
      {preview && s ? (
        <div className="flex flex-col gap-4">
          <ul data-testid="preview-summary" className="grid grid-cols-2 gap-2 sm:grid-cols-5">
            {LINK_RESULTS.map((k) => (
              <li key={k} data-testid={`summary-${k}`} className="rounded-xl border border-line px-3 py-2">
                <p className="text-xl font-extrabold">{s[k]}</p>
                <p className="text-xs text-muted">{RESULT_CHIP[k].label}</p>
              </li>
            ))}
          </ul>
          {cont ? (
            <p
              role="status"
              data-testid="run-progress"
              className="rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn"
            >
              {plural(cont.linked, 'account', 'accounts')} linked so far. Time ran out before everyone was
              checked ({cont.remaining} checks left). Run again to continue.
            </p>
          ) : left > 0 ? (
            <p
              role="status"
              data-testid="run-partial"
              className="rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn"
            >
              This preview stopped early to stay within the time limit ({left} checks left). Link what was
              found, then run again to continue.
            </p>
          ) : preview.result.truncated ? (
            <p role="status" className="rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn">
              This run covers the first 2000 employees only. Run it again after confirming to cover the rest.
            </p>
          ) : null}
          {preview.result.rows.length === 0 ? (
            <p className="text-sm text-muted">No employees to check for this app.</p>
          ) : (
            <Table
              caption="Preview of account matches"
              data-testid="list-link-preview"
              maxHeight={320}
              minWidth={420}
            >
              <THead>
                <Tr>
                  <Th>Employee</Th>
                  <Th>App</Th>
                  <Th>Result</Th>
                </Tr>
              </THead>
              <TBody>
                {preview.result.rows.map((r, i) => {
                  const chip = RESULT_CHIP[r.result as keyof typeof RESULT_CHIP];
                  return (
                    <Tr key={`${r.employeeId}-${r.provider}-${i}`} data-testid="row-link-preview">
                      <Td>{r.name}</Td>
                      <Td>{r.provider}</Td>
                      <Td>
                        <Chip kind={chip?.kind ?? 'neutral'}>{chip?.label ?? r.result}</Chip>
                        {r.error ? <span className="ml-2 text-xs text-muted">{r.error}</span> : null}
                      </Td>
                    </Tr>
                  );
                })}
              </TBody>
            </Table>
          )}
          {error ? (
            <p role="alert" className="rounded-ctl bg-bad-bg px-3 py-2 text-sm font-semibold text-bad">
              {error}
            </p>
          ) : null}
          <div className="flex flex-wrap items-center justify-end gap-2.5 border-t border-line pt-4">
            {s.linked === 0 && left === 0 && !cont ? (
              <span className="mr-auto text-sm text-muted">Nothing to link.</span>
            ) : null}
            <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
              Cancel
            </Button>
            <Button
              data-testid="btn-confirm"
              disabled={s.linked === 0 && left === 0 && !cont}
              loading={run.isPending}
              onClick={() => {
                setError('');
                run.mutate(
                  {
                    providers: [preview.app.provider],
                    dry_run: false,
                    ...(cont?.after ? { after: cont.after } : {}),
                  },
                  {
                    onSuccess: (r) => {
                      const total = (cont?.linked ?? 0) + r.summary.linked;
                      if (r.remaining > 0) {
                        setCont({ after: r.nextAfter ?? '', linked: total, remaining: r.remaining });
                        return;
                      }
                      toast.success(`${plural(total, 'account', 'accounts')} linked`);
                      onClose();
                    },
                    onError: (e) => setError(errorMessage(e)),
                  },
                );
              }}
            >
              {cont
                ? 'Run again to continue'
                : s.linked > 0
                  ? `Link ${plural(s.linked, 'account', 'accounts')}`
                  : 'Link accounts'}
            </Button>
          </div>
        </div>
      ) : null}
    </Modal>
  );
}
