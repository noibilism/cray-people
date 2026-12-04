'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf, pageOf } from '@/lib/schemas';
import { SENSITIVE_FIELDS, bankSchema, changeRequestSchema, documentSchema, profileSchema } from './schemas';

const list = <T extends z.ZodType>(s: T) => z.union([pageOf(s).transform((p) => p.data), z.array(s)]);

export function useProfile() {
  return useQuery({
    queryKey: ['me', 'profile'],
    queryFn: () => api.get('/me/profile', { schema: oneOf(profileSchema) }),
  });
}
export function useDocuments() {
  return useQuery({
    queryKey: ['me', 'documents'],
    queryFn: () => api.get('/me/documents', { schema: list(documentSchema) }),
  });
}
export function useBank() {
  return useQuery({
    queryKey: ['me', 'bank'],
    queryFn: () =>
      api.get('/me/bank', {
        schema: z.union([z.object({ data: bankSchema }).transform((r) => r.data), bankSchema]),
      }),
  });
}
export function useChangeRequests() {
  return useQuery({
    queryKey: ['me', 'change-requests'],
    queryFn: () => api.get('/me/change-requests', { schema: list(changeRequestSchema) }),
  });
}

/** Sensitive fields become change requests; the rest are patched directly. */
export function useSubmitProfileChanges() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (changes: Record<string, string>) => {
      const direct: Record<string, string> = {};
      const requests: [string, string][] = [];
      for (const [k, v] of Object.entries(changes)) {
        if (SENSITIVE_FIELDS.has(k)) requests.push([k, v]);
        else direct[k] = v;
      }
      if (Object.keys(direct).length) await api.patch('/me/profile', direct);
      for (const [field, value] of requests)
        await api.post('/me/change-requests', { field, value }, { idempotencyKey: crypto.randomUUID() });
      return { requested: requests.length, applied: Object.keys(direct).length };
    },
    onSettled: () => {
      qc.invalidateQueries({ queryKey: ['me', 'profile'] });
      qc.invalidateQueries({ queryKey: ['me', 'change-requests'] });
    },
  });
}

export function useRequestBankChange() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { bank_name: string; account_name: string; account_number: string }) =>
      api.post(
        '/me/change-requests',
        {
          field: 'bank_account',
          value: v.account_number,
          details: { bank_name: v.bank_name, account_name: v.account_name },
        },
        { idempotencyKey: crypto.randomUUID() },
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['me', 'change-requests'] }),
  });
}

/** One change request per edited bio field; HR approves each. Returns the number sent. */
export function useRequestBioChanges() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (changes: Record<string, string>) => {
      let sent = 0;
      for (const [field, value] of Object.entries(changes)) {
        await api.post('/me/change-requests', { field, value }, { idempotencyKey: crypto.randomUUID() });
        sent += 1;
      }
      return sent;
    },
    onSettled: () => {
      qc.invalidateQueries({ queryKey: ['me', 'profile'] });
      qc.invalidateQueries({ queryKey: ['me', 'change-requests'] });
    },
  });
}

export function useUploadDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { file: File; type: string }) => {
      const fd = new FormData();
      fd.append('file', v.file);
      fd.append('type', v.type);
      fd.append('name', v.file.name);
      return api.post('/me/documents', undefined, { formData: fd });
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['me', 'documents'] }),
  });
}
