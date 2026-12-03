'use client';

import { cn } from '@/lib/cn';
import { Icon } from './Icon';

/** Page-number pagination for small admin tables (`?page=`). */
export function Pagination({
  page,
  pageSize,
  total,
  onChange,
  className,
}: {
  page: number;
  pageSize: number;
  total: number;
  onChange: (page: number) => void;
  className?: string;
}) {
  const pages = Math.max(1, Math.ceil(total / pageSize));
  const from = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const to = Math.min(total, page * pageSize);
  const nums: (number | '…')[] = [];
  for (let p = 1; p <= pages; p++) {
    if (p === 1 || p === pages || Math.abs(p - page) <= 1) nums.push(p);
    else if (nums[nums.length - 1] !== '…') nums.push('…');
  }
  const btn = 'flex h-9 min-w-9 items-center justify-center rounded-ctl border px-2 text-sm font-bold';
  return (
    <nav
      aria-label="Pagination"
      className={cn('flex flex-wrap items-center justify-between gap-3 text-sm text-muted', className)}
    >
      <p>
        Showing {from}-{to} of {total}
      </p>
      <div className="flex items-center gap-1.5">
        <button
          type="button"
          className={cn(btn, 'border-[#D5E2F5] bg-white text-navy disabled:opacity-40')}
          onClick={() => onChange(page - 1)}
          disabled={page <= 1}
          aria-label="Previous page"
        >
          <Icon name="chevronLeft" size={16} />
        </button>
        {nums.map((n, i) =>
          n === '…' ? (
            <span key={`e${i}`} className="px-1">
              …
            </span>
          ) : (
            <button
              key={n}
              type="button"
              onClick={() => onChange(n)}
              aria-current={n === page ? 'page' : undefined}
              aria-label={`Page ${n}`}
              className={cn(
                btn,
                n === page
                  ? 'border-navy bg-navy text-white'
                  : 'border-[#D5E2F5] bg-white text-navy hover:bg-tint',
              )}
            >
              {n}
            </button>
          ),
        )}
        <button
          type="button"
          className={cn(btn, 'border-[#D5E2F5] bg-white text-navy disabled:opacity-40')}
          onClick={() => onChange(page + 1)}
          disabled={page >= pages}
          aria-label="Next page"
        >
          <Icon name="chevronRight" size={16} />
        </button>
      </div>
    </nav>
  );
}

/** Cursor pagination ("Load more") for large lists. */
export function LoadMore({
  hasMore,
  loading,
  onLoad,
}: {
  hasMore: boolean;
  loading?: boolean;
  onLoad: () => void;
}) {
  if (!hasMore) return null;
  return (
    <div className="flex justify-center pt-3">
      <button
        type="button"
        onClick={onLoad}
        disabled={loading}
        className="h-10 rounded-ctl border border-[#D5E2F5] bg-white px-5 text-sm font-bold shadow-card hover:bg-tint disabled:opacity-50"
      >
        {loading ? 'Loading…' : 'Load more'}
      </button>
    </div>
  );
}
