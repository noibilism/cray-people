'use client';

import { useMemo, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { FilterBar, SearchInput } from '@/components/ui/FilterBar';
import { Select, Textarea } from '@/components/ui/Form';
import { LoadMore } from '@/components/ui/Pagination';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { formatDate, formatMoney } from '@/lib/format';
import { useSession } from '@/lib/auth/context';
import {
  useAdminExpenses,
  useApproveExpense,
  useBatchPay,
  useRejectExpense,
  useRequestInfo,
} from '@/features/admin-expenses/hooks';
import { expenseStatus, flagLabel, type AdminExpense } from '@/features/admin-expenses/schemas';
import { useEntities } from '@/features/admin-payroll/hooks';
import { splitApiError } from '@/features/workflow/util';
import { useDebouncedValue } from '@/features/workflow/hooks';
import { ConfirmDialog, FormDialog, FormField } from '@/components/admin/workflow/dialogs';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { StatusChip } from '@/components/admin/workflow/StatusChip';

type Dlg = { kind: 'reject' | 'request-info'; expense: AdminExpense } | { kind: 'pay' } | null;

const FLAG_OPTIONS = ['duplicate', 'over_limit', 'no_receipt', 'alcohol'];
const STATUS_OPTIONS = ['pending', 'approved', 'paid', 'rejected', 'info_requested'];

export function QueuePanel() {
  const { can } = useSession();
  const canAct = can('expenses:approve');
  const [status, setStatus] = useState('');
  const [flag, setFlag] = useState('');
  const [entity, setEntity] = useState('');
  const [q, setQ] = useState('');
  const dq = useDebouncedValue(q, 300);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [dlg, setDlg] = useState<Dlg>(null);
  const [text, setText] = useState('');
  const [fieldError, setFieldError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);

  const list = useAdminExpenses({ status, flag, entity, q: dq });
  const entities = useEntities();
  const rows = useMemo(() => list.data?.pages.flatMap((p) => p.data) ?? [], [list.data]);
  const approve = useApproveExpense();
  const reject = useRejectExpense();
  const info = useRequestInfo();
  const pay = useBatchPay();

  const payable = rows.filter((r) => expenseStatus(r.status).key === 'approved');
  const selected = payable.filter((r) => picked.has(r.id));
  const totals = selected.reduce<Record<string, number>>((a, r) => {
    const c = r.currency ?? '';
    a[c] = (a[c] ?? 0) + r.amount_minor;
    return a;
  }, {});

  const close = () => {
    setDlg(null);
    setText('');
    setFieldError(null);
    setFormError(null);
  };
  const toggle = (id: string) =>
    setPicked((p) => {
      const n = new Set(p);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  const submitText = async () => {
    if (!dlg || dlg.kind === 'pay') return;
    const min = dlg.kind === 'reject' ? 3 : 3;
    if (text.trim().length < min) {
      setFieldError(
        dlg.kind === 'reject'
          ? 'Give a reason the employee will understand'
          : 'Say what you need from the employee',
      );
      return;
    }
    setFieldError(null);
    setFormError(null);
    try {
      if (dlg.kind === 'reject') await reject.mutateAsync({ id: dlg.expense.id, reason: text.trim() });
      else await info.mutateAsync({ id: dlg.expense.id, message: text.trim() });
      close();
    } catch (e) {
      const s = splitApiError(e);
      setFieldError(s.fields.reason ?? s.fields.message ?? null);
      setFormError(s.form);
    }
  };

  const doPay = async () => {
    setFormError(null);
    try {
      await pay.mutateAsync(selected.map((r) => r.id));
      setPicked(new Set());
      close();
    } catch (e) {
      setFormError(splitApiError(e).form);
    }
  };

  return (
    <Panel
      title="Approval queue"
      description="Claims that passed manager approval. Flags show policy checks that need a human look."
      actions={
        canAct ? (
          <Button
            icon="money"
            size="sm"
            data-testid="btn-batch-pay"
            disabled={selected.length === 0}
            onClick={() => setDlg({ kind: 'pay' })}
          >
            Pay selected{selected.length ? ` (${selected.length})` : ''}
          </Button>
        ) : null
      }
    >
      <FilterBar className="mb-4">
        <SearchInput
          value={q}
          onChange={setQ}
          placeholder="Search employee or merchant"
          label="Search claims"
        />
        <Select
          aria-label="Status"
          data-testid="filter-status"
          className="w-44"
          value={status}
          onChange={(e) => setStatus(e.target.value)}
        >
          <option value="">All statuses</option>
          {STATUS_OPTIONS.map((s) => (
            <option key={s} value={s}>
              {expenseStatus(s).label}
            </option>
          ))}
        </Select>
        <Select
          aria-label="Flag"
          data-testid="filter-flag"
          className="w-44"
          value={flag}
          onChange={(e) => setFlag(e.target.value)}
        >
          <option value="">All flags</option>
          {FLAG_OPTIONS.map((f) => (
            <option key={f} value={f}>
              {flagLabel(f)}
            </option>
          ))}
        </Select>
        <Select
          aria-label="Entity"
          data-testid="filter-entity"
          className="w-52"
          value={entity}
          onChange={(e) => setEntity(e.target.value)}
        >
          <option value="">All entities</option>
          {(entities.data?.data ?? []).map((en) => (
            <option key={en.id} value={en.id}>
              {en.name}
            </option>
          ))}
        </Select>
      </FilterBar>

      <QueryState
        query={list}
        isEmpty={rows.length === 0}
        empty={{ title: 'Nothing waiting', description: 'No claims match these filters.' }}
      >
        <div data-testid="list-admin-expenses">
          <Table caption="Expense claims" minWidth={980}>
            <THead>
              <tr>
                {canAct ? (
                  <Th>
                    <span className="sr-only">Select for payment</span>
                  </Th>
                ) : null}
                <Th>Employee</Th>
                <Th>Claim</Th>
                <Th align="right">Amount</Th>
                <Th>Policy</Th>
                <Th>Status</Th>
                {canAct ? <Th>Action</Th> : null}
              </tr>
            </THead>
            <TBody>
              {rows.map((r) => {
                const st = expenseStatus(r.status);
                const flags = r.flags ?? [];
                return (
                  <Tr key={r.id} data-testid="row-admin-expenses">
                    {canAct ? (
                      <Td>
                        {st.key === 'approved' ? (
                          <input
                            type="checkbox"
                            className="h-[18px] w-[18px] accent-royal"
                            aria-label={`Select ${r.employee_name} claim for payment`}
                            checked={picked.has(r.id)}
                            onChange={() => toggle(r.id)}
                            data-testid="select-expense"
                          />
                        ) : null}
                      </Td>
                    ) : null}
                    <Td>
                      <p className="font-bold">{r.employee_name}</p>
                      {r.department ? <p className="text-xs text-muted">{r.department}</p> : null}
                    </Td>
                    <Td>
                      <p className="font-semibold">{r.merchant || r.description || '-'}</p>
                      <p className="text-xs text-muted">
                        {[
                          r.category_name ?? r.category,
                          formatDate(r.date),
                          r.merchant ? r.description : null,
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </p>
                    </Td>
                    <Td align="right" className="font-bold">
                      {formatMoney(r.amount_minor, r.currency ?? 'USD')}
                    </Td>
                    <Td>
                      {flags.length === 0 ? (
                        <Chip kind="good">Pass</Chip>
                      ) : (
                        <span className="flex flex-wrap gap-1">
                          {flags.map((f) => (
                            <span key={f} data-testid={`flag-${f}`}>
                              <Chip kind="warn">{flagLabel(f)}</Chip>
                            </span>
                          ))}
                        </span>
                      )}
                    </Td>
                    <Td>
                      <StatusChip thing="expense" kind={st.kind} label={st.label} />
                    </Td>
                    {canAct ? (
                      <Td>
                        {st.actionable ? (
                          <span className="flex flex-wrap gap-1.5">
                            <Button
                              size="sm"
                              data-testid="btn-approve"
                              aria-label={`Approve ${r.employee_name} claim`}
                              loading={approve.isPending && approve.variables === r.id}
                              onClick={() => approve.mutate(r.id)}
                            >
                              Approve
                            </Button>
                            <Button
                              size="sm"
                              variant="outline"
                              data-testid="btn-request-info"
                              aria-label={`Request more information on ${r.employee_name} claim`}
                              onClick={() => setDlg({ kind: 'request-info', expense: r })}
                            >
                              Ask for info
                            </Button>
                            <Button
                              size="sm"
                              variant="danger"
                              data-testid="btn-reject"
                              aria-label={`Reject ${r.employee_name} claim`}
                              onClick={() => setDlg({ kind: 'reject', expense: r })}
                            >
                              Reject
                            </Button>
                          </span>
                        ) : null}
                      </Td>
                    ) : null}
                  </Tr>
                );
              })}
            </TBody>
          </Table>
        </div>
        <LoadMore
          hasMore={Boolean(list.hasNextPage)}
          loading={list.isFetchingNextPage}
          onLoad={() => list.fetchNextPage()}
        />
      </QueryState>

      <FormDialog
        open={dlg?.kind === 'reject'}
        onClose={close}
        testid="reject"
        title="Reject this claim"
        description="The employee sees your reason."
        submitLabel="Reject claim"
        danger
        loading={reject.isPending}
        error={formError}
        onSubmit={submitText}
      >
        <FormField name="reason" label="Reason" required error={fieldError}>
          <Textarea
            data-testid="field-reason"
            rows={3}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </FormField>
      </FormDialog>
      <FormDialog
        open={dlg?.kind === 'request-info'}
        onClose={close}
        testid="request-info"
        title="Ask for more information"
        description="The claim goes back to the employee until they reply."
        submitLabel="Send request"
        loading={info.isPending}
        error={formError}
        onSubmit={submitText}
      >
        <FormField name="message" label="What do you need?" required error={fieldError}>
          <Textarea
            data-testid="field-message"
            rows={3}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </FormField>
      </FormDialog>
      <ConfirmDialog
        open={dlg?.kind === 'pay'}
        onClose={close}
        title="Pay the selected claims?"
        message={
          <>
            <p>
              {selected.length} approved claim{selected.length === 1 ? '' : 's'} will be reimbursed:{' '}
              <strong>
                {Object.entries(totals)
                  .map(([c, v]) => formatMoney(v, c || 'USD'))
                  .join(' + ')}
              </strong>
              .
            </p>
            <p className="mt-2 text-muted">
              Payments go out through the payout provider and cannot be recalled here.
            </p>
          </>
        }
        confirmLabel="Pay now"
        loading={pay.isPending}
        error={formError}
        onConfirm={doPay}
      />
    </Panel>
  );
}
