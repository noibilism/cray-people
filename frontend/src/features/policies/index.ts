'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey, post } from '@/features/ops/http';

const version = z.union([z.string(), z.number()]).nullish();

export const policySchema = z.object({
  id: z.string(),
  title: z.string(),
  owner: z.string().nullish(),
  category: z.string().nullish(),
  version: version,
  status: z.string().default('draft'),
  acknowledged_pct: z.number().nullish(),
  requires_acknowledgement: z.boolean().nullish(),
  updated_at: z.string().nullish(),
  body: z.string().nullish(),
  file_name: z.string().nullish(),
  versions: z
    .array(
      z.object({
        version: version,
        status: z.string().nullish(),
        published_at: z.string().nullish(),
        created_at: z.string().nullish(),
        change_note: z.string().nullish(),
        author: z.string().nullish(),
      }),
    )
    .nullish(),
});
export type Policy = z.infer<typeof policySchema>;

export const versionLabel = (v: string | number | null | undefined) =>
  v === null || v === undefined || v === '' ? '-' : String(v).startsWith('v') ? String(v) : `v${v}`;

export const policyStatusMap = {
  draft: { label: 'Draft', kind: 'neutral' },
  in_review: { label: 'In review', kind: 'warn' },
  published: { label: 'Published', kind: 'good' },
  archived: { label: 'Archived', kind: 'neutral' },
} as const;

export const ackSchema = z.object({
  id: z.string().nullish(),
  employee_name: z.string().nullish(),
  name: z.string().nullish(),
  department: z.string().nullish(),
  version: version,
  acknowledged_at: z.string().nullish(),
  status: z.string().nullish(),
});
export type Ack = z.infer<typeof ackSchema>;

export function usePolicies(params: { q: string; status: string }) {
  return useQuery({
    queryKey: ['policies', 'list', params],
    queryFn: async () =>
      (
        await api.get('/admin/policies', {
          query: { q: params.q || undefined, status: params.status || undefined, limit: 100 },
          schema: listOf(policySchema),
        })
      ).data,
  });
}
export function usePolicy(id: string | null) {
  return useQuery({
    queryKey: ['policies', 'one', id],
    enabled: id !== null,
    queryFn: () => api.get(`/admin/policies/${id}`, { schema: oneOf(policySchema) }),
  });
}
export function useAcknowledgements(id: string | null, enabled: boolean) {
  return useQuery({
    queryKey: ['policies', 'acks', id],
    enabled: id !== null && enabled,
    queryFn: async () =>
      (await api.get(`/admin/policies/${id}/acknowledgements`, { schema: listOf(ackSchema) })).data,
  });
}

export interface PolicyInput {
  title: string;
  body: string;
  owner: string;
  category: string;
  requires_acknowledgement: boolean;
  publish: boolean;
  change_note?: string;
}

async function upload(id: string, file: File | null) {
  if (!file) return;
  const fd = new FormData();
  fd.append('file', file);
  await api.post(`/admin/policies/${id}/file`, undefined, { formData: fd, idempotencyKey: newKey() });
}

export function usePolicyMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['policies'] });
  return {
    create: useMutation({
      mutationFn: async ({ input, file }: { input: PolicyInput; file: File | null }) => {
        const p = await post('/admin/policies', input, oneOf(policySchema));
        await upload(p.id, file);
        return p;
      },
      onSuccess: done,
    }),
    update: useMutation({
      mutationFn: async ({
        id,
        input,
        file,
      }: {
        id: string;
        input: Partial<PolicyInput>;
        file: File | null;
      }) => {
        const p = await api.patch(`/admin/policies/${id}`, input, {
          idempotencyKey: newKey(),
          schema: oneOf(policySchema),
        });
        await upload(id, file);
        return p;
      },
      onSuccess: done,
    }),
  };
}
