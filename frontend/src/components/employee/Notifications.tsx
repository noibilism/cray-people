'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { z } from 'zod';
import { Drawer } from '@/components/ui/Modal';
import { EmptyState } from '@/components/ui/EmptyState';
import { Icon } from '@/components/ui/Icon';
import { api } from '@/lib/api';
import { formatRelative } from '@/lib/format';
import { cn } from '@/lib/cn';
import { pageOf } from '@/lib/schemas';

const notificationSchema = z.object({
  id: z.string(),
  title: z.string(),
  body: z.string().nullish(),
  href: z.string().nullish(),
  read: z.boolean().default(false),
  created_at: z.string(),
});

export function NotificationsButton() {
  const [open, setOpen] = useState(false);
  const qc = useQueryClient();
  const { data } = useQuery({
    queryKey: ['me', 'notifications'],
    queryFn: () => api.get('/me/notifications', { schema: pageOf(notificationSchema) }),
    refetchInterval: 60_000,
  });
  const items = data?.data ?? [];
  const unread = items.filter((n) => !n.read).length;

  const markRead = async (id: string) => {
    await api.post(`/me/notifications/${id}/read`).catch(() => undefined);
    qc.invalidateQueries({ queryKey: ['me', 'notifications'] });
  };

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label={unread ? `Notifications, ${unread} unread` : 'Notifications'}
        className="relative flex h-10 w-10 items-center justify-center rounded-ctl border border-[#D5E2F5] text-[#3F5680]"
      >
        <Icon name="bell" />
        {unread > 0 ? (
          <span className="absolute right-2 top-2 h-2.5 w-2.5 rounded-full border-2 border-white bg-coral" />
        ) : null}
      </button>
      <Drawer open={open} onClose={() => setOpen(false)} title="Notifications">
        {items.length === 0 ? (
          <EmptyState
            icon="bell"
            title="You are all caught up"
            description="New approvals, reminders and announcements show up here."
          />
        ) : (
          <ul className="divide-y divide-soft">
            {items.map((n) => (
              <li key={n.id} className="py-3">
                <button
                  type="button"
                  onClick={() => markRead(n.id)}
                  className="flex w-full items-start gap-3 text-left"
                >
                  <span
                    className={cn(
                      'mt-1.5 h-2 w-2 flex-none rounded-full',
                      n.read ? 'bg-transparent' : 'bg-coral',
                    )}
                  />
                  <span className="min-w-0 flex-1">
                    <span className="block text-sm font-bold">{n.title}</span>
                    {n.body ? <span className="block text-[13px] text-muted">{n.body}</span> : null}
                    <span className="block text-xs text-faint">{formatRelative(n.created_at)}</span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </Drawer>
    </>
  );
}
