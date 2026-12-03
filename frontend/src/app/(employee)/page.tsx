import { HomeView } from '@/components/employee/intranet/HomeView';
import { feedPageSchema, widgetsSchema } from '@/features/intranet/schemas';
import { onboardingSchema } from '@/features/onboarding/schemas';
import { policyPageSchema } from '@/features/policies/schemas';
import { oneOf } from '@/lib/schemas';
import { Prefetched } from '@/lib/server/prefetch';

export const metadata = { title: 'Home' };

const widgets = oneOf(widgetsSchema);

export default function Page() {
  return (
    <Prefetched
      entries={[
        {
          key: ['feed', { kind: 'all', limit: 10 }],
          path: '/feed?limit=10',
          parse: (j) => feedPageSchema.parse(j),
          infinite: true,
        },
        { key: ['feed', 'widgets'], path: '/feed/widgets', parse: (j) => widgets.parse(j) },
        { key: ['me', 'onboarding'], path: '/me/onboarding', parse: (j) => onboardingSchema.parse(j) },
        {
          key: ['policies', 'list', { q: '', category: '' }],
          path: '/policies?limit=100',
          parse: (j) => policyPageSchema.parse(j),
        },
      ]}
    >
      <HomeView />
    </Prefetched>
  );
}
