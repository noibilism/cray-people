'use client';

import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { directoryPageSchema, directoryPersonSchema, orgChartSchema } from './schemas';

export interface DirectoryParams {
  q: string;
  entity: string;
  dept: string;
  location: string;
  /** A department filter also matches its sub departments (the API default). */
  includeDescendants?: boolean;
}

export function useDirectory(p: DirectoryParams, limit = 50) {
  return useInfiniteQuery({
    queryKey: ['directory', p, limit],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      api.get('/directory', {
        query: {
          q: p.q.trim() || undefined,
          entity: p.entity || undefined,
          dept: p.dept || undefined,
          include_descendants: p.dept ? (p.includeDescendants ?? true) : undefined,
          location: p.location || undefined,
          limit,
          cursor: pageParam,
        },
        schema: directoryPageSchema,
      }),
    getNextPageParam: (last) => last.page.next_cursor ?? undefined,
  });
}

export function usePerson(id: string | null) {
  return useQuery({
    queryKey: ['directory', 'person', id],
    enabled: Boolean(id),
    queryFn: () =>
      api.get(`/directory/${encodeURIComponent(id as string)}`, { schema: oneOf(directoryPersonSchema) }),
  });
}

export function useOrgChart(root?: string | null, enabled = true) {
  return useQuery({
    queryKey: ['directory', 'org-chart', root ?? 'root'],
    enabled,
    queryFn: () => api.get('/org-chart', { query: { root: root ?? undefined }, schema: orgChartSchema }),
  });
}
