import { PersonCareerView } from '@/components/admin/career/PersonCareerView';

export const metadata = { title: 'Career record' };

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <PersonCareerView id={id} />;
}
