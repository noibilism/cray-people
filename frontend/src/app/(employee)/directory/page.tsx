import { Suspense } from 'react';
import { DirectoryView } from '@/components/employee/directory/DirectoryView';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { directoryPageSchema } from '@/features/directory/schemas';
import { Prefetched } from '@/lib/server/prefetch';

export const metadata = { title: 'Directory' };

export default function Page() {
  return (
    <Prefetched
      entries={[
        {
          key: ['directory', { q: '', entity: '', dept: '', location: '' }, 50],
          path: '/directory?limit=50',
          parse: (j) => directoryPageSchema.parse(j),
          infinite: true,
        },
      ]}
    >
      <Suspense fallback={<SkeletonRows rows={6} />}>
        <DirectoryView />
      </Suspense>
    </Prefetched>
  );
}
