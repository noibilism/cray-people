'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Icon } from '@/components/ui/Icon';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { useToast } from '@/components/ui/Toast';
import { authApi } from '@/lib/auth/actions';
import { errorMessage } from '@/lib/errors';
import { formatDateTime, formatRelative } from '@/lib/format';

export function SessionsList() {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: ['auth', 'sessions'], queryFn: authApi.sessions });
  const revoke = useMutation({
    mutationFn: authApi.revokeSession,
    onSuccess: () => {
      toast.success('Session signed out');
      qc.invalidateQueries({ queryKey: ['auth', 'sessions'] });
    },
    onError: (e) => toast.error('Could not sign out that session', errorMessage(e)),
  });

  if (q.isLoading) return <SkeletonRows rows={3} />;
  if (q.isError) return <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />;
  const items = q.data ?? [];
  if (items.length === 0) return <EmptyState icon="lock" title="No active sessions" />;

  return (
    <ul className="divide-y divide-soft" aria-label="Active sessions">
      {items.map((s) => (
        <li key={s.id} data-testid="row-session" className="flex flex-wrap items-center gap-4 py-4">
          <span className="flex h-10 w-10 flex-none items-center justify-center rounded-full bg-tint text-royal">
            <Icon name={/mobile|android|iphone/i.test(s.user_agent ?? s.device ?? '') ? 'phone' : 'laptop'} />
          </span>
          <div className="min-w-0 flex-1">
            <p className="flex items-center gap-2 text-sm font-bold">
              {s.device ?? s.user_agent ?? 'Unknown device'}
              {s.current ? <Chip kind="good">Current session</Chip> : null}
            </p>
            <p className="text-[13px] text-muted">
              {[s.ip, s.location].filter(Boolean).join(' · ') || 'Unknown location'} · Signed in{' '}
              {formatDateTime(s.created_at)}
              {s.last_seen_at ? ` · Last active ${formatRelative(s.last_seen_at)}` : ''}
            </p>
          </div>
          {!s.current ? (
            <Button
              variant="outline"
              size="sm"
              loading={revoke.isPending && revoke.variables === s.id}
              onClick={() => revoke.mutate(s.id)}
            >
              Sign out
            </Button>
          ) : null}
        </li>
      ))}
    </ul>
  );
}
