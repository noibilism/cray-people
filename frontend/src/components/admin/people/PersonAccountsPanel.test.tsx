import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderAdminA } from '@/features/people/testing';
import { appLinkingHandlers, resetAppLinkingMock } from '@/mocks/modules/app-linking';
import { setupMockApi } from '@/test/msw';
import { PersonAccountsPanel } from './PersonAccountsPanel';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }), usePathname: () => '/admin/people/p-1' }));
const server = setupMockApi();
beforeEach(() => {
  resetAppLinkingMock();
  server.use(...appLinkingHandlers);
});

const row = (p: string) =>
  screen.getAllByTestId('row-account').find((r) => r.getAttribute('data-provider') === p) as HTMLElement;

describe('PersonAccountsPanel', () => {
  it('disables an active account after a confirm that says what happens', async () => {
    const calls: string[] = [];
    server.use(
      http.post('*/api/v1/admin/people/:id/accounts/:provider/disable', ({ params }) => {
        calls.push(String(params.provider));
        return HttpResponse.json({ data: {} });
      }),
    );
    const user = userEvent.setup();
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" prominent />);
    await screen.findAllByTestId('row-account');
    expect(within(row('slack')).getByTestId('status-account')).toHaveTextContent('Connected');
    expect(within(row('jira')).queryByTestId('btn-disable-account')).toBeNull();
    expect(within(row('github')).queryByTestId('btn-disable-account')).toBeNull();
    await user.click(within(row('slack')).getByTestId('btn-disable-account'));
    const dlg = await screen.findByTestId('dialog-confirm');
    expect(dlg).toHaveTextContent('suspends the Slack account (U02DANIEL) for Daniel Asante');
    expect(calls).toEqual([]);
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(calls).toEqual(['slack']));
    expect(await screen.findByText('Disable queued for Slack')).toBeInTheDocument();
    await waitFor(() => expect(within(row('slack')).getByTestId('status-account')).toHaveTextContent(/Disabling|Suspended/));
    expect(within(row('slack')).queryByTestId('btn-disable-account')).toBeNull();
  });

  it('says how many accounts are still active when shown for a leaver', async () => {
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" prominent />);
    await screen.findAllByTestId('row-account');
    expect(screen.getByTestId('panel-accounts')).toHaveTextContent('2 accounts are still active');
  });

  it('cancel makes no call', async () => {
    const user = userEvent.setup();
    let called = false;
    server.use(
      http.post('*/api/v1/admin/people/:id/accounts/:provider/disable', () => {
        called = true;
        return HttpResponse.json({ data: {} });
      }),
    );
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />);
    await screen.findAllByTestId('row-account');
    await user.click(within(row('google_workspace')).getByTestId('btn-disable-account'));
    await user.click(await screen.findByTestId('btn-cancel'));
    expect(called).toBe(false);
  });

  it('confirms a pending handle link', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />);
    await screen.findAllByTestId('row-account');
    expect(within(row('github')).getByTestId('status-account')).toHaveTextContent('Pending HR confirmation');
    await user.click(within(row('github')).getByTestId('btn-confirm-account'));
    await waitFor(() => expect(within(row('github')).getByTestId('status-account')).toHaveTextContent('Connected'));
  });

  it('hides actions without permission', async () => {
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />, ['people:read']);
    await screen.findAllByTestId('row-account');
    expect(screen.queryByTestId('btn-disable-account')).toBeNull();
    expect(screen.queryByTestId('btn-confirm-account')).toBeNull();
  });

  it('shows the empty state', async () => {
    server.use(http.get('*/api/v1/admin/people/:id/accounts', () => HttpResponse.json({ data: [] })));
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />);
    expect(await screen.findByText('No linked accounts')).toBeInTheDocument();
  });
});
