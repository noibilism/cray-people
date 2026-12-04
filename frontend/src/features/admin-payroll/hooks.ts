'use client';

import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { newKey } from '@/features/workflow/util';
import { useAction } from '@/features/workflow/hooks';
import {
  configList,
  entityList,
  lineList,
  peopleList,
  profileList,
  runList,
  runResponse,
  statutoryResponse,
  varianceList,
  type FileKind,
} from './schemas';

export const payrollKeys = {
  all: ['payroll'] as const,
  runs: (p: object) => ['payroll', 'runs', p] as const,
  run: (id: string) => ['payroll', 'run', id] as const,
  lines: (id: string, q: string) => ['payroll', 'lines', id, q] as const,
  variance: (id: string) => ['payroll', 'variance', id] as const,
  config: (kind: string) => ['payroll', 'config', kind] as const,
  statutory: ['payroll', 'statutory'] as const,
  profiles: (q: string) => ['payroll', 'profiles', q] as const,
};

export function useRuns(params: { year?: string; status?: string; entity?: string }) {
  return useQuery({
    queryKey: payrollKeys.runs(params),
    queryFn: () => api.get('/admin/payroll/runs', { query: { ...params, limit: 100 }, schema: runList }),
  });
}

export function useRun(id: string) {
  return useQuery({
    queryKey: payrollKeys.run(id),
    queryFn: () => api.get(`/admin/payroll/runs/${id}`, { schema: runResponse }),
  });
}

export function useRunLines(id: string, q: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: payrollKeys.lines(id, q),
    enabled,
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      api.get(`/admin/payroll/runs/${id}/lines`, {
        query: { q, cursor: pageParam, limit: 50 },
        schema: lineList,
      }),
    getNextPageParam: (last) => last.page.next_cursor || undefined,
  });
}

export function useVariance(id: string, enabled: boolean) {
  return useQuery({
    queryKey: payrollKeys.variance(id),
    enabled,
    queryFn: () => api.get(`/admin/payroll/runs/${id}/variance`, { schema: varianceList }),
  });
}

export function useConfigList(kind: string) {
  return useQuery({
    queryKey: payrollKeys.config(kind),
    queryFn: () => api.get(`/admin/payroll/${kind}`, { schema: configList }),
  });
}

export function useStatutory() {
  return useQuery({
    queryKey: payrollKeys.statutory,
    queryFn: () => api.get('/admin/payroll/statutory-config', { schema: statutoryResponse }),
  });
}

export function useEntities() {
  return useQuery({
    queryKey: ['admin', 'entities'],
    staleTime: 300_000,
    queryFn: () => api.get('/admin/entities', { schema: entityList }),
  });
}

export function usePeopleSearch(q: string) {
  return useQuery({
    queryKey: ['admin', 'people-search', q],
    enabled: q.trim().length >= 2,
    queryFn: () => api.get('/admin/people', { query: { q, limit: 8 }, schema: peopleList }),
  });
}

export function useCreateRun(onCreated: (id: string) => void) {
  return useAction({
    mutationFn: (v: { entity: string; period: string; pay_group: string }) =>
      api.post('/admin/payroll/runs', v, { idempotencyKey: newKey(), schema: runResponse }),
    invalidate: [payrollKeys.all],
    success: 'Payroll run created',
    errorTitle: 'Could not create the run',
    silentError: true,
    onDone: (r) => onCreated(r.id),
  });
}

type Step = 'calculate' | 'submit' | 'approve' | 'reject' | 'pay' | 'reverse';
const DONE: Record<Step, string> = {
  calculate: 'Payroll calculated',
  submit: 'Submitted for approval',
  approve: 'Run approved',
  reject: 'Run rejected',
  pay: 'Payment sent',
  reverse: 'Run reversed',
};
const FAIL: Record<Step, string> = {
  calculate: 'Could not calculate',
  submit: 'Could not submit',
  approve: 'Could not approve',
  reject: 'Could not reject',
  pay: 'Could not pay',
  reverse: 'Could not reverse',
};

export interface StepBody {
  reason?: string;
  /** Approve only: the approver has reviewed the bank exceptions of the run. */
  acknowledge_exceptions?: boolean;
  note?: string;
}

/** Pay answers with the run; a partial payout means lines are held for a bank account that is not effective yet. */
function paySuccess(r: unknown): string {
  const run = (r && typeof r === 'object' && 'data' in r ? (r as { data: unknown }).data : r) as {
    payout_status?: string;
  } | null;
  return run?.payout_status === 'partial' ? 'Payment sent, some lines held' : DONE.pay;
}

/** One mutation per lifecycle step. Each press mints its own idempotency key. */
export function useRunStep(
  id: string,
  step: Step,
  opts: { silentError?: boolean; onDone?: () => void } = {},
) {
  return useAction<StepBody | undefined>({
    mutationFn: (body) => api.post(`/admin/payroll/runs/${id}/${step}`, body, { idempotencyKey: newKey() }),
    invalidate: [payrollKeys.all],
    success: step === 'pay' ? paySuccess : DONE[step],
    errorTitle: FAIL[step],
    silentError: opts.silentError,
    onDone: opts.onDone,
  });
}

export function useProfiles(q: string, enabled = true) {
  return useInfiniteQuery({
    queryKey: payrollKeys.profiles(q),
    enabled,
    initialPageParam: 1,
    queryFn: ({ pageParam }) =>
      api.get('/admin/payroll/profiles', { query: { q, page: pageParam, limit: 50 }, schema: profileList }),
    getNextPageParam: (last, all) => {
      const loaded = all.reduce((n, p) => n + p.data.length, 0);
      return last.data.length > 0 && loaded < (last.page.total ?? 0) ? all.length + 1 : undefined;
    },
  });
}

export function useAddInput(id: string) {
  return useAction({
    mutationFn: (v: {
      employee_id: string;
      kind: 'addition' | 'deduction';
      label: string;
      amount_minor: number;
    }) => api.post(`/admin/payroll/runs/${id}/inputs`, v, { idempotencyKey: newKey() }),
    invalidate: [payrollKeys.run(id)],
    success: 'Input added',
    errorTitle: 'Could not add the input',
    silentError: true,
  });
}

export function useSaveConfig(kind: string) {
  return useAction({
    mutationFn: (body: Record<string, unknown>) =>
      api.post(`/admin/payroll/${kind}`, body, { idempotencyKey: newKey() }),
    invalidate: [payrollKeys.config(kind)],
    success: 'Saved',
    errorTitle: 'Could not save',
    silentError: true,
  });
}

export async function fetchRunFile(id: string, kind: FileKind): Promise<Blob> {
  return api.get<Blob>(`/admin/payroll/runs/${id}/files/${kind}`, { responseType: 'blob' });
}
