import { pickOption } from '@/test/combobox';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { nav, renderWithProviders, resetNav } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { DirectoryView } from './DirectoryView';
import { OrgChart } from './OrgChart';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => resetNav());

describe('DirectoryView', () => {
  it('lists people, filters by search and department, and exposes only public fields', async () => {
    const user = userEvent.setup();
    renderWithProviders(<DirectoryView />);
    const rows = await screen.findAllByTestId('row-directory');
    expect(rows.length).toBe(12);
    expect(screen.queryByTestId('directory-salary')).not.toBeInTheDocument();
    expect(screen.getByText(/12 people across 7 entities/)).toBeInTheDocument();

    await user.type(screen.getByTestId('search-directory'), 'Amina');
    await waitFor(() => expect(screen.getAllByTestId('row-directory')).toHaveLength(1));
    expect(within(screen.getByTestId('row-directory')).getByText('Amina Okafor')).toBeInTheDocument();

    await user.clear(screen.getByTestId('search-directory'));
    await pickOption(user, screen.getByTestId('filter-dept'), 'Compliance');
    await waitFor(() => expect(screen.getAllByTestId('row-directory')).toHaveLength(2));
  });

  it('shows department paths, filters including sub departments and can switch to the exact match', async () => {
    const user = userEvent.setup();
    renderWithProviders(<DirectoryView />);
    await screen.findAllByTestId('row-directory');
    expect(screen.getAllByText('Engineering / Platform', { selector: 'td' }).length).toBe(2);
    expect(screen.queryByTestId('toggle-include-sub')).toBeNull();
    await pickOption(user, screen.getByTestId('filter-dept'), 'Engineering', { type: 'engineering' });
    // Kwame and Chidi (Platform), Daniel (Mobile): nobody sits in Engineering itself.
    await waitFor(() => expect(screen.getAllByTestId('row-directory')).toHaveLength(3));
    await user.click(screen.getByTestId('toggle-include-sub'));
    expect(await screen.findByText('No one matches those filters')).toBeInTheDocument();
    await user.click(screen.getByTestId('toggle-include-sub'));
    await waitFor(() => expect(screen.getAllByTestId('row-directory')).toHaveLength(3));
    await pickOption(user, screen.getByTestId('filter-dept'), 'Engineering / Mobile', { by: 'label', type: '{Control>}a{/Control}mobile' });
    await waitFor(() => expect(screen.getAllByTestId('row-directory')).toHaveLength(1));
  });

  it('shows an empty state and clears filters', async () => {
    const user = userEvent.setup();
    renderWithProviders(<DirectoryView />);
    await screen.findAllByTestId('row-directory');
    await user.type(screen.getByTestId('search-directory'), 'zzzz');
    expect(await screen.findByText('No one matches those filters')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect((await screen.findAllByTestId('row-directory')).length).toBe(12);
  });

  it('opens the profile drawer, then the org chart tab', async () => {
    const user = userEvent.setup();
    renderWithProviders(<DirectoryView />);
    const rows = await screen.findAllByTestId('row-directory');
    await user.click(rows[1] as HTMLElement);
    const dialog = await screen.findByTestId('dialog-person');
    expect(await within(dialog).findByText('kwame.mensah@cray.test')).toBeInTheDocument();
    await user.click(within(dialog).getByTestId('tab-org-chart'));
    const chart = await screen.findByTestId('org-chart');
    expect(await within(chart).findByRole('tree')).toBeInTheDocument();
    expect(within(chart).getAllByRole('treeitem').length).toBeGreaterThan(2);
    await user.click(within(chart).getByRole('button', { name: /Chidi Eze/ }));
    await waitFor(() => expect(screen.getAllByText('Chidi Eze').length).toBeGreaterThan(0));
  });

  it('switches to the full org chart and back, and supports the cards layout', async () => {
    const user = userEvent.setup();
    renderWithProviders(<DirectoryView />);
    await screen.findAllByTestId('row-directory');
    await user.click(screen.getByTestId('view-cards'));
    expect(screen.getAllByTestId('row-directory')[0]?.tagName).toBe('LI');
    await user.click(screen.getByTestId('btn-org-chart'));
    expect(await screen.findByTestId('org-chart')).toBeInTheDocument();
    expect(await screen.findByRole('tree')).toBeInTheDocument();
    await user.click(screen.getByTestId('btn-org-chart'));
    expect((await screen.findAllByTestId('row-directory')).length).toBe(12);
  });

  it('opens a person from the ?person= link and clears it on close', async () => {
    resetNav('person=p-km');
    const user = userEvent.setup();
    renderWithProviders(<DirectoryView />);
    expect(await screen.findByTestId('dialog-person')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Close' }));
    expect(nav.replace).toHaveBeenCalledWith('/directory');
  });

  it('shows an error state with retry', async () => {
    server.use(
      http.get('*/api/v1/directory', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Directory down', details: {}, request_id: 'r7' } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<DirectoryView />);
    expect(await screen.findByText(/Directory down/)).toBeInTheDocument();
    expect(screen.getByText(/r7/)).toBeInTheDocument();
  });
});

describe('OrgChart', () => {
  it('handles errors and empty charts', async () => {
    server.use(http.get('*/api/v1/org-chart', () => HttpResponse.json({ data: [] })));
    renderWithProviders(<OrgChart root="x" />);
    expect(await screen.findByText('No reporting lines yet')).toBeInTheDocument();
    server.use(
      http.get('*/api/v1/org-chart', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'No chart', details: {} } }, { status: 500 }),
      ),
    );
    renderWithProviders(<OrgChart root="y" />);
    expect(await screen.findByText('No chart')).toBeInTheDocument();
  });
  it('collapses and expands a branch', async () => {
    const user = userEvent.setup();
    renderWithProviders(<OrgChart root="p-oa" maxOpenDepth={1} />);
    const tree = await screen.findByRole('tree');
    expect(within(tree).queryByText('Chidi Eze')).not.toBeInTheDocument();
    await user.click(within(tree).getByRole('button', { name: /Expand Kwame Mensah/ }));
    expect(await within(tree).findByText('Chidi Eze')).toBeInTheDocument();
  });
});
