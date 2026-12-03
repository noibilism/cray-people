'use client';

import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey, post } from '@/features/ops/http';

export const newsSchema = z.object({
  id: z.string(),
  title: z.string(),
  summary: z.string().nullish(),
  body: z.string().nullish(),
  status: z.string().default('draft'),
  pinned: z.boolean().nullish(),
  published_at: z.string().nullish(),
  created_at: z.string().nullish(),
});
export type NewsPost = z.infer<typeof newsSchema>;

export const newsStatusMap = {
  draft: { label: 'Draft', kind: 'neutral' },
  published: { label: 'Published', kind: 'good' },
  archived: { label: 'Archived', kind: 'warn' },
} as const;

export function useNewsList(status: string) {
  return useInfiniteQuery({
    queryKey: ['news', 'list', status],
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      api.get('/admin/news', {
        query: { status: status || undefined, cursor: pageParam || undefined, limit: 25 },
        schema: listOf(newsSchema),
      }),
    getNextPageParam: (last) => last.page.next_cursor ?? undefined,
  });
}

export interface NewsInput {
  title: string;
  summary: string;
  body: string;
  status: string;
  pinned: boolean;
}

export function useNewsMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['news'] });
  return {
    create: useMutation({
      mutationFn: (b: NewsInput) => post('/admin/news', b, oneOf(newsSchema)),
      onSuccess: done,
    }),
    update: useMutation({
      mutationFn: ({ id, patch }: { id: string; patch: Partial<NewsInput> }) =>
        api.patch(`/admin/news/${id}`, patch, { idempotencyKey: newKey(), schema: oneOf(newsSchema) }),
      onSuccess: done,
    }),
    remove: useMutation({
      mutationFn: (id: string) => api.delete(`/admin/news/${id}`, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
  };
}
