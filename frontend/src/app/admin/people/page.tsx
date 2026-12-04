import { PeopleView } from '@/components/admin/people/PeopleView';
import { listOf } from '@/features/common';
import { personSchema } from '@/features/people/schemas';
import { Prefetched } from '@/lib/server/prefetch';

export const metadata = { title: 'People' };

const people = listOf(personSchema);

export default function Page() {
  return (
    <Prefetched
      entries={[
        {
          key: ['admin', 'people', { q: '', entity: '', status: '', country: '' }],
          path: '/admin/people?limit=25',
          parse: (j) => people.parse(j),
        },
      ]}
    >
      <PeopleView />
    </Prefetched>
  );
}
