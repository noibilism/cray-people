'use client';

import { useMutation, useQueryClient, type QueryKey } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useToast } from '@/components/ui/Toast';
import { errorMessage } from '@/lib/errors';
import { useSession } from '@/lib/auth/context';

export function useDebouncedValue<T>(value: T, ms = 300): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return v;
}

interface ActionOptions<V, R> {
  mutationFn: (v: V) => Promise<R>;
  invalidate?: QueryKey[];
  success?: string | ((r: R, v: V) => string);
  errorTitle: string;
  /** Skip the error toast when the caller shows the error inside a form. */
  silentError?: boolean;
  onDone?: (r: R, v: V) => void;
}

/** Mutation with toast feedback and query invalidation. */
export function useAction<V = void, R = unknown>(o: ActionOptions<V, R>) {
  const qc = useQueryClient();
  const toast = useToast();
  return useMutation<R, unknown, V>({
    mutationFn: o.mutationFn,
    onSuccess: async (r, v) => {
      await Promise.all((o.invalidate ?? []).map((k) => qc.invalidateQueries({ queryKey: k })));
      if (o.success) toast.success(typeof o.success === 'function' ? o.success(r, v) : o.success);
      o.onDone?.(r, v);
    },
    onError: (e) => {
      if (!o.silentError) toast.error(o.errorTitle, errorMessage(e));
    },
  });
}

/** Default currency for money inputs: first of the data, else the tenant default, else USD. */
export function useDefaultCurrency(fromData?: string | null): string {
  const { session } = useSession();
  return fromData || session?.tenant.default_currency || 'USD';
}
