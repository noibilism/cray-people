import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderAdminA } from '@/features/people/testing';
import { appLinkingHandlers, resetAppLinkingMock } from '@/mocks/modules/app-linking';
import { setupMockApi } from '@/test/msw';
import { PersonAccountsPanel } from './PersonAccountsPanel';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn() }),
  usePathname: () => '/admin/people/p-1',
}));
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
    const bodies: unknown[] = [];
    server.use(
      http.post('*/api/v1/admin/people/:id/accounts/:provider/disable', async ({ params, request }) => {
        calls.push(String(params.provider));
        bodies.push(await request.json());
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
    expect(bodies).toEqual([{ confirm: true }]); // a leaver needs no reason
    expect(await screen.findByText('Disable queued for Slack')).toBeInTheDocument();
    await waitFor(() =>
      expect(within(row('slack')).getByTestId('status-account')).toHaveTextContent(/Disabling|Suspended/),
    );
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

  it('asks for a reason when the person is not leaving and sends it', async () => {
    const bodies: { confirm?: boolean; reason?: string }[] = [];
    server.use(
      http.post('*/api/v1/admin/people/:id/accounts/:provider/disable', async ({ request }) => {
        bodies.push((await request.json()) as { confirm?: boolean; reason?: string });
        return HttpResponse.json({ data: {} });
      }),
    );
    const user = userEvent.setup();
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />);
    await screen.findAllByTestId('row-account');
    await user.click(within(row('slack')).getByTestId('btn-disable-account'));
    const dlg = await screen.findByTestId('dialog-confirm');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    expect(await within(dlg).findByRole('alert')).toHaveTextContent('reason of at least 5 characters');
    expect(bodies).toEqual([]);
    await user.type(within(dlg).getByTestId('field-reason'), 'Shared outside the company');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(bodies).toEqual([{ confirm: true, reason: 'Shared outside the company' }]));
  });

  it('shows the server refusal text in the dialog', async () => {
    server.use(
      http.post('*/api/v1/admin/people/:id/accounts/:provider/disable', () =>
        HttpResponse.json(
          {
            error: {
              code: 'cannot_disable_self',
              message: 'You cannot disable your own account. Ask another administrator',
            },
          },
          { status: 422 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" prominent />);
    await screen.findAllByTestId('row-account');
    await user.click(within(row('slack')).getByTestId('btn-disable-account'));
    const dlg = await screen.findByTestId('dialog-confirm');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    expect(await within(dlg).findByRole('alert')).toHaveTextContent('You cannot disable your own account');
  });

  it('shows the submitted username with a profile link and confirms exactly that username', async () => {
    const bodies: { handle?: string }[] = [];
    server.use(
      http.post('*/api/v1/admin/integrations/accounts/:id/confirm', async ({ request }) => {
        bodies.push((await request.json()) as { handle?: string });
        return HttpResponse.json({ data: {} });
      }),
    );
    const user = userEvent.setup();
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />);
    await screen.findAllByTestId('row-account');
    expect(within(row('github')).getByTestId('status-account')).toHaveTextContent('Pending HR confirmation');
    await user.click(within(row('github')).getByTestId('btn-confirm-account'));
    const dlg = await screen.findByTestId('dialog-confirm');
    expect(within(dlg).getByTestId('review-handle')).toHaveTextContent('dasante');
    expect(within(dlg).getByTestId('link-profile')).toHaveAttribute('href', 'https://github.com/dasante');
    expect(bodies).toEqual([]);
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(bodies).toEqual([{ handle: 'dasante' }]));
  });

  it('shows the server text when the username changed meanwhile', async () => {
    server.use(
      http.post('*/api/v1/admin/integrations/accounts/:id/confirm', () =>
        HttpResponse.json(
          { error: { code: 'handle_in_use', message: 'That username is already linked to another person' } },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />);
    await screen.findAllByTestId('row-account');
    await user.click(within(row('github')).getByTestId('btn-confirm-account'));
    const dlg = await screen.findByTestId('dialog-confirm');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    expect(await within(dlg).findByRole('alert')).toHaveTextContent('already linked to another person');
  });

  it('hides actions without permission, including when people:read is missing', async () => {
    const { unmount } = renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />, [
      'people:read',
    ]);
    await screen.findAllByTestId('row-account');
    expect(screen.queryByTestId('btn-disable-account')).toBeNull();
    expect(screen.queryByTestId('btn-confirm-account')).toBeNull();
    unmount();
    // integrations:manage alone cannot disable on the server (people:read is needed too), so no button is offered
    renderAdminA(<PersonAccountsPanel personId="p-1" personName="Daniel Asante" />, ['integrations:manage']);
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
