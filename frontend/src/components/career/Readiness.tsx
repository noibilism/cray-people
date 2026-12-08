'use client';

import { useId, useState } from 'react';
import { Chip } from '@/components/ui';
import { READINESS, type Readiness } from '@/features/career/schemas';

export const READINESS_NOTE = 'Readiness is advice only. It changes no pay and no title.';

/** Advisory chip with the reasons one tap or hover away. Managers and HR only, never shown to the employee. */
export function ReadinessChip({ readiness, expandable = true }: { readiness: Readiness; expandable?: boolean }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const r = READINESS[readiness.state];
  const reasons = readiness.reasons;
  return (
    <span className="group relative inline-flex flex-col items-start gap-1" data-testid="readiness">
      <button
        type="button"
        aria-expanded={expandable && reasons.length > 0 ? open : undefined}
        aria-controls={reasons.length > 0 ? id : undefined}
        aria-label={`Readiness: ${r.label}. ${reasons.length > 0 ? 'Show reasons' : ''}`.trim()}
        onClick={() => setOpen((v) => !v)}
        title={reasons.join('. ')}
        className="rounded-full focus-visible:outline focus-visible:outline-[3px] focus-visible:outline-offset-2 focus-visible:outline-royal"
      >
        <Chip kind={r.kind} data-testid="readiness-chip">
          {r.label}
        </Chip>
      </button>
      {open && reasons.length > 0 ? (
        <ul id={id} data-testid="readiness-reasons" className="list-disc space-y-0.5 pl-5 text-xs text-muted">
          {reasons.map((x) => (
            <li key={x}>{x}</li>
          ))}
        </ul>
      ) : null}
    </span>
  );
}
