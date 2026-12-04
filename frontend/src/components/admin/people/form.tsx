'use client';

import { useId, type FormEvent, type ReactNode } from 'react';
import { Button, Icon, Modal, type SearchableSelectProps } from '@/components/ui';
import { CountrySelect, CurrencySelect, DepartmentSelect, EntitySelect, GradeSelect } from '@/components/selects';
import { cn } from '@/lib/cn';
import { useSession } from '@/lib/auth/context';

export const controlCls =
  'h-10 w-full rounded-ctl border bg-white px-3 text-sm font-medium text-navy placeholder:text-faint disabled:bg-soft disabled:text-muted';

export interface ControlProps {
  id: string;
  name: string;
  'data-testid': string;
  'aria-invalid'?: true;
  'aria-describedby'?: string;
  className: string;
}

/** Label + control + error with the data-testids Playwright expects (`field-<name>`, `error-<name>`). */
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
  error?: string | null | undefined;
  hint?: ReactNode;
  required?: boolean;
  className?: string;
  children: (p: ControlProps) => ReactNode;
}) {
  const id = useId();
  const errId = error ? `${id}-err` : undefined;
  const hintId = hint ? `${id}-hint` : undefined;
  const describedBy = [hintId, errId].filter(Boolean).join(' ') || undefined;
  const props: ControlProps = {
    id,
    name,
    'data-testid': `field-${name}`,
    className: cn(controlCls, error ? 'border-bad-dot' : 'border-[#D5E2F5]'),
    ...(error ? { 'aria-invalid': true as const } : {}),
    ...(describedBy ? { 'aria-describedby': describedBy } : {}),
  };
  return (
    <div className={cn('min-w-0', className)}>
      <label htmlFor={id} className="mb-1.5 block text-[13px] font-bold">
        {label}
        {required ? (
          <span className="ml-0.5 text-bad" aria-hidden="true">
            *
          </span>
        ) : null}
      </label>
      {children(props)}
      {hint ? (
        <p id={hintId} className="mt-1 text-xs text-muted">
          {hint}
        </p>
      ) : null}
      {error ? (
        <p id={errId} role="alert" data-testid={`error-${name}`} className="mt-1 text-xs font-semibold text-bad">
          {error}
        </p>
      ) : null}
    </div>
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
  disabled,
  className,
  autoComplete,
  inputMode,
}: {
  name: string;
  label: ReactNode;
  value: string;
  onChange: (v: string) => void;
  error?: string | null | undefined;
  hint?: ReactNode;
  required?: boolean;
  type?: string;
  placeholder?: string;
  disabled?: boolean;
  className?: string;
  autoComplete?: string;
  inputMode?: 'text' | 'numeric' | 'decimal' | 'tel' | 'email';
}) {
  return (
    <FormField name={name} label={label} error={error} hint={hint} required={required} className={className}>
      {(p) => (
        <input
          {...p}
          type={type}
          value={value}
          placeholder={placeholder}
          disabled={disabled}
          autoComplete={autoComplete}
          inputMode={inputMode}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </FormField>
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
  placeholder,
  disabled,
  className,
}: {
  name: string;
  label: ReactNode;
  value: string;
  onChange: (v: string) => void;
  options: { value: string; label: string }[];
  error?: string | null | undefined;
  hint?: ReactNode;
  required?: boolean;
  placeholder?: string;
  disabled?: boolean;
  className?: string;
}) {
  return (
    <FormField name={name} label={label} error={error} hint={hint} required={required} className={className}>
      {(p) => (
        <select {...p} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
          {placeholder !== undefined ? <option value="">{placeholder}</option> : null}
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
      )}
    </FormField>
  );
}

export function TextAreaField({
  name,
  label,
  value,
  onChange,
  error,
  hint,
  required,
  rows = 3,
}: {
  name: string;
  label: ReactNode;
  value: string;
  onChange: (v: string) => void;
  error?: string | null | undefined;
  hint?: ReactNode;
  required?: boolean;
  rows?: number;
}) {
  return (
    <FormField name={name} label={label} error={error} hint={hint} required={required}>
      {(p) => (
        <textarea
          {...p}
          rows={rows}
          value={value}
          className={cn(p.className, 'h-auto py-2.5')}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </FormField>
  );
}

/** Modal wrapping a <form data-testid="dialog-<name>"> so fields and buttons live inside the test root. */
export function FormDialog({
  name,
  open,
  onClose,
  title,
  description,
  submitLabel = 'Save',
  submitVariant = 'primary',
  loading,
  formError,
  onSubmit,
  children,
}: {
  name: string;
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  submitLabel?: string;
  submitVariant?: 'primary' | 'danger';
  loading?: boolean;
  formError?: string | null;
  onSubmit: () => void;
  children: ReactNode;
}) {
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onSubmit();
  };
  return (
    <Modal open={open} onClose={onClose} title={title} {...(description ? { description } : {})}>
      <form data-testid={`dialog-${name}`} onSubmit={submit} noValidate className="flex flex-col gap-4">
        {formError ? (
          <p
            role="alert"
            data-testid="form-error"
            className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad"
          >
            {formError}
          </p>
        ) : null}
        {children}
        <div className="flex flex-wrap justify-end gap-2.5 border-t border-line pt-4">
          <Button type="button" variant="outline" data-testid="btn-cancel" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant={submitVariant} data-testid="btn-submit" loading={Boolean(loading)}>
            {submitLabel}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

/** Destructive / money confirmation. Primary action carries the shared `btn-confirm`. */
export function ConfirmDialog({
  open,
  onClose,
  title,
  description,
  confirmLabel = 'Confirm',
  danger,
  loading,
  onConfirm,
  children,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  confirmLabel?: string;
  danger?: boolean;
  loading?: boolean;
  onConfirm: () => void;
  children?: ReactNode;
}) {
  return (
    <Modal open={open} onClose={onClose} title={title} {...(description ? { description } : {})}>
      <div data-testid="dialog-confirm" className="flex flex-col gap-4">
        {children}
        <div className="flex flex-wrap justify-end gap-2.5 border-t border-line pt-4">
          <Button type="button" variant="outline" data-testid="btn-cancel" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            variant={danger ? 'danger' : 'primary'}
            data-testid="btn-confirm"
            loading={Boolean(loading)}
            onClick={onConfirm}
          >
            {confirmLabel}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

/** Search box whose input carries the test id (`search-<name>`). */
export function SearchBox({
  name,
  value,
  onChange,
  placeholder = 'Search',
}: {
  name: string;
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
}) {
  return (
    <div
      role="search"
      className="flex h-10 min-w-[220px] flex-1 items-center gap-2.5 rounded-ctl border border-[#D5E2F5] bg-white px-3 focus-within:outline focus-within:outline-[3px] focus-within:outline-offset-2 focus-within:outline-royal"
    >
      <Icon name="search" size={16} className="text-faint" />
      <input
        type="search"
        data-testid={`search-${name}`}
        aria-label={placeholder}
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="min-w-0 flex-1 bg-transparent text-sm font-medium outline-none placeholder:text-faint"
      />
    </div>
  );
}

/** Native select used for toolbar filters; carries `filter-<name>`. */
export function FilterSelect({
  name,
  label,
  value,
  onChange,
  options,
  allLabel,
}: {
  name: string;
  label: string;
  value: string;
  onChange: (v: string) => void;
  options: { value: string; label: string }[];
  allLabel: string;
}) {
  return (
    <select
      data-testid={`filter-${name}`}
      aria-label={label}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      // Fixed width: the options arrive after first paint and would otherwise resize the control and re-wrap the filter bar.
      className="h-10 w-44 max-w-full rounded-ctl border border-[#D5E2F5] bg-white px-3 text-sm font-semibold text-navy"
    >
      <option value="">{allLabel}</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

export interface TabDef {
  id: string;
  label: string;
}

/** Client tabs with role=tab and arrow-key support; ids map to `tab-<id>` / `panel-<id>`. */
export function TabList({
  tabs,
  active,
  onChange,
  label,
}: {
  tabs: TabDef[];
  active: string;
  onChange: (id: string) => void;
  label: string;
}) {
  const idx = tabs.findIndex((t) => t.id === active);
  const move = (to: number) => {
    const t = tabs[(to + tabs.length) % tabs.length];
    if (t) {
      onChange(t.id);
      requestAnimationFrame(() => document.getElementById(`tabbtn-${t.id}`)?.focus());
    }
  };
  return (
    <div
      role="tablist"
      aria-label={label}
      className="flex flex-wrap gap-1.5 border-b border-line"
      onKeyDown={(e) => {
        if (e.key === 'ArrowRight') move(idx + 1);
        else if (e.key === 'ArrowLeft') move(idx - 1);
        else return;
        e.preventDefault();
      }}
    >
      {tabs.map((t) => {
        const on = t.id === active;
        return (
          <button
            key={t.id}
            id={`tabbtn-${t.id}`}
            type="button"
            role="tab"
            aria-selected={on}
            aria-controls={`tabpanel-${t.id}`}
            tabIndex={on ? 0 : -1}
            data-testid={`tab-${t.id}`}
            onClick={() => onChange(t.id)}
            className={cn(
              '-mb-px flex h-11 items-center border-b-2 px-3.5 text-sm',
              on
                ? 'border-royal font-extrabold text-navy'
                : 'border-transparent font-semibold text-muted hover:text-navy',
            )}
          >
            {t.label}
          </button>
        );
      })}
    </div>
  );
}

export function TabPanel({ id, children }: { id: string; children: ReactNode }) {
  return (
    <div role="tabpanel" id={`tabpanel-${id}`} aria-labelledby={`tabbtn-${id}`} data-testid={`panel-${id}`} className="pt-5">
      {children}
    </div>
  );
}

/** Settings write access: the contract names it `settings`, the mock/nav also accept `settings:manage`. */
export function CanSettings({ children }: { children: ReactNode }) {
  const { canAny } = useSession();
  return canAny(['settings', 'settings:manage']) ? <>{children}</> : null;
}


export type PickKind = 'country' | 'currency' | 'entity' | 'department' | 'grade';

interface PickShared {
  value: string;
  onChange: (v: string) => void;
  kind: PickKind;
  /** What is stored for entity, department and grade pickers (default: the id). */
  valueKey?: 'id' | 'name' | 'code';
  placeholder?: string;
  /** Label of the empty choice ("All entities", "Keep current grade"). */
  emptyLabel?: string;
  clearable?: boolean;
  disabled?: boolean;
  required?: boolean;
  /** Department pickers only: ids to leave out (a parent picker excludes the node and its descendants). */
  excludeIds?: ReadonlySet<string> | readonly string[];
}

function Picker({ kind, valueKey, excludeIds, ...rest }: PickShared & Omit<SearchableSelectProps, 'options' | 'value' | 'onChange'>) {
  switch (kind) {
    case 'country':
      return <CountrySelect {...rest} />;
    case 'currency':
      return <CurrencySelect {...rest} />;
    case 'entity':
      return <EntitySelect {...rest} valueKey={valueKey ?? 'id'} />;
    case 'department':
      return <DepartmentSelect {...rest} valueKey={valueKey ?? 'id'} excludeIds={excludeIds} />;
    case 'grade':
      return <GradeSelect {...rest} valueKey={valueKey ?? 'id'} />;
  }
}

/** Labelled searchable picker for a country, currency, entity, department or grade. Test id `field-<name>`. */
export function PickField({
  name,
  label,
  error,
  hint,
  className,
  required,
  ...rest
}: PickShared & {
  name: string;
  label: ReactNode;
  error?: string | null | undefined;
  hint?: ReactNode;
  className?: string;
}) {
  return (
    <FormField name={name} label={label} error={error} hint={hint} required={required} className={className}>
      {(p) => (
        <Picker
          {...rest}
          required={required}
          id={p.id}
          name={p.name}
          data-testid={p['data-testid']}
          aria-invalid={p['aria-invalid']}
          aria-describedby={p['aria-describedby']}
        />
      )}
    </FormField>
  );
}

/** Toolbar filter version of the picker. Test id `filter-<name>`; the empty choice is `allLabel`. */
export function FilterPicker({
  name,
  label,
  allLabel,
  className,
  ...rest
}: PickShared & { name: string; label: string; allLabel: string; className?: string }) {
  return (
    <Picker
      {...rest}
      emptyLabel={allLabel}
      aria-label={label}
      data-testid={`filter-${name}`}
      className={cn('w-full sm:w-52', className)}
    />
  );
}
