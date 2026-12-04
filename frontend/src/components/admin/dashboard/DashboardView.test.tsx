import { pickOption } from '@/test/combobox';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import { renderAdminA } from '@/features/people/testing';
import { adminCoreHandlers, resetAdminCoreMock } from '@/mocks/modules/admin-core';
import { setupMockApi } from '@/test/msw';
import { DashboardView } from './DashboardView';

const server = setupMockApi();

describe('DashboardView', () => {
  it('renders KPIs, charts, approvals and labels the currency', async () => {
    resetAdminCoreMock();
    server.use(...adminCoreHandlers);
    renderAdminA(<DashboardView />);
    expect(screen.getByRole('status', { name: /loading dashboard/i })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId('kpi-headcount')).toHaveTextContent('268'));
    for (const id of ['kpi-open-vacancies', 'kpi-pending-approvals', 'kpi-attrition']) expect(screen.getByTestId(id)).toHaveTextContent(/\d/);
    for (const id of ['chart-headcount', 'chart-movement', 'chart-attrition-by-department', 'chart-funnel']) expect(await screen.findByTestId(id)).toBeInTheDocument();
    expect(screen.getByTestId('dashboard-currency')).toHaveTextContent('NGN');
    expect(within(await screen.findByTestId('approvals-queue')).getByText('Bank detail change')).toBeInTheDocument();
    expect(screen.getByTestId('kpi-payroll-cost')).toHaveTextContent(/₦|NGN/);
    expect(screen.getByRole('link', { name: /run payroll/i })).toHaveAttribute('href', '/admin/payroll');
  });

  it('refetches with the entity filter and switches the currency', async () => {
    resetAdminCoreMock();
    server.use(...adminCoreHandlers);
    const user = userEvent.setup();
    renderAdminA(<DashboardView />);
    await screen.findByTestId('kpi-headcount');
    await pickOption(user, screen.getByTestId('filter-entity'), 'Mamlaka');
    await waitFor(() => expect(screen.getByTestId('kpi-headcount')).not.toHaveTextContent('268'));
    expect(screen.getByTestId('dashboard-currency')).toHaveTextContent('KES');
  });

  it('rolls department charts up to the chosen level', async () => {
    resetAdminCoreMock();
    server.use(...adminCoreHandlers);
    const user = userEvent.setup();
    renderAdminA(<DashboardView />);
    const chart = await screen.findByTestId('chart-attrition-by-department');
    // Default: top level departments.
    await waitFor(() => expect(chart).toHaveTextContent('Engineering'));
    expect(chart).not.toHaveTextContent('Engineering / Platform');
    await user.selectOptions(screen.getByTestId('filter-dept-level'), '0');
    await waitFor(() => expect(screen.getByTestId('chart-attrition-by-department')).toHaveTextContent('Finance / Accounts / Accounts Payable'));
    expect(screen.getByTestId('chart-attrition-by-department')).toHaveTextContent('Engineering / Platform');
    await user.selectOptions(screen.getByTestId('filter-dept-level'), '2');
    await waitFor(() => expect(screen.getByTestId('chart-attrition-by-department')).toHaveTextContent('Finance / Accounts'));
    expect(screen.getByTestId('chart-attrition-by-department')).not.toHaveTextContent('Accounts Payable');
  });

  it('shows tab subsets and the compliance heatmap', async () => {
    resetAdminCoreMock();
    server.use(...adminCoreHandlers);
    const user = userEvent.setup();
    renderAdminA(<DashboardView />);
    await screen.findByTestId('kpi-headcount');
    await user.click(screen.getByTestId('tab-compliance'));
    expect(await screen.findByTestId('chart-compliance-heatmap')).toBeInTheDocument();
    expect(screen.queryByTestId('kpi-headcount')).toBeNull();
    expect(screen.getByTestId('provisioning-health')).toHaveTextContent('2 failed syncs');
    await user.click(screen.getByTestId('tab-payroll'));
    expect(await screen.findByTestId('payroll-run-stepper')).toBeInTheDocument();
  });

  it('shows an error state with retry', async () => {
    server.use(http.get('*/api/v1/admin/dashboard', () => HttpResponse.json({ error: { code: 'internal', message: 'Boom', details: {}, request_id: 'r1' } }, { status: 500 })));
    renderAdminA(<DashboardView />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Boom');
    expect(screen.getByRole('button', { name: /try again/i })).toBeInTheDocument();
  });

  it('shows empty states for sparse data and hides money actions without permission', async () => {
    server.use(http.get('*/api/v1/admin/dashboard', () => HttpResponse.json({ data: { currency: 'GHS', kpis: {} } })), ...adminCoreHandlers);
    renderAdminA(<DashboardView />, ['dashboard:read']);
    expect(await screen.findByText('No trend yet')).toBeInTheDocument();
    expect(screen.getByText('No applications yet')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /run payroll/i })).toBeNull();
    expect(screen.getByTestId('dashboard-currency')).toHaveTextContent('GHS');
  });
});
