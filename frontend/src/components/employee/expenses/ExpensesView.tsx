'use client';

import { useMemo, useState } from 'react';
import {
  Button,
  Chip,
  Drawer,
  EmptyState,
  Kpi,
  KpiGrid,
  PageHeader,
  Panel,
  Select,
  useToast,
} from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { ConfirmDialog, ReasonDialog } from '@/components/employee/selfservice/Dialogs';
import { TabBar, TabPanel } from '@/components/employee/selfservice/TabBar';
import { useIsManager } from '@/features/selfservice/hooks';
import {
  useDecideExpense,
  useExpense,
  useExpensePolicy,
  useExpenses,
  useSubmitExpense,
  useTeamExpenses,
  useWithdrawExpense,
} from '@/features/expenses/hooks';
import { OPEN_STATUSES, expenseStatus, type Expense } from '@/features/expenses/schemas';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatDateTime, formatMoney } from '@/lib/format';
import { ClaimDialog } from './ClaimDialog';

function totals(rows: Expense[]): string {
  const by = new Map<string, number>();
  for (const r of rows) by.set(r.currency, (by.get(r.currency) ?? 0) + r.amount);
  if (by.size === 0) return '0';
  return [...by.entries()].map(([c, v]) => formatMoney(v, c, { compact: true })).join(' + ');
}

const isOver = (e: Expense) => e.flags.some((f) => /over|limit/i.test(f));
const isDup = (e: Expense) => e.flags.some((f) => /dup/i.test(f));

export function ExpensesView() {
  const [tab, setTab] = useState('my-claims');
  const [claiming, setClaiming] = useState(false);
  const isManager = useIsManager('/team/expenses', 'expenses');
  const team = useTeamExpenses(isManager);
  const tabs = [
    { id: 'my-claims', label: 'My claims' },
    ...(isManager ? [{ id: 'team-claims', label: 'Team claims', count: team.data?.length }] : []),
  ];
  return (
    <div data-testid="page-expenses" className="space-y-5">
      <PageHeader
        title="Expenses"
        description="Claim back what you spent for work."
        actions={
          <Button icon="plus" data-testid="btn-new-claim" onClick={() => setClaiming(true)}>
            New expense
          </Button>
        }
      />
      <TabBar tabs={tabs} active={tab} onChange={setTab} label="Expense sections" />
      <TabPanel id="my-claims" active={tab}>
        <MyClaims onNew={() => setClaiming(true)} />
      </TabPanel>
      <TabPanel id="team-claims" active={tab}>
        <TeamClaims />
      </TabPanel>
      <ClaimDialog open={claiming} onClose={() => setClaiming(false)} />
    </div>
  );
}

function MyClaims({ onNew }: { onNew: () => void }) {
  const toast = useToast();
  const q = useExpenses();
  const submit = useSubmitExpense();
  const withdraw = useWithdrawExpense();
  const [status, setStatus] = useState('all');
  const [detail, setDetail] = useState<string | null>(null);
  const [withdrawing, setWithdrawing] = useState<Expense | null>(null);

  const rows = useMemo(() => {
    const all = [...(q.data ?? [])].sort((a, b) => b.date.localeCompare(a.date));
    if (status === 'all') return all;
    if (status === 'open') return all.filter((r) => OPEN_STATUSES.includes(r.status.toLowerCase()));
    return all.filter((r) => r.status.toLowerCase() === status);
  }, [q.data, status]);

  const year = String(new Date().getUTCFullYear());
  const data = q.data ?? [];
  const awaiting = data.filter((r) => OPEN_STATUSES.includes(r.status.toLowerCase()));
  const approved = data.filter((r) => r.status.toLowerCase() === 'approved');
  const paid = data.filter((r) => r.status.toLowerCase() === 'paid' && (r.paidAt ?? r.date).startsWith(year));

  return (
    <div className="space-y-5">
      <KpiGrid min={200}>
        <Kpi
          label="Awaiting approval"
          value={q.isPending ? '...' : totals(awaiting)}
          sub={`${awaiting.length} claim${awaiting.length === 1 ? '' : 's'}`}
        />
        <Kpi
          label="Approved, unpaid"
          value={q.isPending ? '...' : totals(approved)}
          sub={`${approved.length} claim${approved.length === 1 ? '' : 's'}`}
        />
        <Kpi
          label="Paid this year"
          value={q.isPending ? '...' : totals(paid)}
          sub={`${paid.length} claim${paid.length === 1 ? '' : 's'}`}
        />
      </KpiGrid>
      <div className="grid gap-5 lg:grid-cols-[1fr_320px]">
        <Panel
          title="My claims"
          actions={
            <label className="flex items-center gap-2 text-[13px] font-semibold">
              <span className="sr-only md:not-sr-only">Status</span>
              <Select
                data-testid="filter-status"
                aria-label="Filter by status"
                value={status}
                onChange={(e) => setStatus(e.target.value)}
                className="h-9 w-40"
              >
                <option value="all">All</option>
                <option value="open">In review</option>
                <option value="draft">Draft</option>
                <option value="approved">Approved</option>
                <option value="paid">Paid</option>
                <option value="rejected">Rejected</option>
                <option value="withdrawn">Withdrawn</option>
              </Select>
            </label>
          }
        >
          <Async query={q}>
            {() =>
              rows.length === 0 ? (
                <EmptyState
                  icon="card"
                  title={status === 'all' ? 'No claims yet' : 'No claims match this filter'}
                  description="Snap a receipt and we will read the details."
                  action={status === 'all' ? <Button onClick={onNew}>New expense</Button> : undefined}
                />
              ) : (
                <ul data-testid="list-expenses" className="divide-y divide-soft">
                  {rows.map((r) => {
                    const st = expenseStatus(r.status);
                    const s = r.status.toLowerCase();
                    return (
                      <li
                        key={r.id}
                        data-testid="row-expenses"
                        onClick={() => setDetail(r.id)}
                        className="flex cursor-pointer flex-wrap items-center justify-between gap-3 px-1 py-3 hover:bg-page"
                      >
                        <div className="min-w-0 flex-1">
                          <p className="break-words text-sm font-bold">
                            {r.description || r.merchant || r.categoryName}
                          </p>
                          <p className="text-[13px] text-muted">
                            {formatDate(r.date)} · {r.categoryName}
                            {r.merchant ? ` · ${r.merchant}` : ''}
                          </p>
                          <div className="mt-1 flex flex-wrap gap-1.5">
                            {isOver(r) ? (
                              <span data-testid="flag-over-limit">
                                <Chip kind="warn">Over limit</Chip>
                              </span>
                            ) : null}
                            {isDup(r) ? (
                              <span data-testid="flag-duplicate">
                                <Chip kind="warn">Possible duplicate</Chip>
                              </span>
                            ) : null}
                            {r.note ? <span className="text-xs text-bad">{r.note}</span> : null}
                          </div>
                        </div>
                        <div className="flex items-center gap-3">
                          <span className="text-sm font-extrabold tabular-nums">
                            {formatMoney(r.amount, r.currency)}
                          </span>
                          <span data-testid="status-expense">
                            <Chip kind={st.kind}>{st.label}</Chip>
                          </span>
                          {s === 'draft' ? (
                            <Button
                              size="sm"
                              data-testid="btn-submit-draft"
                              loading={submit.isPending && submit.variables === r.id}
                              onClick={(e) => {
                                e.stopPropagation();
                                submit.mutate(r.id, {
                                  onSuccess: () => toast.success('Claim submitted'),
                                  onError: (err) => toast.error('Could not submit', errorMessage(err)),
                                });
                              }}
                            >
                              Submit
                            </Button>
                          ) : null}
                          {OPEN_STATUSES.includes(s) ? (
                            <Button
                              size="sm"
                              variant="outline"
                              data-testid="btn-withdraw"
                              onClick={(e) => {
                                e.stopPropagation();
                                setWithdrawing(r);
                              }}
                            >
                              Withdraw
                            </Button>
                          ) : null}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )
            }
          </Async>
        </Panel>
        <PolicyPanel />
      </div>
      <DetailDrawer id={detail} onClose={() => setDetail(null)} />
      <ConfirmDialog
        open={withdrawing !== null}
        title="Withdraw this claim?"
        message={
          withdrawing
            ? `${withdrawing.description || 'This claim'} (${formatMoney(withdrawing.amount, withdrawing.currency)}) will be pulled back. You can create a new claim later.`
            : ''
        }
        confirmLabel="Withdraw claim"
        danger
        loading={withdraw.isPending}
        onClose={() => setWithdrawing(null)}
        onConfirm={() => {
          if (!withdrawing) return;
          withdraw.mutate(withdrawing.id, {
            onSuccess: () => {
              toast.success('Claim withdrawn');
              setWithdrawing(null);
            },
            onError: (e) => toast.error('Could not withdraw', errorMessage(e)),
          });
        }}
      />
    </div>
  );
}

function PolicyPanel() {
  const q = useExpensePolicy();
  return (
    <Panel title="Policy" description="What to know before you claim.">
      {q.isPending ? (
        <p className="text-sm text-muted">Loading policy...</p>
      ) : q.isError ? (
        <p className="text-sm text-muted">
          The policy could not load. Finance reviews every claim against it.
        </p>
      ) : (
        <ul className="space-y-2 text-[13px]" data-testid="expense-policy">
          <li>Add a receipt for every claim.</li>
          <li>Submit within {q.data.submitWithinDays} days of the expense.</li>
          {q.data.receiptOver != null && q.data.currency ? (
            <li>A receipt is required over {formatMoney(q.data.receiptOver, q.data.currency)}.</li>
          ) : null}
          {q.data.categories
            .filter((c) => c.limit != null)
            .slice(0, 6)
            .map((c) => (
              <li key={c.value}>
                {c.label}: limit {formatMoney(c.limit, q.data.currency ?? 'USD')}
              </li>
            ))}
          {q.data.message ? <li>{q.data.message}</li> : null}
        </ul>
      )}
    </Panel>
  );
}

function DetailDrawer({ id, onClose }: { id: string | null; onClose: () => void }) {
  const q = useExpense(id);
  const e = q.data;
  const st = e ? expenseStatus(e.status) : null;
  const events = e
    ? e.history.length > 0
      ? e.history
      : [{ action: e.status, at: e.submittedAt, by: null, note: e.note }]
    : [];
  return (
    <Drawer open={id !== null} onClose={onClose} title="Expense details">
      <div data-testid="expense-detail" className="space-y-5">
        <Async query={q} rows={4}>
          {(d) => (
            <>
              <div>
                <p className="break-words text-base font-extrabold">{d.description || d.categoryName}</p>
                <p className="text-sm text-muted">
                  {formatDate(d.date)} · {d.categoryName}
                </p>
                <p className="mt-2 text-2xl font-extrabold tabular-nums">
                  {formatMoney(d.amount, d.currency)}
                </p>
                {st ? (
                  <div className="mt-2">
                    <Chip kind={st.kind}>{st.label}</Chip>
                  </div>
                ) : null}
              </div>
              <p className="text-[13px] text-muted">
                {d.receipts > 0
                  ? `${d.receipts} receipt${d.receipts === 1 ? '' : 's'} attached`
                  : 'No receipt attached'}
              </p>
              {d.policyMessage ? (
                <p className="rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn">
                  {d.policyMessage}
                </p>
              ) : null}
              <div>
                <h3 className="mb-2 text-sm font-extrabold">History</h3>
                <ol data-testid="expense-history" className="space-y-3 border-l-2 border-line pl-4">
                  {events.map((h, i) => (
                    <li key={i} className="text-[13px]">
                      <p className="font-bold">{expenseStatus(h.action).label}</p>
                      <p className="text-muted">
                        {h.at ? formatDateTime(h.at) : ''}
                        {h.by ? ` · ${h.by}` : ''}
                      </p>
                      {h.note ? <p>{h.note}</p> : null}
                    </li>
                  ))}
                </ol>
              </div>
            </>
          )}
        </Async>
      </div>
    </Drawer>
  );
}

function TeamClaims() {
  const toast = useToast();
  const q = useTeamExpenses(true);
  const decide = useDecideExpense();
  const [rejecting, setRejecting] = useState<Expense | null>(null);
  const [err, setErr] = useState<string | null>(null);
  return (
    <Panel title="Team claims" description="Claims waiting for your approval.">
      <Async query={q}>
        {(rows) =>
          rows.length === 0 ? (
            <EmptyState
              icon="check"
              title="Nothing waiting"
              description="New claims from your team show up here."
            />
          ) : (
            <ul data-testid="list-team-expenses" className="divide-y divide-soft">
              {rows.map((r) => (
                <li
                  key={r.id}
                  data-testid="row-team-expenses"
                  className="flex flex-wrap items-center justify-between gap-3 py-3"
                >
                  <div className="min-w-0">
                    <p className="break-words text-sm font-bold">{r.description || r.categoryName}</p>
                    <p className="text-[13px] text-muted">
                      {r.employee ?? 'Team member'} · {formatDate(r.date)} · {r.categoryName} ·{' '}
                      {r.receipts > 0 ? 'Receipt attached' : 'No receipt'}
                    </p>
                    {isOver(r) ? <Chip kind="warn">Over limit</Chip> : null}
                  </div>
                  <div className="flex items-center gap-2">
                    <span className="text-sm font-extrabold tabular-nums">
                      {formatMoney(r.amount, r.currency)}
                    </span>
                    <Button
                      size="sm"
                      data-testid="btn-approve"
                      loading={
                        decide.isPending &&
                        decide.variables?.id === r.id &&
                        decide.variables.action === 'approve'
                      }
                      onClick={() =>
                        decide.mutate(
                          { id: r.id, action: 'approve' },
                          {
                            onSuccess: () => toast.success('Claim approved'),
                            onError: (e) => toast.error('Could not approve', errorMessage(e)),
                          },
                        )
                      }
                    >
                      Approve
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      data-testid="btn-reject"
                      onClick={() => {
                        setErr(null);
                        setRejecting(r);
                      }}
                    >
                      Reject
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )
        }
      </Async>
      <ReasonDialog
        open={rejecting !== null}
        title="Reject this claim"
        confirmLabel="Reject claim"
        loading={decide.isPending}
        error={err}
        onClose={() => setRejecting(null)}
        onSubmit={(reason) => {
          if (!rejecting) return;
          decide.mutate(
            { id: rejecting.id, action: 'reject', reason },
            {
              onSuccess: () => {
                toast.success('Claim rejected');
                setRejecting(null);
              },
              onError: (e) => setErr(errorMessage(e)),
            },
          );
        }}
      />
    </Panel>
  );
}
