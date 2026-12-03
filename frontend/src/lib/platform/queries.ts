'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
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

export function useAudit(params: {
  q?: string;
  tenant?: string;
  action?: string;
  page?: number;
  limit?: number;
}) {
  return useQuery({
    queryKey: platformKeys.audit(params),
    queryFn: () => api.get('/platform/audit', { query: { ...params }, schema: pageOf(auditEventSchema) }),
    placeholderData: (prev) => prev,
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

export function useUpdateTenant(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (patch: Record<string, unknown>) =>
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
    mutationFn: (plan: Partial<Plan> & { code: string; name: string }) =>
      plan.id ? api.patch(`/platform/plans/${plan.id}`, plan) : api.post('/platform/plans', plan),
    onSuccess: () => qc.invalidateQueries({ queryKey: platformKeys.plans }),
  });
}
