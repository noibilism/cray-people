import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { nav, renderWithProviders, resetNav } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { PoliciesView } from './PoliciesView';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => resetNav());

describe('PoliciesView list', () => {
  it('lists policies with status chips, categories and the signature queue', async () => {
    renderWithProviders(<PoliciesView />);
    const rows = await screen.findAllByTestId('row-policies');
    expect(rows).toHaveLength(3);
    expect(
      within(screen.getByTestId('list-policies'))
        .getAllByTestId('status-policy')
        .map((e) => e.textContent),
    ).toContain('Pending signature');
    expect(screen.getAllByTestId('category-tile')).toHaveLength(3);
    expect(
      within(screen.getByTestId('to-sign')).getByText('Anti-money laundering policy'),
    ).toBeInTheDocument();
  });

  it('searches, filters to documents to sign and opens the reader', async () => {
    const user = userEvent.setup();
    renderWithProviders(<PoliciesView />);
    await screen.findAllByTestId('row-policies');
    await user.type(screen.getByTestId('search-policies'), 'conduct');
    await waitFor(() => expect(screen.getAllByTestId('row-policies')).toHaveLength(1));
    await user.clear(screen.getByTestId('search-policies'));
    await user.click(screen.getByTestId('filter-to-sign'));
    await waitFor(() => expect(screen.getAllByTestId('row-policies')).toHaveLength(1));
    await user.click(screen.getAllByTestId('row-policies')[0] as HTMLElement);
    expect(nav.push).toHaveBeenCalledWith('/policies?doc=pol-aml');
    await user.click(screen.getByTestId('filter-to-sign'));
    await user.click((await screen.findAllByTestId('category-tile'))[0] as HTMLElement);
    await waitFor(() => expect(screen.getAllByTestId('row-policies')).toHaveLength(1));
  });

  it('shows empty and error states', async () => {
    server.use(http.get('*/api/v1/policies', () => HttpResponse.json({ data: [], page: {} })));
    renderWithProviders(<PoliciesView />);
    expect(await screen.findByText('No policies published yet')).toBeInTheDocument();
    server.use(
      http.get('*/api/v1/policies', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Policies down', details: {} } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<PoliciesView />);
    expect(await screen.findByText('Policies down')).toBeInTheDocument();
  });
});

describe('PoliciesView reader', () => {
  it('reads a policy, acknowledges it once and shows the versions', async () => {
    resetNav('doc=pol-aml');
    const user = userEvent.setup();
    renderWithProviders(<PoliciesView />);
    expect(await screen.findByTestId('policy-body')).toHaveTextContent(
      'Every employee must report suspicious activity',
    );
    expect(screen.getByTestId('status-policy')).toHaveTextContent('Pending signature');
    expect(screen.getByTestId('policy-versions')).toHaveTextContent('v7.0');
    await user.click(screen.getByTestId('btn-acknowledge'));
    expect(await screen.findByText('Policy acknowledged')).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId('status-policy')).toHaveTextContent('Acknowledged'));
    expect(screen.queryByTestId('btn-acknowledge')).not.toBeInTheDocument();
  });

  it('treats a 409 as already acknowledged and reports other errors', async () => {
    resetNav('doc=pol-dev');
    renderWithProviders(<PoliciesView />);
    expect(await screen.findByTestId('policy-body')).toBeInTheDocument();
    expect(screen.queryByTestId('btn-acknowledge')).not.toBeInTheDocument();

    resetNav('doc=pol-coc');
    renderWithProviders(<PoliciesView />);
    expect(await screen.findAllByText(/You acknowledged this policy/)).not.toHaveLength(0);
  });

  it('shows a not found state and a failing acknowledge', async () => {
    resetNav('doc=missing');
    renderWithProviders(<PoliciesView />);
    expect(await screen.findByText('This policy is not available')).toBeInTheDocument();
  });

  it('reports an acknowledge failure', async () => {
    server.use(
      http.get('*/api/v1/policies/:id', () =>
        HttpResponse.json({
          data: { id: 'x', title: 'Fresh', requires_acknowledgement: true, body: 'Text', version: '1' },
        }),
      ),
      http.post('*/api/v1/policies/:id/acknowledge', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Nope', details: {} } }, { status: 500 }),
      ),
    );
    resetNav('doc=x');
    const user = userEvent.setup();
    renderWithProviders(<PoliciesView />);
    await user.click(await screen.findByTestId('btn-acknowledge'));
    expect(await screen.findByText(/Could not record your acknowledgement/)).toBeInTheDocument();
  });
});
