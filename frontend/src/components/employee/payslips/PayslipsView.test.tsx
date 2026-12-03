import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { PayslipsView, periodLabel } from './PayslipsView';

const server = setupMockApi();

describe('periodLabel', () => {
  it('formats YYYY-MM and leaves other labels alone', () => {
    expect(periodLabel('2026-11')).toBe('November 2026');
    expect(periodLabel('Bonus run')).toBe('Bonus run');
  });
});

describe('PayslipsView', () => {
  it('lists payslips, opens the latest unlocked one and shows the breakdown', async () => {
    renderView(<PayslipsView />);
    const detail = await screen.findByTestId('payslip-detail');
    for (const id of ['payslip-gross', 'payslip-tax', 'payslip-pension', 'payslip-net'])
      expect(within(detail).getByTestId(id)).toHaveTextContent(/\d/);
    expect(within(detail).getByTestId('payslip-currency')).toHaveTextContent(/^NGN$/);
    expect(within(detail).getByTestId('payslip-bank')).toHaveTextContent('****4417');
    expect(screen.getAllByTestId('row-payslips')).toHaveLength(4);
  });

  it('keeps the payslip for the next pay day locked', async () => {
    renderView(<PayslipsView />);
    const locked = (await screen.findAllByTestId('row-payslips')).find((r) => r.hasAttribute('data-locked'))!;
    expect(within(locked).getByTestId('payslip-locked')).toBeInTheDocument();
    expect(within(locked).queryByRole('button')).not.toBeInTheDocument();
  });

  it('shows year to date totals with a currency label', async () => {
    renderView(<PayslipsView />);
    expect(await screen.findByTestId('pay-summary')).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId('pay-summary')).toHaveTextContent(/NGN/));
  });

  it('hides and shows amounts', async () => {
    const user = userEvent.setup();
    renderView(<PayslipsView />);
    const detail = await screen.findByTestId('payslip-detail');
    await user.click(screen.getByTestId('btn-hide-amounts'));
    expect(within(detail).getByTestId('payslip-net')).toHaveTextContent('••••••');
    await user.click(screen.getByTestId('btn-hide-amounts'));
    expect(within(detail).getByTestId('payslip-net')).toHaveTextContent(/\d/);
  });

  it('switches payslip from the list and downloads the PDF', async () => {
    const user = userEvent.setup();
    URL.createObjectURL = vi.fn(() => 'blob:x');
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    renderView(<PayslipsView />);
    const rows = await screen.findAllByTestId('row-payslips');
    await user.click(rows[2]!);
    await user.click(await screen.findByTestId('btn-download-pdf'));
    await waitFor(() => expect(click).toHaveBeenCalled());
    click.mockRestore();
  });

  it('shows an error when the PDF fails', async () => {
    server.use(
      http.get('*/api/v1/me/payslips/:id/pdf', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'No PDF', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderView(<PayslipsView />);
    await user.click(await screen.findByTestId('btn-download-pdf'));
    expect(await screen.findByText(/could not download the pdf/i)).toBeInTheDocument();
  });

  it('shows the empty state', async () => {
    server.use(http.get('*/api/v1/me/payslips', () => HttpResponse.json({ data: [] })));
    renderView(<PayslipsView />);
    expect(await screen.findByText(/no payslips yet/i)).toBeInTheDocument();
  });

  it('shows an error state when the list fails', async () => {
    server.use(
      http.get('*/api/v1/me/payslips', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Down', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<PayslipsView />);
    expect((await screen.findAllByRole('alert'))[0]).toHaveTextContent(/down/i);
  });
});
