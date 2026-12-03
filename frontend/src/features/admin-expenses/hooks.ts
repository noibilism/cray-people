'use client';

import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { newKey } from '@/features/workflow/util';
import { useAction } from '@/features/workflow/hooks';
import { categoryList, expenseList, policyResponse, statsResponse, type ExpensePolicy } from './schemas';

export const expenseKeys = {
  all: ['admin-expenses'] as const,
  list: (p: object) => ['admin-expenses', 'list', p] as const,
  stats: ['admin-expenses', 'stats'] as const,
  policy: ['admin-expenses', 'policy'] as const,
  categories: ['admin-expenses', 'categories'] as const,
};

export function useAdminExpenses(p: { status: string; flag: string; entity: string; q: string }) {
  return useInfiniteQuery({
    queryKey: expenseKeys.list(p),
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      api.get('/admin/expenses', { query: { ...p, cursor: pageParam, limit: 25 }, schema: expenseList }),
    getNextPageParam: (last) => last.page.next_cursor || undefined,
  });
}

export const useExpenseStats = () =>
  useQuery({
    queryKey: expenseKeys.stats,
    queryFn: () => api.get('/admin/expenses/stats', { schema: statsResponse }),
  });

export const useExpensePolicy = () =>
  useQuery({
    queryKey: expenseKeys.policy,
    queryFn: () => api.get('/admin/expenses/policy', { schema: policyResponse }),
  });

export const useExpenseCategories = () =>
  useQuery({
    queryKey: expenseKeys.categories,
    queryFn: () => api.get('/admin/expenses/categories', { schema: categoryList }),
  });

export const useApproveExpense = () =>
  useAction({
    mutationFn: (id: string) =>
      api.post(`/admin/expenses/${id}/approve`, undefined, { idempotencyKey: newKey() }),
    invalidate: [expenseKeys.all],
    success: 'Claim approved',
    errorTitle: 'Could not approve the claim',
  });

export const useRejectExpense = () =>
  useAction({
    mutationFn: (v: { id: string; reason: string }) =>
      api.post(`/admin/expenses/${v.id}/reject`, { reason: v.reason }, { idempotencyKey: newKey() }),
    invalidate: [expenseKeys.all],
    success: 'Claim rejected',
    errorTitle: 'Could not reject the claim',
    silentError: true,
  });

export const useRequestInfo = () =>
  useAction({
    mutationFn: (v: { id: string; message: string }) =>
      api.post(`/admin/expenses/${v.id}/request-info`, { message: v.message }, { idempotencyKey: newKey() }),
    invalidate: [expenseKeys.all],
    success: 'Sent back to the employee',
    errorTitle: 'Could not request more information',
    silentError: true,
  });

export const useBatchPay = () =>
  useAction({
    mutationFn: (ids: string[]) =>
      api.post('/admin/expenses/batch-pay', { ids }, { idempotencyKey: newKey() }),
    invalidate: [expenseKeys.all],
    success: (_r, ids) => `Paying ${ids.length} claim${ids.length === 1 ? '' : 's'}`,
    errorTitle: 'Could not pay the claims',
    silentError: true,
  });

export const useSavePolicy = () =>
  useAction({
    mutationFn: (body: Partial<ExpensePolicy>) =>
      api.patch('/admin/expenses/policy', body, { idempotencyKey: newKey() }),
    invalidate: [expenseKeys.policy],
    success: 'Policy limits saved',
    errorTitle: 'Could not save the policy',
    silentError: true,
  });

export const useAddCategory = () =>
  useAction({
    mutationFn: (body: Record<string, unknown>) =>
      api.post('/admin/expenses/categories', body, { idempotencyKey: newKey() }),
    invalidate: [expenseKeys.categories, expenseKeys.policy],
    success: 'Category added',
    errorTitle: 'Could not add the category',
    silentError: true,
  });
