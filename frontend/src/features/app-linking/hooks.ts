'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey } from '@/features/selfservice/common';
import {
  coverageSchema,
  linkExistingSchema,
  linkInvitesSchema,
  myAppSchema,
  personAccountSchema,
} from './schemas';

// ---- employee ----
export const useMyApps = () =>
  useQuery({
    queryKey: ['me', 'apps'],
    queryFn: () => api.get('/me/apps', { schema: listOf(myAppSchema) }),
  });

export function useLinkMyApp() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ provider, handle }: { provider: string; handle?: string }) =>
      api.post(`/me/apps/${encodeURIComponent(provider)}/link`, handle ? { handle } : {}, {
        idempotencyKey: newKey(),
        schema: oneOf(myAppSchema),
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['me', 'apps'] }),
  });
}

// ---- admin ----
export const useCoverage = () =>
  useQuery({
    queryKey: ['integrations', 'coverage'],
    queryFn: () => api.get('/admin/integrations/coverage', { schema: listOf(coverageSchema) }),
  });

export interface LinkExistingInput {
  providers?: string[];
  employee_ids?: string[];
  dry_run: boolean;
  /** Cursor from a run that ran out of time (`nextAfter`). */
  after?: string;
}

export function useLinkExisting() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: LinkExistingInput) =>
      api.post('/admin/integrations/link-existing', body, {
        idempotencyKey: newKey(),
        schema: linkExistingSchema,
      }),
    onSuccess: (_d, v) => {
      if (!v.dry_run) void qc.invalidateQueries({ queryKey: ['integrations'] });
    },
  });
}

export function useLinkInvites() {
  return useMutation({
    mutationFn: (body: { employee_ids?: string[] }) =>
      api.post('/admin/integrations/link-invites', body, {
        idempotencyKey: newKey(),
        schema: oneOf(linkInvitesSchema),
      }),
  });
}

export const usePersonAccounts = (personId: string, pollMs: number | false = false) =>
  useQuery({
    queryKey: ['people', personId, 'accounts'],
    queryFn: () =>
      api.get(`/admin/people/${encodeURIComponent(personId)}/accounts`, { schema: listOf(personAccountSchema) }),
    refetchInterval: pollMs,
  });

export function useAccountMutations(personId?: string) {
  const qc = useQueryClient();
  const done = () => {
    void qc.invalidateQueries({ queryKey: ['integrations'] });
    if (personId) void qc.invalidateQueries({ queryKey: ['people', personId, 'accounts'] });
  };
  return {
    disable: useMutation({
      mutationFn: ({
        personId: pid,
        provider,
        reason,
      }: {
        personId: string;
        provider: string;
        /** Required by the server for someone who is not leaving. */
        reason?: string;
      }) =>
        api.post(
          `/admin/people/${encodeURIComponent(pid)}/accounts/${encodeURIComponent(provider)}/disable`,
          reason ? { confirm: true, reason } : { confirm: true },
          { idempotencyKey: newKey() },
        ),
      onSuccess: done,
    }),
    decide: useMutation({
      // Confirming sends back the username that was shown, so the server can tell it did not change meanwhile.
      mutationFn: ({ id, decision, handle }: { id: string; decision: 'confirm' | 'reject'; handle?: string }) =>
        api.post(`/admin/integrations/accounts/${encodeURIComponent(id)}/${decision}`, decision === 'confirm' ? { handle } : {}, {
          idempotencyKey: newKey(),
        }),
      onSuccess: done,
    }),
  };
}
