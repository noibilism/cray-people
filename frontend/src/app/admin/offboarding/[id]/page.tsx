import { OffboardingView } from '@/components/admin/lifecycle/OffboardingView';

export const metadata = { title: 'Offboarding case' };

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <OffboardingView id={id} />;
}
