import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { setupMockApi } from '@/test/msw';
import { renderAdmin } from '@/features/ops/testing';
import { reportsHandlers } from '@/mocks/modules/reports';
import { coursesHandlers } from '@/mocks/modules/courses';
import { csvCell, toCsv } from '@/features/ops/http';
import { moneyText, toAmount, totalsText } from '@/features/ops/money';
import { diffRows } from '@/features/reports/audit';
import { isPayColumn } from '@/features/reports';
import { ReportsView } from './ReportsView';
import { BuilderView } from './BuilderView';
import { AuditLogView } from './AuditLogView';
import { PayrollHistoryView, periodLabel } from './PayrollHistoryView';
import { ExpenseHistoryView } from './ExpenseHistoryView';

vi.mock('next/navigation', () => ({ usePathname: () => '/admin/reports' }));
const server = setupMockApi();

describe('helpers', () => {
  it('neutralises spreadsheet formulas and quotes cells', () => {
    expect(csvCell('=SUM(A1)')).toBe("'=SUM(A1)");
    expect(csvCell('a,"b"')).toBe('"a,""b"""');
    expect(toCsv(['a', 'b'], [[1, '@x']])).toBe("a,b\r\n1,'@x");
  });
  it('formats money from data with the currency it came with', () => {
    expect(moneyText({ amount: 123456, currency: 'KES' })).toMatch(/KES|KSh/);
    expect(moneyText(null)).toBe('-');
    expect(toAmount(100, 'GHS')).toEqual({ minor: 100, currency: 'GHS' });
    expect(totalsText({ NGN: 100, KES: 500 }).more).toBe(1);
  });
  it('detects pay columns and computes audit diffs', () => {
    expect(isPayColumn({ key: 'net_pay', label: 'Net pay' })).toBe(true);
    expect(isPayColumn({ key: 'department', label: 'Department' })).toBe(false);
    expect(diffRows({ id: '1', action: 'x', before: { a: 1, b: 2 }, after: { a: 1, b: 3 } })).toEqual([
      { field: 'b', before: '2', after: '3' },
    ]);
    expect(periodLabel('2026-11')).toBe('Nov 2026');
  });
});

describe('ReportsView', () => {
  it('runs a report, shows the result with downloads, and lists recent exports and schedules', async () => {
    server.use(...reportsHandlers);
    const user = userEvent.setup();
    const click = vi.fn();
    const orig = HTMLAnchorElement.prototype.click;
    HTMLAnchorElement.prototype.click = click;
    URL.createObjectURL = vi.fn(() => 'blob:x');
    URL.revokeObjectURL = vi.fn();
    renderAdmin(<ReportsView />);
    const rows = await screen.findAllByTestId('row-report-library');
    await user.click(within(rows[0] as HTMLElement).getByTestId('btn-run'));
    expect(await screen.findByTestId('run-result')).toHaveTextContent('Payroll register');
    await user.click(screen.getByTestId('btn-export-csv'));
    await waitFor(() => expect(click).toHaveBeenCalled());
    await waitFor(() => expect(screen.getAllByTestId('row-recent-exports').length).toBeGreaterThan(1));
    expect(screen.getAllByTestId('row-schedules')).toHaveLength(1);
    HTMLAnchorElement.prototype.click = orig;
  });

  it('deletes a schedule after confirmation and creates one with validation', async () => {
    server.use(...reportsHandlers);
    const user = userEvent.setup();
    renderAdmin(<ReportsView />);
    await user.click(await screen.findByTestId('btn-schedule'));
    const d = await screen.findByTestId('dialog-schedule');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-report')).toBeInTheDocument();
    expect(within(d).getByTestId('error-recipients')).toBeInTheDocument();
    await user.selectOptions(within(d).getByTestId('field-report'), 'rp-1');
    await user.type(within(d).getByTestId('field-recipients'), 'not-an-email');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-recipients')).toHaveTextContent('valid email');
    await user.clear(within(d).getByTestId('field-recipients'));
    await user.type(within(d).getByTestId('field-recipients'), 'hr@cray.test');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-schedules')).toHaveLength(2));
    const row = screen.getAllByTestId('row-schedules')[0] as HTMLElement;
    await user.click(within(row).getByTestId('btn-delete'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getAllByTestId('row-schedules')).toHaveLength(1));
  });

  it('shows an error state when the library fails', async () => {
    server.use(
      http.get('*/api/v1/admin/reports/library', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'down', request_id: 'r9' } },
          { status: 500 },
        ),
      ),
      ...reportsHandlers,
    );
    renderAdmin(<ReportsView />);
    expect(await screen.findByText(/down/)).toBeInTheDocument();
  });
});

describe('BuilderView', () => {
  async function pick(user: ReturnType<typeof userEvent.setup>) {
    await screen.findByTestId('field-dataset');
    await user.type(screen.getByTestId('field-name'), 'People by dept');
    await user.selectOptions(screen.getByTestId('field-dataset'), 'employees');
  }

  it('hides pay columns without payroll:read and always shows the masked notice', async () => {
    server.use(...reportsHandlers);
    const user = userEvent.setup();
    renderAdmin(<BuilderView />, ['reports:read']);
    await pick(user);
    const labels = screen.getAllByTestId('column-option').map((c) => c.closest('label')?.textContent);
    expect(labels).toEqual(['Employee', 'Department', 'Entity']);
    expect(screen.getByTestId('pay-columns-notice')).toHaveTextContent('Payroll viewer');
  });

  it('offers pay columns with payroll:read, previews, saves and schedules', async () => {
    server.use(...reportsHandlers);
    const user = userEvent.setup();
    renderAdmin(<BuilderView />, ['reports:read', 'payroll:read']);
    await pick(user);
    expect(screen.getAllByTestId('column-option')).toHaveLength(5);
    await user.click(screen.getByTestId('btn-preview'));
    expect(await screen.findByTestId('error-columns')).toBeInTheDocument();
    await user.click(screen.getAllByTestId('column-option')[0] as HTMLElement);
    await user.click(screen.getAllByTestId('column-option')[1] as HTMLElement);
    await user.click(screen.getByTestId('btn-add-filter'));
    await user.selectOptions(screen.getByTestId('field-group-by'), 'department');
    await user.selectOptions(screen.getByTestId('field-sort'), 'name');
    await user.click(screen.getByTestId('btn-preview'));
    expect((await screen.findAllByTestId('row-preview')).length).toBe(2);
    await user.click(screen.getByTestId('btn-save-report'));
    await user.click(screen.getByTestId('btn-schedule'));
    const d = await screen.findByTestId('dialog-schedule');
    await user.selectOptions(within(d).getByTestId('field-frequency'), 'weekly');
    await user.type(within(d).getByTestId('field-recipients'), 'hr@cray.test');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-schedule')).toBeNull());
  });
});

describe('AuditLogView', () => {
  it('lists events, opens the diff, filters sensitive, verifies the chain', async () => {
    server.use(...reportsHandlers, ...coursesHandlers);
    const user = userEvent.setup();
    renderAdmin(<AuditLogView />);
    const rows = await screen.findAllByTestId('row-audit');
    expect(rows).toHaveLength(3);
    expect(within(rows[0] as HTMLElement).getByTestId('cell-audit-actor')).toHaveTextContent('Amina Okafor');
    await user.click(rows[1] as HTMLElement);
    expect(await screen.findByTestId('audit-diff')).toHaveTextContent('****2222');
    await user.keyboard('{Escape}');

    await user.click(screen.getByTestId('toggle-sensitive'));
    await waitFor(() => expect(screen.getAllByTestId('row-audit')).toHaveLength(1));

    expect(screen.queryByTestId('chain-status')).toBeNull();
    await user.click(screen.getByTestId('btn-verify-chain'));
    expect(await screen.findByTestId('chain-status')).toHaveTextContent(/verified/i);
  });

  it('reports a broken chain and confirms before exporting', async () => {
    server.use(
      http.get('*/api/v1/admin/audit/verify', () => HttpResponse.json({ valid: false, broken_at: 17 })),
      ...reportsHandlers,
      ...coursesHandlers,
    );
    const user = userEvent.setup();
    URL.createObjectURL = vi.fn(() => 'blob:x');
    URL.revokeObjectURL = vi.fn();
    renderAdmin(<AuditLogView />);
    await user.click(await screen.findByTestId('btn-verify-chain'));
    expect(await screen.findByTestId('chain-status')).toHaveTextContent(/broken at entry 17/i);
    await user.click(screen.getByTestId('btn-export'));
    expect(await screen.findByText('Export the audit log?')).toBeInTheDocument();
    await user.click(screen.getByTestId('btn-confirm'));
    await waitFor(() => expect(screen.queryByText('Export the audit log?')).toBeNull());
  });
});

describe('history views', () => {
  it('payroll history: KPIs per currency, files and status', async () => {
    server.use(...reportsHandlers, ...coursesHandlers);
    renderAdmin(<PayrollHistoryView />);
    expect(await screen.findAllByTestId('row-payroll-history')).toHaveLength(3);
    expect(screen.getAllByTestId('status-run')[0]).toHaveTextContent('Paid');
    expect(screen.getByText(/more currencies/)).toBeInTheDocument();
    expect(screen.getByTestId('btn-file-bank')).toBeInTheDocument();
    expect(screen.getAllByRole('link', { name: /Open Nov 2026/ })[0]).toHaveAttribute(
      'href',
      '/admin/payroll/runs/pr-1',
    );
  });

  it('expense history: ledger, stats and filter', async () => {
    server.use(...reportsHandlers, ...coursesHandlers);
    const user = userEvent.setup();
    renderAdmin(<ExpenseHistoryView />);
    expect(await screen.findAllByTestId('row-expense-history')).toHaveLength(2);
    expect(await screen.findByText('1,284')).toBeInTheDocument();
    expect(screen.getAllByTestId('status-expense')[1]).toHaveTextContent('Flagged');
    await user.type(screen.getByTestId('search-expense-history'), 'Tunde');
    await waitFor(() => expect(screen.getAllByTestId('row-expense-history')).toHaveLength(1));
  });
});
