'use client';

import {
  createContext,
  forwardRef,
  useContext,
  useId,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react';
import { cn } from '@/lib/cn';

interface FieldCtx {
  id: string;
  describedBy: string | undefined;
  invalid: boolean;
  name: string | undefined;
}
const FieldContext = createContext<FieldCtx | null>(null);

const control =
  'w-full rounded-ctl border bg-white px-3 text-sm font-medium text-navy placeholder:text-faint disabled:bg-soft disabled:text-muted';

/** Label + control + hint + error, wired with ids and aria. */
export function Field({
  label,
  hint,
  error,
  required,
  children,
  className,
  name,
}: {
  label: ReactNode;
  hint?: ReactNode;
  error?: string | null;
  required?: boolean;
  children: ReactNode;
  className?: string;
  /** API field name: puts `field-<name>` on the control and `error-<name>` on the error text (qa/TESTIDS.md) */
  name?: string;
}) {
  const id = useId();
  const hintId = hint ? `${id}-hint` : undefined;
  const errId = error ? `${id}-err` : undefined;
  const describedBy = [hintId, errId].filter(Boolean).join(' ') || undefined;
  return (
    <FieldContext.Provider value={{ id, describedBy, invalid: Boolean(error), name }}>
      <div className={cn('min-w-0', className)}>
        <label htmlFor={id} className="mb-1.5 block text-[13px] font-bold">
          {label}
          {required ? (
            <span className="ml-0.5 text-bad" aria-hidden="true">
              *
            </span>
          ) : null}
        </label>
        {children}
        {hint ? (
          <p id={hintId} className="mt-1 text-xs text-muted">
            {hint}
          </p>
        ) : null}
        {error ? (
          <p id={errId} role="alert" data-testid={name ? `error-${name}` : undefined} className="mt-1 text-xs font-semibold text-bad">
            {error}
          </p>
        ) : null}
      </div>
    </FieldContext.Provider>
  );
}

export function useFieldProps() {
  const ctx = useContext(FieldContext);
  return ctx
    ? {
        id: ctx.id,
        'aria-describedby': ctx.describedBy,
        'aria-invalid': ctx.invalid || undefined,
        ...(ctx.name ? { 'data-testid': `field-${ctx.name}` } : {}),
      }
    : {};
}
const borderFor = (p: { 'aria-invalid'?: boolean | undefined }) =>
  p['aria-invalid'] ? 'border-bad-dot' : 'border-[#D5E2F5]';

export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(function Input(
  { className, ...rest },
  ref,
) {
  const f = useFieldProps();
  return <input ref={ref} className={cn(control, 'h-10', borderFor(f), className)} {...f} {...rest} />;
});

export const Select = forwardRef<HTMLSelectElement, SelectHTMLAttributes<HTMLSelectElement>>(function Select(
  { className, children, ...rest },
  ref,
) {
  const f = useFieldProps();
  return (
    <select
      ref={ref}
      className={cn(
        control,
        'bg-[url("data:image/svg+xml,%3Csvg xmlns=%27http://www.w3.org/2000/svg%27 width=%2716%27 height=%2716%27 viewBox=%270 0 24 24%27 fill=%27none%27 stroke=%27%234F6A94%27 stroke-width=%272.5%27 stroke-linecap=%27round%27%3E%3Cpath d=%27M6 9l6 6 6-6%27/%3E%3C/svg%3E")] h-10 appearance-none bg-[length:16px] bg-[right_12px_center] bg-no-repeat pr-9',
        borderFor(f),
        className,
      )}
      {...f}
      {...rest}
    >
      {children}
    </select>
  );
});

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaHTMLAttributes<HTMLTextAreaElement>>(
  function Textarea({ className, rows = 4, ...rest }, ref) {
    const f = useFieldProps();
    return (
      <textarea
        ref={ref}
        rows={rows}
        className={cn(control, 'py-2.5', borderFor(f), className)}
        {...f}
        {...rest}
      />
    );
  },
);

export const Checkbox = forwardRef<
  HTMLInputElement,
  Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> & { label: ReactNode; description?: ReactNode }
>(function Checkbox({ label, description, className, id: idProp, ...rest }, ref) {
  const auto = useId();
  const id = idProp ?? auto;
  return (
    <div className={cn('flex items-start gap-3', className)}>
      <input
        ref={ref}
        id={id}
        type="checkbox"
        className="mt-0.5 h-[18px] w-[18px] flex-none rounded border-[#8EA0C0] accent-royal"
        {...rest}
      />
      <label htmlFor={id} className="text-sm font-semibold">
        {label}
        {description ? <span className="block text-xs font-normal text-muted">{description}</span> : null}
      </label>
    </div>
  );
});

export function Switch({
  checked,
  onChange,
  label,
  disabled,
  id: idProp,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
  disabled?: boolean;
  id?: string;
}) {
  const auto = useId();
  const id = idProp ?? auto;
  return (
    <span className="inline-flex items-center gap-3">
      <button
        id={id}
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={cn(
          'relative h-6 w-11 flex-none rounded-full transition-colors disabled:opacity-50',
          checked ? 'bg-royal' : 'bg-[#B9C6DC]',
        )}
      >
        <span
          className={cn(
            'absolute left-0.5 top-0.5 h-5 w-5 rounded-full bg-white shadow transition-transform',
            checked && 'translate-x-5',
          )}
        />
      </button>
    </span>
  );
}
