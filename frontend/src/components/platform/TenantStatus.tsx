import { Chip, type ChipKind } from '@/components/ui/Chip';
import type { TenantStatus } from '@/lib/schemas';

const MAP: Record<TenantStatus, { kind: ChipKind; label: string }> = {
  active: { kind: 'good', label: 'Active' },
  trial: { kind: 'info', label: 'Trial' },
  suspended: { kind: 'warn', label: 'Suspended' },
  pending_deletion: { kind: 'bad', label: 'Pending deletion' },
  deleted: { kind: 'neutral', label: 'Deleted' },
};

export function TenantStatusChip({ status }: { status: TenantStatus }) {
  const m = MAP[status];
  return (
    <Chip kind={m.kind} data-testid="status-tenant">
      {m.label}
    </Chip>
  );
}
