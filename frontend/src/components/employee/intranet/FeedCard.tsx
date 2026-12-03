'use client';

import Link from 'next/link';
import { useState, type FormEvent } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Icon } from '@/components/ui/Icon';
import { useToast } from '@/components/ui/Toast';
import { cn } from '@/lib/cn';
import { errorMessage } from '@/lib/errors';
import { formatRelative } from '@/lib/format';
import { localComment, useComment, useReact, useVote } from '@/features/intranet/hooks';
import { internalHref } from '@/features/shared';
import type { FeedComment, FeedItem, Poll } from '@/features/intranet/schemas';

const KIND_LABEL: Record<string, string> = {
  news: 'Company news',
  announcement: 'Announcement',
  kudos: 'Kudos',
  question: 'Question',
  poll: 'Poll',
  welcome: 'Welcome',
};

export function PollView({ itemId, poll }: { itemId: string; poll: Poll }) {
  const toast = useToast();
  const vote = useVote((e) => toast.error('Could not record your vote', errorMessage(e)));
  const total = poll.options.reduce((n, o) => n + o.votes, 0);
  const closed = poll.closes_at ? new Date(poll.closes_at).getTime() < Date.now() : false;
  return (
    <ul className="mt-3 space-y-2" aria-label="Poll options" data-testid="poll">
      {poll.options.map((o) => {
        const pct = total === 0 ? 0 : Math.round((o.votes / total) * 100);
        const mine = poll.my_vote === o.id;
        return (
          <li key={o.id}>
            <button
              type="button"
              disabled={closed || vote.isPending}
              onClick={() => vote.mutate({ id: itemId, optionId: o.id })}
              aria-pressed={mine}
              className={cn(
                'relative flex min-h-11 w-full items-center justify-between gap-3 overflow-hidden rounded-ctl border px-3.5 text-left text-sm font-bold',
                mine ? 'border-royal' : 'border-[#D5E2F5]',
              )}
            >
              <span
                aria-hidden="true"
                className="absolute inset-y-0 left-0 bg-tint"
                style={{ width: `${pct}%` }}
              />
              <span className="relative">{o.label}</span>
              <span className="relative tabular-nums text-muted">{pct}%</span>
            </button>
          </li>
        );
      })}
      {poll.closes_at ? (
        <li className="text-xs text-muted">
          {closed ? 'Poll closed' : `Closes ${formatRelative(poll.closes_at)}`}
        </li>
      ) : null}
    </ul>
  );
}

export function CommentList({ comments }: { comments: FeedComment[] }) {
  if (comments.length === 0) return null;
  return (
    <ul className="mt-3 space-y-2.5" aria-label="Comments">
      {comments.map((c) => (
        <li key={c.id} data-testid="comment" className="flex items-start gap-2.5">
          <Avatar name={c.author_name} src={c.author_avatar_url} size={28} />
          <div className="min-w-0 rounded-xl bg-page px-3 py-2">
            <p className="text-[13px] font-bold">
              {c.author_name}
              {c.created_at ? (
                <span className="ml-2 font-medium text-muted">{formatRelative(c.created_at)}</span>
              ) : null}
            </p>
            <p className="whitespace-pre-wrap break-words text-sm">{c.body}</p>
          </div>
        </li>
      ))}
    </ul>
  );
}

export function CommentBox({
  onSubmit,
  pending,
  name,
}: {
  onSubmit: (body: string) => Promise<unknown>;
  pending: boolean;
  name: string;
}) {
  const [text, setText] = useState('');
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const body = text.trim();
    if (!body) return;
    try {
      await onSubmit(body);
      setText('');
    } catch {
      /* the mutation reports the error */
    }
  };
  return (
    <form onSubmit={submit} className="mt-3 flex items-center gap-2.5">
      <Avatar name={name} size={28} />
      <input
        data-testid="field-comment"
        aria-label="Write a comment"
        placeholder="Write a comment"
        maxLength={2000}
        value={text}
        onChange={(e) => setText(e.target.value)}
        className="h-10 min-w-0 flex-1 rounded-full border border-[#D5E2F5] bg-white px-4 text-sm font-medium placeholder:text-faint"
      />
      <Button
        type="submit"
        size="sm"
        variant="outline"
        data-testid="btn-comment"
        loading={pending}
        disabled={!text.trim()}
      >
        Post
      </Button>
    </form>
  );
}

export function ReactButton({
  count,
  reacted,
  onClick,
  disabled,
}: {
  count: number;
  reacted: boolean;
  onClick: () => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      data-testid="btn-react"
      aria-pressed={reacted}
      aria-label={reacted ? 'Remove your reaction' : 'React'}
      onClick={onClick}
      disabled={disabled}
      className={cn(
        'flex h-10 items-center gap-1.5 rounded-ctl px-2.5 text-sm font-bold hover:bg-tint',
        reacted ? 'text-bad' : 'text-muted',
      )}
    >
      <span aria-hidden="true">{reacted ? '♥' : '♡'}</span>
      <span data-testid="reaction-count">{count}</span>
    </button>
  );
}

export function FeedCard({ item, viewerName }: { item: FeedItem; viewerName: string }) {
  const toast = useToast();
  const react = useReact((e) => toast.error('Could not update your reaction', errorMessage(e)));
  const comment = useComment((e) => toast.error('Could not post your comment', errorMessage(e)));
  const [local, setLocal] = useState<FeedComment[]>([]);
  const [showAll, setShowAll] = useState(false);

  const isNews = Boolean(item.news_id) || item.kind === 'news' || item.kind === 'announcement';
  const newsHref = `/news/${encodeURIComponent(item.news_id ?? item.id)}`;
  const seen = new Set(item.comments.map((c) => c.id));
  const serverBodies = new Set(item.comments.map((c) => c.body));
  const all = [...item.comments, ...local.filter((c) => !seen.has(c.id) && !serverBodies.has(c.body))];
  const shown = showAll ? all : all.slice(-3);
  const count = Math.max(item.comment_count, all.length);
  const cta = item.cta && internalHref(item.cta.href) ? item.cta : null;
  const author = item.author;

  return (
    <article
      data-testid="feed-item"
      aria-label={item.title ?? `Post by ${author?.name ?? 'a colleague'}`}
      className={cn(
        'rounded-card border bg-white p-5 shadow-card',
        item.pinned ? 'border-[#F0DDA0] bg-cream' : 'border-line',
      )}
    >
      {item.pinned ? (
        <p className="mb-2 flex items-center gap-2 text-[12px] font-extrabold uppercase tracking-wider text-warn">
          <Icon name="pin" size={14} /> Pinned
          {item.source ? (
            <span className="font-semibold normal-case tracking-normal">From {item.source}</span>
          ) : null}
        </p>
      ) : null}
      <div className="flex items-center gap-3">
        <Avatar name={author?.name ?? 'Cray'} src={author?.avatar_url} size={40} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-extrabold">{author?.name ?? item.source ?? 'Company'}</p>
          <p className="truncate text-xs text-muted">
            {[author?.title, item.at ? formatRelative(item.at) : null].filter(Boolean).join(' · ')}
          </p>
        </div>
        <Chip kind={item.kind === 'news' || item.kind === 'announcement' ? 'info' : 'neutral'}>
          {item.category ?? KIND_LABEL[item.kind] ?? 'Update'}
        </Chip>
      </div>

      {item.title ? (
        <h3 className="mt-3 text-[17px] font-extrabold leading-snug">
          {isNews ? (
            <Link data-testid="link-news" href={newsHref} className="hover:underline">
              {item.title}
            </Link>
          ) : (
            item.title
          )}
        </h3>
      ) : null}
      {item.body ? (
        <p
          className={cn(
            'mt-1.5 whitespace-pre-wrap break-words text-sm leading-relaxed',
            isNews && 'line-clamp-4',
          )}
        >
          {item.body}
        </p>
      ) : null}
      {isNews && !item.title ? (
        <Link
          data-testid="link-news"
          href={newsHref}
          className="mt-2 inline-block text-sm font-bold text-royal hover:underline"
        >
          Read more
        </Link>
      ) : null}
      {item.poll ? <PollView itemId={item.id} poll={item.poll} /> : null}
      {cta ? (
        <Link
          href={cta.href}
          className="mt-3 inline-flex h-10 items-center rounded-ctl bg-navy px-4 text-sm font-bold text-white hover:bg-royal"
        >
          {cta.label}
        </Link>
      ) : null}

      <div className="mt-3 flex items-center gap-1 border-t border-soft pt-2">
        <ReactButton
          count={item.reaction_count}
          reacted={item.reacted}
          onClick={() => react.mutate({ id: item.id, reacted: item.reacted })}
        />
        <span className="flex h-10 items-center gap-1.5 px-2.5 text-sm font-bold text-muted">
          <Icon name="mail" size={16} />
          {count} {count === 1 ? 'comment' : 'comments'}
        </span>
        {isNews ? (
          <button
            type="button"
            onClick={() => {
              const url = `${window.location.origin}${newsHref}`;
              navigator.clipboard?.writeText(url).then(
                () => toast.success('Link copied'),
                () => toast.error('Could not copy the link'),
              );
            }}
            className="ml-auto flex h-10 items-center gap-1.5 rounded-ctl px-2.5 text-sm font-bold text-muted hover:bg-tint"
          >
            <Icon name="link" size={16} /> Share
          </button>
        ) : null}
      </div>

      {count > shown.length ? (
        <button
          type="button"
          onClick={() => setShowAll(true)}
          className="mt-2 text-[13px] font-bold text-royal hover:underline"
        >
          View all {count} comments
        </button>
      ) : null}
      <CommentList comments={shown} />
      <CommentBox
        name={viewerName}
        pending={comment.isPending}
        onSubmit={async (body) => {
          await comment.mutateAsync({ id: item.id, body });
          setLocal((l) => [...l, localComment(body, viewerName)]);
        }}
      />
    </article>
  );
}
