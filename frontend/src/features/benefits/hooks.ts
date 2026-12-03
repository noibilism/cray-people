'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey } from '@/features/selfservice/common';
import { benefitsSchema, dependantSchema, type DependantForm } from './schemas';

export const useBenefits = () =>
  useQuery({
    queryKey: ['benefits', 'me'],
    queryFn: () => api.get('/me/benefits', { schema: oneOf(benefitsSchema) }),
  });

export const useDependants = () =>
  useQuery({
    queryKey: ['benefits', 'dependants'],
    queryFn: () => api.get('/me/dependants', { schema: listOf(dependantSchema) }),
  });

export function useAddDependant() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (form: DependantForm) => api.post('/me/dependants', form, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['benefits'] }),
  });
}

export function useRemoveDependant() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.delete(`/me/dependants/${id}`),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['benefits'] }),
  });
}

export function useEnrol() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { plan_id: string; dependant_ids: string[] }) =>
      api.post('/me/benefits/enrol', body, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['benefits'] }),
  });
}
