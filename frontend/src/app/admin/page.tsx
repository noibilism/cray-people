import { DashboardView } from '@/components/admin/dashboard/DashboardView';
import { dashboardSchema } from '@/features/dashboard/schemas';
import { ENTITY_OPTIONS_KEY, parseEntityOptions } from '@/features/refs/entities';
import { oneOf } from '@/lib/schemas';
import { Prefetched } from '@/lib/server/prefetch';

export const metadata = { title: 'Dashboard' };

const dashboard = oneOf(dashboardSchema);

// Same defaults as DashboardView (entity: all, year to date, departments grouped at the top level) so the server data lands under the client's query key.
const yearStart = () => `${new Date().getFullYear()}-01-01`;
const today = () => new Date().toISOString().slice(0, 10);

export default function Page() {
  const from = yearStart();
  const to = today();
  return (
    <Prefetched
      entries={[
        {
          key: ['admin', 'dashboard', { entity: '', from, to, deptLevel: 1 }],
          path: `/admin/dashboard?from=${from}&to=${to}&dept_level=1`,
          parse: (j) => dashboard.parse(j),
        },
        // Without the entity list the filter bar re-wraps when the select fills in (layout shift).
        { key: [...ENTITY_OPTIONS_KEY], path: '/admin/entities?limit=100', parse: parseEntityOptions },
      ]}
    >
      <DashboardView />
    </Prefetched>
  );
}
