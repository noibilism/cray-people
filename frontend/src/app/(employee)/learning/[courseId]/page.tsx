import { CourseView } from '@/components/employee/learning/CourseView';
import { courseDetailSchema } from '@/features/learning/schemas';
import { oneOf } from '@/lib/schemas';
import { serverFetch } from '@/lib/server/session';

export const metadata = { title: 'Course' };

export default async function Page({ params }: { params: Promise<{ courseId: string }> }) {
  const { courseId } = await params;
  // Server-render the course so the enrol button and lessons are in the first paint.
  const initial = await serverFetch(`/learning/courses/${encodeURIComponent(courseId)}`, (j) =>
    oneOf(courseDetailSchema).parse(j),
  );
  return <CourseView id={courseId} initial={initial} />;
}
