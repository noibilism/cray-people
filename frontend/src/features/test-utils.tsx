import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactElement, ReactNode } from 'react';
import { vi } from 'vitest';
import { ToastProvider } from '@/components/ui/Toast';
import { SessionProvider } from '@/lib/auth/context';
import { ACCOUNTS } from '@/mocks/data';

/** Mutable stand-in for next/navigation, shared by view tests. */
export const nav = {
  push: vi.fn(),
  replace: vi.fn(),
  params: new URLSearchParams(),
  pathname: '/',
};

export const navigationMock = {
  useRouter: () => ({
    push: nav.push,
    replace: nav.replace,
    back: vi.fn(),
    prefetch: vi.fn(),
    refresh: vi.fn(),
  }),
  useSearchParams: () => nav.params,
  usePathname: () => nav.pathname,
};

export function resetNav(search = '', pathname = '/') {
  nav.push.mockReset();
  nav.replace.mockReset();
  nav.params = new URLSearchParams(search);
  nav.pathname = pathname;
}

export function Providers({ children }: { children: ReactNode }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const session = ACCOUNTS.find((a) => a.key === 'tunde')?.session ?? null;
  return (
    <QueryClientProvider client={client}>
      <SessionProvider initial={session}>
        <ToastProvider>{children}</ToastProvider>
      </SessionProvider>
    </QueryClientProvider>
  );
}

export const renderWithProviders = (ui: ReactElement) => render(ui, { wrapper: Providers });
