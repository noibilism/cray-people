'use client';

import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import {
  auditEventSchema,
  healthSchema,
  impersonationSchema,
  oneOf,
  pageOf,
  planSchema,
  platformTenantSchema,
  tenantUsageSchema,
  limitsToApi,
  type Plan,
} from '@/lib/schemas';

export const platformKeys = {
  tenants: (p?: object) => ['platform', 'tenants', p ?? {}] as const,
  tenant: (id: string) => ['platform', 'tenant', id] as const,
  usage: (id: string) => ['platform', 'tenant', id, 'usage'] as const,
  plans: ['platform', 'plans'] as const,
  audit: (p?: object) => ['platform', 'audit', p ?? {}] as const,
  health: ['platform', 'health'] as const,
};

export interface TenantListParams {
  q?: string;
  status?: string;
  page?: number;
  limit?: number;
}

export function useTenants(params: TenantListParams) {
  return useQuery({
    queryKey: platformKeys.tenants(params),
    queryFn: () =>
      api.get('/platform/tenants', { query: { ...params }, schema: pageOf(platformTenantSchema) }),
    placeholderData: (prev) => prev,
  });
}

export function useTenant(id: string) {
  return useQuery({
    queryKey: platformKeys.tenant(id),
    queryFn: () => api.get(`/platform/tenants/${id}`, { schema: oneOf(platformTenantSchema) }),
  });
}

export function useTenantUsage(id: string) {
  return useQuery({
    queryKey: platformKeys.usage(id),
    queryFn: () => api.get(`/platform/tenants/${id}/usage`, { schema: oneOf(tenantUsageSchema) }),
  });
}

export function usePlans() {
  return useQuery({
    queryKey: platformKeys.plans,
    queryFn: () => api.get('/platform/plans', { schema: pageOf(planSchema) }),
  });
}

export function useAudit(params: { tenant?: string; action?: string; limit?: number }) {
  return useQuery({
    queryKey: platformKeys.audit(params),
    queryFn: () => api.get('/platform/audit', { query: { ...params }, schema: pageOf(auditEventSchema) }),
    placeholderData: (prev) => prev,
  });
}

/** Cursor paged audit (the API pages this log by cursor and filters by `tenant` and `action`). */
export function useAuditPages(params: { tenant?: string; action?: string; limit?: number }) {
  return useInfiniteQuery({
    queryKey: [...platformKeys.audit(params), 'pages'],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      api.get('/platform/audit', {
        query: { ...params, cursor: pageParam },
        schema: pageOf(auditEventSchema),
      }),
    getNextPageParam: (last) => last.page.next_cursor ?? undefined,
  });
}

export function useHealth() {
  return useQuery({
    queryKey: platformKeys.health,
    queryFn: () => api.get('/platform/health', { schema: oneOf(healthSchema) }),
    refetchInterval: 15_000,
  });
}

export type TenantAction = 'suspend' | 'reactivate' | 'schedule-deletion' | 'cancel-deletion';

export function useTenantAction(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ action, body }: { action: TenantAction; body?: Record<string, unknown> }) =>
      api.post(`/platform/tenants/${id}/${action}`, body ?? {}),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['platform', 'tenant', id] });
      qc.invalidateQueries({ queryKey: ['platform', 'tenants'] });
      qc.invalidateQueries({ queryKey: ['platform', 'audit'] });
    },
  });
}

/** PATCH takes `plan_id`, `limits` (API keys), `modules`, `branding`, `name`, `slug`, `country`, `default_currency`. */
export interface TenantPatch {
  name?: string;
  plan_id?: string;
  limits?: Record<string, number>;
  modules?: string[];
  branding?: { logo_url?: string | null; primary_color?: string; accent_color?: string };
}

export function useUpdateTenant(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (patch: TenantPatch) =>
      api.patch(`/platform/tenants/${id}`, patch, { schema: oneOf(platformTenantSchema) }),
    onSuccess: (t) => {
      qc.setQueryData(platformKeys.tenant(id), t);
      qc.invalidateQueries({ queryKey: ['platform', 'tenants'] });
    },
  });
}

export function useImpersonate(id: string) {
  return useMutation({
    mutationFn: (body: { reason: string; minutes: number }) =>
      api.post(`/platform/tenants/${id}/impersonate`, body, { schema: oneOf(impersonationSchema) }),
  });
}

export function useSavePlan() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (plan: Partial<Plan> & { code: string; name: string }) => {
      const limits = limitsToApi(plan);
      // The API plan id is its code; PATCH takes only name, limits, modules and active.
      return plan.id
        ? api.patch(`/platform/plans/${encodeURIComponent(plan.id)}`, {
            name: plan.name,
            limits,
            modules: plan.modules,
            active: plan.active,
          })
        : api.post('/platform/plans', {
            id: plan.code,
            name: plan.name,
            limits,
            modules: plan.modules,
            active: plan.active,
          });
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: platformKeys.plans }),
  });
}
