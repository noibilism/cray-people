import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderView } from '@/components/employee/selfservice/test-utils';
import { appLinkingHandlers, resetAppLinkingMock } from '@/mocks/modules/app-linking';
import { setupMockApi } from '@/test/msw';
import { MyAppsView } from './MyAppsView';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => {
  resetAppLinkingMock();
  server.use(...appLinkingHandlers);
});

const row = (provider: string) =>
  screen.getAllByTestId('row-apps').find((r) => r.getAttribute('data-provider') === provider) as HTMLElement;

describe('MyAppsView', () => {
  it('lists available apps with state, account and progress', async () => {
    renderView(<MyAppsView />);
    await screen.findAllByTestId('row-apps');
    expect(screen.getAllByTestId('row-apps')).toHaveLength(4);
    expect(screen.getByTestId('apps-progress')).toHaveTextContent('2 of 4 connected');
    expect(within(row('google_workspace')).getByTestId('status-app')).toHaveTextContent('Connected');
    expect(within(row('google_workspace')).getByTestId('app-account')).toHaveTextContent('amara@cray.test');
    expect(within(row('slack')).getByTestId('status-app')).toHaveTextContent('Not linked');
    expect(within(row('google_workspace')).queryByTestId('btn-link')).toBeNull();
  });

  it('links an email app in one click and shows the account', async () => {
    const user = userEvent.setup();
    renderView(<MyAppsView />);
    await screen.findAllByTestId('row-apps');
    await user.click(within(row('slack')).getByTestId('btn-link'));
    await waitFor(() =>
      expect(within(row('slack')).getByTestId('status-app')).toHaveTextContent('Connected'),
    );
    expect(await screen.findByText('Slack linked')).toBeInTheDocument();
    expect(within(row('slack')).getByTestId('app-account')).toHaveTextContent('amara@cray.test');
    expect(screen.getByTestId('apps-progress')).toHaveTextContent('3 of 4 connected');
  });

  it('shows a clear error when no account matches the work email', async () => {
    server.use(
      http.post('*/api/v1/me/apps/slack/link', () =>
        HttpResponse.json(
          { error: { code: 'account_not_found', message: 'nope', details: {}, request_id: 'r' } },
          { status: 404 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderView(<MyAppsView />);
    await screen.findAllByTestId('row-apps');
    await user.click(within(row('slack')).getByTestId('btn-link'));
    expect(await within(row('slack')).findByTestId('error-link')).toHaveTextContent(
      'We could not find an account for your work email',
    );
    expect(within(row('slack')).getByTestId('status-app')).toHaveTextContent('Not linked');
    expect(within(row('slack')).getByTestId('btn-link')).toBeInTheDocument();
  });

  it('asks for a username for handle apps, validates it and waits for HR', async () => {
    const user = userEvent.setup();
    renderView(<MyAppsView />);
    await screen.findAllByTestId('row-apps');
    await user.click(within(row('github')).getByTestId('btn-link'));
    const dlg = await screen.findByTestId('dialog-link-handle');
    expect(screen.getByText(/HR will confirm it/)).toBeInTheDocument();
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-handle')).toHaveTextContent('Enter your username');
    await user.type(within(dlg).getByTestId('field-handle'), 'bad name!');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-handle')).toHaveTextContent('Use letters');
    await user.clear(within(dlg).getByTestId('field-handle'));
    await user.type(within(dlg).getByTestId('field-handle'), 'amara-dev');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-link-handle')).toBeNull());
    await waitFor(() =>
      expect(within(row('github')).getByTestId('status-app')).toHaveTextContent('Pending HR confirmation'),
    );
    expect(within(row('github')).getByTestId('app-account')).toHaveTextContent('amara-dev');
    expect(within(row('github')).queryByTestId('btn-link')).toBeNull();
  });

  it('shows empty and error states', async () => {
    server.use(http.get('*/api/v1/me/apps', () => HttpResponse.json({ data: [] })));
    const { unmount } = renderView(<MyAppsView />);
    expect(await screen.findByText('No apps to connect yet')).toBeInTheDocument();
    unmount();
    server.use(
      http.get('*/api/v1/me/apps', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Boom', details: {} } }, { status: 500 }),
      ),
    );
    renderView(<MyAppsView />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });

  it('shows the server text when a username is already taken by someone else', async () => {
    server.use(
      http.post('*/api/v1/me/apps/github/link', () =>
        HttpResponse.json(
          {
            error: {
              code: 'handle_in_use',
              message:
                'That username is already linked to another person. Check it, or ask HR to look into it',
            },
          },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderView(<MyAppsView />);
    await screen.findAllByTestId('row-apps');
    await user.click(within(row('github')).getByTestId('btn-link'));
    const dlg = await screen.findByTestId('dialog-link-handle');
    await user.type(within(dlg).getByTestId('field-handle'), 'taken-name');
    await user.click(within(dlg).getByRole('button', { name: /send for confirmation/i }));
    expect(await within(dlg).findByRole('alert')).toHaveTextContent('already linked to another person');
  });
});
