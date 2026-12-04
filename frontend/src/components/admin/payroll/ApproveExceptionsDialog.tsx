'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Textarea } from '@/components/ui/Form';
import { Modal } from '@/components/ui/Modal';
import { FormField } from '@/components/admin/workflow/dialogs';
import type { BankException, ExceptionSummary } from '@/features/admin-payroll/schemas';
import { exceptionHeadline, ExceptionRow } from './BankExceptionsPanel';

/**
 * Approval with bank exceptions: the approver reads every exception, ticks the box and may leave a note.
 * Sends `{acknowledge_exceptions: true, note}`; the parent closes or reports the error.
 */
export function ApproveExceptionsDialog({
  open,
  onClose,
  exceptions,
  summary,
  currency,
  fallbackCount,
  loading,
  error,
  onSubmit,
}: {
  open: boolean;
  onClose: () => void;
  exceptions: BankException[];
  summary: ExceptionSummary | null | undefined;
  currency: string;
  /** Count from a 409 when the list was not loaded yet. */
  fallbackCount?: number;
  loading?: boolean;
  error?: string | null;
  onSubmit: (v: { acknowledge_exceptions: true; note?: string }) => void;
}) {
  const [checked, setChecked] = useState(false);
  const [note, setNote] = useState('');
  const [touched, setTouched] = useState(false);
  const close = () => {
    setChecked(false);
    setNote('');
    setTouched(false);
    onClose();
  };
  const submit = () => {
    if (!checked) {
      setTouched(true);
      return;
    }
    const n = note.trim();
    onSubmit({ acknowledge_exceptions: true, ...(n ? { note: n } : {}) });
  };
  return (
    <Modal
      open={open}
      onClose={close}
      title="Approve with bank exceptions"
      description="Review these before you approve. Lines marked not paid stay unpaid until their account is effective."
      dismissible={!loading}
      data-testid="dialog-approve-exceptions"
    >
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <p
          data-testid="ack-headline"
          className="mb-3 rounded-ctl bg-warn-bg px-3 py-2 text-sm font-extrabold text-warn"
        >
          {summary ? exceptionHeadline(summary, currency) : `${fallbackCount ?? 0} bank exceptions`}
        </p>
        <ul
          className="max-h-[40vh] space-y-2.5 overflow-y-auto pr-1"
          aria-label="Bank exceptions to acknowledge"
        >
          {exceptions.map((e) => (
            <ExceptionRow key={`${e.employee_id}-${e.code}`} e={e} currency={currency} />
          ))}
        </ul>
        <div className="mt-4 space-y-3">
          <div data-testid={touched && !checked ? 'error-acknowledge' : undefined}>
            <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-ctl py-2 text-sm font-semibold">
              <input
                type="checkbox"
                data-testid="field-acknowledge"
                className="h-[22px] w-[22px] flex-none rounded border-[#8EA0C0] accent-royal"
                checked={checked}
                onChange={(e) => setChecked(e.target.checked)}
                aria-invalid={touched && !checked}
                aria-required="true"
              />
              I have reviewed these bank exceptions
            </label>
            {touched && !checked ? (
              <p role="alert" className="mt-1 text-[13px] font-semibold text-bad">
                Tick the box to confirm you reviewed them
              </p>
            ) : null}
          </div>
          <FormField
            name="note"
            label="Note (optional)"
            hint="Kept with the acknowledgement. Up to 500 characters."
          >
            <Textarea
              data-testid="field-note"
              rows={2}
              maxLength={500}
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </FormField>
        </div>
        {error ? (
          <p
            data-testid="form-error"
            role="alert"
            className="mt-4 rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad"
          >
            {error}
          </p>
        ) : null}
        <div className="mt-6 flex flex-wrap justify-end gap-2.5">
          <Button
            variant="outline"
            className="min-h-11"
            data-testid="btn-cancel"
            onClick={close}
            disabled={loading}
          >
            Cancel
          </Button>
          <Button type="submit" className="min-h-11" data-testid="btn-submit" loading={loading}>
            Approve run
          </Button>
        </div>
      </form>
    </Modal>
  );
}
