'use client';

import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { isApiError } from '@/lib/errors';
import { api } from '@/lib/api';
import { newKey } from '@/features/workflow/util';
import { useAction } from '@/features/workflow/hooks';
import {
  configList,
  entityList,
  lineList,
  payScaleList,
  payComponentList,
  payComponentResponse,
  payScaleResponse,
  peopleList,
  profileList,
  profileResponse,
  resolveResponse,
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
  profile: (employee: string) => ['payroll', 'profile', employee] as const,
  scales: ['payroll', 'pay-scales'] as const,
  resolve: (p: object) => ['payroll', 'resolve', p] as const,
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

/** Pay structures: what each level earns, globally or per department. */
export function usePayScales(enabled = true) {
  return useQuery({
    queryKey: payrollKeys.scales,
    enabled,
    queryFn: () => api.get('/admin/payroll/pay-scales', { schema: payScaleList }),
  });
}

export function useCreatePayScale(onDone?: () => void) {
  return useAction<
    { grade: string; department: string; currency: string; lines: LineBody[]; structure?: string },
    unknown
  >({
    mutationFn: (v) =>
      api.post('/admin/payroll/pay-scales', v, { idempotencyKey: newKey(), schema: payScaleResponse }),
    invalidate: [payrollKeys.scales],
    success: 'Pay structure added',
    errorTitle: 'Could not add the pay structure',
    silentError: true,
    ...(onDone ? { onDone } : {}),
  });
}

export function usePatchPayScale(id: string, onDone?: () => void) {
  return useAction<{ gross_minor?: number; lines?: LineBody[]; status?: 'active' | 'archived' }, unknown>({
    mutationFn: (v) => api.patch(`/admin/payroll/pay-scales/${id}`, v, { schema: payScaleResponse }),
    invalidate: [payrollKeys.scales],
    success: 'Pay structure updated',
    errorTitle: 'Could not update the pay structure',
    silentError: true,
    ...(onDone ? { onDone } : {}),
  });
}

/** The pay structure that matches an employee, or one for a level and department chosen on a form. */
export function useResolvedPay(
  p: { employee_id?: string; entity_id?: string; grade_id?: string; department_id?: string },
  enabled = true,
) {
  const query = Object.fromEntries(Object.entries(p).filter(([, v]) => Boolean(v)));
  const ready = Boolean(query.employee_id) || Boolean(query.entity_id);
  return useQuery({
    queryKey: payrollKeys.resolve(query),
    enabled: enabled && ready,
    queryFn: () => api.get('/admin/payroll/pay-scales/resolve', { query, schema: resolveResponse }),
  });
}

/** An employee's own pay profile (salary included): only for people who hold payroll:read. */
export function useEmployeePay(employeeId: string, enabled: boolean) {
  return useQuery({
    queryKey: payrollKeys.profile(employeeId),
    enabled,
    retry: false,
    queryFn: async () => {
      try {
        return await api.get(`/admin/payroll/profiles/${employeeId}`, { schema: profileResponse });
      } catch (e) {
        if (isApiError(e) && e.status === 404) return null;
        throw e;
      }
    },
  });
}

export function useSetEmployeePay(employeeId: string, onDone?: () => void) {
  const qc = useQueryClient();
  return useAction<{ gross_minor?: number; lines?: LineBody[]; apply_scale?: boolean }, unknown>({
    mutationFn: (v) =>
      api.put(`/admin/payroll/profiles/${employeeId}`, v, { idempotencyKey: newKey(), schema: profileResponse }),
    invalidate: [payrollKeys.profile(employeeId), ['people']],
    success: 'Pay saved',
    errorTitle: 'Could not save pay',
    silentError: true,
    onDone: () => {
      void qc.invalidateQueries({ queryKey: payrollKeys.all });
      onDone?.();
    },
  });
}

/** Set or clear one employee's pension override. An empty body clears it. */
export function useSetPension(employeeId: string, onDone?: () => void) {
  const qc = useQueryClient();
  return useAction<{ employee_bp?: number; employer_bp?: number; opt_out?: boolean; reason?: string }, unknown>({
    mutationFn: (v) =>
      api.put(`/admin/payroll/profiles/${employeeId}/pension`, v, { idempotencyKey: newKey(), schema: profileResponse }),
    invalidate: [payrollKeys.profile(employeeId)],
    success: 'Pension saved',
    errorTitle: 'Could not save pension',
    silentError: true,
    onDone: () => {
      void qc.invalidateQueries({ queryKey: payrollKeys.all });
      onDone?.();
    },
  });
}

/** Used right after an employee is created, when the id is not known to a hook yet. */
export function putEmployeePay(employeeId: string, body: { gross_minor?: number; lines?: LineBody[]; apply_scale?: boolean }) {
  return api.put(`/admin/payroll/profiles/${employeeId}`, body, { idempotencyKey: newKey(), schema: profileResponse });
}

export type LineBody = { component: string; amount_minor: number; percent_bp: number };

export function useComponents(status: 'active' | 'archived' = 'active', enabled = true) {
  return useQuery({
    enabled,
    queryKey: [...payrollKeys.all, 'components', status],
    queryFn: () => api.get('/admin/payroll/components', { query: { status }, schema: payComponentList }),
  });
}

export type ComponentBody = {
  code?: string;
  name?: string;
  kind?: 'earning' | 'deduction';
  calc?: 'fixed' | 'percent_basic' | 'percent_gross';
  default_minor?: number;
  default_bp?: number;
  is_basic?: boolean;
  taxable?: boolean;
  pensionable?: boolean;
  pre_tax?: boolean;
  prorate?: boolean;
  entity?: string;
  status?: 'active' | 'archived';
};

export function useCreateComponent(onDone?: () => void) {
  return useAction<ComponentBody, unknown>({
    mutationFn: (v) => api.post('/admin/payroll/components', v, { idempotencyKey: newKey(), schema: payComponentResponse }),
    invalidate: [[...payrollKeys.all, 'components']],
    success: 'Component added',
    errorTitle: 'Could not add the component',
    silentError: true,
    ...(onDone ? { onDone } : {}),
  });
}

export function usePatchComponent(id: string, onDone?: () => void) {
  return useAction<ComponentBody, unknown>({
    mutationFn: (v) => api.patch(`/admin/payroll/components/${id}`, v, { schema: payComponentResponse }),
    invalidate: [[...payrollKeys.all, 'components']],
    success: 'Component updated',
    errorTitle: 'Could not update the component',
    silentError: true,
    ...(onDone ? { onDone } : {}),
  });
}

export function useAddStandardComponents() {
  return useAction<undefined, unknown>({
    mutationFn: () => api.post('/admin/payroll/components/standard', {}, { idempotencyKey: newKey() }),
    invalidate: [[...payrollKeys.all, 'components']],
    success: 'Standard components added',
    errorTitle: 'Could not add the standard components',
  });
}
