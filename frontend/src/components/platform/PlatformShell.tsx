'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import type { ReactNode } from 'react';
import { BrandLogo } from '@/components/auth/BrandLogo';
import { SignOutButton } from '@/components/auth/SignOutButton';
import { Icon } from '@/components/ui/Icon';
import { usePlatformAdmin } from '@/lib/auth/platform-context';
import { cn } from '@/lib/cn';
import { PLATFORM_NAV } from '@/lib/nav/platform';
import { CommandPalette, CommandPaletteTrigger } from '@/components/ui/CommandPalette';
import { useState } from 'react';

/** Super admin console. Distinct dark-navy top bar and a PLATFORM tag. Same brand, never mixed with /admin. */
export function PlatformShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const admin = usePlatformAdmin();
  const [palette, setPalette] = useState(false);
  const commands = [
    ...PLATFORM_NAV.map((n) => ({ id: n.href, label: n.label, group: 'Go to', icon: n.icon, href: n.href })),
    {
      id: 'new-tenant',
      label: 'Create tenant',
      group: 'Actions',
      icon: 'plus' as const,
      href: '/platform/tenants/new',
    },
  ];
  return (
    <div className="min-h-dvh bg-page">
      <header className="on-dark sticky top-0 z-30 bg-platform text-white">
        <div className="flex h-1.5" aria-hidden="true">
          <div className="bg-yellow" style={{ flex: 560 }} />
          <div className="bg-coral" style={{ flex: 280 }} />
          <div className="bg-sky" style={{ flex: 240 }} />
        </div>
        <div className="mx-auto flex h-14 max-w-[1280px] items-center gap-4 px-4 lg:px-8">
          <Link
            href="/platform/tenants"
            className="flex items-center gap-3"
            aria-label="Cray People platform home"
          >
            <BrandLogo variant="white" height={24} />
            <span className="rounded-md bg-yellow px-2 py-[3px] text-[11px] font-extrabold tracking-[1px] text-navy">
              PLATFORM
            </span>
          </Link>
          <nav aria-label="Platform" className="ml-2 hidden items-center gap-1 md:flex">
            {PLATFORM_NAV.map((n) => {
              const on = pathname === n.href || pathname.startsWith(`${n.href}/`);
              return (
                <Link
                  key={n.href}
                  href={n.href}
                  aria-current={on ? 'page' : undefined}
                  className={cn(
                    'flex h-9 items-center gap-2 rounded-ctl px-3 text-sm',
                    on ? 'bg-white/15 font-extrabold' : 'font-semibold text-sky hover:bg-white/10',
                  )}
                >
                  <Icon name={n.icon} size={16} />
                  {n.label}
                </Link>
              );
            })}
          </nav>
          <div className="ml-auto flex items-center gap-3">
            <div className="hidden w-64 lg:block">
              <CommandPaletteTrigger onClick={() => setPalette(true)} placeholder="Jump to…" />
            </div>
            <div className="hidden text-right sm:block">
              <p className="text-[13px] font-bold leading-tight">{admin.name}</p>
              <p className="text-[11px] leading-tight text-sky">{admin.email}</p>
            </div>
            <SignOutButton
              realm="platform"
              className="h-9 rounded-ctl border border-white/25 px-3 text-[13px] hover:bg-white/10"
            />
          </div>
        </div>
        <nav aria-label="Platform (mobile)" className="flex gap-1 overflow-x-auto px-3 pb-2 md:hidden">
          {PLATFORM_NAV.map((n) => {
            const on = pathname.startsWith(n.href);
            return (
              <Link
                key={n.href}
                href={n.href}
                aria-current={on ? 'page' : undefined}
                className={cn(
                  'flex h-9 flex-none items-center gap-2 rounded-ctl px-3 text-sm',
                  on ? 'bg-white/15 font-extrabold' : 'font-semibold text-sky',
                )}
              >
                {n.label}
              </Link>
            );
          })}
        </nav>
      </header>
      <main
        id="main"
        tabIndex={-1}
        className="mx-auto w-full max-w-[1280px] px-4 pb-12 pt-7 outline-none lg:px-8"
      >
        {children}
      </main>
      <CommandPalette
        items={commands}
        open={palette}
        onOpenChange={setPalette}
        placeholder="Jump to a platform page"
      />
    </div>
  );
}
