'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { BrandLogo } from '@/components/auth/BrandLogo';
import { SupportSessionBanner } from '@/components/auth/SupportSessionBanner';
import { UserMenu } from '@/components/auth/UserMenu';
import { SignOutButton } from '@/components/auth/SignOutButton';
import { Avatar } from '@/components/ui/Avatar';
import { CommandPalette, CommandPaletteTrigger, type CommandItem } from '@/components/ui/CommandPalette';
import { Icon } from '@/components/ui/Icon';
import { useSession } from '@/lib/auth/context';
import { cn } from '@/lib/cn';
import { ADMIN_NAV, adminActive, adminTitle } from '@/lib/nav/admin';

/**
 * Admin console shell: white sidebar with ADMIN tag, route pill, audit banner.
 * Never links into the employee nav except the explicit "Switch to my employee portal" action.
 */
export function AdminShell({
  children,
  badges = {},
}: {
  children: ReactNode;
  badges?: Record<string, number | string>;
}) {
  const pathname = usePathname();
  const { session, canAny } = useSession();
  const [navOpen, setNavOpen] = useState(false);
  const [palette, setPalette] = useState(false);
  const title = adminTitle(pathname);
  const name = session?.user.name ?? 'Admin';

  useEffect(() => setNavOpen(false), [pathname]);

  const groups = useMemo(
    () =>
      ADMIN_NAV.map((g) => ({ ...g, items: g.items.filter((i) => canAny(i.anyOf)) })).filter(
        (g) => g.items.length > 0,
      ),
    [canAny],
  );
  const commands = useMemo<CommandItem[]>(
    () =>
      groups.flatMap((g) =>
        g.items.map((i) => ({
          id: i.key,
          label: i.label,
          group: 'Go to',
          icon: i.icon,
          href: i.href,
          hint: i.href,
        })),
      ),
    [groups],
  );

  const sidebar = (
    <div className="flex h-full flex-col overflow-y-auto pb-4">
      <div className="flex items-center gap-3 px-6 pb-3.5 pt-[22px]">
        <BrandLogo />
        <span className="h-5 w-px bg-[#D5E2F5]" aria-hidden="true" />
        <span className="rounded-md bg-yellow px-2 py-[3px] text-[11px] font-extrabold tracking-[.8px] text-navy">
          ADMIN
        </span>
      </div>
      <div className="mx-3 mb-2.5 flex items-center gap-2.5 rounded-ctl border border-line bg-page px-2.5 py-2">
        <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-navy text-xs font-extrabold text-yellow">
          {(session?.tenant.name ?? 'C').slice(0, 1)}
        </span>
        <div className="min-w-0 flex-1">
          <p className="truncate text-[13px] font-bold">All entities</p>
          <p data-testid="tenant-name" className="truncate text-[11px] text-muted">
            {session?.tenant.name}
          </p>
        </div>
      </div>
      <nav aria-label="Admin">
        {groups.map((g, gi) => (
          <div key={g.label}>
            <p
              className={cn(
                'mx-6 mb-1.5 text-[11px] font-bold uppercase tracking-[1.4px] text-faint',
                gi === 0 ? 'mt-2.5' : 'mt-[18px]',
              )}
            >
              {g.label}
            </p>
            {g.items.map((i) => {
              const on = adminActive(pathname, i.href);
              const badge = badges[i.key];
              return (
                <Link
                  key={i.key}
                  href={i.href}
                  aria-current={on ? 'page' : undefined}
                  data-testid={i.href === '/admin' ? 'nav-admin' : `nav-admin-${i.key}`}
                  className={cn(
                    'mx-3 my-0.5 flex h-10 items-center gap-3 rounded-ctl px-3 text-sm',
                    on ? 'bg-tint font-extrabold text-navy' : 'font-semibold text-[#3F5680] hover:bg-page',
                  )}
                >
                  <Icon name={i.icon} className={on ? 'text-royal' : 'text-faint'} />
                  <span className="flex-1">{i.label}</span>
                  {badge ? (
                    <span className="flex h-5 min-w-5 items-center justify-center rounded-full bg-yellow px-1.5 text-[11px] font-extrabold text-navy">
                      {badge}
                    </span>
                  ) : null}
                </Link>
              );
            })}
          </div>
        ))}
      </nav>
      <div className="mt-auto px-3 pt-5">
        <div className="rounded-xl border border-yellow bg-cream p-3.5">
          <p className="text-[13px] font-extrabold">Every action is audited</p>
          <p className="mt-0.5 text-xs text-muted">
            Changes to pay, bank and access are logged with your name.
          </p>
        </div>
        <div className="mt-3 flex items-center gap-2.5 p-2">
          <Avatar name={name} src={session?.user.avatar_url} size={36} />
          <div className="min-w-0 flex-1">
            <p className="truncate text-[13px] font-bold">{name}</p>
            <p className="truncate text-xs text-muted">
              {session?.user.roles[0]?.replace(/_/g, ' ') ?? 'Administrator'}
            </p>
          </div>
          <SignOutButton className="rounded-lg p-2 text-muted hover:bg-tint">
            <Icon name="logout" label="Sign out" />
          </SignOutButton>
        </div>
        <Link
          href="/"
          className="mt-1 flex h-10 items-center justify-center gap-2 rounded-ctl border border-[#D5E2F5] text-[13px] font-bold"
        >
          Switch to my employee portal
        </Link>
      </div>
    </div>
  );

  return (
    <div className="min-h-dvh bg-page">
      <aside
        data-testid="sidebar"
        className="fixed inset-y-0 left-0 z-30 hidden w-64 border-r border-line bg-white lg:block"
        aria-label="Admin sidebar"
      >
        {sidebar}
      </aside>
      {navOpen ? (
        <div className="fixed inset-0 z-40 lg:hidden">
          <button
            type="button"
            aria-label="Close menu"
            className="absolute inset-0 bg-navy/45"
            onClick={() => setNavOpen(false)}
          />
          <div className="relative h-full w-72 max-w-[85vw] animate-slide-left bg-white shadow-pop">
            {sidebar}
          </div>
        </div>
      ) : null}

      <div className="lg:pl-64">
        <SupportSessionBanner />
        <div
          data-testid="admin-audit-banner"
          className="flex items-center gap-3 bg-navy px-4 py-1.5 text-xs font-semibold text-sky lg:px-8"
        >
          <span className="font-extrabold tracking-wider text-yellow">ADMIN CONSOLE</span>
          <span className="hidden sm:inline">Restricted to HR and Finance roles. Actions are audited.</span>
        </div>
        <header className="sticky top-0 z-20 flex flex-wrap items-center gap-3 border-b border-line bg-white px-4 py-3 lg:gap-4 lg:px-8">
          <button
            type="button"
            onClick={() => setNavOpen(true)}
            aria-label="Open menu"
            className="flex h-10 w-10 items-center justify-center rounded-ctl border border-[#D5E2F5] lg:hidden"
          >
            <Icon name="menu" />
          </button>
          <nav
            aria-label="Breadcrumb"
            className="flex min-w-0 flex-1 basis-48 items-center gap-1.5 whitespace-nowrap text-[13px] text-muted"
          >
            <span className="font-bold text-royal">Admin</span>
            <span aria-hidden="true">/</span>
            <strong className="truncate text-navy" aria-current="page">
              {title}
            </strong>
            <code
              data-testid="route-pill"
              className="ml-2.5 hidden truncate rounded-md bg-soft px-2 py-0.5 font-mono text-[11px] text-[#3F5680] sm:inline"
              aria-label="Route"
            >
              {pathname}
            </code>
          </nav>
          <div className="hidden flex-[2] basis-80 md:block">
            <CommandPaletteTrigger
              onClick={() => setPalette(true)}
              placeholder="Search people, payroll, reports"
            />
          </div>
          <button
            type="button"
            onClick={() => setPalette(true)}
            aria-label="Search"
            className="flex h-10 w-10 items-center justify-center rounded-ctl border border-[#D5E2F5] md:hidden"
          >
            <Icon name="search" />
          </button>
          <div className="flex items-center gap-2.5">
            <Link
              href="/admin/reports/audit-log"
              aria-label="Audit log"
              className="flex h-10 w-10 items-center justify-center rounded-ctl border border-[#D5E2F5] text-[#3F5680]"
            >
              <Icon name="shield" />
            </Link>
            <UserMenu
              name={name}
              subtitle={session?.user.email}
              src={session?.user.avatar_url}
              profileHref="/profile/security"
            />
          </div>
        </header>
        <main
          id="main"
          tabIndex={-1}
          className="mx-auto w-full max-w-[1440px] px-4 pb-10 pt-6 outline-none lg:px-8"
        >
          {children}
        </main>
      </div>
      <CommandPalette
        items={commands}
        open={palette}
        onOpenChange={setPalette}
        placeholder="Jump to an admin page"
      />
    </div>
  );
}
