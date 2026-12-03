import { Avatar } from '@/components/ui/Avatar';
import { Chip, type ChipKind } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { formatDateTime } from '@/lib/format';
import type { PayrollRun } from '@/features/admin-payroll/schemas';
import { runStatus } from '@/features/admin-payroll/schemas';

function Step({ name, role, state, kind }: { name: string; role: string; state: string; kind: ChipKind }) {
  return (
    <li className="flex items-center gap-3 py-2.5">
      <Avatar name={name} size={32} />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-bold">{name}</p>
        <p className="text-xs text-muted">{role}</p>
      </div>
      <Chip kind={kind}>{state}</Chip>
    </li>
  );
}

/** Maker, checker and lock state. */
export function ApprovalChain({ run }: { run: PayrollRun }) {
  const s = runStatus(run.status).key;
  const approved = ['approved', 'paid', 'reversed'].includes(s);
  const submitted = approved || s === 'pending_approval';
  return (
    <Panel title="Approval chain" headingLevel={3}>
      <ol className="divide-y divide-soft" aria-label="Approval chain">
        <Step
          name={run.created_by_name ?? 'Preparer'}
          role={`Prepared the run${run.created_at ? `, ${formatDateTime(run.created_at)}` : ''}`}
          state="Done"
          kind="good"
        />
        <Step
          name={run.approved_by_name ?? run.rejected_by_name ?? 'Approver'}
          role={
            s === 'rejected'
              ? 'Rejected the run'
              : approved
                ? `Approved${run.approved_at ? `, ${formatDateTime(run.approved_at)}` : ''}`
                : 'Approval'
          }
          state={
            s === 'rejected' ? 'Rejected' : approved ? 'Approved' : submitted ? 'Waiting' : 'Not started'
          }
          kind={s === 'rejected' ? 'bad' : approved ? 'good' : submitted ? 'warn' : 'neutral'}
        />
        <Step
          name="Run lock"
          role="Inputs lock once approved"
          state={approved ? 'Locked' : 'Open'}
          kind={approved ? 'navy' : 'neutral'}
        />
      </ol>
      <p className="mt-3 text-xs text-muted">Whoever prepares a run cannot approve it.</p>
      {s === 'rejected' && run.reject_reason ? (
        <p className="mt-3 rounded-ctl bg-bad-bg px-3 py-2 text-[13px] text-bad">
          <strong className="font-extrabold">Reason:</strong> {run.reject_reason}
        </p>
      ) : null}
    </Panel>
  );
}
