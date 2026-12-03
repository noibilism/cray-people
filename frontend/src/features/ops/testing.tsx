import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, type RenderResult } from '@testing-library/react';
import type { ReactElement } from 'react';
import { ToastProvider } from '@/components/ui';
import { SessionProvider } from '@/lib/auth/context';

export const ALL_PERMS = [
  'performance:manage',
  'learning:manage',
  'surveys:manage',
  'assets:manage',
  'content:manage',
  'integrations:manage',
  'reports:read',
  'audit:read',
  'payroll:read',
  'expenses:read',
];

/** Render with query client, toasts and a session. Pass `permissions` to test gating. */
export function renderAdmin(ui: ReactElement, permissions: string[] = ALL_PERMS): RenderResult {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
  return render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <SessionProvider
          initial={{
            user: { id: 'u1', email: 'a@x.test', name: 'Admin', roles: [] },
            permissions,
            tenant: { id: 't1', slug: 'cray', name: 'Cray' },
          }}
        >
          {ui}
        </SessionProvider>
      </ToastProvider>
    </QueryClientProvider>,
  );
}
