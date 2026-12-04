import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderWithProviders, resetNav } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { ProfileView } from './ProfileView';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => resetNav());

describe('Profile bio data', () => {
  it('shows bio fields but never blood group or genotype', async () => {
    renderWithProviders(<ProfileView />);
    expect(await screen.findByTestId('bio-marital_status')).toHaveTextContent('Single');
    expect(screen.getByTestId('bio-gender')).toHaveTextContent('Male');
    expect(screen.getByTestId('bio-next_of_kin_name')).toHaveTextContent('Ada Bello');
    expect(screen.queryByText(/blood group/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/genotype/i)).not.toBeInTheDocument();
  });

  it('sends only the changed fields as change requests and shows them as waiting', async () => {
    const user = userEvent.setup();
    const posted: { field: string; value: string }[] = [];
    server.use(
      http.post('*/api/v1/me/change-requests', async ({ request }) => {
        const b = (await request.json()) as { field: string; value: string };
        posted.push(b);
        return HttpResponse.json({ data: { id: 'cr-bio', ...b, status: 'pending' } }, { status: 201 });
      }),
      http.get('*/api/v1/me/change-requests', () =>
        HttpResponse.json({
          data: posted.map((b, i) => ({ id: `cr${i}`, field: b.field, new_value: b.value, status: 'pending' })),
          page: { total: posted.length },
        }),
      ),
    );
    renderWithProviders(<ProfileView />);
    await user.click(await screen.findByTestId('btn-request-bio'));
    const d = await screen.findByTestId('dialog-bio-change');
    expect(within(d).queryByTestId('field-blood_group')).not.toBeInTheDocument();
    expect(within(d).queryByTestId('field-genotype')).not.toBeInTheDocument();

    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByTestId('form-error')).toHaveTextContent('Change at least one detail');

    await user.selectOptions(within(d).getByTestId('field-marital_status'), 'married');
    const nat = within(d).getByTestId('field-nationality');
    await user.clear(nat);
    await user.type(nat, 'NGA');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText('Use a two letter country code, for example NG')).toBeInTheDocument();
    await user.clear(nat);
    await user.type(nat, 'GH');
    await user.click(within(d).getByTestId('btn-submit'));

    expect(await screen.findByText('Sent to HR for checking')).toBeInTheDocument();
    expect(posted).toEqual([
      { field: 'marital_status', value: 'married' },
      { field: 'nationality', value: 'GH' },
    ]);
    await waitFor(() => expect(screen.queryByTestId('dialog-bio-change')).not.toBeInTheDocument());
    // the value stays as it was until HR approves
    expect(screen.getByTestId('bio-marital_status')).toHaveTextContent('Single');
    await waitFor(() => expect(screen.getByTestId('bio-marital_status')).toHaveTextContent('Change waiting for HR'));
  });

  it('shows a server error on the field', async () => {
    const user = userEvent.setup();
    server.use(
      http.post('*/api/v1/me/change-requests', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: 'Check the highlighted fields',
              details: { fields: { value: 'must be a valid phone number' } },
              request_id: 'r1',
            },
          },
          { status: 422 },
        ),
      ),
    );
    renderWithProviders(<ProfileView />);
    await user.click(await screen.findByTestId('btn-request-bio'));
    const d = await screen.findByTestId('dialog-bio-change');
    const kin = within(d).getByTestId('field-next_of_kin_name');
    await user.clear(kin);
    await user.type(kin, 'Kemi Bello');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(await within(d).findByText('must be a valid phone number')).toBeInTheDocument();
  });
});
