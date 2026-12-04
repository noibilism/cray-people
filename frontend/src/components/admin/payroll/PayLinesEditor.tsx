'use client';

import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { SelectField } from '@/components/admin/people/form';
import { controlCls } from '@/components/admin/people/form';
import { calcLabel, computeDrafts, defaultValue, isPercent, type Draft } from '@/features/admin-payroll/lines';
import type { PayComponent } from '@/features/admin-payroll/schemas';
import { formatMoney } from '@/lib/format';

/**
 * Pay as components: basic pay, allowances and deductions, each with an amount or percentage. Used for pay
 * structures (what a level earns), an employee's own pay and the Add employee form. Tax and pension are not
 * here: the country rules calculate them at every run.
 */
export function PayLinesEditor({
  components,
  drafts,
  onChange,
  currency,
  errors = {},
  error,
}: {
  components: PayComponent[];
  drafts: Draft[];
  onChange: (d: Draft[]) => void;
  currency: string;
  errors?: Record<string, string>;
  error?: string | null;
}) {
  const byId = new Map(components.map((c) => [c.id, c]));
  const used = new Set(drafts.map((d) => d.component));
  const available = components.filter((c) => !used.has(c.id));
  const calc = computeDrafts(drafts, components, currency);
  const minorOf = new Map(calc.rows.map((r) => [r.id, r.minor]));
  const section = (kind: 'earning' | 'deduction') =>
    drafts
      .map((d) => ({ d, c: byId.get(d.component) }))
      .filter((x): x is { d: Draft; c: PayComponent } => Boolean(x.c) && x.c!.kind === kind)
      .sort((a, b) => Number(b.c.is_basic) - Number(a.c.is_basic) || (a.c.sort_order ?? 0) - (b.c.sort_order ?? 0));
  const setValue = (id: string, value: string) => onChange(drafts.map((d) => (d.component === id ? { ...d, value } : d)));
  const renderRows = (kind: 'earning' | 'deduction') =>
    section(kind).map(({ d, c }) => (
      <div key={c.id} className="grid grid-cols-[1fr_auto] items-start gap-2 sm:grid-cols-[1.2fr_1fr_auto_auto]" data-testid="pay-line">
        <div className="min-w-0">
          <p className="text-sm font-bold">{c.name}</p>
          <p className="text-xs text-muted">
            {calcLabel(c)}
            {c.kind === 'earning' && !c.taxable ? ' · not taxed' : ''}
          </p>
        </div>
        <div>
          <input
            aria-label={`${c.name} ${isPercent(c) ? 'percentage' : `amount (${currency})`}`}
            data-testid={`line-${c.code}`}
            className={`${controlCls} ${errors[c.id] ? 'border-bad-dot' : 'border-[#D5E2F5]'}`}
            value={d.value}
            inputMode="decimal"
            autoComplete="off"
            placeholder={isPercent(c) ? '%' : '0'}
            onChange={(e) => setValue(c.id, e.target.value)}
          />
          {errors[c.id] ? <p className="mt-1 text-xs font-semibold text-bad">{errors[c.id]}</p> : null}
        </div>
        <p className="hidden min-h-10 items-center font-mono text-sm sm:flex" data-testid={`line-total-${c.code}`}>
          {isPercent(c) ? formatMoney(minorOf.get(c.id) ?? 0, currency) : ''}
        </p>
        {c.is_basic ? (
          <Chip kind="neutral">Required</Chip>
        ) : (
          <Button type="button" variant="outline" size="sm" data-testid={`btn-remove-line-${c.code}`} onClick={() => onChange(drafts.filter((x) => x.component !== c.id))}>
            Remove
          </Button>
        )}
      </div>
    ));
  return (
    <div className="flex flex-col gap-4" data-testid="pay-lines-editor">
      <div className="flex flex-col gap-3">
        <p className="text-[13px] font-bold uppercase tracking-wide text-muted">Earnings</p>
        {renderRows('earning')}
      </div>
      {section('deduction').length > 0 ? (
        <div className="flex flex-col gap-3">
          <p className="text-[13px] font-bold uppercase tracking-wide text-muted">Deductions</p>
          {renderRows('deduction')}
        </div>
      ) : null}
      {available.length > 0 ? (
        <SelectField
          name="add_component"
          label="Add a component"
          value=""
          placeholder="Choose earning or deduction to add"
          options={available.map((c) => ({ value: c.id, label: `${c.name} (${c.kind === 'earning' ? 'earning' : 'deduction'})` }))}
          onChange={(id) => {
            const c = byId.get(id);
            if (c) onChange([...drafts, { component: c.id, value: defaultValue(c, currency) }]);
          }}
        />
      ) : null}
      <div className="rounded-ctl bg-soft px-3 py-2 text-[13px]" data-testid="lines-summary">
        <p className="flex justify-between">
          <span className="font-bold">Gross pay per month</span>
          <span className="font-mono font-bold" data-testid="lines-gross">
            {formatMoney(calc.gross, currency)}
          </span>
        </p>
        {calc.deductions > 0 ? (
          <p className="mt-1 flex justify-between text-muted">
            <span>Deductions set here</span>
            <span className="font-mono" data-testid="lines-deductions">
              {formatMoney(calc.deductions, currency)}
            </span>
          </p>
        ) : null}
        <p className="mt-1 text-muted">Tax and pension are worked out by the country rules at each payroll run.</p>
      </div>
      {error ? (
        <p role="alert" data-testid="error-lines" className="text-[13px] font-semibold text-bad">
          {error}
        </p>
      ) : null}
    </div>
  );
}
