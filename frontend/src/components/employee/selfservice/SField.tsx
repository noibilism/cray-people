'use client';

import type { ReactNode } from 'react';
import { Field } from '@/components/ui';

/** `Field` with a `error-<name>` test id on the message. Spread `errProps` onto the control. */
export function SField({
  name,
  label,
  hint,
  error,
  required,
  className,
  children,
}: {
  name: string;
  label: ReactNode;
  hint?: ReactNode;
  error?: string | null;
  required?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <Field label={label} hint={hint} required={required} className={className}>
      {children}
      {error ? (
        <p
          id={`err-${name}`}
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

export const errProps = (name: string, error?: string | null) =>
  error ? ({ 'aria-invalid': true, 'aria-describedby': `err-${name}` } as const) : ({} as const);
