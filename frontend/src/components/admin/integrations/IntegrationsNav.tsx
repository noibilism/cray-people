'use client';

import { usePathname } from 'next/navigation';
import { Tabs } from '@/components/ui';

export function IntegrationsNav() {
  const path = usePathname() ?? '';
  const items = [
    { label: 'Apps', href: '/admin/integrations' },
    { label: 'Access packs', href: '/admin/integrations/access-packs' },
    { label: 'Activity', href: '/admin/integrations/activity' },
  ];
  return <Tabs label="Integrations sections" items={items} active={path.replace(/\/$/, '')} />;
}
