'use client';

import { useState } from 'react';
import { Button, ButtonLink } from '@/components/ui/Button';
import { Card, PageHeader, Panel } from '@/components/ui/Card';
import { ErrorState } from '@/components/ui/EmptyState';
import { Textarea } from '@/components/ui/Form';
import { Icon } from '@/components/ui/Icon';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Stepper } from '@/components/ui/Stepper';
import { ApiError, errorMessage } from '@/lib/errors';
import { formatDate, formatMoney, formatNumber } from '@/lib/format';
import { useSession } from '@/lib/auth/context';
import { useRun, useRunStep } from '@/features/admin-payroll/hooks';
import { periodLabel, RUN_STEPS, runStatus, type PayrollRun } from '@/features/admin-payroll/schemas';
import { splitApiError } from '@/features/workflow/util';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { ConfirmDialog, FormDialog, FormField } from '@/components/admin/workflow/dialogs';
import { StatusChip } from '@/components/admin/workflow/StatusChip';
import { TabBar, TabPanel } from '@/components/admin/workflow/TabBar';
import { ApprovalChain } from './ApprovalChain';
import { MockBanner } from './MockBanner';
import { RunFiles } from './RunFiles';
import { RunInputsPanel } from './RunInputsPanel';
import { RunLinesPanel } from './RunLinesPanel';
import { VariancePanel } from './VariancePanel';

type Dialog = null | 'approve' | 'reject' | 'pay' | 'reverse';

export function RunView({ id }: { id: string }) {
  const q = useRun(id);
  const { session, can } = useSession();
  const [tab, setTab] = useState('lines');
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState('');
  const [reasonError, setReasonError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const close = () => {
    setDialog(null);
    setReason('');
    setReasonError(null);
    setFormError(null);
  };

  const calculate = useRunStep(id, 'calculate');
  const submitStep = useRunStep(id, 'submit');
  const approve = useRunStep(id, 'approve', { onDone: close });
  const pay = useRunStep(id, 'pay', { onDone: close });
  const reject = useRunStep(id, 'reject', { silentError: true, onDone: close });
  const reverse = useRunStep(id, 'reverse', { silentError: true, onDone: close });
  const fallbackCurrency = useDefaultCurrency(q.data?.currency);

  if (q.isLoading)
    return (
      <div data-testid="page-admin-payroll-runs-detail" className="space-y-5">
        <SkeletonRows rows={6} />
      </div>
    );
  if (q.isError || !q.data)
    return (
      <div data-testid="page-admin-payroll-runs-detail">
        <Card>
          <ErrorState
            title={
              q.error instanceof ApiError && q.error.status === 404
                ? 'Run not found'
                : 'Could not load this run'
            }
            message={errorMessage(q.error)}
            requestId={q.error instanceof ApiError ? q.error.requestId : undefined}
            onRetry={() => q.refetch()}
          />
        </Card>
      </div>
    );

  const run: PayrollRun = q.data;
  const meta = runStatus(run.status);
  const cur = run.currency || fallbackCurrency;
  const calculated = meta.key !== 'draft';
  const mine = Boolean(
    session &&
    run.created_by &&
    (run.created_by === session.user.id || run.created_by === session.user.employee_id),
  );
  const canRun = can('payroll:run');
  const canApprove = can('payroll:approve');
  const canPay = can('payroll:pay');
  const editableInputs = canRun && ['draft', 'calculated', 'rejected'].includes(meta.key);
  const showProvider = ['approved', 'paid', 'reversed'].includes(meta.key) || Boolean(run.provider);
  const providerLabel = `${(run.provider ?? 'mock').replace(/^./, (c) => c.toUpperCase())} provider`;

  const doReject = async () => {
    if (reason.trim().length < 3) {
      setReasonError('Give a reason so the preparer knows what to fix');
      return;
    }
    setReasonError(null);
    try {
      await reject.mutateAsync({ reason: reason.trim() });
    } catch (e) {
      const s = splitApiError(e);
      setReasonError(s.fields.reason ?? null);
      setFormError(s.form);
    }
  };
  const doReverse = async () => {
    if (reason.trim().length < 3) {
      setReasonError('A reason is required to reverse a paid run');
      return;
    }
    setReasonError(null);
    try {
      await reverse.mutateAsync({ reason: reason.trim() });
    } catch (e) {
      const s = splitApiError(e);
      setReasonError(s.fields.reason ?? null);
      setFormError(s.form);
    }
  };

  const blocked = meta.key === 'pending_approval' && mine;
  const busy = calculate.isPending || submitStep.isPending;

  return (
    <div data-testid="page-admin-payroll-runs-detail" className="space-y-5">
      <PageHeader
        title={`Payroll run: ${periodLabel(run.period)}`}
        description={[
          run.entity_name,
          run.pay_group_name,
          cur,
          run.pay_date ? `pay day ${formatDate(run.pay_date)}` : null,
        ]
          .filter(Boolean)
          .join(' · ')}
        actions={
          <>
            <StatusChip thing="run" kind={meta.kind} label={meta.label} />
            <ButtonLink href="/admin/reports/payroll-runs" variant="outline" icon="clock" size="sm">
              Run history
            </ButtonLink>
            <Button
              variant="outline"
              size="sm"
              icon="chart"
              onClick={() => setTab('variance')}
              disabled={!calculated}
            >
              Variance report
            </Button>
            {canRun && ['draft', 'calculated', 'rejected'].includes(meta.key) ? (
              <Button
                variant="outline"
                size="sm"
                icon="refresh"
                data-testid="btn-calculate"
                loading={calculate.isPending}
                onClick={() => calculate.mutate(undefined)}
              >
                {meta.key === 'draft' ? 'Calculate' : 'Recalculate'}
              </Button>
            ) : null}
          </>
        }
      />

      <MockBanner provider={run.provider} />
      <Card padded>
        <Stepper steps={[...RUN_STEPS]} current={meta.step} />
      </Card>

      <KpiGrid min={210}>
        <Kpi label="Employees" value={formatNumber(run.employee_count)} />
        <Kpi label="Total gross" value={formatMoney(run.total_gross_minor, cur)} />
        <div data-testid="run-total-net" className="min-w-0 [&>*]:h-full">
          <Kpi
            label="Total net"
            value={formatMoney(run.total_net_minor, cur)}
            sub={
              run.total_deductions_minor != null
                ? `after ${formatMoney(run.total_deductions_minor, cur)} deductions`
                : undefined
            }
          />
        </div>
        <Kpi
          label="Employer cost"
          value={formatMoney(run.employer_cost_minor, cur)}
          sub="incl. pension and levies"
        />
      </KpiGrid>

      {blocked ? (
        <div
          role="alert"
          data-testid="maker-checker-block"
          className="flex items-start gap-3 rounded-xl border border-[#F2DFA2] bg-warn-bg px-4 py-3 text-sm text-warn"
        >
          <Icon name="lock" size={18} className="mt-0.5 flex-none" />
          <p>
            <strong className="font-extrabold">
              You prepared this run, so you cannot approve or reject it.
            </strong>{' '}
            A different person with approval rights must review it. The server enforces this too.
          </p>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-2.5" aria-label="Run actions">
        {canRun && meta.key === 'calculated' ? (
          <Button
            data-testid="btn-submit-for-approval"
            loading={submitStep.isPending}
            disabled={busy}
            onClick={() => submitStep.mutate(undefined)}
          >
            Send for approval
          </Button>
        ) : null}
        {meta.key === 'pending_approval' && canApprove ? (
          <>
            <Button
              data-testid="btn-approve"
              icon="check"
              disabled={blocked}
              title={blocked ? 'You prepared this run, so someone else must approve it' : undefined}
              onClick={() => setDialog('approve')}
            >
              Approve
            </Button>
            <Button
              variant="danger"
              data-testid="btn-reject"
              disabled={blocked}
              onClick={() => setDialog('reject')}
            >
              Reject
            </Button>
          </>
        ) : null}
        {meta.key === 'approved' && canPay ? (
          <Button data-testid="btn-pay" icon="money" onClick={() => setDialog('pay')}>
            Pay {formatMoney(run.total_net_minor, cur)}
          </Button>
        ) : null}
        {meta.key === 'paid' && canRun ? (
          <Button variant="danger" data-testid="btn-reverse" onClick={() => setDialog('reverse')}>
            Reverse run
          </Button>
        ) : null}
      </div>

      <div className="grid items-start gap-5 xl:grid-cols-[minmax(0,1fr)_320px]">
        <div className="min-w-0 space-y-4">
          <TabBar
            label="Run details"
            active={tab}
            onChange={setTab}
            tabs={[
              { id: 'lines', label: 'Review' },
              { id: 'variance', label: 'Variance' },
              { id: 'inputs', label: 'Inputs', count: run.inputs?.length },
            ]}
          />
          <TabPanel id="lines" active={tab}>
            <RunLinesPanel runId={id} currency={cur} calculated={calculated} />
          </TabPanel>
          <TabPanel id="variance" active={tab}>
            <VariancePanel runId={id} currency={cur} calculated={calculated} />
          </TabPanel>
          <TabPanel id="inputs" active={tab}>
            <RunInputsPanel runId={id} currency={cur} inputs={run.inputs ?? []} editable={editableInputs} />
          </TabPanel>
        </div>
        <aside className="space-y-4" aria-label="Approval, payment and files">
          <ApprovalChain run={run} />
          <Panel title="Payment" headingLevel={3}>
            {showProvider ? (
              <p className="text-sm">
                <span data-testid="payout-provider" className="font-extrabold">
                  {providerLabel}
                </span>
                <span className="mt-1 block text-[13px] text-muted">
                  {formatNumber(run.employee_count)} salary payments. Mock payouts mark the run paid and write
                  a payout ledger.
                  {run.paid_at ? ` Paid ${formatDate(run.paid_at)}.` : ''}
                </span>
              </p>
            ) : (
              <p className="text-[13px] text-muted">Payment opens once the run is approved.</p>
            )}
          </Panel>
          <RunFiles runId={id} period={run.period} enabled={calculated} />
        </aside>
      </div>

      <ConfirmDialog
        open={dialog === 'approve'}
        onClose={close}
        title="Approve this run?"
        message={`Approving locks ${periodLabel(run.period)} for ${formatNumber(run.employee_count)} employees with a net total of ${formatMoney(run.total_net_minor, cur)}.`}
        confirmLabel="Approve run"
        loading={approve.isPending}
        onConfirm={() => approve.mutate(undefined, { onSettled: close })}
      />
      <ConfirmDialog
        open={dialog === 'pay'}
        onClose={close}
        title="Pay this run?"
        message={`This sends ${formatMoney(run.total_net_minor, cur)} to ${formatNumber(run.employee_count)} employees through the ${providerLabel.toLowerCase()}. A paid run can only be undone by reversing it.`}
        confirmLabel="Pay now"
        loading={pay.isPending}
        onConfirm={() => pay.mutate(undefined, { onSettled: close })}
      />
      <FormDialog
        open={dialog === 'reject'}
        onClose={close}
        testid="reject"
        title="Reject this run"
        description="The run returns to the preparer to fix and recalculate."
        submitLabel="Reject run"
        danger
        loading={reject.isPending}
        error={formError}
        onSubmit={doReject}
      >
        <FormField name="reason" label="Reason" required error={reasonError}>
          <Textarea
            data-testid="field-reason"
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
        </FormField>
      </FormDialog>
      <FormDialog
        open={dialog === 'reverse'}
        onClose={close}
        testid="reverse"
        title="Reverse this paid run"
        description="Reversal writes offsetting ledger entries and is audited. Use it only for a payment made in error."
        submitLabel="Reverse run"
        danger
        loading={reverse.isPending}
        error={formError}
        onSubmit={doReverse}
      >
        <FormField name="reason" label="Reason" required error={reasonError}>
          <Textarea
            data-testid="field-reason"
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
        </FormField>
      </FormDialog>
    </div>
  );
}
