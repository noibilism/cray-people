import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { resetSelfService } from '@/mocks/modules/selfservice';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { BenefitsView } from './BenefitsView';

const server = setupMockApi();
beforeEach(() => resetSelfService());

describe('BenefitsView', () => {
  it('lists plans, open enrolment and dependants', async () => {
    renderView(<BenefitsView />);
    expect(await screen.findAllByTestId('benefit-plan')).toHaveLength(3);
    expect(screen.getByText(/open enrolment closes/i)).toBeInTheDocument();
    expect(await screen.findByTestId('row-dependants')).toHaveTextContent('Kofi Bello');
    expect(screen.getByTestId('status-enrolment')).toHaveTextContent(/not enrolled/i);
  });

  it('adds a dependant with validation', async () => {
    const user = userEvent.setup();
    renderView(<BenefitsView />);
    await user.click(await screen.findByTestId('btn-add-dependant'));
    const d = await screen.findByTestId('dialog-dependant');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-name')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-name'), 'Ada Bello');
    await user.type(within(d).getByTestId('field-dob'), '2020-02-02');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-dependants')).toHaveLength(2));
  });

  it('removes a dependant after confirmation', async () => {
    const user = userEvent.setup();
    renderView(<BenefitsView />);
    const row = await screen.findByTestId('row-dependants');
    await user.click(within(row).getByTestId('btn-remove'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.queryByTestId('row-dependants')).not.toBeInTheDocument());
  });

  it('enrols in a plan and shows the premium', async () => {
    const user = userEvent.setup();
    renderView(<BenefitsView />);
    const plan = (await screen.findAllByTestId('benefit-plan'))[2]!;
    await user.click(within(plan).getByTestId('btn-enrol'));
    const d = await screen.findByTestId('dialog-enrol');
    expect(within(d).getByTestId('premium')).toHaveTextContent(/\d/);
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getByTestId('status-enrolment')).toHaveTextContent(/pending/i));
  });

  it('blocks enrolment when too many dependants are chosen', async () => {
    server.use(
      http.get('*/api/v1/me/dependants', () =>
        HttpResponse.json({
          data: Array.from({ length: 5 }, (_, i) => ({
            id: `x${i}`,
            name: `Kid ${i}`,
            relationship: 'child',
            dob: '2020-01-01',
          })),
        }),
      ),
    );
    const user = userEvent.setup();
    renderView(<BenefitsView />);
    await user.click(within((await screen.findAllByTestId('benefit-plan'))[0]!).getByTestId('btn-enrol'));
    const d = await screen.findByTestId('dialog-enrol');
    expect(await within(d).findByTestId('form-error')).toHaveTextContent(/up to 4/i);
    expect(within(d).getByTestId('btn-submit')).toBeDisabled();
  });

  it('shows an empty plans state and an error state', async () => {
    server.use(http.get('*/api/v1/me/benefits', () => HttpResponse.json({ data: { plans: [] } })));
    const { unmount } = renderView(<BenefitsView />);
    expect(await screen.findByText(/no plans are open to you/i)).toBeInTheDocument();
    unmount();
    server.use(
      http.get('*/api/v1/me/benefits', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Nope', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<BenefitsView />);
    expect(await screen.findByRole('alert')).toHaveTextContent(/nope/i);
  });
});
