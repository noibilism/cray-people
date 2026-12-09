'use client';

import Link from 'next/link';
import { PageHeader } from '@/components/ui';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { CareerDetail } from '@/components/career/CareerDetail';
import { usePersonCareer } from '@/features/career/hooks';

/** HR view of one person's career page. HR can record the quarterly check-in. */
export function PersonCareerView({ id }: { id: string }) {
  const q = usePersonCareer(id);
  return (
    <div data-testid="page-admin-person-career" className="space-y-5">
      <PageHeader
        title="Career record"
        description="What the person and their manager see, plus advisory readiness. Nothing here changes pay or title."
        actions={
          <Link href="/admin/career" className="text-sm font-bold text-royal hover:underline" data-testid="link-back-career">
            Back to Career and growth
          </Link>
        }
      />
      <QueryBoundary query={q} rows={5}>
        {(c) => <CareerDetail career={c} viewer="hr" employeeId={id} name={c.name || 'Employee'} />}
      </QueryBoundary>
    </div>
  );
}
