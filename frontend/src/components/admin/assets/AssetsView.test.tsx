import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { setupMockApi } from '@/test/msw';
import { renderAdmin } from '@/features/ops/testing';
import { assetsHandlers } from '@/mocks/modules/assets';
import { coursesHandlers } from '@/mocks/modules/courses';
import { AssetsView } from './AssetsView';

const server = setupMockApi();

describe('AssetsView', () => {
  it('adds a device, assigns it to a person and returns it after confirmation', async () => {
    server.use(...assetsHandlers, ...coursesHandlers);
    const user = userEvent.setup();
    renderAdmin(<AssetsView />);
    await screen.findByText('CRY-LT-0450');
    await user.click(screen.getByTestId('btn-add-asset'));
    const d = await screen.findByTestId('dialog-asset');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-asset_tag')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-asset_tag'), 'QA-001');
    await user.type(within(d).getByTestId('field-model'), 'QA Book');
    await user.click(within(d).getByTestId('btn-submit'));
    const row = (await screen.findByRole('cell', { name: 'QA-001' })).closest('tr') as HTMLElement;

    await user.click(within(row).getByTestId('btn-assign'));
    const a = await screen.findByTestId('dialog-assign-asset');
    await user.type(within(a).getByTestId('field-employee'), 'Tunde');
    await user.click(within(a).getByTestId('btn-submit'));
    await waitFor(() => expect(within(row).getByTestId('status-asset')).toHaveTextContent('Assigned'));

    await user.click(within(row).getByTestId('btn-return'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(row).getByTestId('status-asset')).toHaveTextContent('In stock'));
  });

  it('rejects an unknown person', async () => {
    server.use(...assetsHandlers, ...coursesHandlers);
    const user = userEvent.setup();
    renderAdmin(<AssetsView />);
    const row = (await screen.findByText('CRY-LT-0450')).closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-assign'));
    const a = await screen.findByTestId('dialog-assign-asset');
    await user.type(within(a).getByTestId('field-employee'), 'Zzz');
    await user.click(within(a).getByTestId('btn-submit'));
    expect(await within(a).findByTestId('error-employee')).toHaveTextContent('No one matches');
  });

  it('shows unreturned devices and starts a stocktake', async () => {
    server.use(...assetsHandlers);
    const user = userEvent.setup();
    renderAdmin(<AssetsView />);
    await user.click(await screen.findByTestId('tab-unreturned'));
    expect(await screen.findByText('Ada Nwosu')).toBeInTheDocument();
    expect(screen.getByTestId('panel-unreturned')).toBeInTheDocument();
    await user.click(screen.getByTestId('tab-stocktake'));
    await user.click(await screen.findByTestId('btn-start-stocktake'));
    await waitFor(() => expect(screen.getAllByTestId('row-stocktakes').length).toBeGreaterThan(1));
  });

  it('retires a device only after confirming', async () => {
    server.use(...assetsHandlers);
    const user = userEvent.setup();
    renderAdmin(<AssetsView />);
    const row = (await screen.findByText('CRY-LT-0291')).closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-retire'));
    expect(within(row).getByTestId('status-asset')).toHaveTextContent('In repair');
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(row).getByTestId('status-asset')).toHaveTextContent('Retired'));
  });
});
