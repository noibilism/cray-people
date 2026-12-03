import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { setupMockApi } from '@/test/msw';
import { renderAdmin } from '@/features/ops/testing';
import { integrationsHandlers } from '@/mocks/modules/integrations';
import { coursesHandlers } from '@/mocks/modules/courses';
import { AppsView } from './AppsView';
import { AccessPacksView } from './AccessPacksView';
import { ActivityView } from './ActivityView';

vi.mock('next/navigation', () => ({ usePathname: () => '/admin/integrations' }));
const server = setupMockApi();

describe('AppsView', () => {
  it('shows every provider, connects with a masked write-only secret, never renders it back', async () => {
    server.use(...integrationsHandlers);
    const user = userEvent.setup();
    renderAdmin(<AppsView />);
    const card = await screen.findByTestId('app-card-slack');
    expect(within(card).getByTestId('status-app')).toHaveTextContent('Available');
    expect(screen.getByTestId('app-card-jira')).toBeInTheDocument();
    await user.click(within(card).getByTestId('btn-connect'));
    const dlg = await screen.findByTestId('dialog-connect');
    const token = within(dlg).getByTestId('field-token');
    expect(token).toHaveAttribute('type', 'password');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-token')).toBeInTheDocument();
    await user.type(token, 'xoxb-secret-value');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(within(card).getByTestId('status-app')).toHaveTextContent('Connected'));
    expect(within(card).getByTestId('badge-simulated')).toBeInTheDocument();
    expect(document.body.textContent).not.toContain('xoxb-secret-value');
    await user.click(within(card).getByTestId('btn-test'));
    await waitFor(() => expect(screen.getByText('Simulated adapter reachable')).toBeInTheDocument());
  });

  it('validates the Jira site URL, flags attention apps, reports a failed test and confirms disconnect', async () => {
    server.use(...integrationsHandlers);
    const user = userEvent.setup();
    renderAdmin(<AppsView />);
    expect(await screen.findByRole('alert')).toHaveTextContent('GitLab');
    await user.click(within(screen.getByTestId('app-card-jira')).getByTestId('btn-connect'));
    const dlg = await screen.findByTestId('dialog-connect');
    await user.type(within(dlg).getByTestId('field-token'), 'x');
    await user.type(within(dlg).getByTestId('field-site_url'), 'http://nope');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-site_url')).toHaveTextContent('https://');
    await user.click(within(dlg).getByTestId('btn-cancel'));

    const gl = screen.getByTestId('app-card-gitlab');
    await user.click(within(gl).getByTestId('btn-test'));
    await waitFor(() => expect(screen.getByText('Token expired')).toBeInTheDocument());

    const g = screen.getByTestId('app-card-google_workspace');
    await user.click(within(g).getByTestId('btn-disconnect'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(g).getByTestId('status-app')).toHaveTextContent('Available'));
  });

  it('hides actions without integrations:manage', async () => {
    server.use(...integrationsHandlers);
    renderAdmin(<AppsView />, []);
    await screen.findByTestId('app-card-slack');
    expect(screen.queryByTestId('btn-connect')).toBeNull();
  });
});

describe('AccessPacksView', () => {
  it('creates a pack and edits its apps', async () => {
    server.use(...integrationsHandlers, ...coursesHandlers);
    const user = userEvent.setup();
    renderAdmin(<AccessPacksView />);
    await screen.findByText('Engineering');
    await user.click(screen.getByTestId('btn-new-pack'));
    const dlg = await screen.findByTestId('dialog-access-pack');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-name')).toBeInTheDocument();
    await user.type(within(dlg).getByTestId('field-name'), 'Finance pack');
    await user.type(within(dlg).getByTestId('field-department'), 'Finance');
    await user.click(within(dlg).getByTestId('btn-submit'));
    const editor = await screen.findByTestId('pack-editor');
    expect(within(editor).getByTestId('field-pack_name')).toHaveValue('Finance pack');
    await user.click(within(editor).getByTestId('field-app_zoom'));
    await user.type(within(editor).getByTestId('field-grants_zoom'), 'Licensed user');
    await user.click(within(editor).getByTestId('btn-save-pack'));
    await waitFor(() =>
      expect(screen.getAllByRole('status').length + screen.getAllByText('Pack saved').length).toBeGreaterThan(
        0,
      ),
    );
    expect(screen.getByTestId('pack-preview')).toHaveTextContent('Baseline apps (2)');
  });
});

describe('ActivityView', () => {
  it('filters failures and retries', async () => {
    server.use(...integrationsHandlers);
    const user = userEvent.setup();
    renderAdmin(<ActivityView />);
    await screen.findByText('Invite sent to org cray-finance');
    await user.selectOptions(screen.getByTestId('filter-status'), 'failed');
    await waitFor(() => expect(screen.queryByText('Invite sent to org cray-finance')).toBeNull());
    const row = screen.getAllByTestId('row-activity')[0] as HTMLElement;
    await user.click(within(row).getByTestId('btn-retry'));
    await waitFor(() => expect(screen.queryByTestId('btn-retry')).toBeNull());
  });

  it('completes a manual task', async () => {
    server.use(...integrationsHandlers);
    const user = userEvent.setup();
    renderAdmin(<ActivityView />);
    const row = (await screen.findByText('Add agent seat')).closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-complete'));
    await waitFor(() => expect(within(row).getByTestId('status-manual-task')).toHaveTextContent('Done'));
  });
});
