'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useRef, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Icon } from '@/components/ui/Icon';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { cn } from '@/lib/cn';
import { api } from '@/lib/api';
import { errorMessage } from '@/lib/errors';
import { formatRelative } from '@/lib/format';
import { useMarkNotificationRead, useNotifications } from '@/features/intranet/hooks';
import { internalHref } from '@/features/shared';
import { useQueryClient } from '@tanstack/react-query';

/** Bell with a dropdown on desktop and a sheet-like panel on phones. */
export function NotificationsMenu() {
  const router = useRouter();
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const boxRef = useRef<HTMLDivElement>(null);
  const q = useNotifications();
  const markRead = useMarkNotificationRead();
  const items = q.data?.data ?? [];
  const unread = items.filter((n) => !n.read);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (boxRef.current && !boxRef.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const openItem = (id: string, href: string | null | undefined, read: boolean) => {
    if (!read) markRead.mutate(id);
    const to = internalHref(href);
    if (to) {
      setOpen(false);
      router.push(to);
    }
  };

  const markAll = async () => {
    await Promise.all(
      unread.map((n) =>
        api.post<void>(`/me/notifications/${encodeURIComponent(n.id)}/read`).catch(() => undefined),
      ),
    );
    qc.invalidateQueries({ queryKey: ['me', 'notifications'] });
  };

  return (
    <div ref={boxRef} className="md:relative">
      <button
        type="button"
        data-testid="notifications-bell"
        onClick={() => setOpen((o) => !o)}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={unread.length ? `Notifications, ${unread.length} unread` : 'Notifications'}
        className="relative flex h-11 w-11 items-center justify-center rounded-ctl border border-[#D5E2F5] text-[#3F5680] md:h-10 md:w-10"
      >
        <Icon name="bell" />
        {unread.length > 0 ? (
          <span
            className="absolute right-2 top-2 h-2.5 w-2.5 rounded-full border-2 border-white bg-coral"
            aria-hidden="true"
          />
        ) : null}
      </button>
      {open ? (
        <div
          role="dialog"
          aria-label="Notifications"
          data-testid="notifications-panel"
          className="fixed inset-x-2 top-16 z-50 max-h-[75vh] overflow-hidden rounded-2xl border border-line bg-white shadow-pop md:absolute md:inset-x-auto md:right-0 md:top-12 md:w-[400px]"
        >
          <div className="flex items-center justify-between gap-3 border-b border-line px-4 py-3">
            <h2 className="text-base font-extrabold">Notifications</h2>
            {unread.length > 0 ? (
              <Button size="sm" variant="ghost" onClick={markAll} data-testid="btn-mark-all-read">
                Mark all read
              </Button>
            ) : null}
          </div>
          <div className="max-h-[60vh] overflow-y-auto px-2 py-1">
            {q.isLoading ? (
              <div className="p-3">
                <SkeletonRows rows={3} />
              </div>
            ) : q.isError ? (
              <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
            ) : items.length === 0 ? (
              <EmptyState
                icon="bell"
                title="You are all caught up"
                description="New approvals, reminders and announcements show up here."
              />
            ) : (
              <ul className="divide-y divide-soft">
                {items.map((n) => (
                  <li key={n.id} data-testid="notification" data-read={n.read}>
                    <button
                      type="button"
                      onClick={() => openItem(n.id, n.href, n.read)}
                      className="flex min-h-11 w-full items-start gap-3 rounded-lg px-2 py-3 text-left hover:bg-page"
                    >
                      <span
                        className={cn(
                          'mt-1.5 h-2 w-2 flex-none rounded-full',
                          n.read ? 'bg-transparent' : 'bg-coral',
                        )}
                        aria-hidden="true"
                      />
                      <span className="min-w-0 flex-1">
                        <span className="sr-only">{n.read ? 'Read: ' : 'Unread: '}</span>
                        <span className="block text-sm font-bold">{n.title}</span>
                        {n.body ? <span className="block text-[13px] text-muted">{n.body}</span> : null}
                        <span className="block text-xs text-muted">{formatRelative(n.created_at)}</span>
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      ) : null}
    </div>
  );
}
