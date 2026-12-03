import { SurveyForm } from '@/components/employee/surveys/SurveyForm';

export const metadata = { title: 'Survey' };

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <SurveyForm id={id} />;
}
