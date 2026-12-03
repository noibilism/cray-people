'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey, post } from '@/features/ops/http';

export const courseSchema = z.object({
  id: z.string(),
  title: z.string(),
  description: z.string().nullish(),
  category: z.string().nullish(),
  status: z.string().default('draft'),
  pass_mark: z.number().nullish(),
  certificate_months: z.number().nullish(),
  assigned: z.number().nullish(),
  completion_pct: z.number().nullish(),
  content_type: z.string().nullish(),
  updated_at: z.string().nullish(),
});
export type Course = z.infer<typeof courseSchema>;

export const courseStatusMap = {
  draft: { label: 'Draft', kind: 'neutral' },
  published: { label: 'Published', kind: 'good' },
  archived: { label: 'Archived', kind: 'warn' },
} as const;

export const statsSchema = z.object({
  assigned: z.number().nullish(),
  in_progress: z.number().nullish(),
  completed: z.number().nullish(),
  overdue: z.number().nullish(),
  avg_score: z.number().nullish(),
  pass_rate: z.number().nullish(),
  completion_pct: z.number().nullish(),
});
export type CourseStats = z.infer<typeof statsSchema>;

export const complianceSchema = z.object({
  courses: z
    .array(
      z.object({
        id: z.string().nullish(),
        title: z.string(),
        assigned: z.number().nullish(),
        completion_pct: z.number().nullish(),
        overdue: z.number().nullish(),
      }),
    )
    .default([]),
  heatmap: z
    .object({
      rows: z.array(z.string()),
      cols: z.array(z.string()),
      values: z.array(z.array(z.number())),
    })
    .nullish(),
});
export type Compliance = z.infer<typeof complianceSchema>;

export interface QuizQuestionPayload {
  text: string;
  options: { text: string; is_correct: boolean }[];
}
export interface CoursePayload {
  title: string;
  description: string;
  category: string;
  pass_mark: number;
  certificate_months: number | null;
  questions: QuizQuestionPayload[];
}

export function useCourses() {
  return useQuery({
    queryKey: ['courses', 'list'],
    queryFn: async () => (await api.get('/admin/learning/courses', { schema: listOf(courseSchema) })).data,
  });
}
export function useCompliance(enabled: boolean) {
  return useQuery({
    queryKey: ['courses', 'compliance'],
    enabled,
    queryFn: () => api.get('/admin/learning/compliance', { schema: oneOf(complianceSchema) }),
  });
}
export function useCourseStats(id: string | null) {
  return useQuery({
    queryKey: ['courses', 'stats', id],
    enabled: id !== null,
    queryFn: () => api.get(`/admin/learning/courses/${id}/stats`, { schema: oneOf(statsSchema) }),
  });
}

export function useCreateCourse() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ course, file }: { course: CoursePayload; file: File | null }) => {
      const created = await post('/admin/learning/courses', course, oneOf(courseSchema));
      if (file) {
        const fd = new FormData();
        fd.append('file', file);
        await api.post(`/admin/learning/courses/${created.id}/content`, undefined, {
          formData: fd,
          idempotencyKey: newKey(),
        });
      }
      return created;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['courses'] }),
  });
}
export function usePublishCourse() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.patch(`/admin/learning/courses/${id}`, { status: 'published' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['courses'] }),
  });
}

export interface AssignPayload {
  course_id: string;
  target_type: 'person' | 'department' | 'entity' | 'role';
  target_id?: string;
  target_name?: string;
  due_date: string | null;
  mandatory: boolean;
}
export function useAssignCourse() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: AssignPayload) => post('/admin/learning/assignments', b),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['courses'] }),
  });
}
