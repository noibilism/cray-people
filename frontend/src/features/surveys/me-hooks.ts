'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey } from '@/features/selfservice/common';
import { surveyDetailSchema, surveyListItemSchema, type AnswerValue, type SurveyDetail } from './me-schemas';

export const useSurveys = () =>
  useQuery({
    queryKey: ['surveys', 'mine'],
    queryFn: () => api.get('/me/surveys', { schema: listOf(surveyListItemSchema) }),
  });

export const useSurvey = (id: string, initial?: SurveyDetail | null) =>
  useQuery({
    queryKey: ['surveys', 'detail', id],
    queryFn: () => api.get(`/surveys/${id}`, { schema: oneOf(surveyDetailSchema) }),
    ...(initial ? { initialData: initial } : {}),
  });

export function useRespond(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (answers: { question_id: string; value: AnswerValue }[]) =>
      api.post(`/surveys/${id}/respond`, { answers }, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['surveys'] }),
  });
}
