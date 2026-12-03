'use client';

import type { FormEvent, ReactNode } from 'react';
import { Button } from '@/components/ui/Button';
import { Field } from '@/components/ui/Form';
import { Modal } from '@/components/ui/Modal';

/** Modal form. The root carries `dialog-<testid>`, submit `btn-submit`, cancel `btn-cancel`. */
export function FormDialog({
  open,
  onClose,
  testid,
  title,
  description,
  submitLabel = 'Save',
  onSubmit,
  loading,
  error,
  danger,
  children,
}: {
  open: boolean;
  onClose: () => void;
  testid: string;
  title: string;
  description?: string;
  submitLabel?: string;
  onSubmit: () => void;
  loading?: boolean;
  error?: string | null;
  danger?: boolean;
  children: ReactNode;
}) {
  return (
    <Modal open={open} onClose={onClose} title={title} description={description} dismissible={!loading}>
      <form
        data-testid={`dialog-${testid}`}
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          onSubmit();
        }}
      >
        <div className="space-y-4">{children}</div>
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
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose} disabled={loading}>
            Cancel
          </Button>
          <Button
            type="submit"
            variant={danger ? 'danger' : 'primary'}
            data-testid="btn-submit"
            loading={loading}
          >
            {submitLabel}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

/** Confirmation for destructive and money actions. Confirm button is `btn-confirm`. */
export function ConfirmDialog({
  open,
  onClose,
  title,
  message,
  confirmLabel = 'Confirm',
  danger,
  loading,
  error,
  onConfirm,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  message: ReactNode;
  confirmLabel?: string;
  danger?: boolean;
  loading?: boolean;
  error?: string | null;
  onConfirm: () => void;
}) {
  return (
    <Modal open={open} onClose={onClose} title={title} dismissible={!loading}>
      <div data-testid="dialog-confirm">
        <div className="text-sm text-navy">{message}</div>
        {error ? (
          <p role="alert" className="mt-3 rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">
            {error}
          </p>
        ) : null}
        <div className="mt-6 flex flex-wrap justify-end gap-2.5">
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose} disabled={loading}>
            Cancel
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

/** Field with `error-<name>` on a wrapper while invalid. The control inside carries `field-<name>`. */
export function FormField({
  name,
  label,
  error,
  hint,
  required,
  className,
  children,
}: {
  name: string;
  label: ReactNode;
  error?: string | null;
  hint?: ReactNode;
  required?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div data-testid={error ? `error-${name}` : undefined} className={className}>
      <Field label={label} error={error} hint={hint} required={required}>
        {children}
      </Field>
    </div>
  );
}
