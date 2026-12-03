import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { SESSION_EXPIRED_EVENT } from '@/lib/api';
import { ACCOUNTS } from '@/mocks/data';
import { setupMockApi } from '@/test/msw';
import { Can, SessionProvider, useSession } from './context';
import { PlatformSessionProvider, usePlatformAdmin } from './platform-context';

const server = setupMockApi();
const admin = ACCOUNTS[0]!.session;
const employee = ACCOUNTS[1]!.session;

function Probe() {
  const { session, isAdmin, can, canAny, refresh, clear } = useSession();
  return (
    <div>
      <p data-testid="who">{session?.user.name ?? 'nobody'}</p>
      <p data-testid="admin">{String(isAdmin)}</p>
      <p data-testid="can">{String(can('payroll:read'))}</p>
      <p data-testid="any">{String(canAny(['x:y', 'people:read']))}</p>
      <button onClick={() => refresh()}>refresh</button>
      <button onClick={clear}>clear</button>
    </div>
  );
}

describe('SessionProvider', () => {
  it('exposes permission helpers for an admin', () => {
    render(
      <SessionProvider initial={admin}>
        <Probe />
      </SessionProvider>,
    );
    expect(screen.getByTestId('admin')).toHaveTextContent('true');
    expect(screen.getByTestId('can')).toHaveTextContent('true');
    expect(screen.getByTestId('any')).toHaveTextContent('true');
  });
  it('treats an employee as non-admin', () => {
    render(
      <SessionProvider initial={employee}>
        <Probe />
      </SessionProvider>,
    );
    expect(screen.getByTestId('admin')).toHaveTextContent('false');
    expect(screen.getByTestId('can')).toHaveTextContent('false');
  });
  it('refresh() reloads the session from /auth/me, and clears on failure', async () => {
    server.use(http.get('*/api/v1/auth/me', () => HttpResponse.json(admin)));
    render(
      <SessionProvider initial={null}>
        <Probe />
      </SessionProvider>,
    );
    expect(screen.getByTestId('who')).toHaveTextContent('nobody');
    await userEvent.click(screen.getByText('refresh'));
    await waitFor(() => expect(screen.getByTestId('who')).toHaveTextContent('Amina Okafor'));
    server.use(
      http.get('*/api/v1/auth/me', () =>
        HttpResponse.json({ error: { code: 'unauthenticated', message: 'no' } }, { status: 401 }),
      ),
    );
    server.use(
      http.post('*/api/v1/auth/refresh', () =>
        HttpResponse.json({ error: { code: 'unauthenticated', message: 'no' } }, { status: 401 }),
      ),
    );
    await userEvent.click(screen.getByText('refresh'));
    await waitFor(() => expect(screen.getByTestId('who')).toHaveTextContent('nobody'));
  });
  it('clear() drops the session', async () => {
    render(
      <SessionProvider initial={admin}>
        <Probe />
      </SessionProvider>,
    );
    await userEvent.click(screen.getByText('clear'));
    expect(screen.getByTestId('who')).toHaveTextContent('nobody');
  });
  it('redirects to login when the API client reports an expired session', () => {
    const assign = vi.fn();
    Object.defineProperty(window, 'location', {
      value: { ...window.location, assign, pathname: '/payslips', search: '' },
      writable: true,
    });
    render(
      <SessionProvider initial={employee}>
        <Probe />
      </SessionProvider>,
    );
    window.dispatchEvent(new CustomEvent(SESSION_EXPIRED_EVENT, { detail: { realm: 'platform' } }));
    expect(assign).not.toHaveBeenCalled();
    window.dispatchEvent(new CustomEvent(SESSION_EXPIRED_EVENT, { detail: { realm: 'tenant' } }));
    expect(assign).toHaveBeenCalledWith('/login?next=%2Fpayslips');
  });
  it('throws outside a provider', () => {
    const spy = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    expect(() => render(<Probe />)).toThrow(/SessionProvider/);
    spy.mockRestore();
  });
});

describe('<Can>', () => {
  it('renders children only with the permission, else the fallback', () => {
    render(
      <SessionProvider initial={employee}>
        <Can permission="payroll:read" fallback={<span>denied</span>}>
          <span>secret</span>
        </Can>
        <Can anyOf={['a:b']}>
          <span>never</span>
        </Can>
        <Can>
          <span>no rule</span>
        </Can>
      </SessionProvider>,
    );
    expect(screen.getByText('denied')).toBeInTheDocument();
    expect(screen.queryByText('secret')).toBeNull();
    expect(screen.queryByText('never')).toBeNull();
    expect(screen.queryByText('no rule')).toBeNull();
  });
});

describe('PlatformSessionProvider', () => {
  it('provides the platform admin', () => {
    function P() {
      return <p>{usePlatformAdmin().email}</p>;
    }
    render(
      <PlatformSessionProvider admin={{ id: '1', email: 'super@x.test', name: 'S' }}>
        <P />
      </PlatformSessionProvider>,
    );
    expect(screen.getByText('super@x.test')).toBeInTheDocument();
    const spy = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    expect(() => render(<P />)).toThrow(/platform console/);
    spy.mockRestore();
  });
});
