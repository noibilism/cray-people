'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { downloadBlob, listOf, newKey, safeFileName } from '@/features/selfservice/common';
import {
  courseDetailSchema,
  courseSummarySchema,
  myLearningSchema,
  quizResultSchema,
  type CourseDetail,
} from './schemas';

export const useCatalogue = () =>
  useQuery({
    queryKey: ['learning', 'catalogue'],
    queryFn: () => api.get('/learning/catalogue', { schema: listOf(courseSummarySchema) }),
  });

export const useMyLearning = () =>
  useQuery({
    queryKey: ['learning', 'mine'],
    queryFn: () => api.get('/me/learning', { schema: oneOf(myLearningSchema) }),
  });

export const useCourse = (id: string, initial?: CourseDetail | null) =>
  useQuery({
    queryKey: ['learning', 'course', id],
    queryFn: () => api.get(`/learning/courses/${id}`, { schema: oneOf(courseDetailSchema) }),
    ...(initial ? { initialData: initial } : {}),
  });

export function useEnrol(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.post(`/learning/courses/${id}/enrol`, undefined, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['learning'] }),
  });
}

export function useEnrolAny() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      api.post(`/learning/courses/${id}/enrol`, undefined, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['learning'] }),
  });
}

export function useCompleteLesson() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (lessonId: string) =>
      api.post(
        `/learning/lessons/${lessonId}/progress`,
        { status: 'completed' },
        { idempotencyKey: newKey() },
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['learning'] }),
  });
}

export function useSubmitQuiz() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      quizId,
      answers,
    }: {
      quizId: string;
      answers: { question_id: string; option_ids: string[] }[];
    }) =>
      api.post(
        `/learning/quizzes/${quizId}/attempt`,
        { answers },
        { schema: oneOf(quizResultSchema), idempotencyKey: newKey() },
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['learning'] }),
  });
}

export async function downloadCertificate(id: string, title: string): Promise<void> {
  const blob = await api.get<Blob>(`/me/certificates/${id}`, { responseType: 'blob' });
  downloadBlob(blob, safeFileName(`certificate-${title}`, 'pdf'));
}
