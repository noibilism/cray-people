'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, post, humanize } from '@/features/ops/http';

export const cycleSchema = z.object({
  id: z.string(),
  name: z.string(),
  start_date: z.string().nullish(),
  end_date: z.string().nullish(),
  status: z.string().default('draft'),
  self_review_due: z.string().nullish(),
  manager_review_due: z.string().nullish(),
  participants: z.number().nullish(),
});
export type Cycle = z.infer<typeof cycleSchema>;

const pct = z.number().nullish();
export const completionSchema = z.object({
  cycle: z.string().nullish(),
  cycle_name: z.string().nullish(),
  self_review_pct: pct,
  self_review_due: z.string().nullish(),
  manager_review_pct: pct,
  manager_review_open: z.string().nullish(),
  goals_pct: pct,
  goals_count: z.number().nullish(),
  feedback_count: z.number().nullish(),
  by_department: z
    .array(z.object({ department: z.string(), pct: z.number() }))
    .nullish()
    .transform((v) => v ?? []),
});
export type Completion = z.infer<typeof completionSchema>;

export const RATINGS = [
  { key: 'exceeds', label: 'Exceeds' },
  { key: 'meets', label: 'Meets' },
  { key: 'needs_improvement', label: 'Needs improvement' },
] as const;
export type RatingKey = (typeof RATINGS)[number]['key'];

export const calibrationItemSchema = z.object({
  id: z.string(),
  name: z.string().nullish(),
  employee: z.string().nullish(),
  department: z.string().nullish(),
  department_path: z.string().nullish(),
  manager: z.string().nullish(),
  rating: z.string().nullish(),
  proposed_rating: z.string().nullish(),
});
export const calibrationSchema = z.object({
  data: z.array(calibrationItemSchema),
  targets: z.record(z.string(), z.number()).nullish(),
  cycle: z.string().nullish(),
});
export type CalibrationItem = z.infer<typeof calibrationItemSchema>;

const calibrationAny = z.union([
  calibrationSchema,
  z.array(calibrationItemSchema).transform((data) => ({ data, targets: null, cycle: null })),
]);

/** Default target distribution from the board (Exceeds 17, Meets 66, Needs improvement 17). */
export const DEFAULT_TARGETS: Record<RatingKey, number> = { exceeds: 17, meets: 66, needs_improvement: 17 };

export const cycleStatusMap = {
  draft: { label: 'Draft', kind: 'neutral' },
  open: { label: 'Open', kind: 'good' },
  active: { label: 'Open', kind: 'good' },
  closed: { label: 'Closed', kind: 'info' },
} as const;

export function useCycles() {
  return useQuery({
    queryKey: ['performance', 'cycles'],
    queryFn: async () => (await api.get('/admin/performance/cycles', { schema: listOf(cycleSchema) })).data,
  });
}
export function useCompletion() {
  return useQuery({
    queryKey: ['performance', 'completion'],
    queryFn: () => api.get('/admin/performance/completion', { schema: oneOf(completionSchema) }),
  });
}
export function useCalibration() {
  return useQuery({
    queryKey: ['performance', 'calibration'],
    queryFn: () => api.get('/admin/performance/calibration', { schema: calibrationAny }),
  });
}

export interface NewCycle {
  name: string;
  start_date: string;
  end_date: string;
}
export function useCycleMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['performance'] });
  return {
    create: useMutation({
      mutationFn: (b: NewCycle) => post('/admin/performance/cycles', b),
      onSuccess: done,
    }),
    transition: useMutation({
      mutationFn: ({ id, action }: { id: string; action: 'open' | 'close' }) =>
        post(`/admin/performance/cycles/${id}/${action}`),
      onSuccess: done,
    }),
  };
}
export function useSetRating() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, rating }: { id: string; rating: RatingKey }) =>
      post(`/admin/performance/calibration/${id}/rating`, { rating }),
    onMutate: async ({ id, rating }) => {
      await qc.cancelQueries({ queryKey: ['performance', 'calibration'] });
      const prev = qc.getQueryData<z.infer<typeof calibrationSchema>>(['performance', 'calibration']);
      if (prev)
        qc.setQueryData(['performance', 'calibration'], {
          ...prev,
          data: prev.data.map((i) => (i.id === id ? { ...i, rating } : i)),
        });
      return { prev };
    },
    onError: (_e, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(['performance', 'calibration'], ctx.prev);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ['performance', 'calibration'] }),
  });
}

export const ratingLabel = (k: string | null | undefined) =>
  RATINGS.find((r) => r.key === k)?.label ?? humanize(k) ?? 'Unrated';
