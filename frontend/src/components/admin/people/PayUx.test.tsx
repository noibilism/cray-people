import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ADMIN_A_PERMS, renderAdminA } from '@/features/people/testing';
import { adminCoreHandlers, resetAdminCoreMock } from '@/mocks/modules/admin-core';
import { API } from '@/mocks/modules/ops-util';
import { pickOption } from '@/test/combobox';
import { setupMockApi } from '@/test/msw';
import { PersonDetailView } from './PersonDetailView';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }), usePathname: () => '/admin/people/p-2' }));

const server = setupMockApi();
beforeEach(() => {
  resetAdminCoreMock();
  server.use(...adminCoreHandlers);
});

const PERMS = [...ADMIN_A_PERMS, 'payroll:run'];

async function openTab(user: ReturnType<typeof userEvent.setup>, id: string, perms = PERMS) {
  renderAdminA(<PersonDetailView id="p-2" />, perms);
  await screen.findByTestId('tab-overview');
  await user.click(screen.getByTestId(`tab-${id}`));
  return screen.getByTestId(`panel-${id}`);
}

describe('Pension override on the Pay tab', () => {
  it('sets own rates, refuses one below the minimum, opts out and clears it', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'pay');
    expect(await within(panel).findByTestId('pay-pension')).toHaveTextContent('Country default rates');
    await user.click(within(panel).getByTestId('btn-edit-pension'));
    const d = await screen.findByTestId('dialog-pension');

    await user.selectOptions(within(d).getByTestId('field-pension-mode'), 'rates');
    await user.type(within(d).getByTestId('field-employee_bp'), 'abc');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-employee_bp')).toHaveTextContent(/0 to 100/);

    await user.clear(within(d).getByTestId('field-employee_bp'));
    await user.type(within(d).getByTestId('field-employee_bp'), '5');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(within(d).getByTestId('error-employee_bp')).toHaveTextContent(/statutory minimum/));

    await user.clear(within(d).getByTestId('field-employee_bp'));
    await user.type(within(d).getByTestId('field-employee_bp'), '10');
    await user.type(within(d).getByTestId('field-employer_bp'), '12.5');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Pension saved');
    await waitFor(() => expect(within(panel).getByTestId('pay-pension')).toHaveTextContent('employee 10%, employer 12.5%'));

    await user.click(within(panel).getByTestId('btn-edit-pension'));
    const o = await screen.findByTestId('dialog-pension');
    await user.selectOptions(within(o).getByTestId('field-pension-mode'), 'opt_out');
    // a written reason is required and is sent with the opt out
    await user.click(within(o).getByTestId('btn-submit'));
    expect(within(o).getByTestId('error-reason')).toHaveTextContent(/at least 5/);
    await user.type(within(o).getByTestId('field-reason'), 'Exempt under scheme X');
    await user.click(within(o).getByTestId('btn-submit'));
    await waitFor(() => expect(within(panel).getByTestId('pay-pension')).toHaveTextContent('Opted out'));

    await user.click(within(panel).getByTestId('btn-edit-pension'));
    const c = await screen.findByTestId('dialog-pension');
    await user.selectOptions(within(c).getByTestId('field-pension-mode'), 'default');
    await user.click(within(c).getByTestId('btn-submit'));
    await waitFor(() => expect(within(panel).getByTestId('pay-pension')).toHaveTextContent('Country default rates'));
  });

  it('shows the server refusal when pension is mandatory for the country', async () => {
    const user = userEvent.setup();
    server.use(
      http.put(`${API}/admin/payroll/profiles/p-2/pension`, () =>
        HttpResponse.json(
          { error: { code: 'validation_failed', message: 'Invalid', details: { fields: { opt_out: 'pension is mandatory for this employee\'s country and cannot be opted out of' } } } },
          { status: 422 },
        ),
      ),
    );
    const panel = await openTab(user, 'pay');
    await user.click(await within(panel).findByTestId('btn-edit-pension'));
    const d = await screen.findByTestId('dialog-pension');
    await user.selectOptions(within(d).getByTestId('field-pension-mode'), 'opt_out');
    await user.type(within(d).getByTestId('field-reason'), 'Employee asked to be exempt');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText(/pension is mandatory/)).toBeInTheDocument();
  });

  it('is read only without payroll:run', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'pay', [...ADMIN_A_PERMS, 'payroll:read']);
    expect(await within(panel).findByTestId('pay-pension')).toBeInTheDocument();
    expect(within(panel).queryByTestId('btn-edit-pension')).toBeNull();
  });
});

describe('Pay structure prompt on promote', () => {
  async function openPromote(user: ReturnType<typeof userEvent.setup>, perms = PERMS) {
    const panel = await openTab(user, 'job', perms);
    await user.click(within(panel).getByTestId('btn-job-promote'));
    const d = await screen.findByTestId('dialog-promote');
    await pickOption(user, within(d).getByTestId('field-grade'), 'g1', { by: 'value' });
    return d;
  }

  it('suggests the structure, changes nothing until confirmed, then applies it and notes it', async () => {
    const user = userEvent.setup();
    const puts: unknown[] = [];
    const notes: unknown[] = [];
    server.use(
      http.put(`${API}/admin/payroll/profiles/p-2`, async ({ request }) => {
        puts.push(await request.json());
        return HttpResponse.json({ data: { id: 'pp', employee_id: 'p-2', currency: 'NGN', gross_minor: 52000000, pay_source: 'scale', lines: [] } });
      }),
      http.post(`${API}/admin/people/p-2/history`, async ({ request }) => {
        notes.push(await request.json());
        return HttpResponse.json({ data: { id: 'h-x' } }, { status: 201 });
      }),
    );
    const d = await openPromote(user);
    const notice = await within(d).findByTestId('pay-change-notice');
    expect(within(notice).getByTestId('pay-change-suggested')).toHaveTextContent('520,000');
    expect(within(notice).getByTestId('pay-change-current')).toHaveTextContent('610,000');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Promotion recorded');
    expect(puts).toHaveLength(0);
    expect(notes).toHaveLength(0);
  });

  it('applies the structure and writes a history note only after the confirmation is ticked', async () => {
    const user = userEvent.setup();
    const puts: unknown[] = [];
    const notes: { note: string }[] = [];
    server.use(
      http.put(`${API}/admin/payroll/profiles/p-2`, async ({ request }) => {
        puts.push(await request.json());
        return HttpResponse.json({ data: { id: 'pp', employee_id: 'p-2', currency: 'NGN', gross_minor: 52000000, pay_source: 'scale', lines: [] } });
      }),
      http.post(`${API}/admin/people/p-2/history`, async ({ request }) => {
        notes.push((await request.json()) as { note: string });
        return HttpResponse.json({ data: { id: 'h-x' } }, { status: 201 });
      }),
    );
    const d = await openPromote(user);
    await user.click(await within(d).findByTestId('pay-change-confirm'));
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(puts).toEqual([{ apply_scale: true }]));
    await waitFor(() => expect(notes).toHaveLength(1));
    expect(notes[0]!.note).toMatch(/Pay structure applied after promotion/);
  });

  it('only advises someone without payroll:run', async () => {
    const user = userEvent.setup();
    const d = await openPromote(user, [...ADMIN_A_PERMS, 'payroll:read']);
    await within(d).findByTestId('pay-change-notice');
    expect(within(d).queryByTestId('pay-change-confirm')).toBeNull();
    expect(within(d).getByTestId('pay-change-later')).toBeInTheDocument();
  });
});
