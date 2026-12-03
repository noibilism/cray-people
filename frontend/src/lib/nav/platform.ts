import type { IconName } from '@/components/ui/Icon';

export const PLATFORM_NAV: { label: string; href: string; icon: IconName }[] = [
  { label: 'Tenants', href: '/platform/tenants', icon: 'building' },
  { label: 'Plans', href: '/platform/plans', icon: 'card' },
  { label: 'Audit', href: '/platform/audit', icon: 'shield' },
  { label: 'Health', href: '/platform/health', icon: 'pulse' },
];
