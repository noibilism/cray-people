import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { adminSession, renderWithApp } from '@/components/admin/workflow/test-utils';
import { createAdminExpenseHandlers } from '@/mocks/modules/admin-expenses';
import { workflowSupportHandlers } from '@/mocks/modules/workflow-support';
import { setupMockApi } from '@/test/msw';
import { expenseStatus, flagLabel } from '@/features/admin-expenses/schemas';
import { ExpensesView } from './ExpensesView';

const server = setupMockApi();
const use = () => server.use(...createAdminExpenseHandlers(), ...workflowSupportHandlers);

describe('expense helpers', () => {
  it('maps statuses and flags', () => {
    expect(expenseStatus('manager_approved')).toMatchObject({ label: 'Awaiting approval', actionable: true });
    expect(expenseStatus('approved').actionable).toBe(false);
    expect(expenseStatus('info_requested').label).toBe('Info requested');
    expect(flagLabel('over_limit')).toBe('Over limit');
    expect(flagLabel('odd_thing')).toBe('Odd thing');
  });
});

describe('ExpensesView', () => {
  it('shows the queue with flags and approves in place', async () => {
    use();
    renderWithApp(<ExpensesView />);
    const rows = await screen.findAllByTestId('row-admin-expenses');
    expect(rows).toHaveLength(4);
    expect(screen.getAllByTestId('flag-duplicate')).toHaveLength(1);
    await waitFor(() => expect(screen.getByText('Awaiting approval', { selector: 'p' })).toBeInTheDocument());
    const row = rows.find((r) => r.textContent?.includes('Uber'))!;
    await userEvent.click(within(row).getByTestId('btn-approve'));
    await waitFor(() =>
      expect(
        within(
          screen.getAllByTestId('row-admin-expenses').find((r) => r.textContent?.includes('Uber'))!,
        ).getByTestId('status-expense'),
      ).toHaveTextContent('Approved'),
    );
    expect(screen.getByRole('status')).toHaveTextContent('Claim approved');
  });

  it('filters by flag, rejects with a reason and requests info', async () => {
    use();
    renderWithApp(<ExpensesView />);
    await screen.findAllByTestId('row-admin-expenses');
    await userEvent.selectOptions(screen.getByTestId('filter-flag'), 'duplicate');
    await waitFor(() => expect(screen.getAllByTestId('row-admin-expenses')).toHaveLength(1));
    await userEvent.click(screen.getByTestId('btn-reject'));
    const d = await screen.findByTestId('dialog-reject');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-reason')).toBeInTheDocument();
    await userEvent.type(within(d).getByTestId('field-reason'), 'Duplicate claim');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getByTestId('status-expense')).toHaveTextContent('Rejected'));

    await userEvent.selectOptions(screen.getByTestId('filter-flag'), '');
    const ask = await screen.findAllByTestId('btn-request-info');
    await userEvent.click(ask[0]!);
    const r = await screen.findByTestId('dialog-request-info');
    await userEvent.type(within(r).getByTestId('field-message'), 'Please attach the receipt');
    await userEvent.click(within(r).getByTestId('btn-submit'));
    await waitFor(() =>
      expect(
        screen.getAllByTestId('status-expense').some((e) => /info requested/i.test(e.textContent ?? '')),
      ).toBe(true),
    );
  });

  it('batch pays approved claims after confirmation', async () => {
    use();
    renderWithApp(<ExpensesView />);
    await screen.findAllByTestId('row-admin-expenses');
    expect(screen.getByTestId('btn-batch-pay')).toBeDisabled();
    await userEvent.click(screen.getByTestId('select-expense'));
    await userEvent.click(screen.getByTestId('btn-batch-pay'));
    await userEvent.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() =>
      expect(screen.getAllByTestId('status-expense').some((e) => e.textContent === 'Paid')).toBe(true),
    );
  });

  it('renders stats, edits policy limits and adds a category', async () => {
    use();
    renderWithApp(<ExpensesView />);
    await userEvent.click(screen.getByTestId('tab-stats'));
    expect(await screen.findByTestId('chart-expenses-by-category')).toBeVisible();
    await userEvent.click(screen.getByTestId('tab-policy'));
    const form = await screen.findByTestId('policy-limits');
    const claim = await within(form).findByLabelText('Meals limit per claim');
    await userEvent.clear(claim);
    await userEvent.type(claim, 'abc');
    await userEvent.click(within(form).getByTestId('btn-save-policy'));
    expect(await within(form).findByText(/Fix the highlighted limits/)).toBeInTheDocument();
    await userEvent.clear(claim);
    await userEvent.type(claim, '25000');
    await userEvent.click(within(form).getByTestId('btn-save-policy'));
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Policy limits saved'));

    await userEvent.click(screen.getByTestId('tab-categories'));
    await userEvent.click(await screen.findByTestId('btn-add-category'));
    const c = await screen.findByTestId('dialog-category');
    await userEvent.click(within(c).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-name')).toBeInTheDocument();
    await userEvent.type(within(c).getByTestId('field-name'), 'Software');
    await userEvent.click(within(c).getByTestId('btn-submit'));
    expect(await screen.findByText('Software')).toBeInTheDocument();
  });

  it('hides actions without the approve permission', async () => {
    use();
    renderWithApp(<ExpensesView />, adminSession({ permissions: ['expenses:read'] }));
    await screen.findAllByTestId('row-admin-expenses');
    expect(screen.queryByTestId('btn-approve')).toBeNull();
    expect(screen.queryByTestId('btn-batch-pay')).toBeNull();
  });
});
