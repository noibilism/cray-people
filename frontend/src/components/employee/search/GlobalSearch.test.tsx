import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { CommandItem } from '@/components/ui/CommandPalette';
import { nav, renderWithProviders, resetNav } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { GlobalSearch, MobileSearch } from './GlobalSearch';
import { SearchBox } from './SearchBox';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => resetNav());

const commands: CommandItem[] = [
  { id: 'home', label: 'Home', group: 'Go to', icon: 'home', href: '/' },
  { id: 'policies', label: 'Policies and docs', group: 'Go to', icon: 'lib', href: '/policies' },
  { id: 'noop', label: 'No link', group: 'Go to' },
];

describe('GlobalSearch', () => {
  it('shows shortcuts on focus and grouped results for a query', async () => {
    const user = userEvent.setup();
    renderWithProviders(<GlobalSearch commands={commands} />);
    await user.click(screen.getByTestId('search-global'));
    expect(within(screen.getByTestId('search-results')).getByText('Home')).toBeInTheDocument();
    await user.type(screen.getByTestId('search-global'), 'a');
    const results = await screen.findByTestId('search-results');
    expect(await within(results).findByTestId('search-group-people')).toBeInTheDocument();
    expect(within(results).getByTestId('search-group-policies')).toHaveTextContent(
      'Anti-money laundering policy',
    );
    expect(within(results).getByTestId('search-group-courses')).toBeInTheDocument();
  });

  it('navigates with the keyboard and with a click', async () => {
    const user = userEvent.setup();
    renderWithProviders(<GlobalSearch commands={commands} />);
    await user.type(screen.getByTestId('search-global'), 'amina');
    await screen.findByTestId('search-group-people');
    await user.keyboard('{ArrowDown}{ArrowUp}{ArrowDown}');
    await user.keyboard('{Enter}');
    await waitFor(() => expect(nav.push).toHaveBeenCalledTimes(1));
    expect(nav.push.mock.calls[0]?.[0]).toMatch(/^\/(directory\?person=p-ao|policies|)/);

    await user.type(screen.getByTestId('search-global'), 'money');
    const policy = await screen.findByText('Anti-money laundering policy');
    await user.click(policy);
    expect(nav.push).toHaveBeenLastCalledWith('/policies?doc=pol-aml');
  });

  it('opens with Ctrl+K and closes on Escape', async () => {
    renderWithProviders(<GlobalSearch commands={commands} />);
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    expect(await screen.findByTestId('search-results')).toBeInTheDocument();
    expect(document.activeElement).toBe(screen.getByTestId('search-global'));
    fireEvent.keyDown(screen.getByTestId('search-global'), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('search-results')).not.toBeInTheDocument());
    act(() => {
      fireEvent.focus(screen.getByTestId('search-global'));
    });
    fireEvent.mouseDown(document.body);
    await waitFor(() => expect(screen.queryByTestId('search-results')).not.toBeInTheDocument());
  });

  it('shows no-result and error messages', async () => {
    const user = userEvent.setup();
    renderWithProviders(<GlobalSearch commands={commands} />);
    await user.type(screen.getByTestId('search-global'), 'qqqq');
    expect(await screen.findByText(/No results for/)).toBeInTheDocument();
    server.use(
      http.get('*/api/v1/search', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Search broke', details: {} } },
          { status: 500 },
        ),
      ),
    );
    await user.clear(screen.getByTestId('search-global'));
    await user.type(screen.getByTestId('search-global'), 'zzzz');
    expect(await screen.findByText(/Search is unavailable/)).toBeInTheDocument();
  });

  it('never follows an external href from search results', async () => {
    server.use(
      http.get('*/api/v1/search', () =>
        HttpResponse.json({
          data: {
            people: [{ id: '1', name: 'Evil', href: 'https://evil.test' }],
            policies: [],
            courses: [],
            news: [],
          },
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<GlobalSearch commands={commands} />);
    await user.type(screen.getByTestId('search-global'), 'evil');
    await user.click(await screen.findByText('Evil'));
    expect(nav.push).toHaveBeenCalledWith('/directory?person=1');
  });
});

describe('MobileSearch', () => {
  it('opens a sheet, searches and navigates', async () => {
    const user = userEvent.setup();
    renderWithProviders(<MobileSearch commands={commands} />);
    await user.click(screen.getByRole('button', { name: 'Search' }));
    const input = await screen.findByTestId('search-global-mobile');
    await user.type(input, 'kwame');
    await user.click(await screen.findByText('Kwame Mensah'));
    expect(nav.push).toHaveBeenCalledWith('/directory?person=p-km');
  });
  it('closes with Cancel', async () => {
    const user = userEvent.setup();
    renderWithProviders(<MobileSearch commands={commands} />);
    await user.click(screen.getByRole('button', { name: 'Search' }));
    await user.click(await screen.findByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByTestId('search-global-mobile')).not.toBeInTheDocument());
  });
});

describe('SearchBox', () => {
  it('forwards typing and the test id to the real input', async () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SearchBox testId="search-x" value="" onChange={onChange} placeholder="Find" label="Find things" />,
    );
    await userEvent.setup().type(screen.getByTestId('search-x'), 'a');
    expect(onChange).toHaveBeenCalledWith('a');
  });
});
