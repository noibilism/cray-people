'use client';

import type { ReactNode } from 'react';
import type { UseQueryResult } from '@tanstack/react-query';
import { EmptyState, ErrorState, SkeletonRows } from '@/components/ui';
import type { IconName } from '@/components/ui/Icon';
import { ApiError, errorMessage } from '@/lib/errors';

/** The four states of a data view: loading, error, empty, data. */
export function QueryBoundary<T>({
  query,
  isEmpty,
  empty,
  rows = 5,
  skeleton,
  children,
}: {
  query: Pick<UseQueryResult<T>, 'data' | 'isPending' | 'isError' | 'error' | 'refetch'>;
  isEmpty?: (data: T) => boolean;
  empty?: { title: string; description?: string; icon?: IconName; action?: ReactNode };
  rows?: number;
  skeleton?: ReactNode;
  children: (data: T) => ReactNode;
}) {
  if (query.isPending) return <>{skeleton ?? <SkeletonRows rows={rows} />}</>;
  if (query.isError)
    return (
      <ErrorState
        message={errorMessage(query.error)}
        requestId={query.error instanceof ApiError ? query.error.requestId : undefined}
        onRetry={() => void query.refetch()}
      />
    );
  const data = query.data as T;
  if (isEmpty?.(data) && empty) return <EmptyState {...empty} />;
  return <>{children(data)}</>;
}
