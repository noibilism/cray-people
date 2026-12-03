'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { idem, listOf } from '../common';
import { offboardingSchema, onboardingCaseSchema, onboardingDetailSchema } from './schemas';

export function useOnboardingList() {
  return useQuery({
    queryKey: ['admin', 'lifecycle', 'onboarding'],
    queryFn: () =>
      api.get('/admin/onboarding', { query: { limit: 100 }, schema: listOf(onboardingCaseSchema) }),
    select: (r) => r.data,
  });
}

export function useOnboarding(id: string | null) {
  return useQuery({
    queryKey: ['admin', 'lifecycle', 'onboarding', id],
    enabled: Boolean(id),
    queryFn: () =>
      api.get(`/admin/onboarding/${encodeURIComponent(id ?? '')}`, { schema: oneOf(onboardingDetailSchema) }),
  });
}

export function useCompleteTask(kind: 'onboarding' | 'offboarding', caseId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (taskId: string) =>
      api.post(
        `/admin/${kind}/${encodeURIComponent(caseId)}/tasks/${encodeURIComponent(taskId)}/complete`,
        undefined,
        {
          idempotencyKey: idem(),
        },
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'lifecycle'] }),
  });
}

export function useRetryProvision() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (activityId: string) =>
      api.post(`/admin/integrations/activity/${encodeURIComponent(activityId)}/retry`, undefined, {
        idempotencyKey: idem(),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'lifecycle'] }),
  });
}

export function useOffboarding(id: string) {
  return useQuery({
    queryKey: ['admin', 'lifecycle', 'offboarding', id],
    queryFn: () =>
      api.get(`/admin/offboarding/${encodeURIComponent(id)}`, { schema: oneOf(offboardingSchema) }),
  });
}

export function useStartOffboarding() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { employee_id: string; last_day: string; reason: string }) =>
      api.post('/admin/offboarding', body, {
        idempotencyKey: idem(),
        schema: oneOf(offboardingSchema.pick({ id: true })),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin'] }),
  });
}

export function useRevokeAccess(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      api.post(`/admin/offboarding/${encodeURIComponent(id)}/revoke-access`, undefined, {
        idempotencyKey: idem(),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'lifecycle'] }),
  });
}

export function useReturnAsset(offboardingId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (assetId: string) =>
      api.post(`/admin/assets/${encodeURIComponent(assetId)}/return`, undefined, { idempotencyKey: idem() }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'lifecycle', 'offboarding', offboardingId] }),
  });
}
