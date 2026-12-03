'use client';

import { keepPreviousData, useInfiniteQuery, useMutation } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { downloadFrom, listOf } from '@/features/ops/http';

const jsonish = z.unknown();
export const auditRowSchema = z.object({
  id: z.string(),
  at: z.string().nullish(),
  created_at: z.string().nullish(),
  actor: z.string().nullish(),
  actor_name: z.string().nullish(),
  action: z.string(),
  object: z.string().nullish(),
  object_type: z.string().nullish(),
  object_id: z.string().nullish(),
  object_label: z.string().nullish(),
  entity: z.string().nullish(),
  ip: z.string().nullish(),
  source: z.string().nullish(),
  result: z.string().nullish(),
  sensitive: z.boolean().nullish(),
  before: jsonish.nullish(),
  after: jsonish.nullish(),
  reason: z.string().nullish(),
  request_id: z.string().nullish(),
  hash: z.string().nullish(),
});
export type AuditRow = z.infer<typeof auditRowSchema>;

export const auditWhen = (r: AuditRow) => r.at ?? r.created_at ?? null;
export const auditActor = (r: AuditRow) => r.actor_name ?? r.actor ?? 'System';
export const auditObject = (r: AuditRow) =>
  r.object_label ?? r.object ?? [r.object_type, r.object_id].filter(Boolean).join(' ') ?? '';

export interface AuditFilters {
  actor: string;
  action: string;
  object: string;
  entity: string;
  days: string;
  sensitive: boolean;
}

export function useAudit(f: AuditFilters) {
  return useInfiniteQuery({
    queryKey: ['audit', 'list', f],
    placeholderData: keepPreviousData,
    initialPageParam: '',
    queryFn: ({ pageParam }) => {
      const from = f.days ? new Date(Date.now() - Number(f.days) * 86_400_000).toISOString() : undefined;
      return api.get('/admin/audit', {
        query: {
          actor: f.actor || undefined,
          action: f.action || undefined,
          object: f.object || undefined,
          entity: f.entity || undefined,
          from,
          sensitive: f.sensitive ? 'true' : undefined,
          cursor: pageParam || undefined,
          limit: 25,
        },
        schema: listOf(auditRowSchema),
      });
    },
    getNextPageParam: (last) => last.page.next_cursor ?? undefined,
  });
}

export const chainSchema = z.object({
  valid: z.boolean().nullish(),
  ok: z.boolean().nullish(),
  status: z.string().nullish(),
  checked: z.number().nullish(),
  broken_at: z.union([z.string(), z.number()]).nullish(),
  first_broken_id: z.union([z.string(), z.number()]).nullish(),
});
export type ChainResult = z.infer<typeof chainSchema>;
export const chainValid = (c: ChainResult) => c.valid ?? c.ok ?? c.status === 'valid';

export function useVerifyChain() {
  return useMutation({
    mutationFn: () => api.get('/admin/audit/verify', { schema: oneOf(chainSchema) }),
  });
}
export const exportAudit = () => downloadFrom('/admin/audit/export', 'audit-log.csv');

/** Before/after pairs from whatever shape the API sends (objects, or a ready-made diff). */
export function diffRows(r: AuditRow): { field: string; before: string; after: string }[] {
  const b = (r.before && typeof r.before === 'object' ? r.before : {}) as Record<string, unknown>;
  const a = (r.after && typeof r.after === 'object' ? r.after : {}) as Record<string, unknown>;
  const keys = Array.from(new Set([...Object.keys(b), ...Object.keys(a)]));
  const str = (v: unknown) =>
    v === undefined || v === null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v);
  return keys
    .filter((k) => str(b[k]) !== str(a[k]))
    .map((k) => ({ field: k, before: str(b[k]), after: str(a[k]) }));
}
