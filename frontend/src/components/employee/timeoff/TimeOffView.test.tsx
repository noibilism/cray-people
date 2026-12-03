import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { resetSelfService } from '@/mocks/modules/selfservice';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { TimeOffView } from './TimeOffView';

const server = setupMockApi();
beforeEach(() => resetSelfService());

const monday = () => {
  const d = new Date();
  d.setUTCDate(d.getUTCDate() + 40);
  while (d.getUTCDay() !== 1) d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString().slice(0, 10);
};

describe('TimeOffView', () => {
  it('shows balances per leave type and the request history', async () => {
    renderView(<TimeOffView />);
    const balances = await screen.findAllByTestId('leave-balance');
    expect(balances).toHaveLength(2);
    expect(within(balances[0]!).getByText(/annual leave/i)).toBeInTheDocument();
    expect(await screen.findAllByTestId('row-leave-requests')).toHaveLength(2);
    expect(screen.queryByTestId('tab-team-requests')).not.toBeInTheDocument();
  });

  it('submits a request and shows it as pending', async () => {
    const user = userEvent.setup({ applyAccept: false });
    renderView(<TimeOffView />);
    await user.click(await screen.findByTestId('btn-request-leave'));
    const d = await screen.findByTestId('dialog-leave-request');
    const day = monday();
    await user.type(within(d).getByTestId('field-start'), day);
    await user.type(within(d).getByTestId('field-reason'), 'Dentist appointment');
    expect(await within(d).findByTestId('leave-preview')).toHaveTextContent(/1 working day/);
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-leave-request')).not.toBeInTheDocument());
    expect(await screen.findByText('Dentist appointment')).toBeInTheDocument();
  });

  it('validates the form before calling the API', async () => {
    const user = userEvent.setup();
    renderView(<TimeOffView />);
    await user.click(await screen.findByTestId('btn-request-leave'));
    const d = await screen.findByTestId('dialog-leave-request');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-start')).toBeInTheDocument();
  });

  it('blocks a request longer than the balance with a form error', async () => {
    const user = userEvent.setup();
    renderView(<TimeOffView />);
    await user.click(await screen.findByTestId('btn-request-leave'));
    const d = await screen.findByTestId('dialog-leave-request');
    await user.type(within(d).getByTestId('field-start'), monday());
    fireEvent.change(within(d).getByTestId('field-end'), { target: { value: '2030-01-01' } });
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('form-error')).toHaveTextContent(/left of annual leave/i);
  });

  it('maps server validation_failed details onto fields', async () => {
    server.use(
      http.post('*/api/v1/me/leave/requests', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: 'Overlaps an approved request',
              details: { fields: { start: 'Overlaps another request' } },
              request_id: 'r1',
            },
          },
          { status: 422 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderView(<TimeOffView />);
    await user.click(await screen.findByTestId('btn-request-leave'));
    const d = await screen.findByTestId('dialog-leave-request');
    await user.type(within(d).getByTestId('field-start'), monday());
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-start')).toHaveTextContent('Overlaps another request');
    expect(within(d).getByTestId('form-error')).toHaveTextContent(/overlaps/i);
  });

  it('cancels a pending request after confirmation', async () => {
    const user = userEvent.setup();
    renderView(<TimeOffView />);
    const rows = await screen.findAllByTestId('row-leave-requests');
    const pending = rows.find((r) => within(r).queryByTestId('btn-cancel'))!;
    await user.click(within(pending).getByTestId('btn-cancel'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(pending).getByTestId('status-leave')).toHaveTextContent(/cancelled/i));
  });

  it('shows the team calendar with public holidays', async () => {
    const user = userEvent.setup();
    renderView(<TimeOffView />);
    await user.click(await screen.findByTestId('tab-calendar'));
    expect(await screen.findByTestId('team-calendar')).toBeInTheDocument();
    expect((await screen.findAllByTestId('holiday')).length).toBeGreaterThan(0);
    await user.click(screen.getByLabelText('Next month'));
    expect(screen.getByTestId('team-calendar')).toBeInTheDocument();
  });

  it('gives managers an approvals tab with approve and reject', async () => {
    server.use(
      http.get('*/api/v1/team/leave/requests', () =>
        HttpResponse.json({
          data: [
            {
              id: 'tl9',
              type: 'annual',
              type_name: 'Annual leave',
              start: '2030-01-07',
              end: '2030-01-08',
              days: 2,
              reason: 'Wedding',
              status: 'pending',
              employee_name: 'Ngozi Eze',
            },
          ],
        }),
      ),
      http.post('*/api/v1/team/leave/requests/:id/:action', () => HttpResponse.json({ data: {} })),
    );
    const user = userEvent.setup();
    renderView(<TimeOffView />);
    await user.click(await screen.findByTestId('tab-team-requests'));
    const row = await screen.findByTestId('row-team-leave');
    expect(row).toHaveTextContent('Ngozi Eze');
    await user.click(within(row).getByTestId('btn-reject'));
    const dlg = await screen.findByTestId('dialog-reject');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('error-reason')).toBeInTheDocument();
    await user.type(within(dlg).getByTestId('field-reason'), 'Team coverage');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-reject')).not.toBeInTheDocument());
    await user.click(within(row).getByTestId('btn-approve'));
  });

  it('shows an error state with retry when balances fail', async () => {
    server.use(
      http.get('*/api/v1/me/leave/balances', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Boom', details: {}, request_id: 'rq9' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<TimeOffView />);
    expect(await screen.findByRole('alert')).toHaveTextContent(/boom/i);
  });

  it('shows an empty state when there are no leave types', async () => {
    server.use(http.get('*/api/v1/me/leave/balances', () => HttpResponse.json({ data: [] })));
    renderView(<TimeOffView />);
    expect(await screen.findByText(/no leave types yet/i)).toBeInTheDocument();
  });
});
