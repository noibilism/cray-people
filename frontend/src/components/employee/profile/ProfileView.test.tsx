import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderWithProviders, resetNav } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { MfaPanel } from './MfaPanel';
import { ProfileView } from './ProfileView';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => resetNav());

describe('ProfileView overview', () => {
  it('shows details and sends a sensitive change for HR review', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ProfileView />);
    expect(await screen.findByRole('heading', { level: 1, name: 'Tunde Bello' })).toBeInTheDocument();
    expect(await screen.findByTestId('profile-emergency-contact')).toHaveTextContent('Ama Bello, spouse');
    await user.click(screen.getByTestId('btn-edit-profile'));
    const d = await screen.findByTestId('dialog-profile-change');
    for (const f of ['salary', 'job_title', 'manager', 'role', 'entity'])
      expect(within(d).queryByTestId(`field-${f}`)).not.toBeInTheDocument();

    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('form-error')).toHaveTextContent('Change at least one detail');

    const name = within(d).getByTestId('field-emergency_contact_name');
    await user.clear(name);
    await user.type(name, 'Kemi Bello');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByText('Sent to HR for checking')).toBeInTheDocument();
    expect(await screen.findByTestId('status-change-request')).toHaveTextContent('Pending HR review');
    await waitFor(() => expect(screen.queryByTestId('dialog-profile-change')).not.toBeInTheDocument());
  });

  it('validates the phone number and maps server field errors', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ProfileView />);
    await user.click(await screen.findByTestId('btn-edit-profile'));
    const d = await screen.findByTestId('dialog-profile-change');
    const phone = within(d).getByTestId('field-phone');
    await user.clear(phone);
    await user.type(phone, 'abc');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText('Enter a valid phone number')).toBeInTheDocument();

    server.use(
      http.patch('*/api/v1/me/profile', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: 'Bad',
              details: { fields: { phone: 'Server says no' } },
            },
          },
          { status: 422 },
        ),
      ),
    );
    await user.clear(phone);
    await user.type(phone, '+234 802 111 2222');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText('Server says no')).toBeInTheDocument();
    await user.click(within(d).getByTestId('btn-cancel'));
  });

  it('shows an error state when the profile fails', async () => {
    server.use(
      http.get('*/api/v1/me/profile', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Profile down', details: {} } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<ProfileView />);
    expect((await screen.findAllByText('Profile down')).length).toBeGreaterThan(0);
  });
});

describe('ProfileView tabs', () => {
  it('shows the job tab', async () => {
    resetNav('tab=job');
    renderWithProviders(<ProfileView />);
    expect(await screen.findByTestId('profile-job')).toHaveTextContent('Operations Associate');
    expect(screen.getByTestId('tab-job')).toHaveAttribute('aria-current', 'page');
    expect(screen.getByTestId('tab-security')).toHaveAttribute('href', '/profile/security');
  });

  it('lists, uploads and validates documents', async () => {
    resetNav('tab=documents');
    const user = userEvent.setup({ applyAccept: false });
    renderWithProviders(<ProfileView />);
    expect((await screen.findAllByTestId('row-documents')).length).toBe(2);
    await user.click(screen.getByTestId('btn-upload-document'));
    const d = await screen.findByTestId('dialog-document-upload');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText('Choose a file to upload')).toBeInTheDocument();
    await user.upload(
      within(d).getByTestId('field-file'),
      new File(['x'], 'virus.exe', { type: 'application/octet-stream' }),
    );
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText('Use a PDF, image or Word file')).toBeInTheDocument();
    await user.upload(
      within(d).getByTestId('field-file'),
      new File(['hello'], 'cert.pdf', { type: 'application/pdf' }),
    );
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByText('Document uploaded')).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByTestId('row-documents').length).toBe(3));
  });

  it('shows the masked bank account and sends a bank change', async () => {
    resetNav('tab=bank');
    const user = userEvent.setup();
    renderWithProviders(<ProfileView />);
    expect(await screen.findByTestId('bank-account')).toHaveTextContent('****4821');
    await user.click(screen.getByTestId('btn-change-bank'));
    const d = await screen.findByTestId('dialog-bank-change');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText('Enter the bank name')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-bank_name'), 'GTBank');
    await user.type(within(d).getByTestId('field-account_name'), 'Tunde Bello');
    await user.type(within(d).getByTestId('field-account_number'), '0123456789');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await screen.findByText('Bank change sent to HR')).toBeInTheDocument();
  });

  it('lists change requests with their status', async () => {
    resetNav('tab=requests');
    renderWithProviders(<ProfileView />);
    expect(await screen.findByText('My change requests')).toBeInTheDocument();
    expect((await screen.findAllByTestId('status-change-request')).length).toBeGreaterThan(0);
  });

  it('shows the pending state while a changed account is on hold', async () => {
    server.use(
      http.get('*/api/v1/me/bank', () =>
        HttpResponse.json({
          data: {
            bank_name: 'Zenith Bank',
            account_name: 'Tunde A Bello',
            account_number_masked: '****5678',
            on_hold: true,
            effective_from: '2026-12-09',
          },
        }),
      ),
    );
    resetNav('tab=bank');
    renderWithProviders(<ProfileView />);
    expect(await screen.findByTestId('bank-pending')).toHaveTextContent(/change pending until 09 Dec 2026/i);
    expect(screen.getByTestId('bank-account')).toHaveTextContent('****5678');
  });

  it('shows empty bank and error states', async () => {
    server.use(http.get('*/api/v1/me/bank', () => HttpResponse.json({ data: null })));
    resetNav('tab=bank');
    renderWithProviders(<ProfileView />);
    expect(await screen.findByText('No bank account on file')).toBeInTheDocument();
    server.use(http.get('*/api/v1/me/documents', () => HttpResponse.json({ data: [] })));
    resetNav('tab=documents');
    renderWithProviders(<ProfileView />);
    expect(await screen.findByText('No documents yet')).toBeInTheDocument();
  });
});

describe('MfaPanel', () => {
  it('enrols, confirms and shows recovery codes', async () => {
    server.use(
      http.post('*/api/v1/auth/mfa/enroll', () =>
        HttpResponse.json({ secret: 'ABCD EFGH', otpauth_url: 'otpauth://x' }),
      ),
      http.post('*/api/v1/auth/mfa/confirm', async ({ request }) => {
        const b = (await request.json()) as { code: string };
        return b.code === '123456'
          ? HttpResponse.json({ recovery_codes: ['AAAA-1111', 'BBBB-2222'] })
          : HttpResponse.json(
              { error: { code: 'unauthenticated', message: 'Wrong code', details: {} } },
              { status: 401 },
            );
      }),
      http.get('*/api/v1/auth/me', () => new HttpResponse(null, { status: 401 })),
    );
    const user = userEvent.setup();
    renderWithProviders(<MfaPanel />);
    await user.click(screen.getByTestId('btn-mfa-enrol'));
    expect(await screen.findByLabelText('Setup key')).toHaveTextContent('ABCD EFGH');
    await user.type(screen.getByTestId('field-code'), '000000');
    await user.click(screen.getByTestId('btn-mfa-confirm'));
    expect(await screen.findByText('Wrong code')).toBeInTheDocument();
    await user.clear(screen.getByTestId('field-code'));
    await user.type(screen.getByTestId('field-code'), '123456');
    await user.click(screen.getByTestId('btn-mfa-confirm'));
    expect(await screen.findByTestId('recovery-codes')).toHaveTextContent('AAAA-1111');
    await user.click(screen.getByRole('button', { name: 'I saved them' }));
  });

  it('reports an enrolment failure and can be cancelled', async () => {
    server.use(
      http.post('*/api/v1/auth/mfa/enroll', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'No enrol', details: {} } }, { status: 500 }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<MfaPanel />);
    await user.click(screen.getByTestId('btn-mfa-enrol'));
    expect(await screen.findByText('No enrol')).toBeInTheDocument();
    server.use(
      http.post('*/api/v1/auth/mfa/enroll', () =>
        HttpResponse.json({ secret: 'S', otpauth_url: 'u', qr_svg: 'PHN2Zy8+' }),
      ),
    );
    await user.click(screen.getByTestId('btn-mfa-enrol'));
    expect(await screen.findByAltText('QR code for your authenticator app')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.getByTestId('btn-mfa-enrol')).toBeInTheDocument();
  });
});
