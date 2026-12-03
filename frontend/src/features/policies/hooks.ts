'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { ApiError } from '@/lib/errors';
import { oneOf } from '@/lib/schemas';
import { policyDetailSchema, policyPageSchema } from './schemas';

export function usePolicies(p: { q: string; category: string }) {
  return useQuery({
    queryKey: ['policies', 'list', p],
    queryFn: () =>
      api.get('/policies', {
        query: { q: p.q.trim() || undefined, category: p.category || undefined, limit: 100 },
        schema: policyPageSchema,
      }),
  });
}

export function usePolicy(id: string | null) {
  return useQuery({
    queryKey: ['policies', 'detail', id],
    enabled: Boolean(id),
    queryFn: () =>
      api.get(`/policies/${encodeURIComponent(id as string)}`, { schema: oneOf(policyDetailSchema) }),
  });
}

/** Acknowledging twice is safe: a 409 means it was already recorded. */
export function useAcknowledge(onError?: (e: unknown) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      try {
        await api.post<void>(`/policies/${encodeURIComponent(id)}/acknowledge`, undefined, {
          idempotencyKey: crypto.randomUUID(),
        });
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 409)) throw e;
      }
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['policies'] }),
    onError,
  });
}
