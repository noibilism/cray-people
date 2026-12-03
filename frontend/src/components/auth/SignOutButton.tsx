'use client';

import { useState, type ReactNode } from 'react';
import { authApi, platformAuthApi } from '@/lib/auth/actions';
import { cn } from '@/lib/cn';
import { Icon } from '@/components/ui/Icon';

export function SignOutButton({
  realm = 'tenant',
  className,
  children,
  testId,
}: {
  realm?: 'tenant' | 'platform';
  className?: string;
  testId?: string;
  children?: ReactNode;
}) {
  const [busy, setBusy] = useState(false);
  return (
    <button
      type="button"
      role={testId ? 'menuitem' : undefined}
      data-testid={testId}
      disabled={busy}
      onClick={async () => {
        setBusy(true);
        try {
          await (realm === 'platform' ? platformAuthApi.logout() : authApi.logout());
        } catch {
          /* cookies are cleared server-side; navigate regardless */
        }
        window.location.assign(realm === 'platform' ? '/platform/login' : '/login');
      }}
      className={cn('inline-flex items-center gap-2 font-bold disabled:opacity-60', className)}
    >
      {children ?? (
        <>
          <Icon name="logout" size={16} />
          Sign out
        </>
      )}
    </button>
  );
}
