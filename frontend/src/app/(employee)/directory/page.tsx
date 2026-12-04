import { Suspense } from 'react';
import { DirectoryView } from '@/components/employee/directory/DirectoryView';
import { SkeletonRows } from '@/components/ui/Skeleton';

export const metadata = { title: 'Directory' };

// Not server-prefetched on purpose: 50 rows in the HTML make hydration (TBT) worse than fetching after first paint.
export default function Page() {
  return (
    <Suspense fallback={<SkeletonRows rows={6} />}>
      <DirectoryView />
    </Suspense>
  );
}
