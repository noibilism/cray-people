'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { onboardingSchema, type Onboarding } from './schemas';

export const ONBOARDING_KEY = ['me', 'onboarding'] as const;

export function useOnboarding() {
  return useQuery({
    queryKey: ONBOARDING_KEY,
    queryFn: () => api.get('/me/onboarding', { schema: onboardingSchema }),
  });
}

export function progressOf(o: Onboarding | undefined) {
  const total = o?.tasks.length ?? 0;
  const done = o?.tasks.filter((t) => t.complete).length ?? 0;
  return { total, done, pct: total === 0 ? 0 : Math.round((done / total) * 100) };
}

export function useCompleteTask(onError?: (e: unknown) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (taskId: string) =>
      api.post<void>(`/me/onboarding/tasks/${encodeURIComponent(taskId)}/complete`, undefined, {
        idempotencyKey: crypto.randomUUID(),
      }),
    onMutate: async (taskId) => {
      await qc.cancelQueries({ queryKey: ONBOARDING_KEY });
      const prev = qc.getQueryData<Onboarding>(ONBOARDING_KEY);
      if (prev)
        qc.setQueryData<Onboarding>(ONBOARDING_KEY, {
          ...prev,
          tasks: prev.tasks.map((t) => (t.id === taskId ? { ...t, complete: true } : t)),
        });
      return { prev };
    },
    onError: (e, _id, ctx) => {
      if (ctx?.prev) qc.setQueryData(ONBOARDING_KEY, ctx.prev);
      onError?.(e);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ONBOARDING_KEY }),
  });
}
