import { Chip, type ChipKind } from '@/components/ui';
import { humanize } from '@/features/ops/http';

export interface StatusMeta {
  label: string;
  kind: ChipKind;
}

/** Status chip with `data-testid="status-<thing>"` on a wrapper so tests read the human label. */
export function StatusChip({
  thing,
  status,
  map,
  fallback = 'neutral',
}: {
  thing: string;
  status: string | null | undefined;
  map: Record<string, StatusMeta>;
  fallback?: ChipKind;
}) {
  const key = (status ?? '').toLowerCase();
  const m = map[key] ?? { label: humanize(status) || 'Unknown', kind: fallback };
  return (
    <span data-testid={`status-${thing}`} className="inline-flex">
      <Chip kind={m.kind}>{m.label}</Chip>
    </span>
  );
}
