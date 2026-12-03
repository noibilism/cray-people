'use client';

import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useSession } from '@/lib/auth/context';
import { ApiError } from '@/lib/errors';

/**
 * Managers see an approvals tab. The session flag is a hint only; the API is the gate, so we probe the
 * team endpoint: a 403 means "not a manager" and the tab stays hidden.
 */
export function useIsManager(probePath: string, scope: string): boolean {
  const { session } = useSession();
  const hint = session?.user.is_manager;
  const q = useQuery({
    queryKey: [scope, 'is-manager', probePath],
    enabled: hint !== false,
    retry: false,
    staleTime: 5 * 60_000,
    queryFn: async () => {
      try {
        await api.get(probePath, { query: { limit: 1 } });
        return true;
      } catch (e) {
        if (e instanceof ApiError && (e.status === 403 || e.status === 404)) return false;
        throw e;
      }
    },
  });
  if (hint === false) return false;
  return q.data === true;
}
