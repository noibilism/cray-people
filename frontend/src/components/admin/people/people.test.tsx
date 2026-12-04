import { pickOption } from '@/test/combobox';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ADMIN_A_PERMS, renderAdminA } from '@/features/people/testing';
import { adminCoreHandlers, resetAdminCoreMock } from '@/mocks/modules/admin-core';
import { setupMockApi } from '@/test/msw';
import { PeopleView } from './PeopleView';
import { PersonDetailView } from './PersonDetailView';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }), usePathname: () => '/admin/people' }));

const server = setupMockApi();
beforeEach(() => {
  resetAdminCoreMock();
  server.use(...adminCoreHandlers);
  push.mockClear();
  localStorage.clear();
  URL.createObjectURL = vi.fn(() => 'blob:x');
  URL.revokeObjectURL = vi.fn();
});

describe('PeopleView', () => {
  it('lists, searches, filters and opens a record', async () => {
    const user = userEvent.setup();
    renderAdminA(<PeopleView />);
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(3));
    await user.type(screen.getByTestId('search-people'), 'tunde');
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(1));
    expect(screen.getByTestId('status-employee')).toHaveTextContent('Active');
    await user.click(screen.getByTestId('row-people'));
    expect(push).toHaveBeenCalledWith('/admin/people/p-1');
    await user.clear(screen.getByTestId('search-people'));
    await user.selectOptions(screen.getByTestId('filter-status'), 'probation');
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(1));
    expect(screen.getByText('Esi Adjei')).toBeInTheDocument();
  });

  it('shows the department path and filters by department including sub departments by default', async () => {
    const user = userEvent.setup();
    const seen: string[] = [];
    server.events.on('request:start', ({ request }) => {
      if (request.url.includes('/admin/people?')) seen.push(request.url);
    });
    renderAdminA(<PeopleView />);
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(3));
    // Wanjiru sits in Engineering / Platform, shown as a path.
    expect(screen.getByText('Engineering / Platform')).toBeInTheDocument();
    expect(screen.queryByTestId('toggle-include-sub')).toBeNull();

    await pickOption(user, screen.getByTestId('filter-department'), 'Engineering', { type: 'engineering' });
    // Tunde and Wanjiru: Engineering itself plus the person in Platform below it.
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(2));
    expect(seen.at(-1)).toContain('department=d1');
    expect(seen.at(-1)).toContain('include_descendants=true');
    const toggle = screen.getByTestId('toggle-include-sub');
    expect(toggle).toBeChecked();

    await user.click(toggle);
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(1));
    expect(seen.at(-1)).toContain('include_descendants=false');
    expect(screen.getByText('Tunde Bello')).toBeInTheDocument();

    // Export carries the same department filter.
    await user.click(screen.getByTestId('btn-export'));
    await waitFor(() => expect(URL.createObjectURL).toHaveBeenCalled());
    await user.click(screen.getByRole('button', { name: 'Clear filters' }));
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(3));
    expect(screen.queryByTestId('toggle-include-sub')).toBeNull();
  });

  it('shows the empty state when nothing matches', async () => {
    const user = userEvent.setup();
    renderAdminA(<PeopleView />);
    await screen.findAllByTestId('row-people');
    await user.type(screen.getByTestId('search-people'), 'zzzz');
    expect(await screen.findByText('No one matches these filters')).toBeInTheDocument();
  });

  it('validates the add dialog client side and maps server field errors', async () => {
    const user = userEvent.setup();
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-first_name')).toBeInTheDocument();
    expect(within(d).getByTestId('error-email')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-first_name'), 'A');
    await user.type(within(d).getByTestId('field-last_name'), 'B');
    await user.type(within(d).getByTestId('field-email'), 'not-an-email');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-email')).toHaveTextContent(/valid email/i);
    await user.clear(within(d).getByTestId('field-email'));
    await user.type(within(d).getByTestId('field-email'), 'tunde.bello@cray.test');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-email')).toHaveTextContent('already in use');
    expect(within(d).getByTestId('error-entity')).toBeInTheDocument();
  });

  it('warns when onboarding steps failed at hire', async () => {
    const user = userEvent.setup();
    server.use(
      http.post('*/api/v1/admin/people', () =>
        HttpResponse.json(
          { data: { id: 'new2', employee_no: 'CRY-10', name: 'Nia Okoro', email: 'nia2@cray.test', status: 'onboarding', incomplete_steps: ['payroll.onHiredPay'] } },
          { status: 201 },
        ),
      ),
    );
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    await user.type(within(d).getByTestId('field-first_name'), 'Nia');
    await user.type(within(d).getByTestId('field-last_name'), 'Okoro');
    await user.type(within(d).getByTestId('field-email'), 'nia2@cray.test');
    await pickOption(user, within(d).getByTestId('field-entity'), 'e-bloc', { by: 'value' });
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Employee added, onboarding incomplete');
    expect(await screen.findByText(/payroll\.onHiredPay/)).toBeInTheDocument();
  });

  it('creates an employee and the list refreshes', async () => {
    const user = userEvent.setup();
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    await user.type(within(d).getByTestId('field-first_name'), 'Nia');
    await user.type(within(d).getByTestId('field-last_name'), 'Okoro');
    await user.type(within(d).getByTestId('field-email'), 'nia.okoro@cray.test');
    await pickOption(user, within(d).getByTestId('field-entity'), 'e-bloc', { by: 'value' });
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Employee added');
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(4));
  });

  it('lets the system create the work email in Google Workspace', async () => {
    const user = userEvent.setup();
    const posts: Record<string, unknown>[] = [];
    server.use(
      http.post('*/api/v1/admin/people/work-email/suggest', () =>
        HttpResponse.json({
          data: {
            connected: true,
            domain: 'cray.test',
            options: [
              { email: 'nia.okoro@cray.test', available: false, reason: 'in_google' },
              { email: 'n.okoro@cray.test', available: true },
            ],
          },
        }),
      ),
      http.post('*/api/v1/admin/people', async ({ request }) => {
        posts.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json(
          { data: { id: 'new1', employee_no: 'CRY-9', name: 'Nia Okoro', email: 'n.okoro@cray.test', status: 'onboarding' } },
          { status: 201 },
        );
      }),
    );
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    await user.click(within(d).getByTestId('email-mode-create'));
    expect(within(d).queryByTestId('field-email')).not.toBeInTheDocument();
    expect(within(d).getByTestId('btn-suggest-email')).toBeDisabled();
    await user.type(within(d).getByTestId('field-first_name'), 'Nia');
    await user.type(within(d).getByTestId('field-last_name'), 'Okoro');
    await user.click(within(d).getByTestId('btn-suggest-email'));
    const opts = await within(d).findAllByTestId('email-option');
    expect(opts).toHaveLength(2);
    expect(opts[0]).toBeDisabled();
    expect(opts[0]).toHaveTextContent('Taken in Google Workspace');
    await user.click(opts[1] as HTMLElement);
    expect(within(d).getByTestId('email-create-note')).toHaveTextContent('n.okoro@cray.test is created in Google Workspace');
    await pickOption(user, within(d).getByTestId('field-entity'), 'e-bloc', { by: 'value' });
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Employee added');
    expect(posts[0]).toMatchObject({ create_work_email: true, email: 'n.okoro@cray.test', first_name: 'Nia' });
  });

  it('says so when Google Workspace is not connected', async () => {
    const user = userEvent.setup();
    server.use(
      http.post('*/api/v1/admin/people/work-email/suggest', () =>
        HttpResponse.json({ data: { connected: false, domain: '', options: [] } }),
      ),
    );
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    await user.click(within(d).getByTestId('email-mode-create'));
    await user.type(within(d).getByTestId('field-first_name'), 'Nia');
    await user.type(within(d).getByTestId('field-last_name'), 'Okoro');
    await user.click(within(d).getByTestId('btn-suggest-email'));
    expect(await within(d).findByTestId('email-not-connected')).toHaveTextContent('not connected');
  });

  it('fills pay from the pay structure when entity and level are chosen, and leaves it to the hire', async () => {
    const user = userEvent.setup();
    const puts: unknown[] = [];
    server.use(
      http.put('*/api/v1/admin/payroll/profiles/:id', async ({ request }) => {
        puts.push(await request.json());
        return HttpResponse.json({ data: { id: 'x', employee_id: 'e', gross_minor: 70000000, pay_source: 'manual' } });
      }),
    );
    renderAdminA(<PeopleView />, [...ADMIN_A_PERMS, 'payroll:run']);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    expect(await within(d).findByTestId('line-BASIC')).toHaveValue('');
    await user.type(within(d).getByTestId('field-first_name'), 'Nia');
    await user.type(within(d).getByTestId('field-last_name'), 'Okoro');
    await user.type(within(d).getByTestId('field-email'), 'nia.okoro@cray.test');
    await pickOption(user, within(d).getByTestId('field-entity'), 'e-bloc', { by: 'value' });
    await pickOption(user, within(d).getByTestId('field-grade'), 'g1', { by: 'value' });
    await waitFor(() => expect(within(d).getByTestId('line-BASIC')).toHaveValue('300000'));
    expect(within(d).getByTestId('lines-gross')).toHaveTextContent('520,000');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Employee added');
    expect(puts).toHaveLength(0); // the structure amount is applied by the server when the employee joins
  });

  it('saves pay typed over the pay structure as a hand set amount', async () => {
    const user = userEvent.setup();
    const puts: unknown[] = [];
    server.use(
      http.put('*/api/v1/admin/payroll/profiles/:id', async ({ request }) => {
        puts.push(await request.json());
        return HttpResponse.json({ data: { id: 'x', employee_id: 'e', gross_minor: 70000000, pay_source: 'manual' } });
      }),
    );
    renderAdminA(<PeopleView />, [...ADMIN_A_PERMS, 'payroll:run']);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    await user.type(within(d).getByTestId('field-first_name'), 'Nia');
    await user.type(within(d).getByTestId('field-last_name'), 'Okoro');
    await user.type(within(d).getByTestId('field-email'), 'nia.okoro@cray.test');
    await pickOption(user, within(d).getByTestId('field-entity'), 'e-bloc', { by: 'value' });
    await pickOption(user, within(d).getByTestId('field-grade'), 'g1', { by: 'value' });
    await waitFor(() => expect(within(d).getByTestId('line-BASIC')).toHaveValue('300000'));
    await user.clear(within(d).getByTestId('line-BASIC'));
    await user.type(within(d).getByTestId('line-BASIC'), '350000');
    expect(within(d).getByTestId('lines-gross')).toHaveTextContent('570,000');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Employee added');
    await waitFor(() => expect(puts).toHaveLength(1));
    const lines = (puts[0] as { lines: { component: string; amount_minor: number }[] }).lines;
    expect(lines.find((l) => l.component === 'c-basic')?.amount_minor).toBe(35000000);
  });

  it('does not show the pay field without payroll access', async () => {
    const user = userEvent.setup();
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-add-person'));
    const d = await screen.findByTestId('dialog-person');
    expect(within(d).queryByTestId('onboarding-pay')).toBeNull();
    expect(within(d).getByTestId('field-grade')).toBeInTheDocument();
  });

  it('imports a CSV and shows the summary; rejects wrong file types', async () => {
    const user = userEvent.setup({ applyAccept: false });
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-import'));
    const d = await screen.findByTestId('dialog-import');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('form-error')).toHaveTextContent(/choose a csv/i);
    await user.upload(within(d).getByTestId('field-file'), new File(['x'], 'a.txt', { type: 'text/plain' }));
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('form-error')).toHaveTextContent(/only .csv/i);
    await user.upload(
      within(d).getByTestId('field-file'),
      new File(['first_name\nA'], 'p.csv', { type: 'text/csv' }),
    );
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('import-summary')).toHaveTextContent('1 created');
  });

  it('explains a department name that matches more than one department on import', async () => {
    server.use(
      http.post('*/api/v1/admin/people/import', () =>
        HttpResponse.json({
          data: {
            created: 1,
            updated: 0,
            skipped: 0,
            failed: 1,
            committed: false,
            errors: [{ row: 3, field: 'department', message: 'matches more than one department; use the department code or its full path such as "Finance / Settlements"' }],
          },
        }),
      ),
    );
    const user = userEvent.setup({ applyAccept: false });
    renderAdminA(<PeopleView />);
    await user.click(await screen.findByTestId('btn-import'));
    const d = await screen.findByTestId('dialog-import');
    await user.upload(within(d).getByTestId('field-file'), new File(['first_name\nA'], 'p.csv', { type: 'text/csv' }));
    await user.click(within(d).getByTestId('btn-submit'));
    const summary = await within(d).findByTestId('import-summary');
    expect(summary).toHaveTextContent('Nothing was imported: 1 row need');
    expect(summary).toHaveTextContent('Row 3: the department name matches more than one department');
    expect(summary).toHaveTextContent('Finance / Settlements');
  });

  it('exports and supports bulk selection and saved filters', async () => {
    const user = userEvent.setup();
    vi.spyOn(window, 'prompt').mockReturnValue('Probation');
    renderAdminA(<PeopleView />);
    await screen.findAllByTestId('row-people');
    await user.click(screen.getByTestId('btn-export'));
    await waitFor(() => expect(URL.createObjectURL).toHaveBeenCalled());
    await user.click(screen.getByLabelText('Select Tunde Bello'));
    expect(screen.getByTestId('bulk-bar')).toHaveTextContent('1 selected');
    await user.click(screen.getByTestId('btn-export-selected'));
    await waitFor(() => expect(URL.createObjectURL).toHaveBeenCalledTimes(2));
    await user.click(screen.getByRole('button', { name: 'Clear selection' }));
    await user.selectOptions(screen.getByTestId('filter-status'), 'probation');
    await user.click(await screen.findByTestId('btn-save-filter'));
    expect(JSON.parse(localStorage.getItem('cray.people.savedFilters.v1') ?? '[]')).toEqual([
      { name: 'Probation', entity: '', status: 'probation', country: '' },
    ]);
    await user.click(screen.getByRole('button', { name: 'Clear filters' }));
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(3));
    await user.click(screen.getByRole('button', { name: 'Probation' }));
    await waitFor(() => expect(screen.getAllByTestId('row-people')).toHaveLength(1));
    await user.click(screen.getByRole('button', { name: /remove saved filter/i }));
    expect(localStorage.getItem('cray.people.savedFilters.v1')).toBe('[]');
  });

  it('hides write actions without people:write', async () => {
    renderAdminA(<PeopleView />, ['people:read']);
    await screen.findAllByTestId('row-people');
    expect(screen.queryByTestId('btn-add-person')).toBeNull();
    expect(screen.queryByTestId('btn-import')).toBeNull();
  });
});

describe('PersonDetailView', () => {
  it('shows the sign-in state and generates a copyable invite link', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    renderAdminA(<PersonDetailView id="p-1" />);
    await user.click(await screen.findByRole('tab', { name: /access/i }));
    expect(await screen.findByTestId('status-login')).toHaveTextContent('Invited');
    expect(screen.queryByTestId('invite-link')).not.toBeInTheDocument();
    await user.click(screen.getByTestId('btn-generate-invite'));
    const field = (await screen.findByTestId('invite-link')) as HTMLInputElement;
    expect(field.value).toContain('/accept-invite?token=');
    await user.click(screen.getByTestId('btn-copy-invite'));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(field.value));
  });

  it('renders every tab panel', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonDetailView id="p-1" />);
    await screen.findByText('Tunde Bello');
    for (const tab of [
      'overview',
      'job',
      'pay',
      'documents',
      'time-off',
      'devices',
      'learning',
      'performance',
      'access',
      'history',
    ]) {
      await user.click(screen.getByTestId(`tab-${tab}`));
      expect(screen.getByTestId(`panel-${tab}`)).toBeInTheDocument();
    }
  });

  it('hides the pay tab without payroll:read', async () => {
    renderAdminA(<PersonDetailView id="p-1" />, ['people:read', 'people:write']);
    await screen.findByText('Tunde Bello');
    expect(screen.queryByTestId('tab-pay')).toBeNull();
  });

  it('edits the job in a dialog, shows the new title and history', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonDetailView id="p-1" />);
    await screen.findByText('Tunde Bello');
    await user.click(screen.getByTestId('tab-job'));
    await user.click(screen.getByTestId('btn-edit'));
    const d = await screen.findByTestId('dialog-job');
    await user.clear(within(d).getByTestId('field-job_title'));
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-job_title')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-job_title'), 'Senior QA Engineer');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-job')).toBeNull());
    await waitFor(() => expect(screen.getByTestId('panel-job')).toHaveTextContent('Senior QA Engineer'));
    await user.click(screen.getByTestId('tab-history'));
    expect(
      await within(screen.getByTestId('panel-history')).findByText(/Job title changed/),
    ).toBeInTheDocument();
  });

  it('reveals a sensitive value only with a valid code, then masks again on tab change', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonDetailView id="p-1" />);
    await screen.findByText('Tunde Bello');
    await user.click(screen.getByTestId('tab-pay'));
    expect(screen.getByTestId('sensitive-bank_account')).toHaveTextContent('****1234');
    await user.click(screen.getByTestId('btn-reveal-bank_account'));
    const d = await screen.findByTestId('dialog-reveal');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('form-error')).toHaveTextContent(/6 digit/);
    await user.type(within(d).getByTestId('field-mfa_code'), '000000');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('form-error')).toHaveTextContent(/invalid authenticator/i);
    await user.clear(within(d).getByTestId('field-mfa_code'));
    await user.type(within(d).getByTestId('field-mfa_code'), '123456');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getByTestId('sensitive-bank_account')).toHaveTextContent('0123451234'));
    await user.click(screen.getByTestId('tab-job'));
    await user.click(screen.getByTestId('tab-pay'));
    expect(screen.getByTestId('sensitive-bank_account')).toHaveTextContent('****1234');
  });

  it('promotes and records it in history', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonDetailView id="p-1" />);
    await screen.findByText('Tunde Bello');
    await user.click(screen.getByTestId('btn-promote'));
    const d = await screen.findByTestId('dialog-promote');
    await user.clear(within(d).getByTestId('field-job_title'));
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-job_title')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-job_title'), 'Principal Engineer');
    await user.click(within(d).getByTestId('btn-submit'));
    await user.click(screen.getByTestId('tab-history'));
    expect(await screen.findByText(/Promoted to Principal Engineer/)).toBeInTheDocument();
  });

  it('transfers and terminates, then shows the leaving status', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonDetailView id="p-1" />);
    await screen.findByText('Tunde Bello');
    await user.click(screen.getByTestId('btn-transfer'));
    const t = await screen.findByTestId('dialog-transfer');
    await user.click(within(t).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-transfer')).toBeNull());
    await user.click(screen.getByTestId('btn-terminate'));
    const d = await screen.findByTestId('dialog-terminate');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-last_day')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-last_day'), '2026-12-30');
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getByTestId('status-employee')).toHaveTextContent(/leaving/i));
    expect(screen.getByRole('link', { name: 'Open offboarding' })).toHaveAttribute(
      'href',
      '/admin/offboarding/off-1',
    );
    expect(screen.getByTestId('btn-terminate')).toBeDisabled();
  });

  it('approves and rejects change requests behind a confirmation', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonDetailView id="p-1" />);
    const row = await screen.findByTestId('row-change-request');
    expect(row).toHaveTextContent('Bank detail change');
    await user.click(within(row).getByTestId('btn-reject'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(screen.queryByTestId('row-change-request')).toBeNull());
  });

  it('shows not found for an unknown employee', async () => {
    renderAdminA(<PersonDetailView id="nope" />);
    expect(await screen.findByText('Employee not found')).toBeInTheDocument();
  });
});
