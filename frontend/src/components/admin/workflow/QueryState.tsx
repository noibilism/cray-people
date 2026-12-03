'use client';

import type { ReactNode } from 'react';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { ApiError } from '@/lib/errors';
import { errorMessage } from '@/lib/errors';

interface Q {
  isLoading: boolean;
  isError: boolean;
  error: unknown;
  refetch: () => unknown;
}

/** The four states every data view needs: loading, error, empty, data. */
export function QueryState({
  query,
  empty,
  isEmpty,
  rows = 5,
  children,
}: {
  query: Q;
  isEmpty?: boolean;
  empty?: { title: string; description?: ReactNode; action?: ReactNode };
  rows?: number;
  children: ReactNode;
}) {
  if (query.isLoading) return <SkeletonRows rows={rows} />;
  if (query.isError)
    return (
      <ErrorState
        message={errorMessage(query.error)}
        requestId={query.error instanceof ApiError ? query.error.requestId : undefined}
        onRetry={() => query.refetch()}
      />
    );
  if (isEmpty)
    return (
      <EmptyState
        title={empty?.title ?? 'Nothing here yet'}
        description={empty?.description}
        action={empty?.action}
      />
    );
  return <>{children}</>;
}
