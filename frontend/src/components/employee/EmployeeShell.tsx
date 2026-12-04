'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useMemo, type ReactNode } from 'react';
import { BrandLogo, TriBar } from '@/components/auth/BrandLogo';
import { SignOutButton } from '@/components/auth/SignOutButton';
import { Avatar } from '@/components/ui/Avatar';
import { Breadcrumb } from '@/components/ui/Breadcrumb';
import { SupportSessionBanner } from '@/components/auth/SupportSessionBanner';
import { UserMenu } from '@/components/auth/UserMenu';
import { GlobalSearch, MobileSearch } from '@/components/employee/search/GlobalSearch';
import { NotificationsMenu } from '@/components/employee/notifications/NotificationsMenu';
import type { CommandItem } from '@/components/ui/CommandPalette';
import { useIsDesktop } from '@/lib/hooks/useMediaQuery';
import { Icon } from '@/components/ui/Icon';
import { useSession } from '@/lib/auth/context';
import { cn } from '@/lib/cn';
import {
  ALL_EMPLOYEE_NAV,
  COMPANY_NAV,
  TAB_BAR,
  WORK_NAV,
  isActive,
  titleFor,
  type NavItem,
} from '@/lib/nav/employee';

function SideLink({ item, pathname }: { item: NavItem; pathname: string }) {
  const on = isActive(pathname, item.href);
  return (
    <Link
      href={item.href}
      prefetch={false}
      aria-current={on ? 'page' : undefined}
      data-testid={`nav-${item.key}`}
      className={cn(
        'mx-3 my-0.5 flex h-10 items-center gap-3 rounded-ctl px-3 text-sm',
        on ? 'bg-tint font-extrabold text-navy' : 'font-semibold text-[#3F5680] hover:bg-page',
      )}
    >
      <Icon name={item.icon} className={on ? 'text-royal' : 'text-faint'} />
      <span className="flex-1">{item.label}</span>
    </Link>
  );
}

/**
 * Employee portal shell. Desktop: sidebar + header. Below 768px: app experience
 * (top app bar + bottom tab bar). Both are rendered and switched with CSS, so there is no hydration flicker.
 */
export function EmployeeShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const { session, isAdmin } = useSession();
  const desktop = useIsDesktop();
  const title = titleFor(pathname);
  const name = session?.user.name ?? 'You';

  const commands = useMemo<CommandItem[]>(() => {
    const nav = ALL_EMPLOYEE_NAV.map((n) => ({
      id: n.key,
      label: n.label,
      group: 'Go to',
      icon: n.icon,
      href: n.href,
    }));
    const extra: CommandItem[] = [
      { id: 'req-leave', label: 'Request time off', group: 'Actions', icon: 'plus', href: '/time-off' },
      { id: 'new-expense', label: 'New expense claim', group: 'Actions', icon: 'plus', href: '/expenses' },
      {
        id: 'sessions',
        label: 'My sessions and security',
        group: 'Account',
        icon: 'lock',
        href: '/profile/sessions',
      },
    ];
    return [...nav, ...extra];
  }, []);

  return (
    <div className="min-h-dvh bg-page">
      {/* Desktop sidebar */}
      <aside
        data-testid="sidebar"
        className="fixed inset-y-0 left-0 z-30 hidden w-64 flex-col overflow-y-auto border-r border-line bg-white pb-4 md:flex"
        aria-label="Sidebar"
      >
        <div className="flex items-center gap-3 px-6 pb-3.5 pt-[22px]">
          <BrandLogo />
          <span className="h-5 w-px bg-[#D5E2F5]" aria-hidden="true" />
          <span className="text-[13px] font-extrabold text-royal">People</span>
        </div>
        <div className="mx-3 mb-2.5 flex items-center gap-2.5 rounded-ctl border border-line bg-page px-2.5 py-2">
          <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-navy text-xs font-extrabold text-yellow">
            {(session?.tenant.name ?? 'C').slice(0, 1)}
          </span>
          <div className="min-w-0 flex-1">
            <p data-testid="tenant-name" className="truncate text-[13px] font-bold">
              {session?.tenant.name ?? 'Cray Group'}
            </p>
            <p className="truncate text-[11px] text-muted">
              {session?.user.entity_name ?? 'Employee portal'}
            </p>
          </div>
        </div>
        <nav aria-label="Primary">
          <p className="mx-6 mb-1.5 mt-2.5 text-[11px] font-bold uppercase tracking-[1.4px] text-faint">
            Company
          </p>
          {COMPANY_NAV.map((i) => (
            <SideLink key={i.key} item={i} pathname={pathname} />
          ))}
          <p className="mx-6 mb-1.5 mt-[18px] text-[11px] font-bold uppercase tracking-[1.4px] text-faint">
            My work
          </p>
          {WORK_NAV.map((i) => (
            <SideLink key={i.key} item={i} pathname={pathname} />
          ))}
        </nav>
        <div className="mt-auto px-3 pt-5">
          {isAdmin ? (
            <Link
              href="/admin"
              data-testid="nav-admin-console"
              className="mb-3 flex h-10 items-center justify-center gap-2 rounded-ctl bg-yellow text-[13px] font-extrabold text-navy hover:brightness-95"
            >
              <Icon name="shield" size={16} />
              Admin console
            </Link>
          ) : null}
          <div className="rounded-xl bg-navy p-3.5 text-white">
            <p className="text-[13px] font-extrabold">Ask Cray AI</p>
            <p className="mb-2.5 mt-0.5 text-xs text-sky">Policies, leave balances, payroll questions.</p>
            <TriBar className="h-1.5 overflow-hidden rounded" />
          </div>
          <div className="mt-3 flex items-center gap-2.5 p-2">
            <Avatar name={name} src={session?.user.avatar_url} size={36} />
            <div className="min-w-0 flex-1">
              <p className="truncate text-[13px] font-bold">{name}</p>
              <p className="truncate text-xs text-muted">{session?.user.title ?? 'Employee'}</p>
            </div>
            <SignOutButton className="rounded-lg p-2 text-muted hover:bg-tint">
              <Icon name="logout" label="Sign out" />
            </SignOutButton>
          </div>
        </div>
      </aside>

      <div className="md:pl-64">
        <SupportSessionBanner />
        {/* Desktop header */}
        <header className="sticky top-0 z-20 hidden items-center gap-4 border-b border-line bg-white px-8 py-3 md:flex">
          <Breadcrumb items={[{ label: 'People', href: '/' }, { label: title }]} className="flex-1" />
          <div className="flex-[2] basis-80">
            <GlobalSearch commands={commands} />
          </div>
          <div className="flex flex-1 items-center justify-end gap-2.5">
            <Link
              href="/policies"
              aria-label="Help and policies"
              className="flex h-10 w-10 items-center justify-center rounded-ctl border border-[#D5E2F5] text-[15px] font-extrabold text-[#3F5680]"
            >
              ?
            </Link>
            <NotificationsMenu />
            <UserMenu
              name={name}
              subtitle={session?.user.email}
              src={session?.user.avatar_url}
              profileHref="/profile/security"
              testId={desktop ? 'user-menu' : null}
            />
          </div>
        </header>

        {/* Mobile app bar */}
        <header className="pt-safe sticky top-0 z-20 border-b border-line bg-white md:hidden">
          <div className="flex h-14 items-center gap-3 px-4">
            <BrandLogo height={22} />
            <h2 className="flex-1 truncate text-base font-extrabold">{title}</h2>
            <MobileSearch commands={commands} />
            <NotificationsMenu />
            <UserMenu
              compact
              name={name}
              subtitle={session?.user.email}
              src={session?.user.avatar_url}
              profileHref="/profile/security"
              testId={desktop ? null : 'user-menu'}
            />
          </div>
        </header>

        <main
          id="main"
          tabIndex={-1}
          className="mx-auto w-full max-w-[1280px] px-4 pb-28 pt-5 outline-none md:px-8 md:pb-10 md:pt-7"
        >
          {children}
        </main>
      </div>

      {/* Mobile tab bar */}
      <nav
        aria-label="App tabs"
        data-testid="tab-bar"
        className="pb-safe fixed inset-x-0 bottom-0 z-30 border-t border-line bg-white md:hidden"
      >
        <ul className="grid grid-cols-5">
          {TAB_BAR.map((t) => {
            const on = isActive(pathname, t.href);
            return (
              <li key={t.key}>
                <Link
                  href={t.href}
                  prefetch={false}
                  aria-current={on ? 'page' : undefined}
                  data-testid={`tab-${t.key}`}
                  className={cn(
                    'flex h-16 flex-col items-center justify-center gap-1 text-[11px]',
                    on ? 'font-extrabold text-navy' : 'font-semibold text-muted',
                  )}
                >
                  <span
                    className={cn('flex h-7 w-12 items-center justify-center rounded-full', on && 'bg-tint')}
                  >
                    <Icon name={t.icon} size={20} className={on ? 'text-royal' : undefined} />
                  </span>
                  {t.label}
                </Link>
              </li>
            );
          })}
        </ul>
      </nav>
    </div>
  );
}
