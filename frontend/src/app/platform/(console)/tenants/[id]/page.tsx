import { Suspense } from 'react';
import { TenantDetail } from '@/components/platform/TenantDetail';

export const metadata = { title: 'Tenant' };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return (
    <Suspense>
      <TenantDetail id={id} />
    </Suspense>
  );
}
