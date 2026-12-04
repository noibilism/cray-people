'use client';

import { useEffect, useState } from 'react';
import { FormDialog, SelectField, TextField } from './form';
import { PayLinesEditor } from '@/components/admin/payroll/PayLinesEditor';
import { useComponents, useSetEmployeePay, useSetPension } from '@/features/admin-payroll/hooks';
import { bodyFromPayLines, defaultDrafts, draftsFromLines, linesFromDrafts, sameLines, type Draft } from '@/features/admin-payroll/lines';
import type { PayProfile, ResolvedPay } from '@/features/admin-payroll/schemas';
import { fromMinor, splitApiError } from '@/features/workflow/util';
import { formatMoney } from '@/lib/format';

/**
 * Enter or change an employee's pay from their page, as components: basic pay, allowances and deductions. It starts
 * from what they earn now, or from the pay structure for their level and department. Keeping the structure's own
 * amounts keeps the link to the structure.
 */
export function SetPayDialog({
  employeeId,
  entityId,
  currency,
  profile,
  suggestion,
  open,
  onClose,
}: {
  employeeId: string;
  entityId?: string | null | undefined;
  currency: string;
  profile: PayProfile | null | undefined;
  suggestion: ResolvedPay | null | undefined;
  open: boolean;
  onClose: () => void;
}) {
  const all = useComponents().data ?? [];
  const comps = all.filter((c) => !c.entity_id || !entityId || c.entity_id === entityId);
  const current = profile?.gross_minor ?? null;
  const suggested = suggestion?.found ? (suggestion.gross_minor ?? null) : null;
  const suggestedLines = suggestion?.found ? (suggestion.scale?.lines ?? []) : [];
  const [drafts, setDrafts] = useState<Draft[]>([]);
  const [lineErrors, setLineErrors] = useState<Record<string, string>>({});
  const [linesError, setLinesError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const save = useSetEmployeePay(employeeId, onClose);

  useEffect(() => {
    if (!open || comps.length === 0) return;
    const fromProfile = draftsFromLines(profile?.lines, comps, currency);
    const fromStructure = draftsFromLines(suggestedLines, comps, currency);
    const basic = comps.find((c) => c.is_basic);
    let start = fromProfile;
    if (start.length === 0 && current !== null && basic) {
      // older pay is one amount: it becomes basic pay, to be split by hand
      start = [{ component: basic.id, value: fromMinor(current, currency) }];
    }
    if (start.length === 0) start = fromStructure;
    if (start.length === 0) start = defaultDrafts(comps, currency);
    setDrafts(start);
    setLineErrors({});
    setLinesError(null);
    setFormError(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, comps.length, current, suggested, currency]);

  const submit = () => {
    const parsed = linesFromDrafts(drafts, comps, currency);
    setLineErrors(parsed.errors);
    setLinesError(parsed.error);
    setFormError(null);
    if (Object.keys(parsed.errors).length > 0 || parsed.error) return;
    const sameAsStructure = suggestedLines.length > 0 && sameLines(parsed.lines, bodyFromPayLines(suggestedLines));
    save.mutate(sameAsStructure ? { apply_scale: true } : { lines: parsed.lines }, {
      onError: (e) => {
        const { fields, form } = splitApiError(e);
        setLinesError(fields.lines ?? fields.apply_scale ?? null);
        setFormError(form);
      },
    });
  };

  return (
    <FormDialog
      name="set-pay"
      open={open}
      onClose={onClose}
      title={current === null ? 'Set pay' : 'Edit pay'}
      description="Pay for one month, part by part. Every change is logged with your name."
      submitLabel="Save pay"
      loading={save.isPending}
      formError={formError}
      onSubmit={submit}
    >
      {comps.length === 0 ? (
        <p className="text-[13px] text-muted" data-testid="no-components">
          No pay components are set up yet. Add them under Payroll, Pay components, then set this employee&apos;s pay.
        </p>
      ) : (
        <PayLinesEditor components={comps} drafts={drafts} onChange={setDrafts} currency={currency} errors={lineErrors} error={linesError} />
      )}
      {suggested !== null && suggestedLines.length > 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-ctl bg-soft px-3 py-2 text-[13px]" data-testid="pay-suggestion">
          <span>
            Pay structure for this level and department: <strong>{formatMoney(suggested, suggestion?.currency ?? currency)}</strong>
            {suggestion?.scale?.scope === 'department' && suggestion.scale.department_name ? ` (${suggestion.scale.department_name})` : ''}
          </span>
          <button
            type="button"
            data-testid="btn-use-structure"
            className="min-h-11 font-bold text-royal underline"
            onClick={() => {
              setDrafts(draftsFromLines(suggestedLines, comps, currency));
              setLineErrors({});
              setLinesError(null);
            }}
          >
            Use the structure
          </button>
        </div>
      ) : suggested === null ? (
        <p className="text-[13px] text-muted" data-testid="pay-no-structure">
          {suggestion?.reason === 'no_level'
            ? 'No level is set on the Job tab, so no pay structure can be used.'
            : 'No pay structure matches this level and department yet. You can add one under Payroll, Pay structures.'}
        </p>
      ) : null}
    </FormDialog>
  );
}

type PensionMode = 'default' | 'rates' | 'opt_out';

const pct = (bp: number | null | undefined) => (bp === null || bp === undefined ? '' : String(bp / 100));

/** One line for the Pay tab: what pension applies to this employee. */
export function pensionSummary(profile: PayProfile | null | undefined): string {
  const x = profile?.pension;
  if (x?.opt_out) return 'Opted out of pension contributions';
  if (x && (x.employee_bp != null || x.employer_bp != null)) {
    const parts = [
      x.employee_bp != null ? `employee ${pct(x.employee_bp)}%` : null,
      x.employer_bp != null ? `employer ${pct(x.employer_bp)}%` : null,
    ].filter(Boolean);
    return `Own rates: ${parts.join(', ')} (the other side uses the country rate)`;
  }
  return 'Country default rates';
}

/**
 * Set or clear an employee specific pension rate, or opt them out. The country rules set a minimum rate and the
 * server refuses anything lower. Saving replaces the whole override; "Country default" clears it.
 */
export function PensionDialog({
  employeeId,
  profile,
  open,
  onClose,
}: {
  employeeId: string;
  profile: PayProfile | null | undefined;
  open: boolean;
  onClose: () => void;
}) {
  const cur = profile?.pension;
  const initial: PensionMode = cur?.opt_out ? 'opt_out' : cur && (cur.employee_bp != null || cur.employer_bp != null) ? 'rates' : 'default';
  const [mode, setMode] = useState<PensionMode>(initial);
  const [ee, setEe] = useState(pct(cur?.employee_bp));
  const [er, setEr] = useState(pct(cur?.employer_bp));
  const [reason, setReason] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const save = useSetPension(employeeId, onClose);

  useEffect(() => {
    if (!open) return;
    setMode(initial);
    setEe(pct(cur?.employee_bp));
    setEr(pct(cur?.employer_bp));
    setReason('');
    setErrors({});
    setFormError(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, cur?.employee_bp, cur?.employer_bp, cur?.opt_out]);

  const toBp = (v: string): number | null | 'bad' => {
    const t = v.trim();
    if (t === '') return null;
    const n = Number(t);
    if (!Number.isFinite(n) || n < 0 || n > 100) return 'bad';
    return Math.round(n * 100);
  };

  const submit = () => {
    setFormError(null);
    if (mode === 'default') {
      setErrors({});
      save.mutate({}, { onError: (e) => setFormError(splitApiError(e).form ?? 'Could not save') });
      return;
    }
    if (mode === 'opt_out') {
      const why = reason.trim();
      if (why.length < 5) {
        setErrors({ reason: 'Give a reason of at least 5 characters' });
        return;
      }
      setErrors({});
      save.mutate(
        { opt_out: true, reason: why },
        {
          onError: (e) => {
            const { fields, form } = splitApiError(e);
            setErrors(fields.reason ? { reason: fields.reason } : {});
            setFormError(form ?? fields.opt_out ?? 'Could not save');
          },
        },
      );
      return;
    }
    const a = toBp(ee);
    const b = toBp(er);
    const errs: Record<string, string> = {};
    if (a === 'bad') errs.employee_bp = 'Enter a percentage from 0 to 100';
    if (b === 'bad') errs.employer_bp = 'Enter a percentage from 0 to 100';
    if (a === null && b === null) errs.employee_bp = 'Enter at least one rate, or choose Country default';
    setErrors(errs);
    if (Object.keys(errs).length > 0 || a === 'bad' || b === 'bad') return;
    save.mutate(
      { ...(a !== null ? { employee_bp: a } : {}), ...(b !== null ? { employer_bp: b } : {}) },
      {
        onError: (e) => {
          const { fields, form } = splitApiError(e);
          setErrors(fields);
          setFormError(form);
        },
      },
    );
  };

  return (
    <FormDialog
      name="pension"
      open={open}
      onClose={onClose}
      title="Pension for this employee"
      description="Change the pension rates for this person only, or opt them out. Every change is logged with your name."
      submitLabel="Save pension"
      loading={save.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <SelectField
        name="pension-mode"
        label="Pension"
        value={mode}
        onChange={(v) => setMode(v as PensionMode)}
        options={[
          { value: 'default', label: 'Country default' },
          { value: 'rates', label: 'Own rates' },
          { value: 'opt_out', label: 'Opt out of pension' },
        ]}
        hint="Country default clears any override."
      />
      {mode === 'rates' ? (
        <>
          <TextField
            name="employee_bp"
            label="Employee rate (%)"
            value={ee}
            onChange={setEe}
            error={errors.employee_bp}
            inputMode="decimal"
            hint="Leave empty to keep the country rate. It cannot be below the statutory minimum."
          />
          <TextField
            name="employer_bp"
            label="Employer rate (%)"
            value={er}
            onChange={setEr}
            error={errors.employer_bp}
            inputMode="decimal"
            hint="Leave empty to keep the country rate. It cannot be below the statutory minimum."
          />
        </>
      ) : null}
      {mode === 'opt_out' ? (
        <>
          <p className="text-[13px] text-muted" data-testid="pension-optout-note">
            No pension is deducted or paid by the employer for this person. Where the country makes pension mandatory the server refuses this.
          </p>
          <TextField
            name="reason"
            label="Reason for the opt out"
            value={reason}
            onChange={setReason}
            error={errors.reason}
            hint="Required, at least 5 characters. It is kept in the audit log only."
          />
        </>
      ) : null}
    </FormDialog>
  );
}
