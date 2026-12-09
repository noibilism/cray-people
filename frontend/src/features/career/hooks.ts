'use client';

import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf as pagedOf } from '@/features/ops/http';
import { listOf, newKey } from '@/features/selfservice/common';
import {
  careerPersonSchema,
  careerSchema,
  careerSettingsSchema,
  checkinSchema,
  competencySchema,
  coverageSchema,
  familySchema,
  gradeLevelsSchema,
  levelNoteSchema,
  mapResponseSchema,
  teamMemberSchema,
} from './schemas';

const KEY = 'career';
const enc = encodeURIComponent;

// ---- admin: ladders ----

export const useFamilies = () =>
  useQuery({
    queryKey: [KEY, 'families'],
    queryFn: () => api.get('/admin/career/families', { schema: listOf(familySchema) }),
  });

/** Grades with their levels. With a family, each level may carry that family's one-line note. */
export const useGradeLevels = (familyId = '') =>
  useQuery({
    queryKey: [KEY, 'levels', familyId],
    queryFn: () =>
      api
        .get('/admin/career/levels', {
          query: { family_id: familyId || undefined },
          schema: listOf(gradeLevelsSchema),
        }),
  });

export const useCompetencies = (familyId: string, gradeId: string) =>
  useQuery({
    queryKey: [KEY, 'competencies', familyId, gradeId],
    enabled: Boolean(familyId && gradeId),
    queryFn: () =>
      api
        .get('/admin/career/competencies', {
          query: { family_id: familyId, grade_id: gradeId },
          schema: listOf(competencySchema),
        }),
  });

export const useLevelNotes = (familyId: string) =>
  useQuery({
    queryKey: [KEY, 'notes', familyId],
    enabled: Boolean(familyId),
    queryFn: () =>
      api.get('/admin/career/level-notes', { query: { family_id: familyId }, schema: listOf(levelNoteSchema) }),
  });

function useInvalidate() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: [KEY] });
}

export function useFamilyMutations() {
  const done = useInvalidate();
  return {
    save: useMutation({
      mutationFn: ({ id, body }: { id?: string | undefined; body: Record<string, unknown> }) =>
        id
          ? api.patch(`/admin/career/families/${enc(id)}`, body, { idempotencyKey: newKey() })
          : api.post('/admin/career/families', body, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
    remove: useMutation({
      mutationFn: (id: string) => api.delete(`/admin/career/families/${enc(id)}`),
      onSuccess: done,
    }),
  };
}

export function useLevelMutations() {
  const done = useInvalidate();
  return {
    save: useMutation({
      mutationFn: ({ id, body }: { id?: string | undefined; body: Record<string, unknown> }) =>
        id
          ? api.patch(`/admin/career/levels/${enc(id)}`, body, { idempotencyKey: newKey() })
          : api.post('/admin/career/levels', body, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
  };
}

export function useCompetencyMutations() {
  const done = useInvalidate();
  return {
    save: useMutation({
      mutationFn: ({ id, body }: { id?: string | undefined; body: Record<string, unknown> }) =>
        id
          ? api.patch(`/admin/career/competencies/${enc(id)}`, body, { idempotencyKey: newKey() })
          : api.post('/admin/career/competencies', body, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
    remove: useMutation({
      mutationFn: (id: string) => api.delete(`/admin/career/competencies/${enc(id)}`),
      onSuccess: done,
    }),
  };
}

export function useSaveLevelNote() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: (body: { family_id: string; level_id: string; note: string }) =>
      api.put('/admin/career/level-notes', body, { idempotencyKey: newKey() }),
    onSuccess: done,
  });
}

// ---- admin: people, coverage, one person ----

export interface CareerPeopleFilters {
  q: string;
  entity: string;
  unmapped: boolean;
  page: number;
}

export const useCareerPeople = (f: CareerPeopleFilters) =>
  useQuery({
    queryKey: [KEY, 'people', f],
    placeholderData: keepPreviousData,
    queryFn: () =>
      api.get('/admin/career/people', {
        query: {
          q: f.q || undefined,
          entity: f.entity || undefined,
          unmapped: f.unmapped ? true : undefined,
          page: f.page > 1 ? f.page : undefined,
        },
        schema: pagedOf(careerPersonSchema),
      }),
  });

export function useMapToLadder() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: (body: { employee_ids: string[]; family_id: string; level_id: string }) =>
      api.post('/admin/career/map', body, { idempotencyKey: newKey(), schema: oneOf(mapResponseSchema) }),
    onSuccess: done,
  });
}

export const useCoverage = (entity: string) =>
  useQuery({
    queryKey: [KEY, 'coverage', entity],
    queryFn: () =>
      api
        .get('/admin/career/coverage', { query: { entity: entity || undefined }, schema: listOf(coverageSchema) }),
  });

export const usePersonCareer = (id: string) =>
  useQuery({
    queryKey: [KEY, 'admin-person', id],
    queryFn: () => api.get(`/admin/career/employees/${enc(id)}`, { schema: oneOf(careerSchema) }),
  });

// ---- employee ----

export const useMyCareer = () =>
  useQuery({
    queryKey: [KEY, 'me'],
    queryFn: () => api.get('/me/career', { schema: oneOf(careerSchema) }),
  });

// ---- manager ----

export const useTeamCareer = (enabled = true) =>
  useQuery({
    queryKey: [KEY, 'team'],
    enabled,
    retry: false,
    queryFn: () => api.get('/team/career', { schema: listOf(teamMemberSchema) }),
  });

export const useTeamMemberCareer = (id: string | null) =>
  useQuery({
    queryKey: [KEY, 'team-member', id],
    enabled: Boolean(id),
    queryFn: () => api.get(`/team/career/${enc(id ?? '')}`, { schema: oneOf(careerSchema) }),
  });

// ---- plan actions, shared by employee and manager ----

export type PlanScope = { kind: 'me' } | { kind: 'team'; employeeId: string };

export const goalBody = (v: {
  title: string;
  description: string;
  target_date: string;
  status?: string;
  course_id: string;
  perf_goal_id: string;
}) => ({
  title: v.title,
  description: v.description,
  target_date: v.target_date || null,
  ...(v.status ? { status: v.status } : {}),
  course_id: v.course_id || null,
  perf_goal_id: v.perf_goal_id || null,
});

export function usePlanActions(scope: PlanScope) {
  const done = useInvalidate();
  const base = scope.kind === 'me' ? '/me/career/plan' : `/team/career/${enc(scope.employeeId)}/plan`;
  return {
    createPlan: useMutation({
      // Active from the start: only an active plan gets a quarterly check-in, and nothing in the UI moves a draft to active.
      mutationFn: () => api.post('/me/career/plan', { status: 'active' }, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
    activatePlan: useMutation({
      mutationFn: () => api.patch('/me/career/plan', { status: 'active' }, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
    saveGoal: useMutation({
      mutationFn: ({ id, body }: { id?: string | undefined; body: Record<string, unknown> }) =>
        id
          ? api.patch(`/me/career/plan/goals/${enc(id)}`, body, { idempotencyKey: newKey() })
          : api.post(`${base}/goals`, body, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
    removeGoal: useMutation({
      mutationFn: (id: string) => api.delete(`/me/career/plan/goals/${enc(id)}`),
      onSuccess: done,
    }),
    agreeGoal: useMutation({
      mutationFn: (id: string) =>
        api.post(`${base}/goals/${enc(id)}/agree`, {}, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
    comment: useMutation({
      mutationFn: ({ id, body }: { id: string; body: string }) =>
        api.post(`${base}/goals/${enc(id)}/comments`, { body }, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
  };
}

// ---- quarterly check-ins and the plan due date ----

export type CheckinScope = PlanScope | { kind: 'hr'; employeeId: string };

const checkinsPath = (s: CheckinScope) =>
  s.kind === 'me'
    ? '/me/career/checkins'
    : s.kind === 'team'
      ? `/team/career/${enc(s.employeeId)}/checkins`
      : `/admin/career/employees/${enc(s.employeeId)}/checkins`;

/** Check-ins newest first. The first row is the current quarter, and its id may be null until someone confirms. */
export const useCheckins = (scope: CheckinScope, enabled = true) =>
  useQuery({
    queryKey: [KEY, 'checkins', scope],
    enabled,
    queryFn: () => api.get(checkinsPath(scope), { schema: listOf(checkinSchema) }),
  });

/** Confirm one quarter as the employee, the manager or HR. The note is optional. */
export function useConfirmCheckin(scope: CheckinScope) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: ({ period, note }: { period: string; note: string }) => {
      const path =
        scope.kind === 'me'
          ? `/me/career/plan/checkins/${enc(period)}/confirm`
          : scope.kind === 'team'
            ? `/team/career/${enc(scope.employeeId)}/plan/checkins/${enc(period)}/confirm`
            : `/admin/career/employees/${enc(scope.employeeId)}/checkins/${enc(period)}/hr-confirm`;
      return api.post(path, note ? { note } : {}, { idempotencyKey: newKey(), schema: oneOf(checkinSchema) });
    },
    onSuccess: done,
  });
}

export const useCareerSettings = () =>
  useQuery({
    queryKey: [KEY, 'settings'],
    queryFn: () => api.get('/admin/career/settings', { schema: oneOf(careerSettingsSchema) }),
  });

export function useSaveCareerSettings() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: (body: { plan_due_date: string | null }) =>
      api.put('/admin/career/settings', body, { idempotencyKey: newKey() }),
    onSuccess: done,
  });
}
