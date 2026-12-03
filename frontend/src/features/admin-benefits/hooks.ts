'use client';

import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { ApiError } from '@/lib/errors';
import { newKey } from '@/features/workflow/util';
import { useAction } from '@/features/workflow/hooks';
import {
  enrolmentList,
  openEnrolmentResponse,
  planList,
  planResponse,
  premiumResponse,
  providerList,
} from './schemas';

export const benefitKeys = {
  plans: ['benefits', 'plans'] as const,
  providers: ['benefits', 'providers'] as const,
  enrolments: (p: object) => ['benefits', 'enrolments', p] as const,
  premiums: ['benefits', 'premiums'] as const,
  open: ['benefits', 'open-enrolment'] as const,
};

export const usePlans = () =>
  useQuery({
    queryKey: benefitKeys.plans,
    queryFn: () => api.get('/admin/benefits/plans', { schema: planList }),
  });

export const useProviders = () =>
  useQuery({
    queryKey: benefitKeys.providers,
    queryFn: () => api.get('/admin/benefits/providers', { schema: providerList }),
  });

export const useEnrolments = (p: { q?: string; plan?: string; status?: string }) =>
  useQuery({
    queryKey: benefitKeys.enrolments(p),
    queryFn: () =>
      api.get('/admin/benefits/enrolments', { query: { ...p, limit: 200 }, schema: enrolmentList }),
  });

export const usePremiums = () =>
  useQuery({
    queryKey: benefitKeys.premiums,
    queryFn: () => api.get('/admin/benefits/premiums', { schema: premiumResponse }),
  });

/** The contract only defines POST for open enrolment; a GET that is missing means none is open. */
export const useOpenEnrolment = () =>
  useQuery({
    queryKey: benefitKeys.open,
    retry: false,
    queryFn: async () => {
      try {
        return await api.get('/admin/benefits/open-enrolment', { schema: openEnrolmentResponse });
      } catch (e) {
        if (e instanceof ApiError && [404, 405].includes(e.status)) return null;
        throw e;
      }
    },
  });

export const useSavePlan = (id?: string) =>
  useAction({
    mutationFn: (body: Record<string, unknown>) =>
      id
        ? api.patch(`/admin/benefits/plans/${id}`, body, { idempotencyKey: newKey(), schema: planResponse })
        : api.post('/admin/benefits/plans', body, { idempotencyKey: newKey(), schema: planResponse }),
    invalidate: [benefitKeys.plans, ['benefits', 'premiums']],
    success: id ? 'Plan updated' : 'Plan added',
    errorTitle: 'Could not save the plan',
    silentError: true,
  });

export const useSaveProvider = () =>
  useAction({
    mutationFn: (body: Record<string, unknown>) =>
      api.post('/admin/benefits/providers', body, { idempotencyKey: newKey() }),
    invalidate: [benefitKeys.providers],
    success: 'Provider added',
    errorTitle: 'Could not save the provider',
    silentError: true,
  });

export const useStartOpenEnrolment = () =>
  useAction({
    mutationFn: (body: Record<string, unknown>) =>
      api.post('/admin/benefits/open-enrolment', body, { idempotencyKey: newKey() }),
    invalidate: [benefitKeys.open, ['benefits', 'enrolments']],
    success: 'Open enrolment started',
    errorTitle: 'Could not start open enrolment',
    silentError: true,
  });
