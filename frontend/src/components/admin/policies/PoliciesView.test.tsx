import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { setupMockApi } from '@/test/msw';
import { renderAdmin } from '@/features/ops/testing';
import { contentHandlers } from '@/mocks/modules/content';
import { PoliciesView } from './PoliciesView';
import { NewsAdminView } from '../news/NewsAdminView';

const server = setupMockApi();

describe('PoliciesView', () => {
  it('creates a policy with validation and an attachment', async () => {
    server.use(...contentHandlers);
    const user = userEvent.setup({ applyAccept: false });
    renderAdmin(<PoliciesView />);
    await screen.findByText('Anti-money laundering policy');
    await user.click(screen.getByTestId('btn-new-policy'));
    const d = await screen.findByTestId('dialog-policy');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-title')).toBeInTheDocument();
    await user.upload(within(d).getByTestId('field-file'), new File(['MZ'], 'x.exe'));
    expect(await within(d).findByTestId('error-file')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-title'), 'Gifts policy');
    await user.type(within(d).getByTestId('field-body'), 'No gifts over 50 USD');
    await user.upload(
      within(d).getByTestId('field-file'),
      new File(['%PDF-1.4'], 'p.pdf', { type: 'application/pdf' }),
    );
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByRole('cell', { name: 'Gifts policy' })).toBeInTheDocument();
  });

  it('opens a policy to see versions and acknowledgement tracking', async () => {
    server.use(...contentHandlers);
    const user = userEvent.setup();
    renderAdmin(<PoliciesView />);
    const row = (await screen.findByText('Anti-money laundering policy')).closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-open'));
    expect(await screen.findByText('Annual review')).toBeInTheDocument();
    await user.click(screen.getByTestId('tab-acks'));
    const tracking = await screen.findByTestId('ack-tracking');
    expect(within(tracking).getByText('1 of 2', { exact: false })).toBeInTheDocument();
    expect(within(tracking).getByText('Pending')).toBeInTheDocument();
  });

  it('filters by status', async () => {
    server.use(...contentHandlers);
    const user = userEvent.setup();
    renderAdmin(<PoliciesView />);
    await screen.findByText('Travel and expense policy');
    await user.selectOptions(screen.getByTestId('filter-status'), 'published');
    await waitFor(() => expect(screen.queryByText('Travel and expense policy')).toBeNull());
  });
});

describe('NewsAdminView', () => {
  it('creates, publishes and deletes a story', async () => {
    server.use(...contentHandlers);
    const user = userEvent.setup();
    renderAdmin(<NewsAdminView />);
    await screen.findByText('Q4 town hall');
    await user.click(screen.getByTestId('btn-new-news'));
    const d = await screen.findByTestId('dialog-news');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-title')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-title'), 'Holiday hours');
    await user.click(within(d).getByTestId('btn-submit'));
    const row = (await screen.findByRole('cell', { name: /Holiday hours/ })).closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-publish'));
    await waitFor(() => expect(within(row).getByTestId('status-news')).toHaveTextContent('Published'));
    await user.click(within(row).getByTestId('btn-delete'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.queryByRole('cell', { name: /Holiday hours/ })).toBeNull());
  });
});
