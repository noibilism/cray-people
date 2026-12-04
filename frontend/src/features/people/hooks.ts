'use client';

import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { idem, listOf, str } from '../common';
import {
  changeRequestSchema,
  importSummarySchema,
  inviteLinkSchema,
  personDetailSchema,
  personSchema,
  bankSchema,
  loginUserSchema,
  refItemSchema,
  revealSchema,
  workEmailSuggestionSchema,
  type Person,
} from './schemas';

export interface PeopleFilters {
  q: string;
  entity: string;
  status: string;
  country: string;
  /** Department id. Rolls up to its sub departments unless `includeDescendants` is false. */
  department?: string | undefined;
  includeDescendants?: boolean | undefined;
  cursor?: string | undefined;
  page?: number;
}

const toQuery = (f: PeopleFilters) => ({
  q: f.q || undefined,
  entity: f.entity || undefined,
  status: f.status || undefined,
  country: f.country || undefined,
  department: f.department || undefined,
  include_descendants: f.department ? (f.includeDescendants ?? true) : undefined,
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

/** Asks for free work email addresses built from the name, checked in HR and in Google Workspace. */
export function useSuggestWorkEmail() {
  return useMutation({
    mutationFn: (body: { first_name: string; last_name: string }) =>
      api.post('/admin/people/work-email/suggest', body, { schema: oneOf(workEmailSuggestionSchema) }),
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

/** PATCH /admin/people/{id}/profile without a hook, for forms that save it right after creating the person. */
export function saveProfileNow(id: string, body: Record<string, unknown>) {
  return api.patch(`/admin/people/${pid(id)}/profile`, body, { idempotencyKey: idem() });
}

export function useAddDependant(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (body: Record<string, unknown>) => api.post(`/admin/people/${pid(id)}/dependants`, body, { idempotencyKey: idem() }),
    onSuccess: refresh,
  });
}

export function useRemoveDependant(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (depId: string) => api.delete(`/admin/people/${pid(id)}/dependants/${encodeURIComponent(depId)}`),
    onSuccess: refresh,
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

// ---------- record tab writes ----------

/** Every write on the record refreshes the detail view and the list behind it. */
function useRefreshPerson(id: string) {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: ['admin', 'people'] });
    void qc.invalidateQueries({ queryKey: ['admin', 'people', 'detail', id] });
  };
}

const pid = (id: string) => encodeURIComponent(id);

/** PATCH /admin/people/{id}/profile: legal name, address, emergency contact, date of birth, national id, tax id, pension pin. */
export function useSaveProfile(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (body: Record<string, unknown>) => api.patch(`/admin/people/${pid(id)}/profile`, body, { idempotencyKey: idem() }),
    onSuccess: refresh,
  });
}

/** PUT /admin/people/{id}/bank. The API checks the account name and holds the account for 3 working days. */
export function useSaveBank(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (body: Record<string, unknown>) => api.put(`/admin/people/${pid(id)}/bank`, body, { schema: oneOf(bankSchema), idempotencyKey: idem() }),
    onSuccess: refresh,
  });
}

export function useUploadPersonDocument(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (v: { file: File; type: string; name: string; expires_at: string }) => {
      const fd = new FormData();
      fd.append('file', v.file);
      fd.append('type', v.type);
      if (v.name.trim()) fd.append('name', v.name.trim());
      if (v.expires_at) fd.append('expires_at', v.expires_at);
      return api.post(`/admin/people/${pid(id)}/documents`, undefined, { formData: fd });
    },
    onSuccess: refresh,
  });
}

export function useDocumentAction(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (v: { docId: string; action: 'verify' | 'reject' | 'delete'; reason?: string }) => {
      const base = `/admin/people/${pid(id)}/documents/${encodeURIComponent(v.docId)}`;
      if (v.action === 'delete') return api.delete(base);
      return api.post(`${base}/${v.action}`, v.action === 'reject' ? { reason: v.reason } : undefined, { idempotencyKey: idem() });
    },
    onSuccess: refresh,
  });
}

export function useDownloadPersonDocument(id: string) {
  return useMutation({
    mutationFn: async (v: { docId: string; filename: string }) => {
      const blob = await api.get<Blob>(`/admin/people/${pid(id)}/documents/${encodeURIComponent(v.docId)}/download`, { responseType: 'blob' });
      await downloadBlob(blob, v.filename);
    },
  });
}

export function useAddHistoryNote(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (body: { note: string; effective?: string }) => api.post(`/admin/people/${pid(id)}/history`, body, { idempotencyKey: idem() }),
    onSuccess: refresh,
  });
}

/** Login roles and status come from the settings endpoints (need `settings`). */
export function useLoginUser(userId: string | null | undefined, email: string | null | undefined, enabled: boolean) {
  return useQuery({
    queryKey: ['admin', 'users', 'login', userId ?? ''],
    enabled: enabled && Boolean(userId && email),
    queryFn: () => api.get('/admin/users', { query: { q: email ?? undefined, limit: 50 }, schema: listOf(loginUserSchema) }),
    select: (r) => r.data.find((u) => u.id === userId) ?? null,
  });
}

export function useSetLoginStatus(id: string) {
  const qc = useQueryClient();
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (v: { userId: string; status: 'active' | 'disabled' }) =>
      api.patch(`/admin/users/${encodeURIComponent(v.userId)}`, { status: v.status }, { idempotencyKey: idem() }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin', 'users'] });
      refresh();
    },
  });
}

export function useSetLoginRoles(id: string) {
  const qc = useQueryClient();
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (v: { userId: string; roles: string[] }) =>
      api.post(`/admin/users/${encodeURIComponent(v.userId)}/roles`, { roles: v.roles.map((role) => ({ role })) }, { idempotencyKey: idem() }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin', 'users'] });
      void qc.invalidateQueries({ queryKey: ['admin', 'roles'] });
      refresh();
    },
  });
}

/** Everyone who can be a manager (the API caps a page at 100, so follow the cursor; 1000 people at most). */
export function useManagerOptions(enabled: boolean) {
  return useQuery({
    queryKey: ['admin', 'people', 'managers'],
    enabled,
    staleTime: 60_000,
    queryFn: async () => {
      const out: Person[] = [];
      let cursor: string | undefined;
      for (let i = 0; i < 10; i++) {
        const r = await api.get('/admin/people', { query: { limit: 100, sort: 'name', cursor }, schema: listOf(personSchema) });
        out.push(...r.data);
        cursor = r.page.next_cursor ?? undefined;
        if (!cursor) break;
      }
      return out.filter((p) => !/terminat/i.test(p.status ?? ''));
    },
  });
}

/** Option lists for the other-module forms on the tabs. */
export function useLeaveTypes(enabled: boolean) {
  return useQuery({
    queryKey: ['admin', 'leave', 'types'],
    enabled,
    staleTime: 5 * 60_000,
    queryFn: () => api.get('/admin/leave/types', { schema: listOf(z.object({ code: z.string(), name: z.string(), active: z.boolean().nullish() }).passthrough()) }),
    select: (r) => r.data.filter((t) => t.active !== false),
  });
}

export function useAdjustLeave(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (body: { employee_id: string; type: string; days: number; reason: string }) => api.post('/admin/leave/adjust', body, { idempotencyKey: idem() }),
    onSuccess: refresh,
  });
}

export function useInStockAssets(enabled: boolean) {
  return useQuery({
    queryKey: ['admin', 'assets', 'in-stock'],
    enabled,
    queryFn: () =>
      api.get('/admin/assets', {
        query: { status: 'in_stock', limit: 100 },
        schema: listOf(z.object({ id: z.string(), asset_tag: z.string(), type: str, make: str, model: str }).passthrough()),
      }),
    select: (r) => r.data,
  });
}

export function useAssignAsset(id: string) {
  const qc = useQueryClient();
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (v: { assetId: string; notes: string }) =>
      api.post(`/admin/assets/${encodeURIComponent(v.assetId)}/assign`, { employee_id: id, notes: v.notes || undefined }, { idempotencyKey: idem() }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin', 'assets'] });
      refresh();
    },
  });
}

export function useCourseOptions(enabled: boolean) {
  return useQuery({
    queryKey: ['admin', 'learning', 'course-options'],
    enabled,
    staleTime: 60_000,
    queryFn: () =>
      api.get('/admin/learning/courses', { query: { limit: 100 }, schema: listOf(z.object({ id: z.string(), title: z.string(), status: str }).passthrough()) }),
    select: (r) => r.data.filter((c) => !c.status || /publish/i.test(c.status)),
  });
}

export function useAssignCourse(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (v: { course_id: string; due_date?: string; mandatory: boolean }) =>
      api.post('/admin/learning/assignments', { ...v, target_type: 'person', target_id: id }, { idempotencyKey: idem() }),
    onSuccess: refresh,
  });
}

export function useCancelScheduled(id: string) {
  const refresh = useRefreshPerson(id);
  return useMutation({
    mutationFn: (historyId: string) => api.post(`/admin/people/${pid(id)}/history/${encodeURIComponent(historyId)}/cancel`, undefined, { idempotencyKey: idem() }),
    onSuccess: refresh,
  });
}

/** Clears the three emergency contact fields. */
export function useRemoveEmergencyContact(personId: string) {
  const save = useSaveProfile(personId);
  return () => save.mutateAsync({ emergency_contact_name: '', emergency_contact_relationship: '', emergency_contact_phone: '' });
}
