import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderAdmin } from '@/features/ops/testing';
import { appLinkingHandlers, resetAppLinkingMock } from '@/mocks/modules/app-linking';
import { setupMockApi } from '@/test/msw';
import { CoveragePanel } from './CoveragePanel';

vi.mock('next/navigation', () => ({ usePathname: () => '/admin/integrations' }));
const server = setupMockApi();
beforeEach(() => {
  resetAppLinkingMock();
  server.use(...appLinkingHandlers);
});

const card = (p: string) =>
  screen.getAllByTestId('row-coverage').find((r) => r.getAttribute('data-provider') === p) as HTMLElement;

describe('CoveragePanel', () => {
  it('shows linked, pending, not linked and total per app', async () => {
    renderAdmin(<CoveragePanel />);
    await screen.findAllByTestId('row-coverage');
    const gh = card('github');
    expect(within(gh).getByTestId('count-linked')).toHaveTextContent('10 linked');
    expect(within(gh).getByTestId('count-pending')).toHaveTextContent('3 pending');
    expect(within(gh).getByTestId('count-not-linked')).toHaveTextContent('29 not linked');
    expect(within(gh).getByTestId('count-total')).toHaveTextContent('42 total');
  });

  it('previews with a dry run first, then links for real on confirm', async () => {
    const bodies: { dry_run?: boolean; providers?: string[] }[] = [];
    server.use(
      http.post('*/api/v1/admin/integrations/link-existing', async ({ request }) => {
        bodies.push((await request.clone().json()) as { dry_run?: boolean });
        return HttpResponse.json({
          data: [
            { employee_id: 'p-1', name: 'Amara Okafor', provider: 'google_workspace', result: 'linked' },
            { employee_id: 'p-3', name: 'Tunde Bello', provider: 'google_workspace', result: 'not_found' },
          ],
          summary: {
            dry_run: true,
            employees: 2,
            truncated: false,
            linked: 1,
            already: 0,
            not_found: 1,
            unsupported: 0,
            error: 0,
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderAdmin(<CoveragePanel />);
    await screen.findAllByTestId('row-coverage');
    await user.click(within(card('google_workspace')).getByTestId('btn-find-accounts'));
    const dlg = await screen.findByTestId('dialog-link-preview');
    expect(bodies).toEqual([{ providers: ['google_workspace'], dry_run: true }]);
    expect(within(dlg).getByTestId('summary-linked')).toHaveTextContent('1');
    expect(within(dlg).getByTestId('summary-not_found')).toHaveTextContent('1');
    expect(within(dlg).getAllByTestId('row-link-preview')).toHaveLength(2);
    expect(within(within(dlg).getByTestId('list-link-preview')).getByText('Will link')).toBeInTheDocument();
    expect(bodies).toHaveLength(1);
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(bodies).toHaveLength(2));
    expect(bodies[1]).toEqual({ providers: ['google_workspace'], dry_run: false });
    expect(await screen.findByText('1 account linked')).toBeInTheDocument();
    await waitFor(() => expect(dlg).not.toHaveAttribute('open'));
  });

  it('keeps Confirm disabled when nothing would link', async () => {
    server.use(
      http.post('*/api/v1/admin/integrations/link-existing', () =>
        HttpResponse.json({
          data: [],
          summary: { linked: 0, already: 5, not_found: 0, unsupported: 0, error: 0, truncated: true },
        }),
      ),
    );
    const user = userEvent.setup();
    renderAdmin(<CoveragePanel />);
    await screen.findAllByTestId('row-coverage');
    await user.click(within(card('google_workspace')).getByTestId('btn-find-accounts'));
    const dlg = await screen.findByTestId('dialog-link-preview');
    expect(within(dlg).getByTestId('btn-confirm')).toBeDisabled();
    expect(dlg).toHaveTextContent('Nothing to link');
    expect(dlg).toHaveTextContent('first 2000 employees');
  });

  it('continues a run that ran out of time with the cursor, until nothing is left', async () => {
    const bodies: { dry_run?: boolean; after?: string }[] = [];
    server.use(
      http.post('*/api/v1/admin/integrations/link-existing', async ({ request }) => {
        const b = (await request.clone().json()) as { dry_run?: boolean; after?: string };
        bodies.push(b);
        const rows = [
          { employee_id: 'p-1', name: 'Amara Okafor', provider: 'google_workspace', result: 'linked' },
        ];
        if (b.dry_run)
          return HttpResponse.json({
            data: rows,
            summary: {
              dry_run: true,
              employees: 3,
              truncated: true,
              remaining: 4,
              next_after: 'p-1',
              linked: 1,
              already: 0,
              not_found: 0,
              unsupported: 0,
              error: 0,
            },
          });
        if (!b.after)
          return HttpResponse.json({
            data: rows,
            summary: {
              dry_run: false,
              employees: 3,
              truncated: true,
              remaining: 4,
              next_after: 'p-1',
              linked: 1,
              already: 0,
              not_found: 0,
              unsupported: 0,
              error: 0,
            },
          });
        return HttpResponse.json({
          data: rows,
          summary: {
            dry_run: false,
            employees: 2,
            truncated: false,
            remaining: 0,
            linked: 1,
            already: 0,
            not_found: 0,
            unsupported: 0,
            error: 0,
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderAdmin(<CoveragePanel />);
    await screen.findAllByTestId('row-coverage');
    await user.click(within(card('google_workspace')).getByTestId('btn-find-accounts'));
    const dlg = await screen.findByTestId('dialog-link-preview');
    expect(within(dlg).getByTestId('run-partial')).toHaveTextContent('4 checks left');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    expect(await within(dlg).findByTestId('run-progress')).toHaveTextContent('Run again to continue');
    expect(within(dlg).getByTestId('btn-confirm')).toHaveTextContent('Run again to continue');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(bodies).toHaveLength(3));
    expect(bodies[2]).toEqual({ providers: ['google_workspace'], dry_run: false, after: 'p-1' });
    expect(await screen.findByText('2 accounts linked')).toBeInTheDocument();
  });

  it('offers the work email lookup for email apps only', async () => {
    renderAdmin(<CoveragePanel />);
    await screen.findAllByTestId('row-coverage');
    expect(within(card('google_workspace')).getByTestId('btn-find-accounts')).toBeInTheDocument();
    expect(within(card('github')).queryByTestId('btn-find-accounts')).toBeNull();
  });

  it('invites employees and reports invited and skipped', async () => {
    const user = userEvent.setup();
    renderAdmin(<CoveragePanel />);
    await screen.findAllByTestId('row-coverage');
    await user.click(within(card('github')).getByTestId('btn-invite-connect'));
    expect(await screen.findByText('31 employees invited')).toBeInTheDocument();
    expect(screen.getByText(/4 skipped/)).toBeInTheDocument();
  });

  it('hides the actions without integrations:manage', async () => {
    renderAdmin(<CoveragePanel />, ['reports:read']);
    await screen.findAllByTestId('row-coverage');
    expect(screen.queryByTestId('btn-find-accounts')).toBeNull();
    expect(screen.queryByTestId('btn-invite-connect')).toBeNull();
  });

  it('shows an error state with retry', async () => {
    server.use(
      http.get('*/api/v1/admin/integrations/coverage', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Boom', details: {} } }, { status: 500 }),
      ),
    );
    renderAdmin(<CoveragePanel />);
    expect(await screen.findByText('Could not load coverage')).toBeInTheDocument();
  });
});
