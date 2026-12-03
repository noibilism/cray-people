import { Chip, type ChipKind } from '@/components/ui/Chip';

/** Status chip with the `status-<thing>` test id on a wrapper so tests read its text. */
export function StatusChip({ thing, kind, label }: { thing: string; kind: ChipKind; label: string }) {
  return (
    <span data-testid={`status-${thing}`}>
      <Chip kind={kind}>{label}</Chip>
    </span>
  );
}
