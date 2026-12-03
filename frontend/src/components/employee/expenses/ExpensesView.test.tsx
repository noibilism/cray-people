import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { resetSelfService } from '@/mocks/modules/selfservice';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { ExpensesView } from './ExpensesView';

const server = setupMockApi();
beforeEach(() => resetSelfService());
const png = () => new File([new Uint8Array([137, 80, 78, 71])], 'receipt.png', { type: 'image/png' });

async function openClaim(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByTestId('btn-new-claim'));
  return screen.findByTestId('dialog-expense-claim');
}
const fill = async (
  user: ReturnType<typeof userEvent.setup>,
  d: HTMLElement,
  v: { category: string; amount: string; description: string },
) => {
  await user.selectOptions(within(d).getByTestId('field-category'), v.category);
  await user.type(within(d).getByTestId('field-amount'), v.amount);
  await user.type(within(d).getByTestId('field-description'), v.description);
};

describe('ExpensesView', () => {
  it('shows totals, claims and the policy panel', async () => {
    renderView(<ExpensesView />);
    expect(await screen.findAllByTestId('row-expenses')).toHaveLength(2);
    expect(screen.getByText('Awaiting approval')).toBeInTheDocument();
    expect(await screen.findByTestId('expense-policy')).toHaveTextContent(/30 days/);
    expect(screen.queryByTestId('tab-team-claims')).not.toBeInTheDocument();
  });

  it('creates and submits a claim with a receipt', async () => {
    const user = userEvent.setup({ applyAccept: false });
    renderView(<ExpensesView />);
    const d = await openClaim(user);
    await user.upload(within(d).getByTestId('field-receipt'), png());
    expect(await within(d).findByTestId('receipt-preview')).toBeInTheDocument();
    await fill(user, d, { category: 'travel', amount: '12500', description: 'Taxi to the airport' });
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-expense-claim')).not.toBeInTheDocument());
    const row = (await screen.findAllByTestId('row-expenses')).find((r) =>
      r.textContent?.includes('Taxi to the airport'),
    )!;
    expect(within(row).getByTestId('status-expense')).toHaveTextContent(/submitted/i);
  });

  it('rejects disallowed receipt files', async () => {
    const user = userEvent.setup({ applyAccept: false });
    renderView(<ExpensesView />);
    const d = await openClaim(user);
    await user.upload(
      within(d).getByTestId('field-receipt'),
      new File(['MZ'], 'evil.exe', { type: 'application/octet-stream' }),
    );
    expect(await within(d).findByTestId('error-receipt')).toBeInTheDocument();
    expect(within(d).queryByTestId('receipt-preview')).not.toBeInTheDocument();
  });

  it('validates required fields', async () => {
    const user = userEvent.setup();
    renderView(<ExpensesView />);
    const d = await openClaim(user);
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-category')).toBeInTheDocument();
    expect(within(d).getByTestId('error-amount')).toBeInTheDocument();
    expect(within(d).getByTestId('error-description')).toBeInTheDocument();
  });

  it('warns when the amount is over the category limit and flags the claim', async () => {
    const user = userEvent.setup();
    renderView(<ExpensesView />);
    const d = await openClaim(user);
    await fill(user, d, { category: 'meals', amount: '99999999', description: 'Big dinner' });
    expect(await within(d).findByTestId('policy-warning')).toHaveTextContent(/above the meals/i);
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByTestId('flag-over-limit')).toBeInTheDocument();
  });

  it('saves a draft and submits it later', async () => {
    const user = userEvent.setup();
    renderView(<ExpensesView />);
    const d = await openClaim(user);
    await fill(user, d, { category: 'travel', amount: '5000', description: 'Draft ride' });
    await user.click(within(d).getByTestId('btn-save-draft'));
    const row = await waitFor(() => {
      const r = screen.getAllByTestId('row-expenses').find((x) => x.textContent?.includes('Draft ride'));
      expect(r).toBeTruthy();
      return r!;
    });
    expect(within(row).getByTestId('status-expense')).toHaveTextContent(/draft/i);
    await user.click(within(row).getByTestId('btn-submit-draft'));
    await waitFor(() => expect(within(row).getByTestId('status-expense')).toHaveTextContent(/submitted/i));
  });

  it('withdraws a submitted claim after confirmation and opens the history drawer', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('*/api/v1/me/expenses', () =>
        HttpResponse.json({
          data: [
            {
              id: 'w1',
              category: 'travel',
              amount_minor: 100000,
              currency: 'NGN',
              date: '2026-11-01',
              description: 'Cab',
              status: 'submitted',
            },
          ],
        }),
      ),
      http.post('*/api/v1/me/expenses/:id/withdraw', () => HttpResponse.json({ data: {} })),
      http.get('*/api/v1/me/expenses/:id', () =>
        HttpResponse.json({
          data: {
            id: 'w1',
            category: 'travel',
            amount_minor: 100000,
            currency: 'NGN',
            date: '2026-11-01',
            description: 'Cab',
            status: 'approved',
            history: [{ action: 'approved', at: '2026-11-02T10:00:00Z', by: 'Olusayo' }],
          },
        }),
      ),
    );
    renderView(<ExpensesView />);
    const row = await screen.findByTestId('row-expenses');
    await user.click(row);
    expect(await screen.findByTestId('expense-history')).toHaveTextContent(/approved/i);
    fireEvent.keyDown(document, { key: 'Escape' });
    await user.click(within(row).getByTestId('btn-withdraw'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.queryByTestId('dialog-confirm')).not.toBeInTheDocument());
  });

  it('lets a manager approve and reject team claims', async () => {
    server.use(
      http.get('*/api/v1/team/expenses', () =>
        HttpResponse.json({
          data: [
            {
              id: 'te9',
              category: 'travel',
              amount_minor: 500000,
              currency: 'NGN',
              date: '2026-11-01',
              description: 'Hotel',
              status: 'submitted',
              employee_name: 'Ngozi',
              receipt_count: 1,
            },
          ],
        }),
      ),
      http.post('*/api/v1/team/expenses/:id/:action', () => HttpResponse.json({ data: {} })),
    );
    const user = userEvent.setup();
    renderView(<ExpensesView />);
    await user.click(await screen.findByTestId('tab-team-claims'));
    const row = await screen.findByTestId('row-team-expenses');
    await user.click(within(row).getByTestId('btn-reject'));
    const dlg = await screen.findByTestId('dialog-reject');
    await user.type(within(dlg).getByTestId('field-reason'), 'No receipt for tip');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-reject')).not.toBeInTheDocument());
    await user.click(within(row).getByTestId('btn-approve'));
  });

  it('handles empty and error states', async () => {
    server.use(http.get('*/api/v1/me/expenses', () => HttpResponse.json({ data: [] })));
    const { unmount } = renderView(<ExpensesView />);
    expect(await screen.findByText(/no claims yet/i)).toBeInTheDocument();
    unmount();
    server.use(
      http.get('*/api/v1/me/expenses', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Broken', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<ExpensesView />);
    expect(await screen.findByRole('alert')).toHaveTextContent(/broken/i);
  });
});
