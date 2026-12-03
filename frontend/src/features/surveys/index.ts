'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, post } from '@/features/ops/http';

export const surveySchema = z.object({
  id: z.string(),
  title: z.string(),
  description: z.string().nullish(),
  status: z.string().default('draft'),
  anonymous: z.boolean().nullish(),
  responses: z.number().nullish(),
  response_rate: z.number().nullish(),
  closes_at: z.string().nullish(),
});
export type Survey = z.infer<typeof surveySchema>;

export const surveyStatusMap = {
  draft: { label: 'Draft', kind: 'neutral' },
  live: { label: 'Live', kind: 'good' },
  open: { label: 'Live', kind: 'good' },
  launched: { label: 'Live', kind: 'good' },
  always_on: { label: 'Always on', kind: 'info' },
  closed: { label: 'Closed', kind: 'neutral' },
} as const;

export const resultsSchema = z.object({
  responses: z.number().default(0),
  invited: z.number().nullish(),
  response_rate: z.number().nullish(),
  min_cohort: z.number().nullish(),
  suppressed: z.boolean().nullish(),
  enps: z.number().nullish(),
  categories: z
    .array(z.object({ name: z.string(), score: z.number() }))
    .nullish()
    .transform((v) => v ?? []),
  questions: z
    .array(
      z.object({
        id: z.union([z.string(), z.number()]).nullish(),
        text: z.string(),
        type: z.string().nullish(),
        average: z.number().nullish(),
        responses: z.number().nullish(),
      }),
    )
    .nullish()
    .transform((v) => v ?? []),
});
export type SurveyResults = z.infer<typeof resultsSchema>;

export const enpsSchema = z.object({
  score: z.number().nullish(),
  previous_score: z.number().nullish(),
  promoters: z.number().nullish(),
  passives: z.number().nullish(),
  detractors: z.number().nullish(),
  responses: z.number().nullish(),
  min_cohort: z.number().nullish(),
});

export const MIN_COHORT = 5;
export const isSuppressed = (r: SurveyResults) => r.suppressed ?? r.responses < (r.min_cohort ?? MIN_COHORT);

export interface SurveyPayload {
  title: string;
  description: string;
  anonymous: boolean;
  questions: { text: string; type: 'scale' | 'text' | 'enps'; required: boolean }[];
}

export function useSurveys() {
  return useQuery({
    queryKey: ['surveys', 'list'],
    queryFn: async () => (await api.get('/admin/surveys', { schema: listOf(surveySchema) })).data,
  });
}
export function useSurveyResults(id: string | null) {
  return useQuery({
    queryKey: ['surveys', 'results', id],
    enabled: id !== null,
    queryFn: () => api.get(`/admin/surveys/${id}/results`, { schema: oneOf(resultsSchema) }),
  });
}
export function useEnps(enabled: boolean) {
  return useQuery({
    queryKey: ['surveys', 'enps'],
    enabled,
    queryFn: () => api.get('/admin/surveys/enps', { schema: oneOf(enpsSchema) }),
  });
}
export function useCreateSurvey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: SurveyPayload) => post('/admin/surveys', b),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['surveys'] }),
  });
}
export function useSurveyTransition() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, action }: { id: string; action: 'launch' | 'close' }) =>
      post(`/admin/surveys/${id}/${action}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['surveys'] }),
  });
}
