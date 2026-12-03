'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { bareList, idem, listOf } from '../common';
import { permissionSchema, roleSchema, tenantSchema, userSchema, type RefKind } from './schemas';
import { z } from 'zod';

export function useTenantSettings() {
  return useQuery({
    queryKey: ['admin', 'tenant'],
    queryFn: () => api.get('/admin/tenant', { schema: oneOf(tenantSchema) }),
  });
}

export function useUpdateTenant() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.patch('/admin/tenant', body, { idempotencyKey: idem(), schema: oneOf(tenantSchema) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'tenant'] }),
  });
}

const refRow = z.record(z.string(), z.unknown()).and(z.object({ id: z.string() }));
export type RefRow = z.infer<typeof refRow>;

export function useRefList(kind: RefKind, q = '') {
  return useQuery({
    queryKey: ['admin', 'ref', kind, q],
    queryFn: () =>
      api.get(`/admin/${kind}`, { query: { q: q || undefined, limit: 100 }, schema: listOf(refRow) }),
    select: (r) => r.data,
  });
}

export function useSaveRef(kind: RefKind) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id?: string | undefined; body: Record<string, unknown> }) =>
      id
        ? api.patch(`/admin/${kind}/${encodeURIComponent(id)}`, body, { idempotencyKey: idem() })
        : api.post(`/admin/${kind}`, body, { idempotencyKey: idem() }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin', 'ref'] });
      void qc.invalidateQueries({ queryKey: ['admin', 'entities'] });
    },
  });
}

export function useRoles() {
  return useQuery({
    queryKey: ['admin', 'roles'],
    queryFn: () => api.get('/admin/roles', { schema: bareList(roleSchema) }),
  });
}

export function usePermissionCatalogue() {
  return useQuery({
    queryKey: ['admin', 'permissions'],
    queryFn: () => api.get('/admin/permissions', { schema: bareList(permissionSchema) }),
    staleTime: 10 * 60_000,
  });
}

export function useSaveRole() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id?: string | undefined; body: Record<string, unknown> }) =>
      id
        ? api.patch(`/admin/roles/${encodeURIComponent(id)}`, body, { idempotencyKey: idem() })
        : api.post('/admin/roles', body, { idempotencyKey: idem() }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'roles'] }),
  });
}

export function useAdminUsers(f: { q: string; status: string; role: string }) {
  return useQuery({
    queryKey: ['admin', 'users', f],
    queryFn: () =>
      api.get('/admin/users', {
        query: { q: f.q || undefined, status: f.status || undefined, role: f.role || undefined, limit: 100 },
        schema: listOf(userSchema),
      }),
  });
}

export function useUserAction() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, action }: { id: string; action: 'lock' | 'unlock' | 'reset-mfa' | 'resend-invite' }) =>
      api.post(`/admin/users/${encodeURIComponent(id)}/${action}`, undefined, { idempotencyKey: idem() }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'users'] }),
  });
}

export function useSetUserRoles() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, roles }: { id: string; roles: string[] }) =>
      api.post(
        `/admin/users/${encodeURIComponent(id)}/roles`,
        { roles: roles.map((role) => ({ role })) },
        { idempotencyKey: idem() },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['admin', 'users'] });
      void qc.invalidateQueries({ queryKey: ['admin', 'roles'] });
    },
  });
}
