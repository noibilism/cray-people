import 'server-only';
import { dehydrate, HydrationBoundary, QueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { serverFetch } from './session';

export interface PrefetchEntry {
  /** Exactly the key the client hook uses. */
  key: readonly unknown[];
  /** API path (without /api/v1) including the query string the client hook sends. */
  path: string;
  /** Validates and unwraps the JSON; throwing drops the entry and the client fetches as before. */
  parse: (json: unknown) => unknown;
  /** Seed an infinite query (one page). */
  infinite?: boolean;
  /** Follow-up entries that depend on this entry's data (for example the detail of the first list row). */
  then?: (data: unknown) => PrefetchEntry[];
}

/**
 * Fetches the first-paint queries on the server (in parallel) and hands them to the client cache, so the HTML
 * already carries the content (better LCP, no skeleton-to-content layout shift, no post-hydration request waterfall).
 * Any failure falls back to the normal client fetch.
 */
export async function Prefetched({ entries, children }: { entries: PrefetchEntry[]; children: ReactNode }) {
  const qc = new QueryClient();
  const run = async (e: PrefetchEntry): Promise<void> => {
    const data = await serverFetch(e.path, e.parse).catch(() => null);
    if (data == null) return;
    qc.setQueryData(e.key, e.infinite ? { pages: [data], pageParams: [undefined] } : data);
    if (e.then) await Promise.all(e.then(data).map(run));
  };
  await Promise.all(entries.map(run));
  return <HydrationBoundary state={dehydrate(qc)}>{children}</HydrationBoundary>;
}
