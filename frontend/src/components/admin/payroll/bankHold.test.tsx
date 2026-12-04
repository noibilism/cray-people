import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { adminSession, renderWithApp } from '@/components/admin/workflow/test-utils';
import { createPayrollHandlers, type BankHoldState } from '@/mocks/modules/admin-payroll';
import { workflowSupportHandlers } from '@/mocks/modules/workflow-support';
import { setupMockApi } from '@/test/msw';
import {
  bankStatusMeta,
  eventKind,
  eventLabel,
  exceptionMeta,
  hasHeldLines,
  type PayrollRun,
} from '@/features/admin-payroll/schemas';
import { exceptionHeadline } from './BankExceptionsPanel';
import { bankSummary, ProfilesPanel } from './ProfilesPanel';
import { RunView } from './RunView';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn() }),
  usePathname: () => '/admin/payroll',
}));

const server = setupMockApi();
const actor = { id: 'u-amina' };
let state: BankHoldState;
let n = 0;

function use(bankHold = true) {
  actor.id = 'u-amina';
  state = { released: false, nothingPayable: false };
  server.use(...createPayrollHandlers(actor, { bankHold, state }), ...workflowSupportHandlers);
}

/** A run waiting for approval, prepared by Amina; the checker then opens it. */
async function pendingRun(): Promise<string> {
  const { api } = await import('@/lib/api');
  const run = (
    await api.post<{ data: { id: string } }>('/admin/payroll/runs', {
      entity: 'ent-1',
      period: `20${40 + n++}-01`,
      pay_group: 'pg-1',
    })
  ).data;
  await api.post(`/admin/payroll/runs/${run.id}/calculate`);
  await api.post(`/admin/payroll/runs/${run.id}/submit`);
  actor.id = 'u-checker';
  return run.id;
}

beforeEach(() => {
  n = 0;
});

describe('bank hold helpers', () => {
  it('tells blocking exceptions from warnings', () => {
    expect(exceptionMeta('bank_on_hold', 'blocks_payment')).toMatchObject({ kind: 'bad', blocks: true });
    expect(exceptionMeta('bank_missing', 'blocks_payment')).toMatchObject({ kind: 'bad', blocks: true });
    expect(exceptionMeta('bank_change_pending', 'warning')).toMatchObject({ kind: 'warn', blocks: false });
    expect(exceptionMeta('bank_changed_after_calculation', 'warning').label).toMatch(/after calculation/);
    expect(exceptionMeta('something_new', 'warning').label).toBe('Something new');
  });

  it('words the bank status column', () => {
    expect(bankStatusMeta({ bank_status: 'ok' }).label).toBe('Ok');
    expect(bankStatusMeta({}).label).toBe('Ok');
    expect(bankStatusMeta({ bank_status: 'prior_in_use', bank_pending_from: '2026-12-09' }).label).toBe(
      'Previous account in use until 09 Dec 2026',
    );
    expect(bankStatusMeta({ bank_status: 'on_hold', excluded_from_payment: true }).label).toBe(
      'On hold, not paid',
    );
    expect(bankStatusMeta({ bank_status: 'missing', excluded_from_payment: true }).label).toBe('No bank');
  });

  it('labels the new timeline actions', () => {
    expect(eventLabel('exceptions_acknowledged')).toBe('Bank exceptions acknowledged');
    expect(eventLabel('payment_held')).toBe('Lines held, not paid');
    expect(eventLabel('input_added')).toBe('Input added');
    expect(eventLabel('brand_new_thing')).toBe('Brand new thing');
    expect(eventKind('payment_held')).toBe('warn');
    expect(eventKind('exceptions_acknowledged')).toBe('info');
  });

  it('builds the headline from the summary and spots held lines', () => {
    expect(exceptionHeadline({ count: 2, excluded_count: 3, excluded_net_minor: 1_000_000 }, 'NGN')).toMatch(
      /^3 lines not paid, total .*10,000.* held$/,
    );
    expect(exceptionHeadline({ count: 1, excluded_count: 1, excluded_net_minor: 5000 }, 'NGN')).toMatch(
      /^1 line not paid/,
    );
    expect(exceptionHeadline({ count: 2, excluded_count: 0 }, 'NGN')).toBe(
      '2 bank warnings, every line will be paid',
    );
    const run = {
      status: 'approved',
      payout_status: 'partial',
      events: [{ action: 'payment_held' }],
    } as unknown as PayrollRun;
    expect(hasHeldLines(run)).toBe(true);
    expect(hasHeldLines({ ...run, payout_status: 'completed' } as PayrollRun)).toBe(false);
    expect(hasHeldLines({ ...run, status: 'paid' } as PayrollRun)).toBe(false);
  });

  it('summarises what payroll pays and the pending change', () => {
    expect(
      bankSummary({
        bank_account: '****1234',
        bank_on_hold: true,
        bank_effective_from: '2026-12-09',
        pending_bank: { bank_name: 'Zenith', account_masked: '****5678', effective_from: '2026-12-09' },
      }).pending,
    ).toBe('Change pending until 09 Dec 2026; payroll still pays ****1234');
    expect(
      bankSummary({ bank_account: '', bank_on_hold: true, bank_effective_from: '2026-12-09' }).pending,
    ).toMatch(/no account can be paid yet/);
    expect(bankSummary({ bank_account: '****1234' }).pending).toBeNull();
  });
});

describe('RunView bank exceptions', () => {
  it('lists exceptions, tags the lines and requires an acknowledgement to approve', async () => {
    use();
    const id = await pendingRun();
    const user = userEvent.setup();
    renderWithApp(<RunView id={id} />, adminSession({ id: 'u-checker' }));

    const panel = await screen.findByTestId('bank-exceptions');
    expect(within(panel).getByTestId('exception-headline')).toHaveTextContent(
      /1 line not paid, total .*380,000.* held/,
    );
    const rows = within(panel).getAllByTestId('row-bank-exception');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveAttribute('data-severity', 'blocks_payment');
    expect(rows[0]).toHaveTextContent('Wanjiru Kamau');
    expect(rows[0]).toHaveTextContent('EMP-005');
    expect(rows[0]).toHaveTextContent(/Not paid: bank on hold/);
    expect(within(rows[0]!).getByTestId('exception-paying')).toHaveTextContent('None, line not paid');
    expect(within(rows[0]!).getByTestId('exception-pending')).toHaveTextContent(
      'Zenith Bank ****5678, effective 09 Dec 2026',
    );
    expect(within(rows[0]!).getByTestId('exception-ack')).toHaveTextContent('Not acknowledged yet');
    expect(rows[1]).toHaveAttribute('data-severity', 'warning');
    expect(within(rows[1]!).getByTestId('exception-paying')).toHaveTextContent('Access Bank ****1234');
    expect(within(rows[1]!).getByTestId('exception-severity')).toHaveTextContent('Bank change pending');

    // Lines table
    const lines = await screen.findAllByTestId('row-run-line');
    const status = (name: string) =>
      within(lines.find((l) => l.textContent?.includes(name))!).getByTestId('cell-bank-status');
    expect(status('Wanjiru Kamau')).toHaveTextContent('On hold, not paid');
    expect(status('Tunde Bello')).toHaveTextContent('Previous account in use until 09 Dec 2026');
    expect(status('Kwame Mensah')).toHaveTextContent('Ok');

    // Approve needs the acknowledgement
    await user.click(screen.getByTestId('btn-approve'));
    const d = await screen.findByTestId('dialog-approve-exceptions');
    expect(within(d).getAllByTestId('row-bank-exception')).toHaveLength(2);
    expect(within(d).getByText('I have reviewed these bank exceptions')).toBeInTheDocument();
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-acknowledge')).toBeInTheDocument();
    expect(screen.getByTestId('status-run')).toHaveTextContent(/pending approval/i);
    await user.click(within(d).getByTestId('field-acknowledge'));
    await user.type(within(d).getByTestId('field-note'), 'Checked with HR');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getByTestId('status-run')).toHaveTextContent(/approved/i));

    // Timeline shows the acknowledgement
    const events = await screen.findAllByTestId('row-run-event');
    expect(events.map((e) => e.getAttribute('data-action'))).toContain('exceptions_acknowledged');
    expect(screen.getByText('Bank exceptions acknowledged')).toBeInTheDocument();
    expect(screen.getAllByTestId('exception-ack')[0]).toHaveTextContent(/Acknowledged by Finance checker/);
  });

  it('pays what it can, says lines are held, then pays again once the account is effective', async () => {
    use();
    const id = await pendingRun();
    const user = userEvent.setup();
    const { api } = await import('@/lib/api');
    await api.post(`/admin/payroll/runs/${id}/approve`, { acknowledge_exceptions: true });
    renderWithApp(<RunView id={id} />, adminSession({ id: 'u-checker' }));

    await user.click(await screen.findByTestId('btn-pay'));
    expect(await screen.findByTestId('pay-held-warning')).toHaveTextContent(
      /1 line with a bank account on hold/,
    );
    await user.click(screen.getByTestId('btn-confirm'));
    const notice = await screen.findByTestId('held-lines-notice');
    expect(notice).toHaveTextContent('1 line held; pay again when the account is effective');
    expect(screen.getByTestId('status-run')).toHaveTextContent(/approved/i);
    expect(screen.getByTestId('btn-pay')).toHaveTextContent('Pay again');
    expect(screen.getAllByTestId('row-run-event').map((e) => e.getAttribute('data-action'))).toContain(
      'payment_held',
    );

    state.released = true;
    await user.click(screen.getByTestId('btn-pay'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('status-run')).toHaveTextContent(/paid/i));
    expect(screen.queryByTestId('held-lines-notice')).toBeNull();
    expect(screen.queryByTestId('bank-exceptions')).toBeNull();
  });

  it('explains when nothing could be paid (409 bank_on_hold)', async () => {
    use();
    const id = await pendingRun();
    const user = userEvent.setup();
    const { api } = await import('@/lib/api');
    await api.post(`/admin/payroll/runs/${id}/approve`, { acknowledge_exceptions: true });
    state.nothingPayable = true;
    renderWithApp(<RunView id={id} />, adminSession({ id: 'u-checker' }));
    await user.click(await screen.findByTestId('btn-pay'));
    await user.click(await screen.findByTestId('btn-confirm'));
    const d = await screen.findByTestId('dialog-confirm');
    expect(await within(d).findByRole('alert')).toHaveTextContent(
      /Nothing can be paid yet: 2 lines have a bank account on hold or missing/,
    );
    expect(screen.getByTestId('status-run')).toHaveTextContent(/approved/i);
    expect(screen.queryByTestId('held-lines-notice')).toBeNull();
  });

  it('sends no body when no acknowledgement is needed', async () => {
    use(false);
    const id = await pendingRun();
    let seen: string | null = null;
    server.use(
      http.post('*/api/v1/admin/payroll/runs/:id/approve', async ({ request }) => {
        seen = await request.clone().text();
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderWithApp(<RunView id={id} />, adminSession({ id: 'u-checker' }));
    await user.click(await screen.findByTestId('btn-approve'));
    expect(screen.queryByTestId('dialog-approve-exceptions')).toBeNull();
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('status-run')).toHaveTextContent(/approved/i));
    expect(seen).toBe('');
    expect(screen.queryByTestId('bank-exceptions')).toBeNull();
  });

  it('reopens with the list when the server answers 409 exceptions_unacknowledged', async () => {
    use(false);
    const id = await pendingRun();
    let calls = 0;
    let changed = false;
    server.use(
      http.post('*/api/v1/admin/payroll/runs/:id/approve', async ({ request }) => {
        calls += 1;
        if (calls === 1) {
          changed = true;
          return HttpResponse.json(
            {
              error: {
                code: 'conflict',
                message: '1 bank exceptions must be acknowledged',
                details: { code: 'exceptions_unacknowledged', unacknowledged: 1, excluded_count: 1 },
                request_id: 'r1',
              },
            },
            { status: 409 },
          );
        }
        expect(await request.clone().json()).toEqual({ acknowledge_exceptions: true });
        changed = false;
        return undefined;
      }),
      http.get('*/api/v1/admin/payroll/runs/:id', ({ params }) =>
        changed
          ? HttpResponse.json({
              data: {
                id: params.id,
                period: '2040-01',
                status: 'pending_approval',
                currency: 'NGN',
                created_by: 'u-amina',
                employee_count: 6,
                total_net_minor: 1000000,
                exceptions: [
                  {
                    employee_id: 'e5',
                    employee_name: 'Wanjiru Kamau',
                    employee_number: 'EMP-005',
                    code: 'bank_missing',
                    severity: 'blocks_payment',
                    message: 'No bank account',
                    excluded_from_payment: true,
                    net_minor: 100000,
                    currency: 'NGN',
                    paying_account: null,
                    pending_account: null,
                    acknowledged: false,
                  },
                ],
                exception_summary: {
                  count: 1,
                  unacknowledged: 1,
                  excluded_count: 1,
                  excluded_net_minor: 100000,
                  requires_acknowledgement: true,
                },
              },
            })
          : undefined,
      ),
    );
    const user = userEvent.setup();
    renderWithApp(<RunView id={id} />, adminSession({ id: 'u-checker' }));
    await user.click(await screen.findByTestId('btn-approve'));
    await user.click(await screen.findByTestId('btn-confirm'));
    const d = await screen.findByTestId('dialog-approve-exceptions');
    expect(within(d).getByTestId('row-bank-exception')).toHaveTextContent('Not paid: no bank');
    await user.click(within(d).getByTestId('field-acknowledge'));
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getByTestId('status-run')).toHaveTextContent(/approved/i));
    expect(calls).toBe(2);
  });

  it('hides approval from people without payroll:approve but still shows the exceptions', async () => {
    use();
    const id = await pendingRun();
    renderWithApp(<RunView id={id} />, adminSession({ permissions: ['payroll:read'] }));
    expect(await screen.findByTestId('bank-exceptions')).toBeInTheDocument();
    expect(screen.queryByTestId('btn-approve')).toBeNull();
  });

  it('shows an error state when the run cannot load', async () => {
    use();
    server.use(
      http.get('*/api/v1/admin/payroll/runs/:id', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'boom', request_id: 'r9' } },
          { status: 500 },
        ),
      ),
    );
    renderWithApp(<RunView id="run-1" />);
    expect(await screen.findByText('Could not load this run')).toBeInTheDocument();
  });
});

describe('Pay profiles', () => {
  it('shows what payroll pays today and the pending change', async () => {
    use();
    renderWithApp(<ProfilesPanel />);
    const rows = await screen.findAllByTestId('row-pay-profile');
    expect(rows.length).toBe(6);
    const tunde = rows.find((r) => r.textContent?.includes('Tunde Bello'))!;
    expect(within(tunde).getByTestId('profile-bank-account')).toHaveTextContent('****1234');
    expect(within(tunde).getByTestId('profile-bank-status')).toHaveTextContent(
      'Change pending until 09 Dec 2026; payroll still pays ****1234',
    );
    const wanjiru = rows.find((r) => r.textContent?.includes('Wanjiru'))!;
    expect(within(wanjiru).getByTestId('profile-bank-status')).toHaveTextContent(
      /no account can be paid yet/,
    );
    expect(
      within(rows.find((r) => r.textContent?.includes('Kwame'))!).getByTestId('profile-bank-status'),
    ).toHaveTextContent('Ok');
  });

  it('shows an empty state for a search with no match', async () => {
    use();
    renderWithApp(<ProfilesPanel />);
    await screen.findAllByTestId('row-pay-profile');
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search pay profiles' }), 'zzzz');
    expect(await screen.findByText('No pay profile matches that search')).toBeInTheDocument();
  });
});
