'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { Chip } from '@/components/ui/Chip';
import { Card, PageHeader } from '@/components/ui/Card';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Icon } from '@/components/ui/Icon';
import { Skeleton } from '@/components/ui/Skeleton';
import { useToast } from '@/components/ui/Toast';
import { LoadMore } from '@/components/ui/Pagination';
import { useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate, formatRelative } from '@/lib/format';
import { localComment, useComment, useFeed, useNews, useReact } from '@/features/intranet/hooks';
import type { FeedComment } from '@/features/intranet/schemas';
import { CommentBox, CommentList, ReactButton } from './FeedCard';

function MoreUpdates({ excludeId }: { excludeId?: string }) {
  const feed = useFeed({ kind: 'news', limit: 5 });
  const items = (feed.data?.pages.flatMap((p) => p.data) ?? [])
    .filter((i) => (i.news_id ?? i.id) !== excludeId)
    .slice(0, 4);
  if (feed.isLoading) return <Skeleton className="h-32" />;
  if (items.length === 0) return null;
  return (
    <Card>
      <h2 className="mb-3 text-[17px] font-extrabold">More updates</h2>
      <ul className="divide-y divide-soft">
        {items.map((i) => (
          <li key={i.id}>
            <Link
              href={`/news/${encodeURIComponent(i.news_id ?? i.id)}`}
              className="block py-2.5 hover:text-royal"
            >
              <span className="block text-sm font-bold">{i.title ?? i.body.slice(0, 60)}</span>
              <span className="block text-xs text-muted">
                {[i.author?.name, i.pinned ? 'pinned' : i.at ? formatRelative(i.at) : null]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  );
}

export function NewsDetailView({ id }: { id: string }) {
  const toast = useToast();
  const { session } = useSession();
  const viewer = session?.user.name ?? 'You';
  const q = useNews(id);
  const react = useReact((e) => toast.error('Could not update your reaction', errorMessage(e)));
  const comment = useComment((e) => toast.error('Could not post your comment', errorMessage(e)));
  const [local, setLocal] = useState<FeedComment[]>([]);

  return (
    <div data-testid="page-news-detail" className="space-y-5">
      <PageHeader
        title="News and updates"
        description="Company announcements"
        actions={
          <Link
            href="/"
            className="inline-flex h-10 items-center gap-2 rounded-ctl border border-[#D5E2F5] bg-white px-4 text-sm font-bold shadow-card hover:bg-tint"
          >
            <Icon name="chevronLeft" size={16} /> Back to home
          </Link>
        }
      />
      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_320px]">
        <Card className="min-w-0">
          {q.isLoading ? (
            <div role="status" aria-label="Loading article" className="space-y-3">
              <Skeleton className="h-8 w-3/4" />
              <Skeleton className="h-5 w-1/2" />
              <Skeleton className="h-32" />
            </div>
          ) : q.isError ? (
            isApiError(q.error) && q.error.status === 404 ? (
              <EmptyState
                icon="doc"
                title="This article is not available"
                description="It may have been removed or you may not have access."
              />
            ) : (
              <ErrorState
                message={isApiError(q.error) ? q.error.message : errorMessage(q.error)}
                requestId={isApiError(q.error) ? q.error.requestId : undefined}
                onRetry={() => q.refetch()}
              />
            )
          ) : q.data ? (
            <article>
              {q.data.category ? <Chip kind="info">{q.data.category}</Chip> : null}
              <h2
                data-testid="news-title"
                className="mt-2 text-[26px] font-extrabold leading-tight tracking-tight"
              >
                {q.data.title}
              </h2>
              <div className="mt-3 flex items-center gap-3">
                <Avatar name={q.data.author?.name ?? 'Cray'} src={q.data.author?.avatar_url} size={40} />
                <p className="text-[13px] text-muted">
                  <span className="block text-sm font-extrabold text-navy">
                    {q.data.author?.name ?? 'Company'}
                  </span>
                  {[
                    q.data.author?.title,
                    q.data.published_at ? formatDate(q.data.published_at) : null,
                    q.data.read_minutes ? `${q.data.read_minutes} min read` : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              </div>
              <div data-testid="news-body" className="mt-5 space-y-4 text-[15px] leading-relaxed">
                {q.data.body
                  .split(/\n{2,}/)
                  .filter(Boolean)
                  .map((para, i) => (
                    <p key={i} className="whitespace-pre-wrap break-words">
                      {para}
                    </p>
                  ))}
              </div>
              <div className="mt-5 flex items-center gap-1 border-t border-soft pt-2">
                <ReactButton
                  count={q.data.reaction_count}
                  reacted={q.data.reacted}
                  onClick={() => react.mutate({ id: q.data.id, reacted: q.data.reacted })}
                />
              </div>
              <h3 className="mt-4 text-[17px] font-extrabold">
                Comments{' '}
                <span className="text-muted">{Math.max(q.data.comment_count, q.data.comments.length)}</span>
              </h3>
              <CommentList
                comments={[
                  ...q.data.comments,
                  ...local.filter((l) => !q.data.comments.some((c) => c.id === l.id || c.body === l.body)),
                ]}
              />
              <CommentBox
                name={viewer}
                pending={comment.isPending}
                onSubmit={async (body) => {
                  await comment.mutateAsync({ id: q.data.id, body });
                  setLocal((l) => [...l, localComment(body, viewer)]);
                }}
              />
            </article>
          ) : null}
        </Card>
        <MoreUpdates excludeId={id} />
      </div>
    </div>
  );
}

export function NewsListView() {
  const feed = useFeed({ kind: 'news', limit: 12 });
  const items = feed.data?.pages.flatMap((p) => p.data) ?? [];
  return (
    <div data-testid="page-news" className="space-y-5">
      <PageHeader title="News and updates" description="Company announcements" />
      <Card padded={false}>
        {feed.isLoading ? (
          <div className="space-y-3 p-6" role="status" aria-label="Loading news">
            <Skeleton className="h-14" />
            <Skeleton className="h-14" />
            <Skeleton className="h-14" />
          </div>
        ) : feed.isError ? (
          <ErrorState message={errorMessage(feed.error)} onRetry={() => feed.refetch()} />
        ) : items.length === 0 ? (
          <EmptyState
            icon="doc"
            title="No news yet"
            description="Announcements from People and Culture will appear here."
          />
        ) : (
          <ul data-testid="list-news" className="divide-y divide-soft">
            {items.map((i) => (
              <li key={i.id} data-testid="row-news">
                <Link
                  href={`/news/${encodeURIComponent(i.news_id ?? i.id)}`}
                  className="flex items-start gap-3 px-6 py-4 hover:bg-page"
                >
                  <Avatar name={i.author?.name ?? 'Cray'} src={i.author?.avatar_url} size={36} />
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-2 text-sm font-extrabold">
                      {i.title ?? i.body.slice(0, 70)}
                      {i.pinned ? <Chip kind="yellow">Pinned</Chip> : null}
                    </span>
                    <span className="block text-xs text-muted">
                      {[i.author?.name, i.at ? formatRelative(i.at) : null].filter(Boolean).join(' · ')}
                    </span>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}
        <div className="px-6 pb-4">
          <LoadMore
            hasMore={Boolean(feed.hasNextPage)}
            loading={feed.isFetchingNextPage}
            onLoad={() => feed.fetchNextPage()}
          />
        </div>
      </Card>
    </div>
  );
}
