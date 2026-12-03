import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { setupMockApi } from '@/test/msw';
import { renderAdmin } from '@/features/ops/testing';
import { surveysHandlers } from '@/mocks/modules/surveys';
import { SurveysView } from './SurveysView';

const server = setupMockApi();

describe('SurveysView', () => {
  it('creates, launches and closes a survey', async () => {
    server.use(...surveysHandlers);
    const user = userEvent.setup();
    renderAdmin(<SurveysView />);
    await screen.findByText('Pulse: December');
    await user.click(screen.getByTestId('btn-new-survey'));
    const dlg = await screen.findByTestId('dialog-survey');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-title')).toBeInTheDocument();
    expect(within(dlg).getByTestId('error-questions')).toBeInTheDocument();
    await user.type(within(dlg).getByTestId('field-title'), 'Pulse: January');
    await user.click(within(dlg).getByTestId('btn-add-question'));
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-question_1')).toBeInTheDocument();
    await user.type(within(dlg).getByTestId('field-question_1'), 'How are you?');
    await user.click(within(dlg).getByTestId('btn-submit'));
    const cell = await screen.findByRole('cell', { name: /Pulse: January/ });
    const row = cell.closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-launch'));
    await waitFor(() => expect(within(row).getByTestId('status-survey')).toHaveTextContent('Live'));
    await user.click(within(row).getByTestId('btn-close'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(row).getByTestId('status-survey')).toHaveTextContent('Closed'));
  });

  it('suppresses results below the minimum cohort and shows them above it', async () => {
    server.use(...surveysHandlers);
    const user = userEvent.setup();
    renderAdmin(<SurveysView />);
    await user.click(await screen.findByText('Pulse: December'));
    expect(await screen.findByTestId('min-cohort-notice')).toHaveTextContent('5');
    expect(screen.queryAllByTestId('survey-result-value')).toHaveLength(0);
    await user.click(screen.getByText('Q3 engagement'));
    await waitFor(() => expect(screen.queryByTestId('min-cohort-notice')).toBeNull());
    expect(await screen.findByTestId('survey-result-value')).toHaveTextContent('4.2');
  });

  it('shows the eNPS score', async () => {
    server.use(...surveysHandlers);
    const user = userEvent.setup();
    renderAdmin(<SurveysView />);
    await user.click(await screen.findByTestId('tab-enps'));
    expect(await screen.findByTestId('enps-score')).toHaveTextContent('+38');
  });

  it('omits management actions without permission', async () => {
    server.use(...surveysHandlers);
    renderAdmin(<SurveysView />, []);
    await screen.findByText('Pulse: December');
    expect(screen.queryByTestId('btn-new-survey')).toBeNull();
    expect(screen.queryByTestId('btn-close')).toBeNull();
  });
});
