import type { IconName } from '@/components/ui/Icon';

export interface AdminNavItem {
  key: string;
  label: string;
  href: string;
  icon: IconName;
  /** Any of these permissions shows the item. The API still enforces. */
  anyOf: string[];
}

export interface AdminNavGroup {
  label: string;
  items: AdminNavItem[];
}

export const ADMIN_NAV: AdminNavGroup[] = [
  {
    label: 'People and pay',
    items: [
      { key: 'dashboard', label: 'Dashboard', href: '/admin', icon: 'grid', anyOf: ['dashboard:read'] },
      { key: 'people', label: 'People', href: '/admin/people', icon: 'people', anyOf: ['people:read'] },
      {
        key: 'onboarding',
        label: 'Onboarding',
        href: '/admin/onboarding',
        icon: 'check',
        anyOf: ['lifecycle:manage'],
      },
      {
        key: 'offboarding',
        label: 'Offboarding',
        href: '/admin/offboarding',
        icon: 'flag',
        anyOf: ['lifecycle:manage'],
      },
      { key: 'payroll', label: 'Payroll', href: '/admin/payroll', icon: 'money', anyOf: ['payroll:read'] },
      {
        key: 'benefits',
        label: 'Benefits and HMO',
        href: '/admin/benefits',
        icon: 'heart',
        anyOf: ['benefits:manage'],
      },
      {
        key: 'expenses',
        label: 'Expenses',
        href: '/admin/expenses',
        icon: 'card',
        anyOf: ['expenses:approve', 'expenses:read'],
      },
    ],
  },
  {
    label: 'Talent and operations',
    items: [
      {
        key: 'recruitment',
        label: 'Recruitment',
        href: '/admin/recruitment',
        icon: 'case',
        anyOf: ['recruit:read'],
      },
      {
        key: 'performance',
        label: 'Performance',
        href: '/admin/performance',
        icon: 'star',
        anyOf: ['performance:manage'],
      },
      {
        key: 'career',
        label: 'Career and growth',
        href: '/admin/career',
        icon: 'flag',
        anyOf: ['career:manage'],
      },
      {
        key: 'courses',
        label: 'Course library',
        href: '/admin/courses',
        icon: 'lib',
        anyOf: ['learning:manage'],
      },
      { key: 'surveys', label: 'Surveys', href: '/admin/surveys', icon: 'pulse', anyOf: ['surveys:manage'] },
      { key: 'assets', label: 'Assets', href: '/admin/assets', icon: 'laptop', anyOf: ['assets:manage'] },
      { key: 'policies', label: 'Policies', href: '/admin/policies', icon: 'doc', anyOf: ['content:manage'] },
      { key: 'news', label: 'News', href: '/admin/news', icon: 'doc', anyOf: ['content:manage'] },
      {
        key: 'integrations',
        label: 'Integrations',
        href: '/admin/integrations',
        icon: 'link',
        anyOf: ['integrations:manage'],
      },
      {
        key: 'reports',
        label: 'Reports',
        href: '/admin/reports',
        icon: 'chart',
        anyOf: ['reports:read', 'audit:read'],
      },
    ],
  },
  {
    label: 'Organisation',
    items: [
      {
        key: 'settings',
        label: 'Settings',
        href: '/admin/settings',
        icon: 'settings',
        anyOf: ['settings:manage', 'settings:read', 'settings'],
      },
    ],
  },
];

export function adminActive(pathname: string, href: string): boolean {
  if (href === '/admin') return pathname === '/admin';
  return pathname === href || pathname.startsWith(`${href}/`);
}

export function adminTitle(pathname: string): string {
  const flat = ADMIN_NAV.flatMap((g) => g.items).sort((a, b) => b.href.length - a.href.length);
  return flat.find((i) => adminActive(pathname, i.href))?.label ?? 'Admin';
}
