'use client';

import { usePathname } from 'next/navigation';
import { Tabs } from '@/components/ui';
import { useSession } from '@/lib/auth/context';

export function ReportsNav() {
  const path = (usePathname() ?? '').replace(/\/$/, '');
  const { can } = useSession();
  const items = [
    { label: 'Library', href: '/admin/reports', show: can('reports:read') },
    { label: 'Payroll run history', href: '/admin/reports/payroll-runs', show: can('payroll:read') },
    {
      label: 'Expense history',
      href: '/admin/reports/expenses',
      show: can('expenses:read') || can('reports:read'),
    },
    { label: 'Report builder', href: '/admin/reports/builder', show: can('reports:read') },
    { label: 'Audit log', href: '/admin/reports/audit-log', show: can('audit:read') },
  ].filter((i) => i.show);
  return <Tabs label="Reports sections" items={items} active={path} />;
}
