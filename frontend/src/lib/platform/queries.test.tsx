import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { describe, expect, it } from 'vitest';
import { setupMockApi } from '@/test/msw';
import {
  useAudit,
  useHealth,
  useImpersonate,
  usePlans,
  useSavePlan,
  useTenant,
  useTenantAction,
  useTenants,
  useTenantUsage,
  useUpdateTenant,
} from './queries';

setupMockApi();
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider
    client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}
  >
    {children}
  </QueryClientProvider>
);

describe('platform queries', () => {
  it('lists, filters and paginates tenants', async () => {
    const { result } = renderHook(() => useTenants({ q: 'acme', limit: 10 }), { wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data?.data.map((t) => t.slug)).toEqual(['acme']);
    expect(result.current.data?.page.total).toBe(1);
  });
  it('loads one tenant, its usage, plans, audit and health', async () => {
    const t = renderHook(() => useTenant('t-cray'), { wrapper });
    const u = renderHook(() => useTenantUsage('t-cray'), { wrapper });
    const p = renderHook(() => usePlans(), { wrapper });
    const a = renderHook(() => useAudit({ tenant: 't-cray', limit: 5 }), { wrapper });
    const h = renderHook(() => useHealth(), { wrapper });
    await waitFor(() => expect([t, u, p, a, h].every((r) => r.result.current.isSuccess)).toBe(true));
    expect(t.result.current.data?.name).toBe('Cray Group');
    expect(u.result.current.data?.employees).toBe(268);
    expect(p.result.current.data?.data.length).toBeGreaterThan(1);
    expect(a.result.current.data?.data.length).toBeLessThanOrEqual(5);
    expect(h.result.current.data?.db.status).toBe('ok');
  });
  it('reports 404 for unknown tenants', async () => {
    const { result } = renderHook(() => useTenant('nope'), { wrapper });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.error).toMatchObject({ status: 404 });
  });
  it('runs tenant actions, updates, impersonation limits and plan saves', async () => {
    const act = renderHook(() => useTenantAction('t-acme'), { wrapper });
    await act.result.current.mutateAsync({ action: 'suspend', body: { reason: 'test reason' } });
    const upd = renderHook(() => useUpdateTenant('t-acme'), { wrapper });
    const updated = await upd.result.current.mutateAsync({ plan_id: 'enterprise' });
    expect(updated.plan).toBe('enterprise');
    const imp = renderHook(() => useImpersonate('t-acme'), { wrapper });
    await expect(
      imp.result.current.mutateAsync({ reason: 'long enough reason', minutes: 10 }),
    ).rejects.toMatchObject({ status: 403 });
    const impOk = renderHook(() => useImpersonate('t-cray'), { wrapper });
    await expect(
      impOk.result.current.mutateAsync({ reason: 'long enough reason', minutes: 45 }),
    ).rejects.toMatchObject({ isValidation: true });
    const r = await impOk.result.current.mutateAsync({ reason: 'long enough reason', minutes: 15 });
    expect(new Date(r.expires_at).getTime()).toBeGreaterThan(Date.now());
    const save = renderHook(() => useSavePlan(), { wrapper });
    await save.result.current.mutateAsync({ code: 'custom', name: 'Custom' });
    await save.result.current.mutateAsync({ id: 'starter', code: 'starter', name: 'Starter+' });
  });
});
