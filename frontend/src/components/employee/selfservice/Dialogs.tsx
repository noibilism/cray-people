'use client';

import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { Button, Modal, Textarea } from '@/components/ui';
import { SField, errProps } from './SField';

/**
 * Modal whose content (fields and buttons) sits inside `data-testid="dialog-<name>"`, so QA finds
 * `btn-submit` and `btn-cancel` scoped to the dialog. Closed dialogs render nothing.
 */
export function FormDialog({
  name,
  open,
  title,
  description,
  onClose,
  onSubmit,
  submitLabel = 'Submit',
  loading,
  error,
  submitDisabled,
  secondary,
  children,
}: {
  name: string;
  open: boolean;
  title: string;
  description?: string;
  onClose: () => void;
  onSubmit: () => void;
  submitLabel?: string;
  loading?: boolean;
  error?: string | null;
  submitDisabled?: boolean;
  secondary?: ReactNode;
  children: ReactNode;
}) {
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onSubmit();
  };
  return (
    <Modal open={open} onClose={onClose} title={title} description={description}>
      <form data-testid={`dialog-${name}`} onSubmit={submit} noValidate className="space-y-4">
        {children}
        {error ? (
          <p
            data-testid="form-error"
            role="alert"
            className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad"
          >
            {error}
          </p>
        ) : null}
        <div className="flex flex-wrap justify-end gap-2.5 pt-1">
          {secondary}
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" data-testid="btn-submit" loading={loading} disabled={submitDisabled}>
            {submitLabel}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

/** Destructive and money confirmations. `btn-confirm` is the shared confirm id. */
export function ConfirmDialog({
  open,
  title,
  message,
  confirmLabel,
  danger,
  loading,
  onConfirm,
  onClose,
}: {
  open: boolean;
  title: string;
  message: ReactNode;
  confirmLabel: string;
  danger?: boolean;
  loading?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  return (
    <Modal open={open} onClose={onClose} title={title}>
      <div data-testid="dialog-confirm" className="space-y-5">
        <div className="text-sm text-muted">{message}</div>
        <div className="flex justify-end gap-2.5">
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
            Keep it
          </Button>
          <Button
            variant={danger ? 'danger' : 'primary'}
            data-testid="btn-confirm"
            loading={loading}
            onClick={onConfirm}
          >
            {confirmLabel}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

/** Reject-with-reason dialog used by managers (leave, expenses, reviews). */
export function ReasonDialog({
  open,
  title,
  label = 'Reason',
  confirmLabel,
  loading,
  error,
  onSubmit,
  onClose,
}: {
  open: boolean;
  title: string;
  label?: string;
  confirmLabel: string;
  loading?: boolean;
  error?: string | null;
  onSubmit: (reason: string) => void;
  onClose: () => void;
}) {
  const [reason, setReason] = useState('');
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    if (open) {
      setReason('');
      setErr(null);
    }
  }, [open]);
  return (
    <FormDialog
      name="reject"
      open={open}
      title={title}
      onClose={onClose}
      loading={loading}
      error={error}
      submitLabel={confirmLabel}
      onSubmit={() => {
        if (reason.trim().length < 3) {
          setErr('Give a short reason so the person knows why.');
          return;
        }
        setErr(null);
        onSubmit(reason.trim());
      }}
    >
      <ReasonField label={label} value={reason} onChange={setReason} error={err} />
    </FormDialog>
  );
}

function ReasonField({
  label,
  value,
  onChange,
  error,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  error: string | null;
}) {
  return (
    <SField name="reason" label={label} error={error} required>
      <Textarea
        data-testid="field-reason"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        {...errProps('reason', error)}
      />
    </SField>
  );
}
