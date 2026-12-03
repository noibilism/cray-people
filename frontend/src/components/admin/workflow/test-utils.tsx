import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement } from 'react';
import { ToastProvider } from '@/components/ui/Toast';
import { SessionProvider } from '@/lib/auth/context';
import type { SessionData } from '@/lib/schemas';

export const adminSession = (over: { id?: string; permissions?: string[] } = {}): SessionData => ({
  user: { id: over.id ?? 'u-admin', email: 'amina@cray.test', name: 'Amina Okafor', roles: ['admin'] },
  permissions: over.permissions ?? ['*'],
  tenant: { id: 't1', slug: 'cray', name: 'Cray', default_currency: 'NGN' },
});

export function renderWithApp(ui: ReactElement, session: SessionData | null = adminSession()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 0 } } });
  return render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <SessionProvider initial={session}>{ui}</SessionProvider>
      </ToastProvider>
    </QueryClientProvider>,
  );
}
