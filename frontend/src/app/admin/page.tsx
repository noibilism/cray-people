import { DashboardView } from '@/components/admin/dashboard/DashboardView';
import { dashboardSchema, entityRefSchema } from '@/features/dashboard/schemas';
import { listOf } from '@/features/common';
import { oneOf } from '@/lib/schemas';
import { Prefetched } from '@/lib/server/prefetch';

export const metadata = { title: 'Dashboard' };

const dashboard = oneOf(dashboardSchema);
const entities = listOf(entityRefSchema);

// Same defaults as DashboardView (entity: all, year to date) so the server data lands under the client's query key.
const yearStart = () => `${new Date().getFullYear()}-01-01`;
const today = () => new Date().toISOString().slice(0, 10);

export default function Page() {
  const from = yearStart();
  const to = today();
  return (
    <Prefetched
      entries={[
        {
          key: ['admin', 'dashboard', { entity: '', from, to }],
          path: `/admin/dashboard?from=${from}&to=${to}`,
          parse: (j) => dashboard.parse(j),
        },
        // Without the entity list the filter bar re-wraps when the select fills in (layout shift).
        { key: ['admin', 'entities'], path: '/admin/entities?limit=100', parse: (j) => entities.parse(j) },
      ]}
    >
      <DashboardView />
    </Prefetched>
  );
}
