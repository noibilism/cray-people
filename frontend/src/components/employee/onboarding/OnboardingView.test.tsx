import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { OnboardingView } from './OnboardingView';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();

describe('OnboardingView', () => {
  it('lists tasks in server order and completes one', async () => {
    const user = userEvent.setup();
    renderWithProviders(<OnboardingView />);
    const rows = await screen.findAllByTestId('row-onboarding-tasks');
    expect(rows).toHaveLength(4);
    expect(rows[0]).toHaveAttribute('data-complete', 'true');
    expect(screen.getByTestId('onboarding-progress')).toHaveTextContent('1 of 4');
    await user.click(within(rows[1] as HTMLElement).getByTestId('btn-complete-task'));
    await waitFor(() =>
      expect(screen.getAllByTestId('row-onboarding-tasks')[1]).toHaveAttribute('data-complete', 'true'),
    );
    expect(screen.getByTestId('onboarding-progress')).toHaveTextContent('2 of 4');
  });

  it('rolls back and reports a failing completion', async () => {
    server.use(
      http.get('*/api/v1/me/onboarding', () =>
        HttpResponse.json({
          data: [{ id: 'z', title: 'Task Z', due_date: '2020-01-01', description: 'Do Z', href: '/devices' }],
        }),
      ),
      http.post('*/api/v1/me/onboarding/tasks/:id/complete', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'No', details: {} } }, { status: 500 }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<OnboardingView />);
    expect(await screen.findByText(/Overdue/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open' })).toHaveAttribute('href', '/devices');
    await user.click(screen.getByTestId('btn-complete-task'));
    expect(await screen.findByText('Could not update that task')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId('row-onboarding-tasks')).toHaveAttribute('data-complete', 'false'),
    );
  });

  it('shows empty and error states', async () => {
    server.use(http.get('*/api/v1/me/onboarding', () => HttpResponse.json({ data: [] })));
    renderWithProviders(<OnboardingView />);
    expect(await screen.findByText('No onboarding tasks')).toBeInTheDocument();
    server.use(
      http.get('*/api/v1/me/onboarding', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Broken', details: {} } }, { status: 500 }),
      ),
    );
    renderWithProviders(<OnboardingView />);
    expect(await screen.findByText('Broken')).toBeInTheDocument();
  });
});
