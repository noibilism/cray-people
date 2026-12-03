import type { ReactNode } from 'react';
import { EmployeeShell } from '@/components/employee/EmployeeShell';
import { SessionProvider } from '@/lib/auth/context';
import { requireSession } from '@/lib/server/guards';

export default async function EmployeeLayout({ children }: { children: ReactNode }) {
  const session = await requireSession();
  return (
    <SessionProvider initial={session}>
      <EmployeeShell>{children}</EmployeeShell>
    </SessionProvider>
  );
}
