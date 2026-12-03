import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { navigationMock, renderWithProviders, resetNav } from '@/features/test-utils';
import { setupMockApi } from '@/test/msw';
import { HomeView } from './HomeView';
import { NewsDetailView, NewsListView } from './NewsViews';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
void navigationMock;

const server = setupMockApi();
beforeEach(() => resetNav());

describe('HomeView', () => {
  it('shows the greeting, quick actions, feed, tasks and widgets', async () => {
    renderWithProviders(<HomeView />);
    expect(screen.getByRole('heading', { level: 1, name: /Tunde/ })).toBeInTheDocument();
    expect(screen.getByTestId('quick-actions')).toBeInTheDocument();
    const items = await screen.findAllByTestId('feed-item');
    expect(items.length).toBeGreaterThanOrEqual(3);
    expect(within(items[0] as HTMLElement).getByTestId('link-news')).toHaveAttribute('href', '/news/n-hmo');
    expect(await screen.findByText('Accept laptop CRY-LT-0418')).toBeInTheDocument();
    expect(await screen.findByText(/Read and sign: Anti-money laundering policy/)).toBeInTheDocument();
    expect(await screen.findByText('Birthday, Friday')).toBeInTheDocument();
    expect(screen.getByTestId('onboarding-card')).toHaveTextContent('1 of 4 tasks done');
    expect(screen.getByTestId('pay-card')).toHaveTextContent('Next pay day');
    expect(screen.getByTestId('quick-links')).toBeInTheDocument();
  });

  it('reacts with an optimistic count and posts a comment', async () => {
    const user = userEvent.setup();
    renderWithProviders(<HomeView />);
    const item = (await screen.findAllByTestId('feed-item'))[1] as HTMLElement;
    const count = within(item).getByTestId('reaction-count');
    const before = Number(count.textContent);
    await user.click(within(item).getByTestId('btn-react'));
    await waitFor(() =>
      expect(Number(within(item).getByTestId('reaction-count').textContent)).toBe(before + 1),
    );
    expect(within(item).getByTestId('btn-react')).toHaveAttribute('aria-pressed', 'true');

    await user.type(within(item).getByTestId('field-comment'), 'Great news');
    await user.click(within(item).getByTestId('btn-comment'));
    expect(await within(item).findByText('Great news')).toBeInTheDocument();
    expect(within(item).getAllByTestId('comment').length).toBeGreaterThanOrEqual(2);
  });

  it('rolls back a reaction and reports the error', async () => {
    server.use(
      http.post('*/api/v1/feed/posts/:id/react', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Boom', details: {}, request_id: 'r1' } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<HomeView />);
    const item = (await screen.findAllByTestId('feed-item'))[2] as HTMLElement;
    const before = within(item).getByTestId('reaction-count').textContent;
    await user.click(within(item).getByTestId('btn-react'));
    expect(await screen.findByText(/Could not update your reaction/)).toBeInTheDocument();
    await waitFor(() => expect(within(item).getByTestId('reaction-count').textContent).toBe(before));
  });

  it('votes in a poll and publishes a post', async () => {
    const user = userEvent.setup();
    renderWithProviders(<HomeView />);
    const poll = await screen.findByTestId('poll');
    await user.click(within(poll).getByRole('button', { name: /Rooftop/ }));
    await waitFor(() =>
      expect(within(screen.getByTestId('poll')).getByRole('button', { name: /Rooftop/ })).toHaveAttribute(
        'aria-pressed',
        'true',
      ),
    );

    await user.click(screen.getByTestId('btn-post'));
    expect(await screen.findByText('Write something to share first.')).toBeInTheDocument();
    await user.type(screen.getByTestId('field-post'), 'Hello team');
    await user.click(screen.getByTestId('btn-post'));
    expect(await screen.findByText('Hello team')).toBeInTheDocument();
  });

  it('shows an error state with retry and an empty state', async () => {
    server.use(
      http.get('*/api/v1/feed', () =>
        HttpResponse.json(
          { error: { code: 'internal', message: 'Feed down', details: {}, request_id: 'req9' } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<HomeView />);
    expect(await screen.findByText('Could not load the feed')).toBeInTheDocument();
    expect(screen.getByText(/req9/)).toBeInTheDocument();
    server.use(http.get('*/api/v1/feed', () => HttpResponse.json({ data: [], page: {} })));
    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No posts yet')).toBeInTheDocument();
  });

  it('hides the composer when posting is not allowed and loads more pages', async () => {
    server.use(
      http.get('*/api/v1/feed', ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        return HttpResponse.json({
          data: [{ id: cursor ? 'b' : 'a', body: cursor ? 'Second page' : 'First page' }],
          page: { next_cursor: cursor ? null : 'c2' },
          meta: { can_post: false },
        });
      }),
    );
    renderWithProviders(<HomeView />);
    expect(await screen.findByText('First page')).toBeInTheDocument();
    expect(screen.queryByTestId('feed-composer')).not.toBeInTheDocument();
    await userEvent.setup().click(screen.getByTestId('btn-load-more'));
    expect(await screen.findByText('Second page')).toBeInTheDocument();
  });

  it('degrades when widgets fail', async () => {
    server.use(
      http.get('*/api/v1/feed/widgets', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'x', details: {} } }, { status: 500 }),
      ),
    );
    renderWithProviders(<HomeView />);
    expect(await screen.findByText('Not available right now')).toBeInTheDocument();
    expect((await screen.findAllByTestId('feed-item')).length).toBeGreaterThan(0);
  });
});

describe('News views', () => {
  it('shows an article with comments and lets the reader react and comment', async () => {
    const user = userEvent.setup();
    renderWithProviders(<NewsDetailView id="n-year" />);
    expect(await screen.findByTestId('news-title')).toHaveTextContent('Our year in numbers');
    expect(screen.getByTestId('page-news-detail')).toBeInTheDocument();
    expect(screen.getByText('Proud of this team. Compliance is ready for Q1.')).toBeInTheDocument();
    const before = Number(screen.getByTestId('reaction-count').textContent);
    const wasOn = screen.getByTestId('btn-react').getAttribute('aria-pressed') === 'true';
    await user.click(screen.getByTestId('btn-react'));
    await waitFor(() =>
      expect(Number(screen.getByTestId('reaction-count').textContent)).toBe(before + (wasOn ? -1 : 1)),
    );
    await user.type(screen.getByTestId('field-comment'), 'Thanks for the update');
    await user.click(screen.getByTestId('btn-comment'));
    expect(await screen.findByText('Thanks for the update')).toBeInTheDocument();
    expect(await screen.findByText('More updates')).toBeInTheDocument();
  });

  it('handles a missing article and a server error', async () => {
    renderWithProviders(<NewsDetailView id="nope" />);
    expect(await screen.findByText('This article is not available')).toBeInTheDocument();
    server.use(
      http.get('*/api/v1/news/:id', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Down', details: {} } }, { status: 500 }),
      ),
    );
    renderWithProviders(<NewsDetailView id="n-year" />);
    expect(await screen.findByText('Could not load this')).toBeInTheDocument();
  });

  it('lists news and handles empty and error states', async () => {
    renderWithProviders(<NewsListView />);
    const rows = await screen.findAllByTestId('row-news');
    expect(rows[0]).toHaveAttribute('data-testid', 'row-news');
    server.use(http.get('*/api/v1/feed', () => HttpResponse.json({ data: [], page: {} })));
    renderWithProviders(<NewsListView />);
    expect(await screen.findByText('No news yet')).toBeInTheDocument();
    server.use(
      http.get('*/api/v1/feed', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Nope', details: {} } }, { status: 500 }),
      ),
    );
    renderWithProviders(<NewsListView />);
    expect(await screen.findAllByText('Could not load this')).not.toHaveLength(0);
  });
});
