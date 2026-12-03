import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { nav, renderWithProviders, resetNav } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { NotificationsMenu } from './NotificationsMenu';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => resetNav());

const list = (items: unknown[]) =>
  http.get('*/api/v1/me/notifications', () => HttpResponse.json({ data: items, page: {} }));
const now = new Date().toISOString();

describe('NotificationsMenu', () => {
  it('shows unread notifications, marks one read and follows its link', async () => {
    const read = vi.fn();
    server.use(
      list([
        {
          id: 'a',
          title: 'Leave approved',
          body: '14 to 18 Dec',
          href: '/time-off',
          read: false,
          created_at: now,
        },
        { id: 'b', title: 'Old news', read: true, created_at: now, href: 'https://evil.test' },
      ]),
      http.post('*/api/v1/me/notifications/:id/read', ({ params }) => {
        read(params.id);
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<NotificationsMenu />);
    const bell = await screen.findByRole('button', { name: /1 unread/ });
    await user.click(bell);
    const panel = screen.getByTestId('notifications-panel');
    expect(within(panel).getAllByTestId('notification')).toHaveLength(2);
    await user.click(within(panel).getByText('Leave approved'));
    expect(read).toHaveBeenCalledWith('a');
    expect(nav.push).toHaveBeenCalledWith('/time-off');
    await user.click(screen.getByTestId('notifications-bell'));
    await user.click(within(screen.getByTestId('notifications-panel')).getByText('Old news'));
    expect(nav.push).toHaveBeenCalledTimes(1);
  });

  it('marks everything read, closes on Escape and outside click', async () => {
    const read = vi.fn();
    server.use(
      list([
        { id: 'a', title: 'One', read: false, created_at: now },
        { id: 'b', title: 'Two', read: false, created_at: now },
      ]),
      http.post('*/api/v1/me/notifications/:id/read', ({ params }) => {
        read(params.id);
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<NotificationsMenu />);
    await user.click(await screen.findByTestId('notifications-bell'));
    await user.click(screen.getByTestId('btn-mark-all-read'));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    await user.keyboard('{Escape}');
    expect(screen.queryByTestId('notifications-panel')).not.toBeInTheDocument();
    await user.click(screen.getByTestId('notifications-bell'));
    await user.click(document.body);
    expect(screen.queryByTestId('notifications-panel')).not.toBeInTheDocument();
  });

  it('shows empty and error states', async () => {
    server.use(list([]));
    const user = userEvent.setup();
    renderWithProviders(<NotificationsMenu />);
    await user.click(screen.getByTestId('notifications-bell'));
    expect(await screen.findByText('You are all caught up')).toBeInTheDocument();
    server.use(
      http.get('*/api/v1/me/notifications', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Bell broke', details: {} } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<NotificationsMenu />);
    const bells = screen.getAllByTestId('notifications-bell');
    await user.click(bells[1] as HTMLElement);
    expect((await screen.findAllByText(/Bell broke/)).length).toBeGreaterThan(0);
  });
});
