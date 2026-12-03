import { z } from 'zod';

export const deviceSchema = z
  .object({
    id: z.string(),
    asset_tag: z.string().nullish(),
    tag: z.string().nullish(),
    name: z.string().nullish(),
    model: z.string().nullish(),
    type: z.string().nullish(),
    serial: z.string().nullish(),
    status: z.string().nullish(),
    condition: z.string().nullish(),
    issued_at: z.string().nullish(),
    assigned_at: z.string().nullish(),
    acknowledged: z.boolean().nullish(),
    acknowledged_at: z.string().nullish(),
  })
  .transform((d) => {
    const ack = d.acknowledged ?? Boolean(d.acknowledged_at) ?? false;
    const st = (d.status ?? '').toLowerCase();
    return {
      id: d.id,
      tag: d.asset_tag ?? d.tag ?? d.serial ?? d.id,
      name: d.name ?? d.model ?? d.type ?? 'Device',
      type: d.type ?? null,
      serial: d.serial ?? null,
      condition: d.condition ?? null,
      issuedAt: d.issued_at ?? d.assigned_at ?? null,
      acknowledged: ack || st === 'acknowledged',
      acknowledgedAt: d.acknowledged_at ?? null,
      status: st,
    };
  });
export type Device = z.infer<typeof deviceSchema>;

export const ISSUE_KINDS = [
  { value: 'fault', label: 'Not working properly' },
  { value: 'damaged', label: 'Damaged' },
  { value: 'lost', label: 'Lost' },
  { value: 'stolen', label: 'Stolen' },
] as const;

export const issueFormSchema = z.object({
  kind: z.enum(['fault', 'damaged', 'lost', 'stolen']),
  description: z
    .string()
    .trim()
    .min(5, 'Tell IT what happened (at least a few words)')
    .max(1000, 'Keep it under 1000 characters'),
});
export type IssueForm = z.infer<typeof issueFormSchema>;
