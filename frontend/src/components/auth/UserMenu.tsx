'use client';

import Link from 'next/link';
import { useEffect, useRef, useState } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { Icon } from '@/components/ui/Icon';
import { SignOutButton } from './SignOutButton';
import { cn } from '@/lib/cn';

/**
 * Account menu: trigger shows the person, the popover has a profile link and Sign out.
 * `testId` is passed only to the instance that is visible at the current breakpoint, so each page has exactly one
 * `user-menu` in the DOM (shells render a desktop and a phone header and switch them with CSS).
 */
export function UserMenu({
  name,
  subtitle,
  src,
  realm = 'tenant',
  profileHref,
  testId = 'user-menu',
  compact = false,
  tone = 'light',
}: {
  name: string;
  subtitle?: string | null;
  src?: string | null;
  realm?: 'tenant' | 'platform';
  profileHref?: string;
  testId?: string | null;
  /** Phone: avatar only (the name stays in the DOM for assistive tech) */
  compact?: boolean;
  tone?: 'light' | 'dark';
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [open]);

  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        data-testid={testId ?? undefined}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className={cn(
          'flex h-10 items-center gap-2.5 rounded-ctl px-1.5',
          tone === 'dark' ? 'text-white hover:bg-white/10' : 'text-navy hover:bg-tint',
        )}
      >
        <Avatar name={name} src={src} size={32} />
        <span className={cn('max-w-[160px] truncate text-[13px] font-bold', compact ? 'sr-only' : 'hidden sm:inline')}>
          {name}
        </span>
        {compact ? null : <Icon name="chevronDown" size={14} className="hidden sm:block" />}
      </button>
      {open ? (
        <div
          role="menu"
          aria-label="Account"
          className="absolute right-0 top-12 z-50 w-60 rounded-xl border border-line bg-white p-1.5 text-navy shadow-pop"
        >
          <div className="px-3 py-2">
            <p className="truncate text-[13px] font-extrabold">{name}</p>
            {subtitle ? <p className="truncate text-xs text-muted">{subtitle}</p> : null}
          </div>
          {profileHref ? (
            <Link
              role="menuitem"
              href={profileHref}
              onClick={() => setOpen(false)}
              className="flex h-10 items-center gap-2.5 rounded-ctl px-3 text-sm font-semibold hover:bg-tint"
            >
              <Icon name="user" size={16} />
              Profile and security
            </Link>
          ) : null}
          <SignOutButton
            realm={realm}
            testId="user-menu-logout"
            className="flex h-10 w-full rounded-ctl px-3 text-sm font-semibold hover:bg-tint"
          />
        </div>
      ) : null}
    </div>
  );
}
