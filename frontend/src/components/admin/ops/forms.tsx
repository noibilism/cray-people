'use client';

import { useId, type ChangeEvent, type ReactNode } from 'react';
import { CountrySelect, CurrencySelect, DepartmentSelect, EntitySelect, GradeSelect } from '@/components/selects';
import { Button, Checkbox, Field, Input, Modal, Select, Textarea } from '@/components/ui';
import { ApiError, errorMessage } from '@/lib/errors';
import type { z } from 'zod';

export type Errors = Record<string, string>;

/** Flatten a zod error into `{field: message}` (first message per field). */
export function zodErrors(err: z.ZodError): Errors {
  const out: Errors = {};
  for (const i of err.issues) {
    const k = String(i.path[0] ?? 'form');
    if (!(k in out)) out[k] = i.message;
  }
  return out;
}

/** Split an API failure into per-field messages and a form-level message. */
export function apiErrors(e: unknown): { fields: Errors; form: string } {
  if (e instanceof ApiError && e.isValidation) {
    const fields = e.fieldErrors;
    return { fields, form: Object.keys(fields).length ? '' : e.display };
  }
  return { fields: {}, form: errorMessage(e) };
}

interface FldProps {
  label: string;
  name: string;
  error?: string | undefined;
  hint?: ReactNode;
  required?: boolean;
  className?: string;
  children: (p: { 'aria-describedby'?: string; 'aria-invalid'?: true; 'data-testid': string }) => ReactNode;
}

/** Label + control + inline error with `data-testid=error-<name>`; control gets `field-<name>`. */
export function Fld({ label, name, error, hint, required, className, children }: FldProps) {
  const errId = useId();
  return (
    <Field label={label} hint={hint} required={required} className={className}>
      {children({
        'data-testid': `field-${name}`,
        ...(error ? { 'aria-describedby': errId, 'aria-invalid': true as const } : {}),
      })}
      {error ? (
        <p
          id={errId}
          role="alert"
          data-testid={`error-${name}`}
          className="mt-1 text-xs font-semibold text-bad"
        >
          {error}
        </p>
      ) : null}
    </Field>
  );
}

export function TextField({
  name,
  label,
  value,
  onChange,
  error,
  hint,
  required,
  type = 'text',
  placeholder,
  className,
  list,
  autoComplete,
  min,
  max,
  disabled,
}: {
  name: string;
  label: string;
  value: string;
  onChange: (v: string) => void;
  error?: string | undefined;
  hint?: ReactNode;
  required?: boolean;
  type?: string;
  placeholder?: string;
  className?: string;
  list?: string;
  autoComplete?: string;
  min?: string | number;
  max?: string | number;
  disabled?: boolean;
}) {
  return (
    <Fld name={name} label={label} error={error} hint={hint} required={required} className={className}>
      {(p) => (
        <Input
          {...p}
          type={type}
          value={value}
          placeholder={placeholder}
          list={list}
          autoComplete={autoComplete}
          min={min}
          max={max}
          disabled={disabled}
          onChange={(e: ChangeEvent<HTMLInputElement>) => onChange(e.target.value)}
        />
      )}
    </Fld>
  );
}

export function SelectField({
  name,
  label,
  value,
  onChange,
  options,
  error,
  hint,
  required,
  className,
  disabled,
}: {
  name: string;
  label: string;
  value: string;
  onChange: (v: string) => void;
  options: { value: string; label: string }[];
  error?: string | undefined;
  hint?: ReactNode;
  required?: boolean;
  className?: string;
  disabled?: boolean;
}) {
  return (
    <Fld name={name} label={label} error={error} hint={hint} required={required} className={className}>
      {(p) => (
        <Select {...p} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </Select>
      )}
    </Fld>
  );
}

export function TextareaField({
  name,
  label,
  value,
  onChange,
  error,
  hint,
  required,
  rows,
  className,
}: {
  name: string;
  label: string;
  value: string;
  onChange: (v: string) => void;
  error?: string | undefined;
  hint?: ReactNode;
  required?: boolean;
  rows?: number;
  className?: string;
}) {
  return (
    <Fld name={name} label={label} error={error} hint={hint} required={required} className={className}>
      {(p) => <Textarea {...p} rows={rows} value={value} onChange={(e) => onChange(e.target.value)} />}
    </Fld>
  );
}

export function CheckField({
  name,
  label,
  checked,
  onChange,
  description,
}: {
  name: string;
  label: ReactNode;
  checked: boolean;
  onChange: (v: boolean) => void;
  description?: ReactNode;
}) {
  return (
    <Checkbox
      data-testid={`field-${name}`}
      label={label}
      description={description}
      checked={checked}
      onChange={(e) => onChange(e.target.checked)}
    />
  );
}

/** Modal form. The `<form>` carries `dialog-<name>`; submit/cancel are `btn-submit`/`btn-cancel`. */
export function FormModal({
  name,
  title,
  description,
  open,
  onClose,
  onSubmit,
  submitLabel = 'Save',
  loading,
  formError,
  children,
  danger,
}: {
  name: string;
  title: string;
  description?: string;
  open: boolean;
  onClose: () => void;
  onSubmit: () => void;
  submitLabel?: string;
  loading?: boolean;
  formError?: string | undefined;
  children: ReactNode;
  danger?: boolean;
}) {
  return (
    <Modal open={open} onClose={onClose} title={title} description={description}>
      <form
        data-testid={`dialog-${name}`}
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          onSubmit();
        }}
        className="space-y-4"
      >
        {children}
        {formError ? (
          <p
            role="alert"
            data-testid="form-error"
            className="rounded-ctl bg-bad-bg px-3 py-2 text-sm font-semibold text-bad"
          >
            {formError}
          </p>
        ) : null}
        <div className="flex flex-wrap justify-end gap-2.5 border-t border-line pt-4">
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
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

/** Destructive / money confirmation. Primary action is the shared `btn-confirm`. */
export function ConfirmDialog({
  open,
  title,
  body,
  confirmLabel,
  onConfirm,
  onClose,
  loading,
  danger = true,
  error,
}: {
  open: boolean;
  title: string;
  body: ReactNode;
  confirmLabel: string;
  onConfirm: () => void;
  onClose: () => void;
  loading?: boolean;
  danger?: boolean;
  error?: string | undefined;
}) {
  return (
    <Modal open={open} onClose={onClose} title={title}>
      <div data-testid="dialog-confirm" className="space-y-4">
        <div className="text-sm text-muted">{body}</div>
        {error ? (
          <p role="alert" className="rounded-ctl bg-bad-bg px-3 py-2 text-sm font-semibold text-bad">
            {error}
          </p>
        ) : null}
        <div className="flex justify-end gap-2.5">
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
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

/** Labelled searchable picker (entity, department, grade, country or currency) for the ops forms. Test id `field-<name>`. */
export function PickField({
  name,
  label,
  kind,
  value,
  onChange,
  valueKey,
  error,
  hint,
  required,
  className,
  emptyLabel,
  placeholder,
}: {
  name: string;
  label: string;
  kind: 'entity' | 'department' | 'grade' | 'country' | 'currency';
  value: string;
  onChange: (v: string) => void;
  /** What is stored: the id (default), or the name or code for fields that hold free text (a code is unique). */
  valueKey?: 'id' | 'name' | 'code';
  error?: string | undefined;
  hint?: ReactNode;
  required?: boolean;
  className?: string;
  emptyLabel?: string;
  placeholder?: string;
}) {
  return (
    <Fld name={name} label={label} error={error} hint={hint} required={required} className={className}>
      {(p) => {
        const shared = { ...p, name, value, onChange, required, emptyLabel, placeholder };
        const k = valueKey ?? 'id';
        return kind === 'entity' ? (
          <EntitySelect {...shared} valueKey={k} />
        ) : kind === 'department' ? (
          <DepartmentSelect {...shared} valueKey={k} />
        ) : kind === 'grade' ? (
          <GradeSelect {...shared} valueKey={k} />
        ) : kind === 'country' ? (
          <CountrySelect {...shared} />
        ) : (
          <CurrencySelect {...shared} />
        );
      }}
    </Fld>
  );
}
