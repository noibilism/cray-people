import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderAdminA } from '@/features/people/testing';
import { adminCoreHandlers, resetAdminCoreMock } from '@/mocks/modules/admin-core';
import { setupMockApi } from '@/test/msw';
import { OffboardingView } from './OffboardingView';
import { OnboardingView } from './OnboardingView';
import { StartOffboarding } from './StartOffboarding';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }), usePathname: () => '/admin/onboarding' }));
const server = setupMockApi();
beforeEach(() => {
  resetAdminCoreMock();
  server.use(...adminCoreHandlers);
  push.mockClear();
});

describe('OnboardingView', () => {
  it('shows joiners, the start-date schedule, provisioning and completes tasks', async () => {
    const user = userEvent.setup();
    renderAdminA(<OnboardingView />);
    const row = await screen.findByTestId('row-onboarding');
    expect(row).toHaveTextContent('Esi Adjei');
    expect(row).toHaveTextContent('Starts in 5 days');
    expect(await screen.findByTestId('onboarding-tasks')).toBeInTheDocument();
    expect(screen.getByText(/3 days before the start date/)).toHaveTextContent('08:00');
    const rows = screen.getAllByTestId('row-onboarding-task');
    expect(rows[0]).toHaveAttribute('data-complete', 'false');
    expect(rows[1]).toHaveAttribute('data-complete', 'true');
    await user.click(within(rows[0]!).getByTestId('btn-complete-task'));
    await waitFor(() => expect(screen.getAllByTestId('row-onboarding-task')[0]).toHaveAttribute('data-complete', 'true'));
    const prov = screen.getAllByTestId('row-provision');
    expect(prov[0]).toHaveTextContent('Created');
    expect(prov[1]).toHaveTextContent('Token expired');
    await user.click(within(prov[1]!).getByTestId('btn-retry'));
    await waitFor(() => expect(screen.getAllByTestId('row-provision')[1]).toHaveTextContent('Scheduled'));
  });

  it('shows an empty state and an error state', async () => {
    server.use(http.get('*/api/v1/admin/onboarding', () => HttpResponse.json({ data: [], page: {} })));
    const { unmount } = renderAdminA(<OnboardingView />);
    expect(await screen.findByText('No joiners right now')).toBeInTheDocument();
    unmount();
    server.use(http.get('*/api/v1/admin/onboarding', () => HttpResponse.json({ error: { code: 'internal', message: 'Nope', details: {}, request_id: 'r' } }, { status: 500 })));
    renderAdminA(<OnboardingView />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Nope');
  });

  it('hides task completion without lifecycle:manage', async () => {
    renderAdminA(<OnboardingView />, ['people:read']);
    await screen.findByTestId('onboarding-tasks');
    expect(screen.queryByTestId('btn-complete-task')).toBeNull();
    expect(screen.queryByTestId('btn-new-joiner')).toBeNull();
  });
});

describe('OffboardingView', () => {
  it('requires confirmation before revoking access and then shows revoked', async () => {
    const user = userEvent.setup();
    renderAdminA(<OffboardingView id="off-1" />);
    await screen.findByTestId('page-admin-offboarding-detail');
    await screen.findByText('Tunde Bello');
    expect(screen.getByTestId('status-access')).toHaveTextContent('Scheduled');
    await user.click(screen.getByTestId('btn-revoke-access'));
    await user.click(screen.getByTestId('btn-cancel'));
    expect(screen.getByTestId('status-access')).toHaveTextContent('Scheduled');
    await user.click(screen.getByTestId('btn-revoke-access'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('status-access')).toHaveTextContent(/revoked/i));
    expect(screen.getByTestId('btn-revoke-access')).toBeDisabled();
  });

  it('shows checklist, assets, final pay and exit interview', async () => {
    const user = userEvent.setup();
    renderAdminA(<OffboardingView id="off-1" />);
    await screen.findByText('Tunde Bello');
    expect(screen.getByTestId('final-pay')).toHaveTextContent('250,000');
    expect(screen.getByTestId('exit-interview')).toHaveTextContent('Not booked');
    expect(screen.getByTestId('handover')).toHaveTextContent('Olusayo Adeyemi');
    await user.click(screen.getByTestId('btn-return'));
    await user.click(within(screen.getByTestId('row-offboarding-task')).getByTestId('btn-complete-task'));
    await waitFor(() => expect(screen.getByTestId('row-offboarding-task')).toHaveAttribute('data-complete', 'true'));
  });

  it('handles a missing case', async () => {
    renderAdminA(<OffboardingView id="missing" />);
    expect(await screen.findByText('Offboarding case not found')).toBeInTheDocument();
  });
});

describe('StartOffboarding', () => {
  it('validates, starts a case and opens it', async () => {
    const user = userEvent.setup();
    renderAdminA(<StartOffboarding />);
    await user.click(screen.getByTestId('btn-submit'));
    expect(screen.getByTestId('error-employee_id')).toBeInTheDocument();
    expect(screen.getByTestId('error-last_day')).toBeInTheDocument();
    await screen.findByRole('option', { name: /Tunde Bello/ });
    await user.selectOptions(screen.getByTestId('field-employee_id'), 'p-1');
    await user.type(screen.getByTestId('field-last_day'), '2026-12-30');
    await user.click(screen.getByTestId('btn-submit'));
    await waitFor(() => expect(push).toHaveBeenCalledWith('/admin/offboarding/off-1'));
  });
});
