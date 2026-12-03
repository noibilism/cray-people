'use client';

import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type InfiniteData,
  type QueryClient,
} from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf, pageOf } from '@/lib/schemas';
import {
  feedPageSchema,
  newsDetailSchema,
  notificationSchema,
  searchResponseSchema,
  widgetsSchema,
  type FeedComment,
  type FeedItem,
} from './schemas';
import type { z } from 'zod';

type FeedPage = z.infer<typeof feedPageSchema>;

export function useFeed(params: { kind?: string; limit?: number } = {}) {
  const limit = params.limit ?? 10;
  return useInfiniteQuery({
    queryKey: ['feed', { kind: params.kind ?? 'all', limit }],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      api.get('/feed', {
        query: { kind: params.kind, limit, cursor: pageParam },
        schema: feedPageSchema,
      }),
    getNextPageParam: (last) => last.page.next_cursor ?? undefined,
  });
}

export function useWidgets() {
  return useQuery({
    queryKey: ['feed', 'widgets'],
    queryFn: () => api.get('/feed/widgets', { schema: oneOf(widgetsSchema) }),
    staleTime: 60_000,
  });
}

export function useNews(id: string) {
  return useQuery({
    queryKey: ['news', id],
    queryFn: () => api.get(`/news/${encodeURIComponent(id)}`, { schema: oneOf(newsDetailSchema) }),
  });
}

function patchFeed(qc: QueryClient, id: string, fn: (item: FeedItem) => FeedItem) {
  qc.setQueriesData<InfiniteData<FeedPage>>({ queryKey: ['feed'] }, (old) => {
    if (!old || !('pages' in old)) return old;
    return {
      ...old,
      pages: old.pages.map((p) => ({ ...p, data: p.data.map((i) => (i.id === id ? fn(i) : i)) })),
    };
  });
}

/** Toggle a reaction with an optimistic count; rolls back on error. */
export function useReact(onError?: (e: unknown) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id }: { id: string; reacted: boolean }) =>
      api.post(`/feed/posts/${encodeURIComponent(id)}/react`, {}),
    onMutate: async ({ id, reacted }) => {
      await qc.cancelQueries({ queryKey: ['feed'] });
      const apply =
        (r: boolean) =>
        (i: FeedItem): FeedItem => ({
          ...i,
          reacted: r,
          reaction_count: Math.max(0, i.reaction_count + (r ? 1 : -1)),
        });
      patchFeed(qc, id, apply(!reacted));
      qc.setQueryData(['news', id], (old: z.infer<typeof newsDetailSchema> | undefined) =>
        old
          ? {
              ...old,
              reacted: !reacted,
              reaction_count: Math.max(0, old.reaction_count + (reacted ? -1 : 1)),
            }
          : old,
      );
      return { id, reacted };
    },
    onError: (e, _v, ctx) => {
      if (ctx) {
        patchFeed(qc, ctx.id, (i) => ({
          ...i,
          reacted: ctx.reacted,
          reaction_count: Math.max(0, i.reaction_count + (ctx.reacted ? 1 : -1)),
        }));
        qc.invalidateQueries({ queryKey: ['news', ctx.id] });
      }
      onError?.(e);
    },
    onSettled: () => {
      qc.invalidateQueries({ queryKey: ['feed'] });
    },
  });
}

export function useComment(onError?: (e: unknown) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: string }) => {
      const res = await api.post(`/feed/posts/${encodeURIComponent(id)}/comment`, { body });
      return res as unknown;
    },
    onSuccess: (_r, v) => {
      patchFeed(qc, v.id, (i) => ({ ...i, comment_count: i.comment_count + 1 }));
      qc.invalidateQueries({ queryKey: ['feed'] });
      qc.invalidateQueries({ queryKey: ['news', v.id] });
    },
    onError,
  });
}

export function useVote(onError?: (e: unknown) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, optionId }: { id: string; optionId: string }) =>
      api.post(`/feed/posts/${encodeURIComponent(id)}/vote`, { option_id: optionId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['feed'] }),
    onError,
  });
}

export function useCreatePost() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { kind: string; body: string }) =>
      api.post('/feed/posts', v, { idempotencyKey: crypto.randomUUID() }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['feed'] }),
  });
}

export function localComment(body: string, name: string): FeedComment {
  return {
    id: `local-${Math.random().toString(36).slice(2)}`,
    body,
    created_at: new Date().toISOString(),
    author_name: name,
    author_avatar_url: null,
  };
}

export function useNotifications() {
  return useQuery({
    queryKey: ['me', 'notifications'],
    queryFn: () => api.get('/me/notifications', { schema: pageOf(notificationSchema) }),
    refetchInterval: 60_000,
  });
}

export function useMarkNotificationRead() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.post<void>(`/me/notifications/${encodeURIComponent(id)}/read`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['me', 'notifications'] }),
  });
}

export function useGlobalSearch(q: string) {
  const term = q.trim();
  return useQuery({
    queryKey: ['search', term],
    enabled: term.length >= 1,
    queryFn: ({ signal }) => api.get('/search', { query: { q: term }, schema: searchResponseSchema, signal }),
    staleTime: 30_000,
  });
}
