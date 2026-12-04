import type { ReactNode } from 'react';
import { EmployeeShell } from '@/components/employee/EmployeeShell';
import { notificationSchema } from '@/features/intranet/schemas';
import { SessionProvider } from '@/lib/auth/context';
import { pageOf } from '@/lib/schemas';
import { requireSession } from '@/lib/server/guards';
import { Prefetched } from '@/lib/server/prefetch';

const notifications = pageOf(notificationSchema);

export default async function EmployeeLayout({ children }: { children: ReactNode }) {
  const session = await requireSession();
  return (
    <SessionProvider initial={session}>
      {/* The bell badge is in the first paint on every page; seeding it avoids a post-hydration fetch and re-render. */}
      <Prefetched
        entries={[
          { key: ['me', 'notifications'], path: '/me/notifications', parse: (j) => notifications.parse(j) },
        ]}
      >
        <EmployeeShell>{children}</EmployeeShell>
      </Prefetched>
    </SessionProvider>
  );
}
