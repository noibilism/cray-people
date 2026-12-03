'use client';

import { usePathname } from 'next/navigation';
import { Tabs } from '@/components/ui/Tabs';

const ITEMS = [
  { label: 'Profile', href: '/profile' },
  { label: 'Security', href: '/profile/security' },
  { label: 'Sessions', href: '/profile/sessions' },
];

export function ProfileTabs() {
  return <Tabs items={ITEMS} active={usePathname()} label="Profile sections" />;
}
