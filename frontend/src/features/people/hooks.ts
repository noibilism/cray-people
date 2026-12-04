'use client';

import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { idem, listOf } from '../common';
import {
  changeRequestSchema,
  importSummarySchema,
  inviteLinkSchema,
  personDetailSchema,
  personSchema,
  refItemSchema,
  revealSchema,
} from './schemas';

export interface PeopleFilters {
  q: string;
  entity: string;
  status: string;
  country: string;
  cursor?: string | undefined;
  page?: number;
}

const toQuery = (f: PeopleFilters) => ({
  q: f.q || undefined,
  entity: f.entity || undefined,
  status: f.status || undefined,
  country: f.country || undefined,
  cursor: f.cursor || undefined,
  page: f.page && f.page > 1 ? f.page : undefined,
  limit: 25,
});

export function usePeople(f: PeopleFilters) {
  return useQuery({
    queryKey: ['admin', 'people', f],
    queryFn: () => api.get('/admin/people', { query: toQuery(f), schema: listOf(personSchema) }),
    placeholderData: keepPreviousData,
  });
}

export function usePerson(id: string) {
  return useQuery({
    queryKey: ['admin', 'people', 'detail', id],
    queryFn: () => api.get(`/admin/people/${encodeURIComponent(id)}`, { schema: oneOf(personDetailSchema) }),
  });
}

export function useRefData(kind: 'departments' | 'grades' | 'locations' | 'cost-centres') {
  return useQuery({
    queryKey: ['admin', 'ref', kind],
    queryFn: () => api.get(`/admin/${kind}`, { query: { limit: 100 }, schema: listOf(refItemSchema) }),
    staleTime: 5 * 60_000,
    select: (r) => r.data,
  });
}

export function useCreatePerson() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.post('/admin/people', body, { idempotencyKey: idem(), schema: oneOf(personSchema) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'people'] }),
  });
}

export function useUpdatePerson(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.patch(`/admin/people/${encodeURIComponent(id)}`, body, { idempotencyKey: idem() }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'people'] }),
  });
}

/** Creates the login if missing and rotates the single-use invite link (valid 7 days). */
export function useInvitePerson(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      api.post(`/admin/people/${encodeURIComponent(id)}/invite`, {}, { schema: oneOf(inviteLinkSchema), idempotencyKey: idem() }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'people', 'detail', id] }),
  });
}

export function usePersonAction(id: string, action: 'transfer' | 'promote' | 'terminate') {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.post(`/admin/people/${encodeURIComponent(id)}/${action}`, body, { idempotencyKey: idem() }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin', 'people'] });
      void qc.invalidateQueries({ queryKey: ['admin', 'lifecycle'] });
    },
  });
}

export function useImportPeople() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (file: File) => {
      const fd = new FormData();
      fd.append('file', file);
      return api.post('/admin/people/import', undefined, {
        formData: fd,
        idempotencyKey: idem(),
        schema: oneOf(importSummarySchema),
      });
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'people'] }),
  });
}

export async function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function useExportPeople() {
  return useMutation({
    mutationFn: async (f: { filters: PeopleFilters; ids?: string[] }) => {
      const blob = await api.get<Blob>('/admin/people/export', {
        query: {
          ...toQuery(f.filters),
          limit: undefined,
          page: undefined,
          cursor: undefined,
          ids: f.ids?.join(',') || undefined,
        },
        responseType: 'blob',
      });
      await downloadBlob(blob, `people-${new Date().toISOString().slice(0, 10)}.csv`);
    },
  });
}

/** Sensitive-field reveal. The API audits every call; the value lives only in component state. */
export function useReveal(id: string) {
  return useMutation({
    mutationFn: (body: { field: string; mfa_code: string }) =>
      api.post(`/admin/people/${encodeURIComponent(id)}/reveal`, body, { schema: oneOf(revealSchema) }),
  });
}

export function useChangeRequests(employeeId?: string) {
  return useQuery({
    queryKey: ['admin', 'change-requests', employeeId ?? 'all'],
    queryFn: () =>
      api.get('/admin/change-requests', {
        query: { status: 'pending', employee_id: employeeId || undefined, limit: 50 },
        schema: listOf(changeRequestSchema),
      }),
    select: (r) => r.data,
  });
}

export function useDecideChangeRequest() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, decision, reason }: { id: string; decision: 'approve' | 'reject'; reason?: string }) =>
      api.post(
        `/admin/change-requests/${encodeURIComponent(id)}/${decision}`,
        reason ? { reason } : undefined,
        {
          idempotencyKey: idem(),
        },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin', 'change-requests'] });
      void qc.invalidateQueries({ queryKey: ['admin', 'people'] });
    },
  });
}
