'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey } from '@/features/selfservice/common';
import { z } from 'zod';
import { expenseSchema, policySchema } from './schemas';

const createdSchema = z.object({
  id: z.string(),
  flags: z.array(z.string()).nullish(),
  policy_message: z.string().nullish(),
});

export const useExpenses = () =>
  useQuery({
    queryKey: ['expenses', 'mine'],
    queryFn: () => api.get('/me/expenses', { query: { limit: 100 }, schema: listOf(expenseSchema) }),
  });

export const useExpense = (id: string | null) =>
  useQuery({
    queryKey: ['expenses', 'detail', id],
    enabled: Boolean(id),
    queryFn: () => api.get(`/me/expenses/${id}`, { schema: oneOf(expenseSchema) }),
  });

export const useExpensePolicy = () =>
  useQuery({
    queryKey: ['expenses', 'policy'],
    queryFn: () => api.get('/expense-policy', { schema: oneOf(policySchema) }),
    staleTime: 10 * 60_000,
    retry: 1,
  });

export const useTeamExpenses = (enabled: boolean) =>
  useQuery({
    queryKey: ['expenses', 'team'],
    enabled,
    queryFn: () => api.get('/team/expenses', { query: { status: 'submitted' }, schema: listOf(expenseSchema) }),
  });

interface CreateInput {
  body: Record<string, unknown>;
  receipt: File | null;
  submit: boolean;
}

/** Create the claim, attach the receipt, then submit. A failure after create leaves a saved draft. */
export function useCreateExpense() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ body, receipt, submit }: CreateInput) => {
      const created = await api.post('/me/expenses', body, {
        schema: oneOf(createdSchema),
        idempotencyKey: newKey(),
      });
      const id = created.id;
      const steps: string[] = [];
      if (receipt) {
        const fd = new FormData();
        fd.append('file', receipt);
        try {
          await api.post(`/me/expenses/${id}/receipts`, undefined, { formData: fd });
        } catch (e) {
          throw Object.assign(e instanceof Error ? e : new Error('Receipt upload failed'), {
            savedDraftId: id,
            step: 'receipt',
          });
        }
        steps.push('receipt');
      }
      if (submit) {
        try {
          await api.post(`/me/expenses/${id}/submit`, undefined, { idempotencyKey: newKey() });
        } catch (e) {
          throw Object.assign(e instanceof Error ? e : new Error('Submit failed'), {
            savedDraftId: id,
            step: 'submit',
          });
        }
      }
      return { id, steps, flags: created.flags ?? [], policyMessage: created.policy_message ?? null };
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: ['expenses'] }),
  });
}

const act = (verb: 'submit' | 'withdraw') =>
  function useAction() {
    const qc = useQueryClient();
    return useMutation({
      mutationFn: (id: string) =>
        api.post(`/me/expenses/${id}/${verb}`, undefined, { idempotencyKey: newKey() }),
      onSuccess: () => void qc.invalidateQueries({ queryKey: ['expenses'] }),
    });
  };
export const useSubmitExpense = act('submit');
export const useWithdrawExpense = act('withdraw');

export function useDecideExpense() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, action, reason }: { id: string; action: 'approve' | 'reject'; reason?: string }) =>
      api.post(`/team/expenses/${id}/${action}`, reason ? { reason } : undefined, {
        idempotencyKey: newKey(),
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['expenses'] }),
  });
}
