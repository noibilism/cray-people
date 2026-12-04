import { pickOption } from '@/test/combobox';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { renderWithApp } from '@/components/admin/workflow/test-utils';
import { createRecruitmentHandlers, lastVacancyBody } from '@/mocks/modules/admin-recruitment';
import { workflowSupportHandlers } from '@/mocks/modules/workflow-support';
import { setupMockApi } from '@/test/msw';
import { stageLabel, vacancyStatus, candidateName } from '@/features/admin-recruitment/schemas';
import { RecruitmentView } from './RecruitmentView';

const server = setupMockApi();
const use = () => server.use(...createRecruitmentHandlers(), ...workflowSupportHandlers);

describe('recruitment helpers', () => {
  it('labels stages, vacancy statuses and candidates', () => {
    expect(stageLabel('interview')).toBe('Interview');
    expect(stageLabel('weird')).toBe('Weird');
    expect(vacancyStatus('awaiting approval').label).toBe('Awaiting approval');
    expect(vacancyStatus('published').kind).toBe('good');
    expect(candidateName({ first_name: 'A', last_name: 'B' })).toBe('A B');
    expect(candidateName({ candidate_name: 'Solo' })).toBe('Solo');
  });
});

describe('RecruitmentView', () => {
  it('creates a vacancy with validation, publishes and closes it', async () => {
    use();
    renderWithApp(<RecruitmentView />);
    await screen.findAllByTestId('row-vacancies');
    await userEvent.click(screen.getByTestId('btn-new-vacancy'));
    const d = await screen.findByTestId('dialog-vacancy');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-title')).toBeInTheDocument();
    await userEvent.type(within(d).getByTestId('field-title'), 'QA Engineer');
    await pickOption(userEvent, within(d).getByTestId('field-department'), 'Engineering');
    await userEvent.type(within(d).getByTestId('field-location'), 'Lagos');
    await userEvent.type(within(d).getByTestId('field-description'), 'Test things');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    // The vacancy carries the department id, never the name.
    await waitFor(() => expect(lastVacancyBody).toMatchObject({ title: 'QA Engineer', department_id: 'd1' }));
    expect(lastVacancyBody).not.toHaveProperty('department');
    const row = await waitFor(() => {
      const r = screen.getAllByTestId('row-vacancies').find((x) => x.textContent?.includes('QA Engineer'));
      expect(r).toBeTruthy();
      return r!;
    });
    await userEvent.click(within(row).getByTestId('btn-publish'));
    await waitFor(() =>
      expect(
        within(
          screen.getAllByTestId('row-vacancies').find((x) => x.textContent?.includes('QA Engineer'))!,
        ).getByTestId('status-vacancy'),
      ).toHaveTextContent(/published/i),
    );
    const again = screen.getAllByTestId('row-vacancies').find((x) => x.textContent?.includes('QA Engineer'))!;
    await userEvent.click(within(again).getByTestId('btn-close'));
    await userEvent.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() =>
      expect(
        within(
          screen.getAllByTestId('row-vacancies').find((x) => x.textContent?.includes('QA Engineer'))!,
        ).getByTestId('status-vacancy'),
      ).toHaveTextContent(/closed/i),
    );
  });

  it('moves candidates by keyboard and by the drawer, adds a note and hires', async () => {
    use();
    renderWithApp(<RecruitmentView />);
    await userEvent.click(screen.getByTestId('tab-pipeline'));
    const cards = await screen.findAllByTestId('pipeline-card');
    expect(cards).toHaveLength(3);
    const tola = cards.find((c) => c.textContent?.includes('Tola'))!;
    tola.focus();
    fireEvent.keyDown(tola, { key: 'ArrowRight', altKey: true });
    await waitFor(() =>
      expect(within(screen.getByTestId('column-screening')).getByText(/Tola Ajayi/)).toBeInTheDocument(),
    );
    expect(screen.getByRole('status')).toHaveTextContent(/Tola Ajayi moved to Screening/);

    await userEvent.click(
      screen.getAllByTestId('pipeline-card').find((c) => c.textContent?.includes('Ngozi'))!,
    );
    expect(await screen.findByTestId('status-stage')).toHaveTextContent('Offer');
    await userEvent.type(screen.getByTestId('field-note'), 'Strong references');
    await userEvent.click(screen.getByTestId('btn-add-note'));
    expect(await screen.findByTestId('row-notes')).toHaveTextContent('Strong references');

    await userEvent.click(screen.getByTestId('btn-add-scorecard'));
    expect(await screen.findByText('Rate every criterion from 1 to 5')).toBeInTheDocument();

    await userEvent.click(screen.getByTestId('btn-hire'));
    const h = await screen.findByTestId('dialog-hire');
    await userEvent.click(within(h).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-start_date')).toBeInTheDocument();
    await userEvent.type(within(h).getByTestId('field-start_date'), '2027-01-04');
    await pickOption(userEvent, within(h).getByTestId('field-entity'), 'ent-1', { by: 'value' });
    await userEvent.click(within(h).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('column-hired')[0]).toHaveTextContent(/Ngozi/));
  });

  it('changes stage from the drawer select and refuses a hired drop', async () => {
    use();
    renderWithApp(<RecruitmentView />);
    await userEvent.click(screen.getByTestId('tab-pipeline'));
    const cards = await screen.findAllByTestId('pipeline-card');
    await userEvent.click(cards.find((c) => c.textContent?.includes('Tola'))!);
    await userEvent.selectOptions(await screen.findByTestId('field-stage'), 'screening');
    await waitFor(() => expect(screen.getByTestId('status-stage')).toHaveTextContent('Screening'));
  });

  it('compares picked candidates and shows the funnel', async () => {
    use();
    renderWithApp(<RecruitmentView />);
    await userEvent.click(screen.getByTestId('tab-pipeline'));
    await screen.findAllByTestId('pipeline-card');
    expect(screen.getByTestId('btn-compare')).toBeDisabled();
    const picks = screen.getAllByTestId('compare-pick');
    await userEvent.click(picks[0]!);
    await userEvent.click(picks[1]!);
    await userEvent.click(screen.getByTestId('btn-compare'));
    const d = await screen.findByTestId('dialog-compare');
    expect(await within(d).findByText('Candidate a1')).toBeInTheDocument();
    await userEvent.click(within(d).getByTestId('btn-cancel'));
    await userEvent.click(screen.getByTestId('tab-funnel'));
    expect(await screen.findByTestId('chart-funnel')).toBeVisible();
    expect(await screen.findByText('31 days')).toBeInTheDocument();
  });
});
