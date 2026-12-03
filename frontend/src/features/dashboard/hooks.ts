'use client';

import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf } from '../common';
import { dashboardSchema, entityRefSchema } from './schemas';

export interface DashboardFilters {
  entity?: string;
  from?: string;
  to?: string;
}

export function useDashboard(f: DashboardFilters) {
  return useQuery({
    queryKey: ['admin', 'dashboard', f],
    queryFn: () =>
      api.get('/admin/dashboard', {
        query: { entity: f.entity || undefined, from: f.from || undefined, to: f.to || undefined },
        schema: oneOf(dashboardSchema),
      }),
    refetchInterval: 5 * 60_000,
  });
}

export function useEntities() {
  return useQuery({
    queryKey: ['admin', 'entities'],
    queryFn: () => api.get('/admin/entities', { query: { limit: 100 }, schema: listOf(entityRefSchema) }),
    staleTime: 5 * 60_000,
    select: (r) => r.data,
  });
}
