import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { pickOption } from '@/test/combobox';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { adminSession, renderWithApp } from '@/components/admin/workflow/test-utils';
import { createPayrollHandlers } from '@/mocks/modules/admin-payroll';
import { workflowSupportHandlers } from '@/mocks/modules/workflow-support';
import { setupMockApi } from '@/test/msw';
import { periodLabel, runStatus } from '@/features/admin-payroll/schemas';
import { buildBody } from './ConfigPanel';
import { CONFIG_SPECS } from './configSpecs';
import { PayrollView } from './PayrollView';
import { RunView } from './RunView';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }), usePathname: () => '/admin/payroll' }));

const server = setupMockApi();
const actor = { id: 'u-amina' };
const mockApi = (userId = 'u-amina') => {
  actor.id = userId;
  server.use(...createPayrollHandlers(actor), ...workflowSupportHandlers);
};

beforeEach(() => push.mockClear());

describe('payroll helpers', () => {
  it('maps backend statuses to labels and stepper positions', () => {
    expect(runStatus('pending approval').label).toBe('Pending approval');
    expect(runStatus('review').key).toBe('calculated');
    expect(runStatus('paid').step).toBe(5);
    expect(runStatus('weird_one').label).toBe('Weird one');
    expect(periodLabel('2026-12')).toBe('December 2026');
    expect(periodLabel('nope')).toBe('nope');
  });

  it('builds money bodies in minor units and reports field errors', () => {
    const spec = CONFIG_SPECS.find((s) => s.kind === 'bonuses')!;
    const ok = buildBody(spec, {
      name: 'Spot',
      code: 'B1',
      type: 'one_off',
      amount: '25,000.50',
      currency: 'NGN',
    });
    expect(ok.errors).toEqual({});
    expect(ok.body).toMatchObject({ amount_minor: 2500050, currency: 'NGN', code: 'B1' });
    const bad = buildBody(spec, { name: '', code: '', type: 'one_off', amount: 'abc', currency: 'NGN' });
    expect(bad.errors).toMatchObject({ name: 'Name is required', amount: expect.any(String) });
    const ded = buildBody(
      CONFIG_SPECS.find((s) => s.kind === 'deductions')!,
      { name: 'X', code: 'X', method: 'fixed', amount: '', percent: '', currency: 'NGN' },
    );
    expect(ded.errors.amount).toMatch(/needs an amount/);
  });
});

describe('Pay components', () => {
  const openComponents = async (perms = ['payroll:read', 'payroll:run']) => {
    mockApi();
    renderWithApp(<PayrollView />, adminSession({ permissions: perms }));
    await userEvent.click(await screen.findByTestId('tab-pay-components'));
    return screen.findAllByTestId('row-component');
  };

  it('lists earnings and deductions with how each is worked out', async () => {
    const rows = await openComponents();
    expect(rows).toHaveLength(4);
    expect(rows[0]).toHaveTextContent('Basic salary');
    expect(rows[3]).toHaveTextContent('Union dues');
    expect(rows[3]).toHaveTextContent('% of basic');
  });

  it('adds a component, refuses a duplicate code, edits flags and stops using one', async () => {
    await openComponents();
    await userEvent.click(screen.getByTestId('btn-add-component'));
    const d = await screen.findByTestId('dialog-component');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-name')).toBeInTheDocument();
    expect(within(d).getByTestId('error-code')).toBeInTheDocument();
    await userEvent.type(within(d).getByTestId('field-name'), 'Leave allowance');
    await userEvent.type(within(d).getByTestId('field-code'), 'BASIC');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('form-error')).toHaveTextContent(/already exists/);
    await userEvent.clear(within(d).getByTestId('field-code'));
    await userEvent.type(within(d).getByTestId('field-code'), 'LEAVE');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Component added');
    await waitFor(() => expect(screen.getAllByTestId('row-component')).toHaveLength(5));

    await userEvent.click(screen.getAllByTestId('btn-edit-component')[4]!);
    const e = await screen.findByTestId('dialog-component-edit');
    await userEvent.click(within(e).getByTestId('chk-pensionable'));
    await userEvent.click(within(e).getByTestId('btn-submit'));
    await screen.findByText('Component updated');
    await waitFor(() => expect(screen.getAllByTestId('row-component')[4]).toHaveTextContent('Counts for pension'));

    await userEvent.click(screen.getAllByTestId('btn-edit-component')[4]!);
    await userEvent.click(await screen.findByTestId('btn-archive-component'));
    await waitFor(() => expect(screen.getAllByTestId('row-component')).toHaveLength(4));
  });

  it('is read only without payroll:run', async () => {
    await openComponents(['payroll:read']);
    expect(screen.queryByTestId('btn-add-component')).toBeNull();
    expect(screen.queryByTestId('btn-edit-component')).toBeNull();
  });
});

describe('Pay structures', () => {
  const openTab = async () => {
    mockApi();
    renderWithApp(<PayrollView />, adminSession({ permissions: ['payroll:read', 'payroll:run'] }));
    await userEvent.click(await screen.findByTestId('tab-pay-structures'));
    return screen.findAllByTestId('row-pay-structure');
  };

  it('lists what each level earns, in all departments or one department', async () => {
    const rows = await openTab();
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByText('All departments')).toBeInTheDocument();
    expect(within(rows[0]!).getByTestId('pay-structure-amount')).toHaveTextContent('520,000');
    expect(within(rows[1]!).getByText('Finance')).toBeInTheDocument();
  });

  it('validates, refuses a duplicate, edits an amount and removes one', async () => {
    await openTab();
    await userEvent.click(screen.getByTestId('btn-add-pay-structure'));
    const d = await screen.findByTestId('dialog-pay-structure');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-grade')).toBeInTheDocument();
    expect(within(d).getByTestId('error-lines')).toHaveTextContent(/Basic pay is required/);
    await userEvent.click(within(d).getByTestId('btn-cancel'));

    await userEvent.click(screen.getAllByTestId('btn-edit-pay-structure')[0]!);
    const e = await screen.findByTestId('dialog-pay-structure-edit');
    await userEvent.clear(within(e).getByTestId('line-BASIC'));
    await userEvent.type(within(e).getByTestId('line-BASIC'), '320000');
    await userEvent.click(within(e).getByTestId('btn-submit'));
    await screen.findByText('Pay structure updated');
    await waitFor(() => expect(screen.getAllByTestId('pay-structure-amount')[0]).toHaveTextContent('540,000'));

    await userEvent.click(screen.getAllByTestId('btn-remove-pay-structure')[1]!);
    const r = await screen.findByTestId('dialog-pay-structure-remove');
    await userEvent.click(within(r).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-pay-structure')).toHaveLength(1));
  });

  it('offers the optional pay split in the add dialog', async () => {
    await openTab();
    await userEvent.click(screen.getByTestId('btn-add-pay-structure'));
    const d = await screen.findByTestId('dialog-pay-structure');
    const select = within(d).getByTestId('field-structure');
    await waitFor(() => expect(within(select).getByRole('option', { name: 'Standard' })).toBeInTheDocument());
    expect(within(select).getByRole('option', { name: 'No pay split' })).toBeInTheDocument();
    expect(select).toHaveValue('');
  });

  it('shows the parts each level is made of', async () => {
    const rows = await openTab();
    expect(within(rows[0]!).getByTestId('pay-structure-parts')).toHaveTextContent('Basic salary, Housing allowance, Transport allowance');
  });

  it('is read only without payroll:run', async () => {
    mockApi();
    renderWithApp(<PayrollView />, adminSession({ permissions: ['payroll:read'] }));
    await userEvent.click(await screen.findByTestId('tab-pay-structures'));
    await screen.findAllByTestId('row-pay-structure');
    expect(screen.queryByTestId('btn-add-pay-structure')).toBeNull();
    expect(screen.queryByTestId('btn-edit-pay-structure')).toBeNull();
  });
});

describe('PayrollView', () => {
  it('lists runs, filters by year and opens the new-run dialog with validation', async () => {
    mockApi();
    renderWithApp(<PayrollView />);
    expect(screen.getByTestId('mock-banner')).toHaveTextContent(/mock/i);
    const rows = await screen.findAllByTestId('row-payroll-runs');
    expect(rows.length).toBeGreaterThan(5);
    const year = screen.getByTestId('filter-year') as HTMLSelectElement;
    await waitFor(() => expect(year.options.length).toBeGreaterThan(1));
    await userEvent.selectOptions(year, year.options[1]!.value);
    await waitFor(() => expect(screen.getAllByTestId('row-payroll-runs').length).toBeLessThan(rows.length));

    await userEvent.click(screen.getByTestId('btn-new-run'));
    const dialog = await screen.findByTestId('dialog-payroll-run');
    await userEvent.click(within(dialog).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-entity')).toBeInTheDocument();
    expect(screen.getByTestId('error-pay_group')).toBeInTheDocument();

    await pickOption(userEvent, within(dialog).getByTestId('field-entity'), 'ent-1', { by: 'value' });
    await waitFor(() =>
      expect(
        (within(dialog).getByTestId('field-pay_group') as HTMLSelectElement).options.length,
      ).toBeGreaterThan(1),
    );
    await userEvent.selectOptions(within(dialog).getByTestId('field-pay_group'), 'pg-1');
    await userEvent.clear(within(dialog).getByTestId('field-period'));
    await userEvent.type(within(dialog).getByTestId('field-period'), '2031-02');
    await userEvent.click(within(dialog).getByTestId('btn-submit'));
    await waitFor(() => expect(push).toHaveBeenCalledWith('/admin/payroll/runs/run-7'));
  });

  it('shows server conflicts inside the dialog', async () => {
    mockApi();
    renderWithApp(<PayrollView />);
    await userEvent.click(await screen.findByTestId('btn-new-run'));
    const dialog = await screen.findByTestId('dialog-payroll-run');
    await pickOption(userEvent, within(dialog).getByTestId('field-entity'), 'ent-1', { by: 'value' });
    await waitFor(() =>
      expect(
        (within(dialog).getByTestId('field-pay_group') as HTMLSelectElement).options.length,
      ).toBeGreaterThan(1),
    );
    await userEvent.selectOptions(within(dialog).getByTestId('field-pay_group'), 'pg-1');
    await userEvent.clear(within(dialog).getByTestId('field-period'));
    await userEvent.type(within(dialog).getByTestId('field-period'), '2026-10');
    await userEvent.click(within(dialog).getByTestId('btn-submit'));
    expect(await within(dialog).findByTestId('form-error')).toHaveTextContent(/already exists/);
  });

  it('shows statutory config and creates a bonus from the config tab', async () => {
    mockApi();
    renderWithApp(<PayrollView />);
    await userEvent.click(screen.getByTestId('tab-statutory'));
    expect(await screen.findByTestId('statutory-table')).toHaveTextContent(/PAYE/);
    await userEvent.click(screen.getByTestId('tab-bonuses'));
    expect(await screen.findByTestId('panel-bonuses')).toBeVisible();
    await screen.findByText('Performance bonus');
    await userEvent.click(screen.getByTestId('btn-add-bonuses'));
    const d = await screen.findByTestId('dialog-bonuses');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-name')).toBeInTheDocument();
    await userEvent.type(within(d).getByTestId('field-name'), 'Spot award');
    await userEvent.type(within(d).getByTestId('field-code'), 'BON-SP');
    await userEvent.type(within(d).getByTestId('field-amount'), '10000');
    await userEvent.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByText('Spot award')).toBeInTheDocument();
  });

  it('shows an error state with retry when runs fail to load', async () => {
    const { http, HttpResponse } = await import('msw');
    mockApi();
    server.use(
      http.get('*/api/v1/admin/payroll/runs', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'boom', request_id: 'r1' } },
          { status: 500 },
        ),
      ),
    );
    renderWithApp(<PayrollView />);
    expect(await screen.findByRole('alert')).toHaveTextContent(/boom/);
  });
});

describe('RunView lifecycle', () => {
  it('prepares, calculates, submits; the creator is blocked from approving', async () => {
    mockApi('u-amina');
    const { api } = await import('@/lib/api');
    const created = (
      await api.post<{ data: { id: string } }>('/admin/payroll/runs', {
        entity: 'ent-1',
        period: '2031-01',
        pay_group: 'pg-1',
      })
    ).data;
    renderWithApp(<RunView id={created.id} />, adminSession({ id: 'u-amina' }));
    const statuses = await screen.findAllByTestId('status-run');
    expect(statuses.at(-1)).toHaveTextContent(/draft/i);
    expect(screen.getAllByTestId('btn-file-bank').at(-1)).toBeDisabled();
    await userEvent.click(screen.getAllByTestId('btn-calculate').at(-1)!);
    await waitFor(() => expect(screen.getAllByTestId('status-run').at(-1)).toHaveTextContent(/calculated/i));
    expect((await screen.findAllByTestId('row-run-line')).length).toBeGreaterThan(2);
    expect(screen.getAllByTestId('run-total-net').at(-1)).toHaveTextContent(/\d/);
    await userEvent.click(screen.getAllByTestId('btn-submit-for-approval').at(-1)!);
    await waitFor(() =>
      expect(screen.getAllByTestId('status-run').at(-1)).toHaveTextContent(/pending approval/i),
    );
    expect(screen.getAllByTestId('btn-approve').at(-1)).toBeDisabled();
    expect(screen.getAllByTestId('maker-checker-block').at(-1)).toHaveTextContent(/cannot approve/i);
  });

  it('lets a different approver approve, then pay and reverse', async () => {
    mockApi('u-ife');
    const { api } = await import('@/lib/api');
    const run = (
      await api.post<{ data: { id: string } }>('/admin/payroll/runs', {
        entity: 'ent-1',
        period: '2032-01',
        pay_group: 'pg-1',
      })
    ).data;
    await api.post(`/admin/payroll/runs/${run.id}/calculate`);
    await api.post(`/admin/payroll/runs/${run.id}/submit`);
    actor.id = 'u-checker';
    renderWithApp(<RunView id={run.id} />, adminSession({ id: 'u-checker' }));
    expect(await screen.findByTestId('status-run')).toHaveTextContent(/pending approval/i);
    await userEvent.click(screen.getByTestId('btn-reject'));
    const rd = await screen.findByTestId('dialog-reject');
    await userEvent.click(within(rd).getByTestId('btn-submit'));
    expect(await screen.findByTestId('error-reason')).toBeInTheDocument();
    await userEvent.click(within(rd).getByTestId('btn-cancel'));

    await userEvent.click(screen.getByTestId('btn-approve'));
    await userEvent.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('status-run')).toHaveTextContent(/approved/i));
    await userEvent.click(screen.getByTestId('btn-pay'));
    await userEvent.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('status-run')).toHaveTextContent(/paid/i));
    expect(screen.getByTestId('payout-provider')).toHaveTextContent(/mock/i);

    const createUrl = vi.fn(() => 'blob:x');
    URL.createObjectURL = createUrl;
    URL.revokeObjectURL = vi.fn();
    fireEvent.click(screen.getByTestId('btn-file-bank'));
    await waitFor(() => expect(createUrl).toHaveBeenCalled());

    await userEvent.click(screen.getByTestId('btn-reverse'));
    const rv = await screen.findByTestId('dialog-reverse');
    await userEvent.type(within(rv).getByTestId('field-reason'), 'Paid in error');
    await userEvent.click(within(rv).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getByTestId('status-run')).toHaveTextContent(/reversed/i));
  });

  it('hides approve for users without payroll:approve and shows 404 state', async () => {
    mockApi('u-ife');
    renderWithApp(<RunView id="run-1" />, adminSession({ permissions: ['payroll:read'] }));
    expect(await screen.findByTestId('status-run')).toHaveTextContent(/paid/i);
    expect(screen.queryByTestId('btn-reverse')).toBeNull();
    renderWithApp(<RunView id="missing" />);
    expect(await screen.findByText('Run not found')).toBeInTheDocument();
  });

  it('adds a one-off input and searches lines', async () => {
    mockApi('u-amina');
    const { api } = await import('@/lib/api');
    const run = (
      await api.post<{ data: { id: string } }>('/admin/payroll/runs', {
        entity: 'ent-1',
        period: '2033-01',
        pay_group: 'pg-1',
      })
    ).data;
    await api.post(`/admin/payroll/runs/${run.id}/calculate`);
    renderWithApp(<RunView id={run.id} />);
    await screen.findAllByTestId('row-run-line');
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search employees' }), 'Tunde');
    await waitFor(() => expect(screen.getAllByTestId('row-run-line')).toHaveLength(1));
    await userEvent.click(screen.getByTestId('tab-inputs'));
    await userEvent.type(screen.getAllByRole('searchbox', { name: 'Search employees' }).at(-1)!, 'Kwa');
    await waitFor(() =>
      expect((screen.getByTestId('field-employee_id') as HTMLSelectElement).options.length).toBeGreaterThan(
        1,
      ),
    );
    await userEvent.click(screen.getByTestId('btn-add-input'));
    expect(await screen.findByTestId('error-amount')).toBeInTheDocument();
    await userEvent.selectOptions(screen.getByTestId('field-employee_id'), 'e1');
    await userEvent.type(screen.getByTestId('field-amount'), '5000');
    await userEvent.type(screen.getByTestId('field-label'), 'Spot award');
    await userEvent.click(screen.getByTestId('btn-add-input'));
    expect(await screen.findByTestId('row-run-input')).toHaveTextContent(/Spot award/);
  });
});
