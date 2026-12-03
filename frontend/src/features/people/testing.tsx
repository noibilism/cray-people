import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, type RenderResult } from '@testing-library/react';
import type { ReactElement } from 'react';
import { ToastProvider } from '@/components/ui';
import { SessionProvider } from '@/lib/auth/context';

export const ADMIN_A_PERMS = [
  'dashboard:read',
  'people:read',
  'people:write',
  'people:reveal',
  'payroll:read',
  'lifecycle:manage',
  'integrations:manage',
  'assets:manage',
  'reports:read',
  'settings:manage',
  'settings',
  'people:write',
];

/** Render with query client, toasts and a session. Pass `permissions` to test gating. */
export function renderAdminA(ui: ReactElement, permissions: string[] = ADMIN_A_PERMS): RenderResult {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <SessionProvider
          initial={{
            user: { id: 'u-amina', email: 'a@x.test', name: 'Admin', roles: [] },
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
