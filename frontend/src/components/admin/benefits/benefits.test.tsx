import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { renderWithApp } from '@/components/admin/workflow/test-utils';
import { createBenefitsHandlers } from '@/mocks/modules/admin-benefits';
import { setupMockApi } from '@/test/msw';
import { enrolmentStatus } from '@/features/admin-benefits/schemas';
import { BenefitsView } from './BenefitsView';

const server = setupMockApi();

describe('BenefitsView', () => {
  it('maps enrolment statuses', () => {
    expect(enrolmentStatus('needs documents').label).toBe('Needs documents');
    expect(enrolmentStatus('waived').kind).toBe('neutral');
  });

  it('shows KPIs and all four tabs', async () => {
    server.use(...createBenefitsHandlers());
    renderWithApp(<BenefitsView />);
    expect(await screen.findAllByTestId('row-plans')).toHaveLength(3);
    await waitFor(() => expect(screen.getByTestId('kpi-premium')).toHaveTextContent(/10,467,000|₦/));
    for (const t of ['plans', 'providers', 'enrolments', 'premiums']) {
      await userEvent.click(screen.getByTestId(`tab-${t}`));
      expect(await screen.findByTestId(`panel-${t}`)).toBeVisible();
    }
    expect((await screen.findAllByTestId('row-premiums')).length).toBe(2);
    await userEvent.click(screen.getByTestId('tab-enrolments'));
    await waitFor(() => expect(screen.getAllByTestId('row-enrolments')).toHaveLength(3));
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search enrolments' }), 'Tunde');
    await waitFor(() => expect(screen.getAllByTestId('row-enrolments')).toHaveLength(1));
    expect(screen.getByTestId('status-enrolment')).toHaveTextContent('Needs documents');
  });

  it('adds a plan with validation, then starts open enrolment', async () => {
    server.use(...createBenefitsHandlers());
    renderWithApp(<BenefitsView />);
    await screen.findAllByTestId('row-plans');
    await userEvent.click(screen.getByTestId('btn-add-plan'));
    const d = await screen.findByTestId('dialog-plan');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-name')).toBeInTheDocument();
    expect(screen.getByTestId('error-provider')).toBeInTheDocument();
    await userEvent.type(within(d).getByTestId('field-name'), 'Platinum');
    await waitFor(() =>
      expect((within(d).getByTestId('field-provider') as HTMLSelectElement).options.length).toBeGreaterThan(
        1,
      ),
    );
    await userEvent.selectOptions(within(d).getByTestId('field-provider'), 'pr-2');
    await userEvent.type(within(d).getByTestId('field-premium'), '25000');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-plans')).toHaveLength(4));
    expect(screen.getByText('Platinum')).toBeInTheDocument();

    await userEvent.click(screen.getByTestId('btn-open-enrolment'));
    const oe = await screen.findByTestId('dialog-open-enrolment');
    await userEvent.click(within(oe).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-opens_on')).toBeInTheDocument();
    await userEvent.type(within(oe).getByTestId('field-opens_on'), '2026-12-01');
    await userEvent.type(within(oe).getByTestId('field-closes_on'), '2026-12-15');
    await userEvent.click(within(oe).getByTestId('btn-submit'));
    await waitFor(() =>
      expect(screen.getByTestId('open-enrolment-card')).toHaveTextContent(/Enrolled or confirmed/),
    );
  });

  it('adds a provider and edits a plan', async () => {
    server.use(...createBenefitsHandlers());
    renderWithApp(<BenefitsView />);
    await screen.findAllByTestId('row-plans');
    await userEvent.click(screen.getAllByTestId('btn-edit')[0]!);
    const d = await screen.findByTestId('dialog-plan');
    await waitFor(() =>
      expect((within(d).getByTestId('field-name') as HTMLInputElement).value).toBe('Basic family'),
    );
    await userEvent.clear(within(d).getByTestId('field-name'));
    await userEvent.type(within(d).getByTestId('field-name'), 'Basic plus');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByText('Basic plus')).toBeInTheDocument();
    await userEvent.click(screen.getByTestId('tab-providers'));
    await userEvent.click(await screen.findByTestId('btn-add-provider'));
    const p = await screen.findByTestId('dialog-provider');
    await userEvent.type(within(p).getByTestId('field-name'), 'Leadway');
    await userEvent.type(within(p).getByTestId('field-contact_email'), 'bad');
    await userEvent.click(within(p).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-contact_email')).toBeInTheDocument();
    await userEvent.clear(within(p).getByTestId('field-contact_email'));
    await userEvent.click(within(p).getByTestId('btn-submit'));
    expect(await screen.findByText('Leadway')).toBeInTheDocument();
  });
});
