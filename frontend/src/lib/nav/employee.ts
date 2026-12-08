import type { IconName } from '@/components/ui/Icon';

export interface NavItem {
  key: string;
  label: string;
  href: string;
  icon: IconName;
}

export const COMPANY_NAV: NavItem[] = [
  { key: 'home', label: 'Home', href: '/', icon: 'home' },
  { key: 'news', label: 'News and updates', href: '/news', icon: 'doc' },
  { key: 'directory', label: 'Directory', href: '/directory', icon: 'people' },
  { key: 'policies', label: 'Policies and docs', href: '/policies', icon: 'lib' },
  { key: 'learning', label: 'Learning', href: '/learning', icon: 'book' },
];

export const WORK_NAV: NavItem[] = [
  { key: 'profile', label: 'My profile', href: '/profile', icon: 'user' },
  { key: 'performance', label: 'Performance', href: '/performance', icon: 'star' },
  { key: 'career', label: 'Career', href: '/career', icon: 'flag' },
  { key: 'time-off', label: 'Time off', href: '/time-off', icon: 'cal' },
  { key: 'payslips', label: 'Payslips', href: '/payslips', icon: 'slip' },
  { key: 'benefits', label: 'Benefits', href: '/benefits', icon: 'heart' },
  { key: 'expenses', label: 'Expenses', href: '/expenses', icon: 'card' },
  { key: 'devices', label: 'My devices', href: '/devices', icon: 'laptop' },
  { key: 'apps', label: 'My apps', href: '/apps', icon: 'link' },
  { key: 'surveys', label: 'Surveys', href: '/surveys', icon: 'pulse' },
];

/** Phone bottom tab bar. */
export const TAB_BAR: NavItem[] = [
  { key: 'home', label: 'Home', href: '/', icon: 'home' },
  { key: 'time-off', label: 'Time off', href: '/time-off', icon: 'cal' },
  { key: 'payslips', label: 'Pay', href: '/payslips', icon: 'slip' },
  { key: 'learning', label: 'Learn', href: '/learning', icon: 'book' },
  { key: 'profile', label: 'Me', href: '/profile', icon: 'user' },
];

export const ALL_EMPLOYEE_NAV = [...COMPANY_NAV, ...WORK_NAV];

export function isActive(pathname: string, href: string): boolean {
  if (href === '/') return pathname === '/';
  return pathname === href || pathname.startsWith(`${href}/`);
}

/** Title for the header/app bar derived from the path. */
export function titleFor(pathname: string, items: NavItem[] = ALL_EMPLOYEE_NAV): string {
  const hit = [...items]
    .sort((a, b) => b.href.length - a.href.length)
    .find((i) => isActive(pathname, i.href));
  return hit?.label ?? 'Happy People';
}
