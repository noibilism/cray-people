import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { resetSelfService } from '@/mocks/modules/selfservice';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { SurveyForm } from './SurveyForm';
import { SurveysList } from './SurveysList';

const server = setupMockApi();
beforeEach(() => resetSelfService());

describe('SurveysList', () => {
  it('lists surveys with anonymous badges and status', async () => {
    renderView(<SurveysList />);
    const cards = await screen.findAllByTestId('survey-card');
    expect(cards).toHaveLength(2);
    expect(within(cards[0]!).getByTestId('badge-anonymous')).toBeInTheDocument();
    expect(within(cards[0]!).getByTestId('status-survey')).toHaveTextContent(/to do/i);
    expect(cards[0]).toHaveAttribute('href', '/surveys/s1');
  });
  it('handles empty and error states', async () => {
    server.use(http.get('*/api/v1/me/surveys', () => HttpResponse.json({ data: [] })));
    const { unmount } = renderView(<SurveysList />);
    expect(await screen.findByText(/no surveys right now/i)).toBeInTheDocument();
    unmount();
    server.use(
      http.get('*/api/v1/me/surveys', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Bad', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<SurveysList />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });
});

describe('SurveyForm', () => {
  it('shows the anonymous notice and requires scale answers', async () => {
    const user = userEvent.setup();
    renderView(<SurveyForm id="s1" />);
    expect(await screen.findByTestId('anonymous-notice')).toHaveTextContent(/5 or more/);
    await user.click(screen.getByTestId('btn-submit-survey'));
    expect(await screen.findByTestId('form-error')).toHaveTextContent(/2 highlighted/);
  });

  it('submits answers and shows the thank you state', async () => {
    const user = userEvent.setup();
    renderView(<SurveyForm id="s1" />);
    const qs = await screen.findAllByTestId('survey-question');
    expect(qs).toHaveLength(3);
    for (const q of qs) {
      const opts = within(q).queryAllByTestId('survey-scale-option');
      if (opts.length) await user.click(opts[opts.length - 1]!);
      else await user.type(within(q).getByTestId('field-answer'), 'Keep it up');
    }
    expect(within(qs[0]!).getAllByRole('radio')[4]).toHaveAttribute('aria-checked', 'true');
    await user.click(screen.getByTestId('btn-submit-survey'));
    expect(await screen.findByTestId('survey-thanks')).toBeInTheDocument();
  });

  it('shows the done state for an already answered survey', async () => {
    renderView(<SurveyForm id="s0" />);
    expect(await screen.findByTestId('survey-thanks')).toHaveTextContent(/already answered/i);
  });

  it('shows the server error when responding twice', async () => {
    server.use(
      http.post('*/api/v1/surveys/:id/respond', () =>
        HttpResponse.json(
          { error: { code: 'conflict', message: 'Already responded', details: {}, request_id: 'rr' } },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderView(<SurveyForm id="s1" />);
    const qs = await screen.findAllByTestId('survey-question');
    for (const q of qs.slice(0, 2)) await user.click(within(q).getAllByTestId('survey-scale-option')[0]!);
    await user.click(screen.getByTestId('btn-submit-survey'));
    await waitFor(() => expect(screen.getByTestId('form-error')).toHaveTextContent(/already responded/i));
  });

  it('renders choice questions for non-anonymous surveys', async () => {
    server.use(
      http.get('*/api/v1/surveys/:id', () =>
        HttpResponse.json({
          data: {
            id: 's5',
            title: 'Offsite',
            anonymous: false,
            questions: [{ id: 'c1', type: 'choice', prompt: 'Where?', options: ['Lagos', 'Accra'] }],
          },
        }),
      ),
    );
    const user = userEvent.setup();
    renderView(<SurveyForm id="s5" />);
    await user.click(await screen.findByLabelText('Accra'));
    expect(screen.queryByTestId('anonymous-notice')).not.toBeInTheDocument();
    await user.click(screen.getByTestId('btn-submit-survey'));
    expect(await screen.findByTestId('survey-thanks')).toBeInTheDocument();
  });
});
