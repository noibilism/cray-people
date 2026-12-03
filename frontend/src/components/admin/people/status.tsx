import { Chip, type ChipKind } from '@/components/ui';

/** Chip wrapped with the `status-<thing>` test id; the human label is the text. */
export function StatusChip({ thing, kind, label }: { thing: string; kind: ChipKind; label: string }) {
  return (
    <span data-testid={`status-${thing}`} className="inline-flex">
      <Chip kind={kind}>{label}</Chip>
    </span>
  );
}

const EMP: Record<string, { kind: ChipKind; label: string }> = {
  active: { kind: 'good', label: 'Active' },
  probation: { kind: 'info', label: 'Probation' },
  on_leave: { kind: 'warn', label: 'On leave' },
  pre_hire: { kind: 'neutral', label: 'Pre-hire' },
  leaving: { kind: 'warn', label: 'Leaving' },
  exiting: { kind: 'warn', label: 'Leaving' },
  offboarding: { kind: 'warn', label: 'Offboarding' },
  terminated: { kind: 'bad', label: 'Terminated' },
  inactive: { kind: 'neutral', label: 'Inactive' },
};

export function employeeStatus(s: string | null | undefined): { kind: ChipKind; label: string } {
  const key = (s ?? 'active').toLowerCase().replace(/[\s-]/g, '_');
  return EMP[key] ?? { kind: 'neutral', label: key.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase()) };
}

export function EmployeeStatus({ status, lastDay }: { status?: string | null | undefined; lastDay?: string | null | undefined }) {
  const e = employeeStatus(status);
  return <StatusChip thing="employee" kind={e.kind} label={lastDay && /leav|exit|offboard/i.test(e.label) ? `${e.label} ${lastDay}` : e.label} />;
}
