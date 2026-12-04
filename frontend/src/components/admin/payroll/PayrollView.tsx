'use client';

import { useState } from 'react';
import { PageHeader } from '@/components/ui/Card';
import { useSession } from '@/lib/auth/context';
import { TabBar, TabPanel } from '@/components/admin/workflow/TabBar';
import { ConfigPanel } from './ConfigPanel';
import { CONFIG_SPECS } from './configSpecs';
import { MockBanner } from './MockBanner';
import { ProfilesPanel } from './ProfilesPanel';
import { RunsPanel } from './RunsPanel';
import { StatutoryPanel } from './StatutoryPanel';

const TABS = [
  { id: 'runs', label: 'Runs' },
  ...CONFIG_SPECS.map((s) => ({ id: s.tab, label: s.title.split(' and ')[0] ?? s.title })),
  { id: 'profiles', label: 'Pay profiles' },
  { id: 'statutory', label: 'Statutory' },
];

export function PayrollView() {
  const [tab, setTab] = useState('runs');
  const { can } = useSession();
  return (
    <div data-testid="page-admin-payroll" className="space-y-5">
      <PageHeader
        title="Payroll"
        description="Runs, pay groups, salary structures, bonuses, loans, deductions and statutory settings."
      />
      <MockBanner />
      <TabBar tabs={TABS} active={tab} onChange={setTab} label="Payroll sections" />
      <TabPanel id="runs" active={tab}>
        <RunsPanel />
      </TabPanel>
      {CONFIG_SPECS.map((s) => (
        <TabPanel key={s.tab} id={s.tab} active={tab}>
          <ConfigPanel spec={s} canWrite={can('payroll:run')} />
        </TabPanel>
      ))}
      <TabPanel id="profiles" active={tab}>
        <ProfilesPanel />
      </TabPanel>
      <TabPanel id="statutory" active={tab}>
        <StatutoryPanel />
      </TabPanel>
    </div>
  );
}
