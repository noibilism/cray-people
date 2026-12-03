import { Suspense } from 'react';
import { DirectoryView } from '@/components/employee/directory/DirectoryView';
import { SkeletonRows } from '@/components/ui/Skeleton';

export const metadata = { title: 'Directory' };

export default function Page() {
  return (
    <Suspense fallback={<SkeletonRows rows={6} />}>
      <DirectoryView />
    </Suspense>
  );
}
