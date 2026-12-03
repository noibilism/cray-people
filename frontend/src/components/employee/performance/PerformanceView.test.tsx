import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { resetSelfService } from '@/mocks/modules/selfservice';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { PerformanceView } from './PerformanceView';

const server = setupMockApi();
beforeEach(() => resetSelfService());

describe('PerformanceView', () => {
  it('shows goals, review status and feedback', async () => {
    renderView(<PerformanceView />);
    expect(await screen.findAllByTestId('row-goals')).toHaveLength(2);
    expect(screen.getByTestId('review-status')).toHaveTextContent(/self review due/i);
    expect(await screen.findByTestId('list-feedback')).toHaveTextContent(/retry logic/);
  });

  it('adds a goal with validation', async () => {
    const user = userEvent.setup();
    renderView(<PerformanceView />);
    await user.click(await screen.findByTestId('btn-add-goal'));
    const d = await screen.findByTestId('dialog-goal');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-title')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-title'), 'Learn Go');
    await user.type(within(d).getByTestId('field-target'), '100');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-goals')).toHaveLength(3));
  });

  it('updates progress on an existing goal', async () => {
    const user = userEvent.setup();
    renderView(<PerformanceView />);
    const row = (await screen.findAllByTestId('row-goals'))[0]!;
    await user.click(within(row).getByTestId('btn-edit'));
    const d = await screen.findByTestId('dialog-goal');
    await user.clear(within(d).getByTestId('field-progress'));
    await user.type(within(d).getByTestId('field-progress'), '90');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-goal')).not.toBeInTheDocument());
  });

  it('gives feedback to a colleague found in the directory', async () => {
    server.use(
      http.get('*/api/v1/directory', () => HttpResponse.json({ data: [{ id: 'p1', name: 'Kwame Mensah' }] })),
    );
    const user = userEvent.setup();
    renderView(<PerformanceView />);
    await user.click(await screen.findByTestId('btn-give-feedback'));
    const d = await screen.findByTestId('dialog-feedback');
    await user.type(within(d).getByTestId('field-to'), 'Kwame');
    await user.type(within(d).getByTestId('field-message'), 'Great job on the launch');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-feedback')).not.toBeInTheDocument());
  });

  it('reports an unknown colleague on the field', async () => {
    server.use(http.get('*/api/v1/directory', () => HttpResponse.json({ data: [] })));
    const user = userEvent.setup();
    renderView(<PerformanceView />);
    await user.click(await screen.findByTestId('btn-give-feedback'));
    const d = await screen.findByTestId('dialog-feedback');
    await user.type(within(d).getByTestId('field-to'), 'Nobody');
    await user.type(within(d).getByTestId('field-message'), 'Hello there friend');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-to')).toBeInTheDocument();
  });

  it('submits a self review', async () => {
    const user = userEvent.setup();
    renderView(<PerformanceView />);
    await user.click(await screen.findByTestId('btn-start-self-review'));
    const d = await screen.findByTestId('dialog-self-review');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-summary')).toBeInTheDocument();
    await user.type(
      within(d).getByTestId('field-summary'),
      'I shipped the wallet API and mentored two engineers.',
    );
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-self-review')).not.toBeInTheDocument());
  });

  it('gives managers a team review tab', async () => {
    server.use(
      http.get('*/api/v1/team/reviews', () =>
        HttpResponse.json({
          data: [
            { id: 'tr1', employee_name: 'Ngozi Eze', status: 'awaiting_manager', self_summary: 'Did well' },
          ],
        }),
      ),
    );
    const user = userEvent.setup();
    renderView(<PerformanceView />);
    await user.click(await screen.findByTestId('tab-team-reviews'));
    const row = await screen.findByTestId('row-team-reviews');
    await user.click(within(row).getByTestId('btn-review'));
    const d = await screen.findByTestId('dialog-manager-review');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-rating')).toBeInTheDocument();
    await user.selectOptions(within(d).getByTestId('field-rating'), '4');
    await user.type(within(d).getByTestId('field-comment'), 'Strong half, keep going.');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-manager-review')).not.toBeInTheDocument());
  });

  it('handles no cycle and errors', async () => {
    server.use(http.get('*/api/v1/me/performance', () => HttpResponse.json({ data: { goals: [] } })));
    const { unmount } = renderView(<PerformanceView />);
    expect(await screen.findByText(/no goals yet/i)).toBeInTheDocument();
    expect(screen.getByTestId('review-status')).toHaveTextContent(/no review cycle/i);
    unmount();
    server.use(
      http.get('*/api/v1/me/performance', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Bad', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<PerformanceView />);
    expect(await screen.findByRole('alert')).toHaveTextContent(/bad/i);
  });
});
