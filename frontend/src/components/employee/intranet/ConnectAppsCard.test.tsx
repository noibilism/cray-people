import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderView } from '@/components/employee/selfservice/test-utils';
import { appLinkingHandlers, resetAppLinkingMock } from '@/mocks/modules/app-linking';
import { setupMockApi } from '@/test/msw';
import { ConnectAppsCard } from './HomeWidgets';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => {
  resetAppLinkingMock();
  server.use(...appLinkingHandlers);
});

describe('ConnectAppsCard', () => {
  it('prompts with progress and links to My apps', async () => {
    renderView(<ConnectAppsCard />);
    const card = await screen.findByTestId('connect-apps-card');
    expect(card).toHaveTextContent('Connect your apps');
    expect(card).toHaveTextContent('2 of 4 connected');
    expect(screen.getByRole('link', { name: 'Connect apps' })).toHaveAttribute('href', '/apps');
  });

  it('is hidden when everything is connected or the call fails', async () => {
    server.use(
      http.get('*/api/v1/me/apps', () =>
        HttpResponse.json({ data: [{ provider: 'slack', name: 'Slack', available: true, link_mode: 'email', state: 'active', external_id: 'a@b.c' }] }),
      ),
    );
    const { unmount } = renderView(<ConnectAppsCard />);
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.queryByTestId('connect-apps-card')).toBeNull();
    unmount();
    server.use(http.get('*/api/v1/me/apps', () => HttpResponse.json({ error: { code: 'internal', message: 'x', details: {} } }, { status: 500 })));
    renderView(<ConnectAppsCard />);
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.queryByTestId('connect-apps-card')).toBeNull();
  });
});
