import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { resetSelfService } from '@/mocks/modules/selfservice';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { DevicesView } from './DevicesView';

const server = setupMockApi();
beforeEach(() => resetSelfService());

describe('DevicesView', () => {
  it('lists devices with acknowledgement status', async () => {
    renderView(<DevicesView />);
    const rows = await screen.findAllByTestId('row-devices');
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByTestId('status-device')).toHaveTextContent(/awaiting/i);
    expect(screen.getByRole('status')).toHaveTextContent(/CRY-LT-0418/);
  });

  it('acknowledges a device after confirmation', async () => {
    const user = userEvent.setup();
    renderView(<DevicesView />);
    const row = (await screen.findAllByTestId('row-devices'))[0]!;
    await user.click(within(row).getByTestId('btn-acknowledge'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(row).getByTestId('status-device')).toHaveTextContent(/acknowledged/i));
  });

  it('reports an issue with validation', async () => {
    const user = userEvent.setup();
    renderView(<DevicesView />);
    const row = (await screen.findAllByTestId('row-devices'))[0]!;
    await user.click(within(row).getByTestId('btn-report-issue'));
    const d = await screen.findByTestId('dialog-device-issue');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-description')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-description'), 'Screen flickers when charging');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-device-issue')).not.toBeInTheDocument());
  });

  it('shows server errors on the form', async () => {
    server.use(
      http.post('*/api/v1/me/devices/:id/report-issue', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: 'Too vague',
              details: { fields: { description: 'Add detail' } },
              request_id: 'x',
            },
          },
          { status: 422 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderView(<DevicesView />);
    await user.click(
      within((await screen.findAllByTestId('row-devices'))[0]!).getByTestId('btn-report-issue'),
    );
    const d = await screen.findByTestId('dialog-device-issue');
    await user.type(within(d).getByTestId('field-description'), 'It is broken somehow');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-description')).toHaveTextContent('Add detail');
    expect(within(d).getByTestId('form-error')).toBeInTheDocument();
  });

  it('handles empty and error states', async () => {
    server.use(http.get('*/api/v1/me/devices', () => HttpResponse.json({ data: [] })));
    const { unmount } = renderView(<DevicesView />);
    expect(await screen.findByText(/no devices assigned/i)).toBeInTheDocument();
    unmount();
    server.use(
      http.get('*/api/v1/me/devices', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Oops', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<DevicesView />);
    expect(await screen.findByRole('alert')).toHaveTextContent(/oops/i);
  });
});
