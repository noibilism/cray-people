import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { resetSelfService } from '@/mocks/modules/selfservice';
import { setupMockApi } from '@/test/msw';
import { renderView } from '../selfservice/test-utils';
import { CourseView } from './CourseView';
import { LearningView } from './LearningView';

const server = setupMockApi();
beforeEach(() => resetSelfService());

describe('LearningView', () => {
  it('shows mandatory progress, assigned courses and the catalogue', async () => {
    renderView(<LearningView />);
    expect(await screen.findByTestId('learning-assigned')).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByTestId('course-card').length).toBeGreaterThan(3));
    expect(screen.getAllByTestId('badge-mandatory').length).toBeGreaterThan(0);
    expect(screen.getByText('Mandatory complete')).toBeInTheDocument();
  });

  it('filters the catalogue and enrols from a card', async () => {
    const user = userEvent.setup();
    renderView(<LearningView />);
    const list = await screen.findByTestId('list-courses');
    await user.type(screen.getByLabelText('Search courses'), 'payments');
    await waitFor(() => expect(within(list).getAllByTestId('course-card')).toHaveLength(1));
    await user.click(within(list).getByRole('button', { name: 'Enrol' }));
    await waitFor(() =>
      expect(within(list).queryByRole('button', { name: 'Enrol' })).not.toBeInTheDocument(),
    );
    await user.clear(screen.getByLabelText('Search courses'));
    await user.type(screen.getByLabelText('Search courses'), 'zzzz');
    expect(await screen.findByText(/no courses found/i)).toBeInTheDocument();
  });

  it('handles an error from the catalogue', async () => {
    server.use(
      http.get('*/api/v1/learning/catalogue', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Down', details: {}, request_id: 'x' } },
          { status: 500 },
        ),
      ),
    );
    renderView(<LearningView />);
    expect((await screen.findAllByRole('alert'))[0]).toHaveTextContent(/down/i);
  });

  it('downloads a certificate from the list', async () => {
    server.use(
      http.get('*/api/v1/me/learning', () =>
        HttpResponse.json({
          data: {
            assigned: [],
            in_progress: [],
            completed: [],
            certificates: [
              { id: 'cert-9', course_title: 'AML refresher', issued_at: '2026-10-03T00:00:00Z' },
            ],
          },
        }),
      ),
    );
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    URL.createObjectURL = vi.fn(() => 'blob:x');
    const user = userEvent.setup();
    renderView(<LearningView />);
    await user.click(await screen.findByRole('button', { name: /view certificate/i }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    click.mockRestore();
  });
});

describe('CourseView', () => {
  it('enrols, completes lessons, passes the quiz and offers the certificate', async () => {
    const user = userEvent.setup();
    renderView(<CourseView id="c1" />);
    await user.click(await screen.findByTestId('btn-enrol'));
    await waitFor(() => expect(screen.queryByTestId('btn-enrol')).not.toBeInTheDocument());
    const lessons = screen.getAllByTestId('lesson');
    for (let i = 0; i < lessons.length; i++) {
      await user.click(screen.getAllByTestId('lesson')[i]!);
      await user.click(screen.getByTestId('btn-complete-lesson'));
      await waitFor(() =>
        expect(screen.getAllByTestId('lesson')[i]).toHaveAttribute('data-complete', 'true'),
      );
    }
    await user.click(screen.getByTestId('btn-start-quiz'));
    const q = await screen.findByTestId('quiz-question');
    await user.click(within(q).getAllByTestId('quiz-option')[0]!);
    await user.click(screen.getByTestId('btn-submit-quiz'));
    expect(await screen.findByTestId('quiz-result')).toHaveAttribute('data-passed', 'true');
    await waitFor(() => expect(screen.getByTestId('course-progress')).toHaveTextContent(/100/));
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    URL.createObjectURL = vi.fn(() => 'blob:x');
    await user.click(await screen.findByTestId('btn-download-certificate'));
    await waitFor(() => expect(click).toHaveBeenCalled());
    click.mockRestore();
  });

  it('a failed quiz issues no certificate and can be retried; starting enrols automatically', async () => {
    const user = userEvent.setup();
    renderView(<CourseView id="c3" />);
    await user.click(await screen.findByTestId('btn-start-quiz'));
    await user.click(await screen.findByTestId('btn-submit-quiz'));
    const res = await screen.findByTestId('quiz-result');
    expect(res).toHaveAttribute('data-passed', 'false');
    expect(screen.queryByTestId('btn-download-certificate')).not.toBeInTheDocument();
    await user.click(within(res).getByRole('button', { name: /try again/i }));
    expect(screen.queryByTestId('quiz-result')).not.toBeInTheDocument();
  });

  it('shows not found as an error state', async () => {
    renderView(<CourseView id="missing" />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });

  it('renders video and document players safely', async () => {
    server.use(
      http.get('*/api/v1/learning/courses/:id', () =>
        HttpResponse.json({
          data: {
            id: 'cv',
            title: 'Video course',
            enrolled: true,
            progress: 0,
            lessons: [
              { id: 'a', title: 'Intro video', type: 'video', content_url: 'https://cdn.example.com/a.mp4' },
              { id: 'b', title: 'Evil link', type: 'document', content_url: 'javascript:alert(1)' },
              { id: 'c', title: 'Handbook', type: 'document', content_url: 'https://cdn.example.com/h.pdf' },
            ],
          },
        }),
      ),
    );
    const user = userEvent.setup();
    const { container } = renderView(<CourseView id="cv" />);
    await screen.findByTestId('page-learning-detail');
    await waitFor(() => expect(container.querySelector('video')).toBeTruthy());
    const lessons = screen.getAllByTestId('lesson');
    await user.click(lessons[1]!);
    expect(container.querySelector('a[href^="javascript"]')).toBeNull();
    await user.click(lessons[2]!);
    expect(await screen.findByRole('link', { name: /open the document/i })).toHaveAttribute(
      'rel',
      'noopener noreferrer',
    );
  });
});
