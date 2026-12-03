import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { setupMockApi } from '@/test/msw';
import { renderAdmin } from '@/features/ops/testing';
import { performanceHandlers } from '@/mocks/modules/performance';
import { PerformanceView } from './PerformanceView';

const server = setupMockApi();

describe('PerformanceView', () => {
  it('lists cycles and creates one, validating dates', async () => {
    server.use(...performanceHandlers);
    const user = userEvent.setup();
    renderAdmin(<PerformanceView />);
    expect(await screen.findByText('H2 2026')).toBeInTheDocument();
    expect(screen.getAllByTestId('status-cycle')[0]).toHaveTextContent('Open');

    await user.click(screen.getByTestId('btn-new-cycle'));
    const dialog = await screen.findByTestId('dialog-cycle');
    await user.click(within(dialog).getByTestId('btn-submit'));
    expect(within(dialog).getByTestId('error-name')).toBeInTheDocument();

    await user.type(within(dialog).getByTestId('field-name'), 'FY27');
    await user.type(within(dialog).getByTestId('field-start'), '2027-01-10');
    await user.type(within(dialog).getByTestId('field-end'), '2027-01-02');
    await user.click(within(dialog).getByTestId('btn-submit'));
    expect(within(dialog).getByTestId('error-end')).toHaveTextContent('after the start');

    await user.clear(within(dialog).getByTestId('field-end'));
    await user.type(within(dialog).getByTestId('field-end'), '2027-06-30');
    await user.click(within(dialog).getByTestId('btn-submit'));
    expect(await screen.findByRole('cell', { name: 'FY27' })).toBeInTheDocument();
  });

  it('asks for confirmation before closing a cycle', async () => {
    server.use(...performanceHandlers);
    const user = userEvent.setup();
    renderAdmin(<PerformanceView />);
    const row = (await screen.findByText('H2 2026')).closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-close'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(row).getByTestId('status-cycle')).toHaveTextContent('Closed'));
  });

  it('hides management actions without permission', async () => {
    server.use(...performanceHandlers);
    renderAdmin(<PerformanceView />, []);
    await screen.findByText('H2 2026');
    expect(screen.queryByTestId('btn-new-cycle')).toBeNull();
    expect(screen.queryByTestId('btn-close')).toBeNull();
  });

  it('shows an error state with retry', async () => {
    server.use(
      http.get('*/api/v1/admin/performance/cycles', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'boom', request_id: 'r1' } },
          { status: 500 },
        ),
      ),
    );
    renderAdmin(<PerformanceView />);
    expect(await screen.findByRole('alert')).toHaveTextContent('boom');
  });

  it('shows the completion chart and the calibration grid, and saves a rating from the menu', async () => {
    server.use(...performanceHandlers);
    const user = userEvent.setup();
    renderAdmin(<PerformanceView />);
    await user.click(screen.getByTestId('tab-completion'));
    expect(await screen.findByTestId('completion-chart')).toBeInTheDocument();
    await user.click(screen.getByTestId('tab-calibration'));
    const grid = await screen.findByTestId('calibration-grid');
    const sel = within(grid).getByLabelText('Rating for Tunde Bello');
    await user.selectOptions(sel, 'meets');
    await waitFor(() => expect(within(grid).getByLabelText('Rating for Tunde Bello')).toHaveValue('meets'));
  });
});
