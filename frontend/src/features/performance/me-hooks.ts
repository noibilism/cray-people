'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey } from '@/features/selfservice/common';
import { directoryPersonSchema, feedbackItemSchema, performanceSchema, teamReviewSchema } from './me-schemas';

export const usePerformance = () =>
  useQuery({
    queryKey: ['performance', 'me'],
    queryFn: () => api.get('/me/performance', { schema: oneOf(performanceSchema) }),
  });

const feedbackBundle = z.union([
  z.object({
    received: z.array(feedbackItemSchema).default([]),
    given: z.array(feedbackItemSchema).default([]),
  }),
  listOf(feedbackItemSchema).transform((r) => ({
    received: r,
    given: [] as z.infer<typeof feedbackItemSchema>[],
  })),
]);

export const useFeedback = () =>
  useQuery({
    queryKey: ['performance', 'feedback'],
    queryFn: () => api.get('/me/feedback', { schema: oneOf(feedbackBundle) }),
  });

export const useTeamReviews = (enabled: boolean) =>
  useQuery({
    queryKey: ['performance', 'team-reviews'],
    enabled,
    queryFn: () => api.get('/team/reviews', { schema: listOf(teamReviewSchema) }),
  });

export function useDirectorySearch(q: string) {
  return useQuery({
    queryKey: ['performance', 'directory', q],
    enabled: q.trim().length >= 2,
    staleTime: 60_000,
    queryFn: () =>
      api.get('/directory', { query: { q: q.trim(), limit: 8 }, schema: listOf(directoryPersonSchema) }),
  });
}

export async function resolvePerson(text: string): Promise<{ id: string; name: string } | null> {
  const res = await api.get('/directory', {
    query: { q: text.trim(), limit: 8 },
    schema: listOf(directoryPersonSchema),
  });
  const t = text.trim().toLowerCase();
  const exact = res.find((p) => p.name.toLowerCase() === t);
  if (exact) return exact;
  const starts = res.find((p) => p.name.toLowerCase().startsWith(t));
  return starts ?? res[0] ?? null;
}

const invalidate = (qc: ReturnType<typeof useQueryClient>) =>
  qc.invalidateQueries({ queryKey: ['performance'] });

export function useSaveGoal() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id?: string; body: Record<string, unknown> }) =>
      id ? api.patch(`/me/goals/${id}`, body) : api.post('/me/goals', body, { idempotencyKey: newKey() }),
    onSuccess: () => void invalidate(qc),
  });
}

export function useGiveFeedback() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.post('/me/feedback', body, { idempotencyKey: newKey() }),
    onSuccess: () => void invalidate(qc),
  });
}

export function useSelfReview() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Record<string, unknown> }) =>
      api.post(`/me/reviews/${id}/self`, body, { idempotencyKey: newKey() }),
    onSuccess: () => void invalidate(qc),
  });
}

export function useManagerReview() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Record<string, unknown> }) =>
      api.post(`/team/reviews/${id}/manager`, body, { idempotencyKey: newKey() }),
    onSuccess: () => void invalidate(qc),
  });
}
