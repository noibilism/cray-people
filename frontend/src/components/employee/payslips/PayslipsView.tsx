'use client';

import { useState, type ReactNode } from 'react';
import { Button, Card, Chip, EmptyState, Icon, PageHeader, Panel, Skeleton, useToast } from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { cn } from '@/lib/cn';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatMoney } from '@/lib/format';
import { downloadPayslipPdf, usePaySummary, usePayslip, usePayslips } from '@/features/payslips/hooks';
import type { PayLine, PayslipDetail, PayslipSummary } from '@/features/payslips/schemas';

export function periodLabel(p: string): string {
  const m = /^(\d{4})-(\d{2})/.exec(p);
  if (!m) return p;
  return new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(
    new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, 1)),
  );
}

const MASK = '••••••';

export function PayslipsView() {
  const list = usePayslips();
  const [picked, setPicked] = useState<string | null>(null);
  const [hidden, setHidden] = useState(false);
  // Default to the newest unlocked payslip. Derived during render (not in an effect) so server-rendered HTML
  // already contains the detail and the page does not shift after hydration.
  const selected = picked ?? list.data?.find((p) => !p.locked)?.id ?? null;

  const pick = (id: string) => {
    setPicked(id);
    if (typeof window !== 'undefined') window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  return (
    <div data-testid="page-payslips" className="space-y-5">
      <PageHeader
        title="Payslips"
        description="Your pay, month by month. Every view is logged."
        actions={
          <Button
            variant="outline"
            icon={hidden ? 'eye' : 'lock'}
            aria-pressed={hidden}
            data-testid="btn-hide-amounts"
            onClick={() => setHidden((h) => !h)}
          >
            {hidden ? 'Show amounts' : 'Hide amounts'}
          </Button>
        }
      />
      <div className="grid gap-5 lg:grid-cols-[1fr_380px]">
        <div className="min-w-0 space-y-5">
          <Detail
            id={selected}
            hidden={hidden}
            hasPayslips={(list.data?.length ?? 0) > 0}
            loading={list.isPending}
          />
        </div>
        <div className="min-w-0 space-y-5">
          <Panel title="All payslips">
            <Async query={list}>
              {(rows) =>
                rows.length === 0 ? (
                  <EmptyState
                    icon="slip"
                    title="No payslips yet"
                    description="Your first payslip appears on pay day."
                  />
                ) : (
                  <ul data-testid="list-payslips" className="divide-y divide-soft">
                    {rows.map((p) => (
                      <Row key={p.id} p={p} active={p.id === selected} hidden={hidden} onPick={pick} />
                    ))}
                  </ul>
                )
              }
            </Async>
          </Panel>
          <YtdPanel hidden={hidden} />
        </div>
      </div>
    </div>
  );
}

function Row({
  p,
  active,
  hidden,
  onPick,
}: {
  p: PayslipSummary;
  active: boolean;
  hidden: boolean;
  onPick: (id: string) => void;
}) {
  const locked = p.locked;
  return (
    <li
      data-testid="row-payslips"
      data-locked={locked || undefined}
      onClick={locked ? undefined : () => onPick(p.id)}
      className={cn(
        'flex items-center justify-between gap-3 py-3',
        !locked && 'cursor-pointer hover:bg-page',
        active && 'bg-tint/60',
      )}
    >
      <div className="min-w-0 px-1">
        <p className="text-sm font-bold">{periodLabel(p.period)}</p>
        <p className="text-xs text-muted">
          {locked
            ? p.pay_date
              ? `Opens on pay day, ${formatDate(p.pay_date)}`
              : 'Opens on pay day'
            : p.pay_date
              ? `Paid ${formatDate(p.pay_date)}`
              : 'Paid'}
        </p>
      </div>
      <div className="flex items-center gap-3 px-1">
        {locked ? (
          <span
            data-testid="payslip-locked"
            className="flex items-center gap-1.5 text-xs font-bold text-muted"
          >
            <Icon name="lock" size={14} /> Locked
          </span>
        ) : (
          <>
            <span className="text-sm font-extrabold tabular-nums">
              {hidden ? MASK : formatMoney(p.net, p.currency)}
            </span>
            <button
              type="button"
              aria-label={`View payslip for ${periodLabel(p.period)}`}
              aria-current={active || undefined}
              onClick={(e) => {
                e.stopPropagation();
                onPick(p.id);
              }}
              className="h-9 rounded-ctl px-3 text-[13px] font-bold text-royal hover:bg-tint"
            >
              View
            </button>
          </>
        )}
      </div>
    </li>
  );
}

function Detail({
  id,
  hidden,
  hasPayslips,
  loading,
}: {
  id: string | null;
  hidden: boolean;
  hasPayslips: boolean;
  loading: boolean;
}) {
  const q = usePayslip(id);
  const toast = useToast();
  const [busy, setBusy] = useState(false);

  if (!id) {
    return (
      <Card>
        {loading ? (
          <Skeleton className="h-64 w-full" />
        ) : hasPayslips ? (
          <EmptyState
            icon="lock"
            title="Latest payslip opens on pay day"
            description="Pick an earlier month from the list."
          />
        ) : (
          <EmptyState icon="slip" title="Nothing to show yet" />
        )}
      </Card>
    );
  }
  return (
    <Async query={q} rows={6}>
      {(d) => (
        <Card data-testid="payslip-detail" className="overflow-hidden" padded={false}>
          <Header
            d={d}
            busy={busy}
            onDownload={async () => {
              setBusy(true);
              try {
                await downloadPayslipPdf(d.id, d.period);
              } catch (e) {
                toast.error('Could not download the PDF', errorMessage(e));
              } finally {
                setBusy(false);
              }
            }}
          />
          <div className="space-y-5 px-6 pb-6">
            <div className="rounded-xl bg-navy p-5 text-white">
              <p className="text-[13px] font-semibold text-sky">Net pay</p>
              <p
                className="mt-1 text-[32px] font-extrabold leading-none tracking-tight"
                data-testid="payslip-net"
              >
                {hidden ? MASK : formatMoney(d.net, d.currency)}
              </p>
              {d.bank ? (
                <p className="mt-2 text-[13px] text-sky" data-testid="payslip-bank">
                  To {d.bankName ? `${d.bankName} ` : ''}
                  {d.bank}
                </p>
              ) : null}
            </div>
            <div className="grid gap-5 md:grid-cols-2">
              <Lines
                title="Earnings"
                lines={d.earnings}
                total={['Gross pay', d.gross, 'payslip-gross']}
                currency={d.currency}
                hidden={hidden}
              />
              <Lines
                title="Deductions"
                lines={d.deductions}
                total={['Total deductions', d.totalDeductions, 'payslip-total-deductions']}
                currency={d.currency}
                hidden={hidden}
              />
            </div>
            <dl className="grid grid-cols-2 gap-3 rounded-xl bg-page p-4 text-sm sm:grid-cols-3">
              <Stat
                label="PAYE tax"
                value={hidden ? MASK : formatMoney(d.tax, d.currency)}
                id="payslip-tax"
              />
              <Stat
                label="Pension (employee)"
                value={hidden ? MASK : formatMoney(d.pension, d.currency)}
                id="payslip-pension"
              />
              <Stat label="Currency" value={d.currency} id="payslip-currency" />
            </dl>
            {d.employer.length > 0 ? (
              <p className="text-[13px] text-muted">
                Employer also paid{' '}
                {d.employer.map((l, i) => (
                  <span key={`${l.code}-${i}`}>
                    {i > 0 ? ', ' : ''}
                    {hidden ? MASK : formatMoney(l.amount, d.currency)} {l.label.toLowerCase()}
                  </span>
                ))}
                .
              </p>
            ) : null}
          </div>
        </Card>
      )}
    </Async>
  );
}

function Header({ d, busy, onDownload }: { d: PayslipDetail; busy: boolean; onDownload: () => void }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3 p-6">
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-[19px] font-extrabold tracking-tight">{periodLabel(d.period)}</h2>
          <Chip kind="good">{d.pay_date ? `Paid ${formatDate(d.pay_date)}` : 'Paid'}</Chip>
        </div>
        <p className="mt-1 text-[13px] text-muted">
          {[d.employee_name, d.employee_number, d.entity_name, d.currency].filter(Boolean).join(' · ')}
        </p>
      </div>
      <Button icon="dl" variant="outline" data-testid="btn-download-pdf" loading={busy} onClick={onDownload}>
        Download PDF
      </Button>
    </div>
  );
}

function Stat({ label, value, id }: { label: string; value: ReactNode; id: string }) {
  return (
    <div>
      <dt className="text-xs font-semibold text-muted">{label}</dt>
      <dd className="font-extrabold tabular-nums" data-testid={id}>
        {value}
      </dd>
    </div>
  );
}

function Lines({
  title,
  lines,
  total,
  currency,
  hidden,
}: {
  title: string;
  lines: PayLine[];
  total: [string, number, string];
  currency: string;
  hidden: boolean;
}) {
  return (
    <div>
      <h3 className="mb-2 text-xs font-extrabold tracking-wider text-muted">{title.toUpperCase()}</h3>
      <dl className="divide-y divide-soft text-sm">
        {lines.map((l, i) => (
          <div key={`${l.code}-${i}`} className="flex justify-between gap-3 py-2">
            <dt className="min-w-0 break-words">{l.label}</dt>
            <dd className="font-semibold tabular-nums">{hidden ? MASK : formatMoney(l.amount, currency)}</dd>
          </div>
        ))}
        <div className="flex justify-between gap-3 py-2 font-extrabold">
          <dt>{total[0]}</dt>
          <dd className="tabular-nums" data-testid={total[2]}>
            {hidden ? MASK : formatMoney(total[1], currency)}
          </dd>
        </div>
      </dl>
    </div>
  );
}

function YtdPanel({ hidden }: { hidden: boolean }) {
  const q = usePaySummary();
  return (
    <Panel title="Year to date" description="Across all payslips this year.">
      <div data-testid="pay-summary">
        <Async query={q} rows={3}>
          {(s) => (
            <dl className="space-y-2 text-sm">
              <div className="mb-1 flex justify-between text-xs font-bold text-muted">
                <span>{s.year}</span>
                <span>Currency {s.currency}</span>
              </div>
              {(
                [
                  ['Gross', s.gross],
                  ['Tax paid', s.tax],
                  ['Pension, employee', s.pension],
                  ['Net received', s.net],
                ] as const
              ).map(([label, v]) => (
                <div key={label} className="flex justify-between gap-3">
                  <dt className="text-muted">{label}</dt>
                  <dd className="font-extrabold tabular-nums">
                    {hidden ? MASK : formatMoney(v, s.currency, { code: true })}
                  </dd>
                </div>
              ))}
            </dl>
          )}
        </Async>
      </div>
    </Panel>
  );
}
