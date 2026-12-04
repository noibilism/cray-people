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

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }), usePathname: () => '/admin/people/p-1' }));

const server = setupMockApi();
beforeEach(() => {
  resetAdminCoreMock();
  server.use(...adminCoreHandlers);
});

async function openTab(user: ReturnType<typeof userEvent.setup>, id: string, person = 'p-1', perms?: string[]) {
  renderAdminA(<PersonDetailView id={person} />, perms);
  await screen.findByTestId('tab-overview');
  await user.click(screen.getByTestId(`tab-${id}`));
  return screen.getByTestId(`panel-${id}`);
}

describe('Overview tab', () => {
  it('adds an emergency contact from the empty state, validates, then edits and removes it', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'overview');
    await user.click(await within(panel).findByTestId('btn-add-emergency'));
    const d = await screen.findByTestId('dialog-emergency');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-emergency_contact_name')).toHaveTextContent('Name is required');
    expect(within(d).getByTestId('error-emergency_contact_phone')).toHaveTextContent('Phone is required');
    await user.type(within(d).getByTestId('field-emergency_contact_name'), 'Ada Bello');
    await user.type(within(d).getByTestId('field-emergency_contact_phone'), 'abc');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-emergency_contact_phone')).toHaveTextContent(/valid phone/);
    await user.clear(within(d).getByTestId('field-emergency_contact_phone'));
    await user.type(within(d).getByTestId('field-emergency_contact_phone'), '+234 801 234 5678');
    await user.type(within(d).getByTestId('field-emergency_contact_relationship'), 'Spouse');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Emergency contact added');
    await waitFor(() => expect(screen.queryByTestId('dialog-emergency')).toBeNull());
    expect(await within(panel).findByText('Ada Bello')).toBeInTheDocument();
    expect(within(panel).queryByTestId('btn-add-emergency')).toBeNull();

    await user.click(within(panel).getByTestId('btn-edit-emergency'));
    const e = await screen.findByTestId('dialog-emergency');
    expect(within(e).getByTestId('field-emergency_contact_name')).toHaveValue('Ada Bello');
    await user.clear(within(e).getByTestId('field-emergency_contact_name'));
    await user.type(within(e).getByTestId('field-emergency_contact_name'), 'Ada Okoye');
    await user.click(within(e).getByTestId('btn-submit'));
    expect(await within(panel).findByText('Ada Okoye')).toBeInTheDocument();

    await user.click(within(panel).getByTestId('btn-remove-emergency'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await screen.findByText('Emergency contact removed');
    expect(await within(panel).findByTestId('btn-add-emergency')).toBeInTheDocument();
  });

  it('shows the field reason from the API on the personal details form', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'overview');
    await user.click(within(panel).getByTestId('btn-edit-personal'));
    const d = await screen.findByTestId('dialog-personal');
    await user.type(within(d).getByTestId('field-national_id'), 'abcd');
    server.use(
      http.patch(`${API}/admin/people/:id/profile`, () =>
        HttpResponse.json({ error: { code: 'validation_failed', message: 'Invalid', details: { fields: { national_id: 'must be 4 to 40 characters' } } } }, { status: 422 }),
      ),
    );
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-national_id')).toHaveTextContent('must be 4 to 40 characters');
    expect(screen.queryByText('Personal details saved')).toBeNull();
  });

  it('adds a home address and edits contact details', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'overview');
    await user.click(within(panel).getByTestId('btn-add-address'));
    const a = await screen.findByTestId('dialog-address');
    await user.click(within(a).getByTestId('btn-submit'));
    expect(within(a).getByTestId('error-address')).toBeInTheDocument();
    await user.type(within(a).getByTestId('field-address'), '7 Admin Close, Lekki');
    await user.click(within(a).getByTestId('btn-submit'));
    expect(await within(panel).findByTestId('value-address')).toHaveTextContent('7 Admin Close, Lekki');

    await user.click(within(panel).getByTestId('btn-edit-contact'));
    const c = await screen.findByTestId('dialog-contact');
    await user.type(within(c).getByTestId('field-personal_email'), 'nope');
    await user.click(within(c).getByTestId('btn-submit'));
    expect(within(c).getByTestId('error-personal_email')).toHaveTextContent(/valid email/);
    await user.clear(within(c).getByTestId('field-personal_email'));
    await user.type(within(c).getByTestId('field-personal_email'), 'tunde@home.test');
    await user.click(within(c).getByTestId('btn-submit'));
    await screen.findByText('Contact details saved');
  });

  it('records health information, next of kin and dependants', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'overview');
    await user.click(within(panel).getByTestId('btn-edit-health'));
    const h = await screen.findByTestId('dialog-health');
    await user.click(within(h).getByTestId('btn-submit'));
    expect(await within(h).findByText(/Change at least one detail/)).toBeInTheDocument();
    await user.selectOptions(within(h).getByTestId('field-blood_group'), 'O+');
    await user.selectOptions(within(h).getByTestId('field-genotype'), 'AA');
    await user.click(within(h).getByTestId('btn-submit'));
    await screen.findByText('Health information saved');

    await user.click(within(panel).getByTestId('btn-edit-kin'));
    const k = await screen.findByTestId('dialog-next-of-kin');
    await user.type(within(k).getByTestId('field-next_of_kin_name'), 'Bola Adewale');
    await user.click(within(k).getByTestId('btn-submit'));
    await screen.findByText('Next of kin added');

    expect(within(panel).queryByTestId('row-dependant')).toBeNull();
    await user.click(within(panel).getByTestId('btn-add-dependant'));
    const d = await screen.findByTestId('dialog-dependant');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-full_name')).toHaveTextContent('Name is required');
    await user.type(within(d).getByTestId('field-full_name'), 'Zainab Adewale');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Dependant added');
    expect(await within(panel).findByTestId('row-dependant')).toHaveTextContent('Zainab Adewale');
    await user.click(within(panel).getByTestId('btn-remove-dependant'));
    await screen.findByText('Dependant removed');
    await waitFor(() => expect(within(panel).queryByTestId('row-dependant')).toBeNull());
  });

  it('hides every edit button without people:write and says why', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'overview', 'p-1', ['people:read']);
    expect(within(panel).queryByTestId('btn-edit-personal')).toBeNull();
    expect(within(panel).queryByTestId('btn-add-emergency')).toBeNull();
    expect(within(panel).getByTestId('readonly-note')).toHaveTextContent('people:write');
  });
});

describe('Job tab', () => {
  it('edits job details with searchable department, grade, location and manager', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'job');
    await user.click(within(panel).getByTestId('btn-edit'));
    const d = await screen.findByTestId('dialog-job');
    await pickOption(user, within(d).getByTestId('field-department_id'), 'Engineering / Platform');
    await pickOption(user, within(d).getByTestId('field-grade_id'), /Senior/);
    await pickOption(user, within(d).getByTestId('field-location_id'), 'Lagos HQ');
    await pickOption(user, within(d).getByTestId('field-manager_id'), /Esi Adjei/);
    await user.selectOptions(within(d).getByTestId('field-employment_type'), 'contract');
    await user.clear(within(d).getByTestId('field-start_date'));
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-start_date')).toBeInTheDocument();
    let sent: Record<string, unknown> = {};
    server.use(
      http.patch(`${API}/admin/people/:id`, async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: {} });
      }),
    );
    await user.type(within(d).getByTestId('field-start_date'), '2025-02-03');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Job details saved');
    expect(sent).toMatchObject({ department_id: 'd-plt', grade_id: 'g1', location_id: 'l1', manager_id: 'p-2', employment_type: 'contract', start_date: '2025-02-03' });
    expect(sent).not.toHaveProperty('job_title');
  });

  it('rejects a probation end before the start date and opens Promote and Transfer', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'job');
    await user.click(within(panel).getByTestId('btn-edit'));
    const d = await screen.findByTestId('dialog-job');
    await user.type(within(d).getByTestId('field-probation_end'), '2020-01-01');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-probation_end')).toHaveTextContent(/before the start date/);
    await user.click(within(d).getByTestId('btn-cancel'));
    await user.click(within(panel).getByTestId('btn-job-promote'));
    expect(await screen.findByTestId('dialog-promote')).toBeInTheDocument();
  });
});

describe('Pay tab', () => {
  it('changes bank details, shows the name check reason, then the hold notice and history', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'pay');
    await user.click(within(panel).getByTestId('btn-edit-bank'));
    const d = await screen.findByTestId('dialog-bank');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-bank_name')).toBeInTheDocument();
    expect(within(d).getByTestId('error-account_number')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-bank_name'), 'Zenith Bank');
    await user.type(within(d).getByTestId('field-bank_code'), '!!');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-bank_code')).toHaveTextContent(/2 to 12/);
    await user.clear(within(d).getByTestId('field-bank_code'));
    await user.type(within(d).getByTestId('field-bank_code'), '057');
    await user.type(within(d).getByTestId('field-account_number'), '12');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-account_number')).toHaveTextContent(/6 to 34/);
    await user.clear(within(d).getByTestId('field-account_number'));
    await user.type(within(d).getByTestId('field-account_number'), '0011223344');
    await user.clear(within(d).getByTestId('field-account_name'));
    await user.type(within(d).getByTestId('field-account_name'), 'Somebody Else');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('error-account_name')).toHaveTextContent("Account name must match the employee's name");
    await user.clear(within(d).getByTestId('field-account_name'));
    await user.type(within(d).getByTestId('field-account_name'), 'Tunde Bello');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Bank details changed');
    expect(await within(panel).findByTestId('bank-hold')).toHaveTextContent(/change pending until/i);
    expect(within(panel).getByTestId('sensitive-bank_account')).toHaveTextContent('****3344');
    expect(within(panel).getAllByTestId('row-bank-history').length).toBeGreaterThanOrEqual(1);
  });

  it('saves tax id and pension PIN and never offers a salary reveal', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'pay');
    expect(within(panel).queryByTestId('btn-reveal-salary')).toBeNull();
    await user.click(within(panel).getByTestId('btn-edit-tax'));
    const d = await screen.findByTestId('dialog-tax-pension');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-tax_id')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-pension_pin'), 'PEN1234567');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Tax and pension details saved');
    await waitFor(() => expect(within(panel).getByTestId('sensitive-pension_pin')).toHaveTextContent('****4567'));
  });
  it('sets pay from the pay structure for the level and department', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'pay', 'p-1', [...ADMIN_A_PERMS, 'payroll:run']);
    expect(await within(panel).findByTestId('pay-none')).toBeInTheDocument();
    await user.click(within(panel).getByTestId('btn-set-pay'));
    const d = await screen.findByTestId('dialog-set-pay');
    expect(await within(d).findByTestId('pay-suggestion')).toHaveTextContent('520,000');
    await user.click(within(d).getByTestId('btn-use-structure'));
    expect(within(d).getByTestId('line-BASIC')).toHaveValue('300000');
    expect(within(d).getByTestId('lines-gross')).toHaveTextContent('520,000');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Pay saved');
    expect(await within(panel).findByTestId('pay-gross')).toHaveTextContent('520,000');
    expect(within(panel).getByTestId('pay-source')).toHaveTextContent('From pay structure');
    expect(within(panel).getByTestId('pay-line-BASIC')).toHaveTextContent('300,000');
    expect(within(panel).getByTestId('pay-line-HOUSING')).toHaveTextContent('140,000');
    expect(within(panel).queryByTestId('btn-apply-structure')).toBeNull();
  });

  it('keeps a typed amount as a hand set override and offers to apply the pay structure again', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'pay', 'p-2', [...ADMIN_A_PERMS, 'payroll:run']);
    expect(await within(panel).findByTestId('pay-gross')).toHaveTextContent('610,000');
    expect(within(panel).getByTestId('pay-source')).toHaveTextContent('Set by hand');
    expect(within(panel).getByTestId('pay-differs')).toHaveTextContent('520,000');
    expect(within(panel).getByTestId('pay-one-amount')).toBeInTheDocument();
    await user.click(within(panel).getByTestId('btn-set-pay'));
    const d = await screen.findByTestId('dialog-set-pay');
    // older pay is one amount: it starts as basic pay, ready to be split
    await waitFor(() => expect(within(d).getByTestId('line-BASIC')).toHaveValue('610000'));
    await user.clear(within(d).getByTestId('line-BASIC'));
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-lines')).toHaveTextContent(/Basic pay is required/);
    await user.type(within(d).getByTestId('line-BASIC'), '640,000');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Pay saved');
    expect(await within(panel).findByTestId('pay-gross')).toHaveTextContent('640,000');
    expect(within(panel).getByTestId('pay-source')).toHaveTextContent('Set by hand');
    await user.click(within(panel).getByTestId('btn-apply-structure'));
    await waitFor(() => expect(within(panel).getByTestId('pay-gross')).toHaveTextContent('520,000'));
    expect(within(panel).getByTestId('pay-source')).toHaveTextContent('From pay structure');
  });

  it('has no Pay tab for someone without payroll access', async () => {
    renderAdminA(<PersonDetailView id="p-1" />, ['people:read', 'people:write']);
    await screen.findByTestId('tab-overview');
    expect(screen.queryByTestId('tab-pay')).toBeNull();
  });
});

describe('Documents tab', () => {
  it('uploads with a type and expiry, verifies nothing pending, and deletes behind a confirmation', async () => {
    const user = userEvent.setup({ applyAccept: false });
    const panel = await openTab(user, 'documents');
    await user.click(within(panel).getByTestId('btn-add-document'));
    const d = await screen.findByTestId('dialog-document');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-file')).toHaveTextContent(/Choose a file/);
    await user.upload(within(d).getByTestId('field-file'), new File(['x'], 'malware.exe', { type: 'application/octet-stream' }));
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-file')).toHaveTextContent(/PDF, PNG, JPG, DOC or DOCX/);
    await user.upload(within(d).getByTestId('field-file'), new File(['%PDF-1.4'], 'passport.pdf', { type: 'application/pdf' }));
    await user.selectOptions(within(d).getByTestId('field-type'), 'government_id');
    await user.type(within(d).getByTestId('field-expires_at'), '2031-05-01');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Document uploaded');
    const rows = await within(panel).findAllByTestId('row-document');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent('passport');
    expect(rows[0]).toHaveTextContent(/government id/i);

    await user.click(within(rows[0]!).getByTestId('btn-delete-document'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await screen.findByText('Document deleted');
    await waitFor(() => expect(within(panel).getAllByTestId('row-document')).toHaveLength(1));
  });

  it('requires a reason to reject a pending document', async () => {
    const user = userEvent.setup();
    server.use(
      http.get(`${API}/admin/people/p-1`, () =>
        HttpResponse.json({ data: { id: 'p-1', first_name: 'Tunde', last_name: 'Bello', documents: [{ id: 'dx', name: 'Visa', type: 'visa', status: 'pending', verification: 'pending' }] } }),
      ),
    );
    const panel = await openTab(user, 'documents');
    await user.click(await within(panel).findByTestId('btn-reject-document'));
    const d = await screen.findByTestId('dialog-reject-document');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-reason')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-reason'), 'Blurry scan');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Document rejected');
  });

  it('is read only without people:write', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'documents', 'p-1', ['people:read']);
    expect(within(panel).queryByTestId('btn-add-document')).toBeNull();
    expect(within(panel).queryByTestId('btn-delete-document')).toBeNull();
    expect(within(panel).getByTestId('btn-download-document')).toBeInTheDocument();
  });
});

describe('Access tab', () => {
  it('revokes then restores a login and edits roles', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'access', 'p-3');
    expect(await within(panel).findByTestId('status-login')).toHaveTextContent('Active');
    expect(await within(panel).findByTestId('login-roles')).toHaveTextContent('employee');
    await user.click(within(panel).getByTestId('btn-edit-roles'));
    const r = await screen.findByTestId('dialog-roles');
    await user.click(await within(r).findByTestId('role-hr_admin'));
    await user.click(within(r).getByTestId('btn-submit'));
    await screen.findByText('Roles saved');
    await waitFor(() => expect(within(panel).getByTestId('login-roles')).toHaveTextContent(/hr admin/i));

    await user.click(within(panel).getByTestId('btn-revoke-login'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await screen.findByText('Login revoked');
    await waitFor(() => expect(within(panel).getByTestId('status-login')).toHaveTextContent('Disabled'));
    await user.click(within(panel).getByTestId('btn-restore-login'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(panel).getByTestId('status-login')).toHaveTextContent('Active'));
  });

  it('hides revoke and roles without the settings permission and explains it', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'access', 'p-3', ['people:read', 'people:write']);
    await within(panel).findByTestId('status-login');
    expect(within(panel).queryByTestId('btn-revoke-login')).toBeNull();
    expect(within(panel).queryByTestId('btn-edit-roles')).toBeNull();
    expect(within(panel).getByTestId('action-reason')).toHaveTextContent('settings');
  });
});

describe('History tab', () => {
  it('adds a note and lists it with its type', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'history');
    await user.click(within(panel).getByTestId('btn-add-note'));
    const d = await screen.findByTestId('dialog-history-note');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-note')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-note'), 'Verbal warning about timekeeping');
    await user.clear(within(d).getByTestId('field-effective'));
    await user.type(within(d).getByTestId('field-effective'), '2999-01-01');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-effective')).toHaveTextContent(/future/);
    await user.clear(within(d).getByTestId('field-effective'));
    await user.type(within(d).getByTestId('field-effective'), '2026-02-02');
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Note added to the history');
    const rows = await within(panel).findAllByTestId('row-history');
    expect(rows[0]).toHaveTextContent('Verbal warning about timekeeping');
    expect(rows[0]).toHaveTextContent('Note');
  });
});

describe('other tabs', () => {
  it('adjusts a leave balance, assigns a device and a course', async () => {
    const user = userEvent.setup();
    renderAdminA(<PersonDetailView id="p-1" />, [...['people:read', 'people:write', 'timeoff:manage', 'assets:manage', 'learning:manage']]);
    await screen.findByTestId('tab-overview');
    await user.click(screen.getByTestId('tab-time-off'));
    await user.click(await screen.findByTestId('btn-adjust-leave'));
    const l = await screen.findByTestId('dialog-adjust-leave');
    await user.click(within(l).getByTestId('btn-submit'));
    expect(within(l).getByTestId('error-type')).toBeInTheDocument();
    expect(within(l).getByTestId('error-days')).toBeInTheDocument();
    await within(l).findByRole('option', { name: 'Annual leave' });
    await user.selectOptions(within(l).getByTestId('field-type'), 'annual');
    await user.type(within(l).getByTestId('field-days'), '1.3');
    await user.type(within(l).getByTestId('field-reason'), 'Carry over');
    await user.click(within(l).getByTestId('btn-submit'));
    expect(within(l).getByTestId('error-days')).toHaveTextContent(/halves or quarters/);
    await user.clear(within(l).getByTestId('field-days'));
    await user.type(within(l).getByTestId('field-days'), '-1.5');
    await user.click(within(l).getByTestId('btn-submit'));
    await screen.findByText('Leave balance adjusted');

    await user.click(screen.getByTestId('tab-devices'));
    await user.click(await screen.findByTestId('btn-assign-device'));
    const dv = await screen.findByTestId('dialog-assign-device');
    await user.click(within(dv).getByTestId('btn-submit'));
    expect(within(dv).getByTestId('error-asset')).toBeInTheDocument();
    await pickOption(user, within(dv).getByTestId('field-asset'), /CRY-LT-0999/);
    await user.click(within(dv).getByTestId('btn-submit'));
    await screen.findByText('Device assigned');

    await user.click(screen.getByTestId('tab-learning'));
    await user.click(await screen.findByTestId('btn-assign-course'));
    const c = await screen.findByTestId('dialog-assign-course');
    await user.click(within(c).getByTestId('btn-submit'));
    expect(within(c).getByTestId('error-course')).toBeInTheDocument();
    await pickOption(user, within(c).getByTestId('field-course'), 'AML basics');
    await user.click(within(c).getByTestId('btn-submit'));
    await screen.findByText('Course assigned');
  });

  it('explains why performance cannot be edited here', async () => {
    const user = userEvent.setup();
    const panel = await openTab(user, 'performance');
    expect(within(panel).getByTestId('readonly-reason')).toHaveTextContent(/review cycle/);
  });
});

describe('empty states carry the add button', () => {
  it('documents, history, devices and learning offer their add action', async () => {
    const user = userEvent.setup();
    server.use(
      http.get(`${API}/admin/people/p-1`, () =>
        HttpResponse.json({ data: { id: 'p-1', first_name: 'Tunde', last_name: 'Bello', documents: [], history: [], devices: [], learning: null } }),
      ),
    );
    renderAdminA(<PersonDetailView id="p-1" />, ['people:read', 'people:write', 'assets:manage', 'learning:manage']);
    await screen.findByTestId('tab-overview');
    await user.click(screen.getByTestId('tab-documents'));
    expect(await screen.findByText('No documents')).toBeInTheDocument();
    await user.click(screen.getByTestId('btn-add-document-empty'));
    expect(await screen.findByTestId('dialog-document')).toBeInTheDocument();
    await user.click(within(screen.getByTestId('dialog-document')).getByTestId('btn-cancel'));
    await user.click(screen.getByTestId('tab-history'));
    expect(await screen.findByText('No history yet')).toBeInTheDocument();
    await user.click(screen.getByTestId('btn-add-note-empty'));
    expect(await screen.findByTestId('dialog-history-note')).toBeInTheDocument();
    await user.click(within(screen.getByTestId('dialog-history-note')).getByTestId('btn-cancel'));
    await user.click(screen.getByTestId('tab-devices'));
    expect(await screen.findByTestId('btn-assign-device-empty')).toBeInTheDocument();
    await user.click(screen.getByTestId('tab-learning'));
    expect(await screen.findByTestId('btn-assign-course-empty')).toBeInTheDocument();
  });

});
