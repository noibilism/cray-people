import type { ReactNode } from 'react';
import { PlatformShell } from '@/components/platform/PlatformShell';
import { PlatformSessionProvider } from '@/lib/auth/platform-context';
import { requirePlatformSession } from '@/lib/server/guards';

export const metadata = { title: { default: 'Platform', template: '%s | Platform | Happy People' } };

export default async function PlatformLayout({ children }: { children: ReactNode }) {
  const { admin } = await requirePlatformSession();
  return (
    <PlatformSessionProvider admin={admin}>
      <PlatformShell>{children}</PlatformShell>
    </PlatformSessionProvider>
  );
}
