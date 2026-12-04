'use client';

import { useEffect, useState } from 'react';
import { FormDialog } from './form';
import { PayLinesEditor } from '@/components/admin/payroll/PayLinesEditor';
import { useComponents, useSetEmployeePay } from '@/features/admin-payroll/hooks';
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
