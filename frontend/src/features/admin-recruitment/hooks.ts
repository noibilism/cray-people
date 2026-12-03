'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useToast } from '@/components/ui/Toast';
import { errorMessage } from '@/lib/errors';
import { newKey } from '@/features/workflow/util';
import { useAction } from '@/features/workflow/hooks';
import {
  applicationDetailResponse,
  applicationList,
  compareList,
  funnelResponse,
  vacancyList,
  vacancyResponse,
  type Application,
} from './schemas';

const BASE = '/admin/recruitment';
export const recruitKeys = {
  all: ['recruit'] as const,
  vacancies: ['recruit', 'vacancies'] as const,
  apps: (vacancy: string) => ['recruit', 'apps', vacancy] as const,
  app: (id: string) => ['recruit', 'app', id] as const,
  funnel: (vacancy: string) => ['recruit', 'funnel', vacancy] as const,
};

export const useVacancies = () =>
  useQuery({
    queryKey: recruitKeys.vacancies,
    queryFn: () => api.get(`${BASE}/vacancies`, { query: { limit: 100 }, schema: vacancyList }),
  });

export const useApplications = (vacancy: string) =>
  useQuery({
    queryKey: recruitKeys.apps(vacancy),
    queryFn: () =>
      api.get(`${BASE}/applications`, { query: { vacancy, limit: 200 }, schema: applicationList }),
  });

export const useApplication = (id: string | null) =>
  useQuery({
    queryKey: recruitKeys.app(id ?? ''),
    enabled: Boolean(id),
    queryFn: () => api.get(`${BASE}/applications/${id}`, { schema: applicationDetailResponse }),
  });

export const useFunnel = (vacancy: string) =>
  useQuery({
    queryKey: recruitKeys.funnel(vacancy),
    queryFn: () => api.get(`${BASE}/funnel`, { query: { vacancy }, schema: funnelResponse }),
  });

export const useCompare = (ids: string[], enabled: boolean) =>
  useQuery({
    queryKey: ['recruit', 'compare', ids],
    enabled: enabled && ids.length >= 2,
    queryFn: () => api.get(`${BASE}/compare`, { query: { ids: ids.join(',') }, schema: compareList }),
  });

export const useSaveVacancy = (id?: string) =>
  useAction({
    mutationFn: (body: Record<string, unknown>) =>
      id
        ? api.patch(`${BASE}/vacancies/${id}`, body, { idempotencyKey: newKey(), schema: vacancyResponse })
        : api.post(`${BASE}/vacancies`, body, { idempotencyKey: newKey(), schema: vacancyResponse }),
    invalidate: [recruitKeys.vacancies],
    success: id ? 'Vacancy updated' : 'Vacancy saved as a draft',
    errorTitle: 'Could not save the vacancy',
    silentError: true,
  });

export const useVacancyAction = (kind: 'publish' | 'close') =>
  useAction({
    mutationFn: (id: string) =>
      api.post(`${BASE}/vacancies/${id}/${kind}`, undefined, { idempotencyKey: newKey() }),
    invalidate: [recruitKeys.vacancies, ['recruit', 'funnel']],
    success: kind === 'publish' ? 'Vacancy published' : 'Vacancy closed',
    errorTitle: kind === 'publish' ? 'Could not publish' : 'Could not close the vacancy',
  });

/** Moves a candidate. The board updates at once and rolls back through a refetch if the server refuses. */
export function useMoveStage() {
  const qc = useQueryClient();
  const toast = useToast();
  return useMutation({
    mutationFn: (v: { id: string; stage: string }) =>
      api.post(`${BASE}/applications/${v.id}/move`, { stage: v.stage }, { idempotencyKey: newKey() }),
    onMutate: (v) => {
      qc.setQueriesData<{ data: Application[]; page: unknown }>({ queryKey: ['recruit', 'apps'] }, (old) =>
        old ? { ...old, data: old.data.map((a) => (a.id === v.id ? { ...a, stage: v.stage } : a)) } : old,
      );
      qc.setQueryData<{ stage: string } | undefined>(recruitKeys.app(v.id), (old) =>
        old ? { ...old, stage: v.stage } : old,
      );
    },
    onError: (e) => toast.error('Could not move the candidate', errorMessage(e)),
    onSettled: () => qc.invalidateQueries({ queryKey: recruitKeys.all }),
  });
}

const useSubAction = (id: string, path: string, success: string, errorTitle: string) =>
  useAction({
    mutationFn: (body: Record<string, unknown>) =>
      api.post(`${BASE}/applications/${id}/${path}`, body, { idempotencyKey: newKey() }),
    invalidate: [recruitKeys.app(id), ['recruit', 'apps']],
    success,
    errorTitle,
    silentError: true,
  });

export const useAddNote = (id: string) => useSubAction(id, 'notes', 'Note added', 'Could not add the note');
export const useAddScorecard = (id: string) =>
  useSubAction(id, 'scorecards', 'Scorecard saved', 'Could not save the scorecard');
export const useScheduleInterview = (id: string) =>
  useSubAction(id, 'interviews', 'Interview scheduled', 'Could not schedule');
export const useSendOffer = (id: string) =>
  useSubAction(id, 'offer', 'Offer recorded', 'Could not record the offer');

export const useHire = () =>
  useAction({
    mutationFn: (v: { id: string; start_date: string; entity: string }) =>
      api.post(
        `${BASE}/applications/${v.id}/hire`,
        { start_date: v.start_date, entity: v.entity },
        { idempotencyKey: newKey() },
      ),
    invalidate: [recruitKeys.all],
    success: 'Hired. The employee record and onboarding checklist are created.',
    errorTitle: 'Could not hire',
    silentError: true,
  });
