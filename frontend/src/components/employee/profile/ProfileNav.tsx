import Link from 'next/link';
import { cn } from '@/lib/cn';

export const PROFILE_TABS = [
  { key: 'overview', label: 'Overview', href: '/profile' },
  { key: 'job', label: 'Job', href: '/profile?tab=job' },
  { key: 'documents', label: 'Documents', href: '/profile?tab=documents' },
  { key: 'bank', label: 'Bank', href: '/profile?tab=bank' },
  { key: 'requests', label: 'Change requests', href: '/profile?tab=requests' },
  { key: 'security', label: 'Security', href: '/profile/security' },
  { key: 'sessions', label: 'Sessions', href: '/profile/sessions' },
] as const;
export type ProfileTabKey = (typeof PROFILE_TABS)[number]['key'];

export function isProfileTab(v: string | null | undefined): v is ProfileTabKey {
  return PROFILE_TABS.some((t) => t.key === v);
}

/** Profile section links: in-page tabs use `?tab=`, security and sessions keep their own routes. */
export function ProfileNav({ active }: { active: ProfileTabKey }) {
  return (
    <nav aria-label="Profile sections" className="-mx-4 overflow-x-auto px-4 md:mx-0 md:px-0">
      <ul className="flex min-w-max gap-1.5 border-b border-line">
        {PROFILE_TABS.map((t) => {
          const on = t.key === active;
          return (
            <li key={t.key}>
              <Link
                href={t.href}
                data-testid={`tab-${t.key}`}
                aria-current={on ? 'page' : undefined}
                className={cn(
                  '-mb-px flex h-11 items-center border-b-2 px-3.5 text-sm',
                  on
                    ? 'border-royal font-extrabold text-navy'
                    : 'border-transparent font-semibold text-muted hover:text-navy',
                )}
              >
                {t.label}
              </Link>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
