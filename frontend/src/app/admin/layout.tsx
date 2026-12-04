import type { ReactNode } from 'react';
import { AdminShell } from '@/components/admin/AdminShell';
import { Forbidden } from '@/components/auth/Forbidden';
import { hasAdminPermission } from '@/lib/auth/permissions';
import { SessionProvider } from '@/lib/auth/context';
import { requireSession } from '@/lib/server/guards';

export const metadata = { title: { default: 'Admin', template: '%s | Admin | Happy People' } };

export default async function AdminLayout({ children }: { children: ReactNode }) {
  const session = await requireSession();
  if (!hasAdminPermission(session.permissions)) return <Forbidden />;
  return (
    <SessionProvider initial={session}>
      <AdminShell>{children}</AdminShell>
    </SessionProvider>
  );
}
