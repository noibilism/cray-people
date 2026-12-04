'use client';

import { useEffect, useState } from 'react';
import { FormDialog, TextField } from './form';
import { useSetEmployeePay } from '@/features/admin-payroll/hooks';
import type { PayProfile, ResolvedPay } from '@/features/admin-payroll/schemas';
import { fromMinor, splitApiError, toMinor } from '@/features/workflow/util';
import { formatMoney } from '@/lib/format';

/**
 * Enter or change an employee's pay from their page. The amount starts from what they earn now, or from the pay
 * structure for their level and department. Typing the structure's own amount keeps the link to the structure.
 */
export function SetPayDialog({
  employeeId,
  currency,
  profile,
  suggestion,
  open,
  onClose,
}: {
  employeeId: string;
  currency: string;
  profile: PayProfile | null | undefined;
  suggestion: ResolvedPay | null | undefined;
  open: boolean;
  onClose: () => void;
}) {
  const current = profile?.gross_minor ?? null;
  const suggested = suggestion?.found ? (suggestion.gross_minor ?? null) : null;
  const [amount, setAmount] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const save = useSetEmployeePay(employeeId, onClose);

  useEffect(() => {
    if (open) {
      setAmount(fromMinor(current ?? suggested, currency));
      setError(null);
      setFormError(null);
    }
  }, [open, current, suggested, currency]);

  const submit = () => {
    const minor = toMinor(amount, currency);
    if (minor === null || minor <= 0) {
      setError('Enter the gross pay for one month');
      return;
    }
    setError(null);
    setFormError(null);
    const body = suggested !== null && minor === suggested ? { apply_scale: true } : { gross_minor: minor };
    save.mutate(body, {
      onError: (e) => {
        const { fields, form } = splitApiError(e);
        setError(fields.gross_minor ?? fields.apply_scale ?? null);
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
      description="Gross pay for one month. Every change is logged with your name."
      submitLabel="Save pay"
      loading={save.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <TextField
        name="gross_minor"
        label={`Gross pay per month (${currency})`}
        required
        value={amount}
        onChange={setAmount}
        error={error}
        inputMode="decimal"
        autoComplete="off"
      />
      {suggested !== null ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-ctl bg-soft px-3 py-2 text-[13px]" data-testid="pay-suggestion">
          <span>
            Pay structure for this level and department:{' '}
            <strong>{formatMoney(suggested, suggestion?.currency ?? currency)}</strong>
            {suggestion?.scale?.scope === 'department' && suggestion.scale.department_name
              ? ` (${suggestion.scale.department_name})`
              : ''}
          </span>
          <button
            type="button"
            data-testid="btn-use-structure"
            className="min-h-11 font-bold text-royal underline"
            onClick={() => {
              setAmount(fromMinor(suggested, currency));
              setError(null);
            }}
          >
            Use this amount
          </button>
        </div>
      ) : (
        <p className="text-[13px] text-muted" data-testid="pay-no-structure">
          {suggestion?.reason === 'no_level'
            ? 'No level is set on the Job tab, so no pay structure can be used.'
            : 'No pay structure matches this level and department yet. You can add one under Payroll, Pay structures.'}
        </p>
      )}
    </FormDialog>
  );
}
