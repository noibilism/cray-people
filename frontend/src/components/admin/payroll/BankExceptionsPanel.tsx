import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { Icon } from '@/components/ui/Icon';
import { cn } from '@/lib/cn';
import { formatDate, formatDateTime, formatMoney } from '@/lib/format';
import {
  exceptionMeta,
  type BankException,
  type ExAccount,
  type ExceptionSummary,
} from '@/features/admin-payroll/schemas';

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** "N lines not paid, total X held" from the server summary. */
export function exceptionHeadline(summary: ExceptionSummary | null | undefined, currency: string): string {
  const held = summary?.excluded_count ?? 0;
  if (held > 0)
    return `${plural(held, 'line', 'lines')} not paid, total ${formatMoney(summary?.excluded_net_minor ?? 0, currency)} held`;
  const n = summary?.count ?? 0;
  return n > 0
    ? `${plural(n, 'bank warning', 'bank warnings')}, every line will be paid`
    : 'No bank exceptions';
}

function accountText(a: ExAccount | null | undefined): string | null {
  if (!a) return null;
  return [a.bank_name, a.account_masked].filter(Boolean).join(' ') || null;
}

function dateText(d?: string | null): string {
  return d ? formatDate(d) : '';
}

/** One exception: severity badge, message, net amount, accounts and who acknowledged it. */
export function ExceptionRow({ e, currency }: { e: BankException; currency: string }) {
  const meta = exceptionMeta(e.code, e.severity);
  const paying = accountText(e.paying_account);
  const pending = accountText(e.pending_account);
  return (
    <li
      data-testid="row-bank-exception"
      data-code={e.code}
      data-severity={meta.blocks ? 'blocks_payment' : 'warning'}
      className={cn(
        'rounded-xl border border-l-4 px-4 py-3',
        meta.blocks
          ? 'border-[#F2B8B5] border-l-bad-dot bg-bad-bg/40'
          : 'border-[#F2DFA2] border-l-warn-dot bg-warn-bg/40',
      )}
    >
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div className="min-w-0">
          <p className="font-bold">
            {e.employee_name}
            {e.employee_number ? (
              <span className="ml-2 text-xs font-semibold text-muted">{e.employee_number}</span>
            ) : null}
          </p>
          <p className="mt-1 text-[13px]">{e.message}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Chip kind={meta.kind} data-testid="exception-severity">
            <Icon name={meta.blocks ? 'ban' : 'alert'} size={12} strokeWidth={2.2} />
            {meta.label}
          </Chip>
          <span className="text-sm font-extrabold" data-testid="exception-net">
            {formatMoney(e.net_minor, e.currency || currency)}
          </span>
        </div>
      </div>
      <dl className="mt-2 grid gap-x-6 gap-y-1 text-[13px] sm:grid-cols-2">
        <div>
          <dt className="inline text-muted">Paying account: </dt>
          <dd className="inline font-semibold" data-testid="exception-paying">
            {paying ?? 'None, line not paid'}
          </dd>
        </div>
        <div>
          <dt className="inline text-muted">Pending account: </dt>
          <dd className="inline font-semibold" data-testid="exception-pending">
            {pending
              ? `${pending}${e.pending_account?.effective_from ? `, effective ${dateText(e.pending_account.effective_from)}` : ''}`
              : 'None'}
          </dd>
        </div>
        <div className="sm:col-span-2" data-testid="exception-ack">
          {e.acknowledged ? (
            <span className="text-good">
              Acknowledged{e.acknowledged_by ? ` by ${e.acknowledged_by}` : ''}
              {e.acknowledged_at ? `, ${formatDateTime(e.acknowledged_at)}` : ''}
            </span>
          ) : (
            <span className="text-muted">Not acknowledged yet</span>
          )}
        </div>
      </dl>
    </li>
  );
}

/** Bank exceptions of a run, shown before and during approval and while held lines wait. */
export function BankExceptionsPanel({
  exceptions,
  summary,
  currency,
}: {
  exceptions: BankException[];
  summary: ExceptionSummary | null | undefined;
  currency: string;
}) {
  if (exceptions.length === 0) return null;
  const held = (summary?.excluded_count ?? 0) > 0;
  return (
    <div data-testid="bank-exceptions" className="min-w-0">
      <Panel
        title="Bank exceptions"
        description="Payroll pays the account that is effective on the day of payment. A changed account is held for 3 working days."
        className={held ? 'border-[#F2B8B5]' : 'border-[#F2DFA2]'}
      >
        <p
          data-testid="exception-headline"
          role="status"
          className={cn(
            'mb-3 rounded-ctl px-3 py-2 text-sm font-extrabold',
            held ? 'bg-bad-bg text-bad' : 'bg-warn-bg text-warn',
          )}
        >
          {exceptionHeadline(summary, currency)}
          {(summary?.unacknowledged ?? 0) > 0 ? (
            <span className="ml-2 font-semibold">
              {summary?.unacknowledged} to acknowledge before approval
            </span>
          ) : null}
        </p>
        <ul className="space-y-2.5" aria-label="Bank exceptions by employee">
          {exceptions.map((e) => (
            <ExceptionRow key={`${e.employee_id}-${e.code}`} e={e} currency={currency} />
          ))}
        </ul>
      </Panel>
    </div>
  );
}
