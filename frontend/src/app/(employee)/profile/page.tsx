import { Suspense } from 'react';
import { ProfileView } from '@/components/employee/profile/ProfileView';
import { SkeletonRows } from '@/components/ui/Skeleton';

export const metadata = { title: 'My profile' };

export default function Page() {
  return (
    <Suspense fallback={<SkeletonRows rows={6} />}>
      <ProfileView />
    </Suspense>
  );
}
