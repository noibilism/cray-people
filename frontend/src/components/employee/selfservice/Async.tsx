'use client';

import type { UseQueryResult } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { ErrorState, SkeletonRows } from '@/components/ui';
import { errorMessage, isApiError } from '@/lib/errors';

/** Loading, error and data states for a query. Empty handling stays with the caller. */
export function Async<T>({
  query,
  rows = 4,
  children,
}: {
  query: Pick<UseQueryResult<T>, 'data' | 'isPending' | 'isError' | 'error' | 'refetch'>;
  rows?: number;
  children: (data: T) => ReactNode;
}) {
  if (query.isPending) return <SkeletonRows rows={rows} />;
  if (query.isError || query.data === undefined) {
    const e = query.error;
    return (
      <ErrorState
        message={errorMessage(e)}
        requestId={isApiError(e) ? e.requestId : undefined}
        onRetry={() => void query.refetch()}
      />
    );
  }
  return <>{children(query.data)}</>;
}
