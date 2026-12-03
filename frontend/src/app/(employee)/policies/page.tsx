import { Suspense } from 'react';
import { PoliciesView } from '@/components/employee/policies/PoliciesView';
import { SkeletonRows } from '@/components/ui/Skeleton';

export const metadata = { title: 'Policies and docs' };

export default function Page() {
  return (
    <Suspense fallback={<SkeletonRows rows={6} />}>
      <PoliciesView />
    </Suspense>
  );
}
