'use client';

import { useState } from 'react';
import { FilterChip, PageHeader } from '@/components/ui';
import { TabList, TabPanel } from '../people/form';
import { DepartmentsPanel } from './DepartmentsPanel';
import { REF_CONFIG, RefSection } from './RefTab';
import { RolesTab } from './RolesTab';
import { TenantTab } from './TenantTab';
import { UsersTab } from './UsersTab';

const TABS = [
  { id: 'tenant', label: 'Tenant' },
  { id: 'entities', label: 'Entities and structure' },
  { id: 'roles', label: 'Roles and permissions' },
  { id: 'users', label: 'Users' },
];

export function SettingsView() {
  const [tab, setTab] = useState('tenant');
  const [ref, setRef] = useState(REF_CONFIG[0]!.kind);
  const cfg = REF_CONFIG.find((c) => c.kind === ref) ?? REF_CONFIG[0]!;
  return (
    <div data-testid="page-admin-settings" className="flex flex-col gap-5">
      <PageHeader title="Settings" description="Tenant branding and security, organisation structure, roles and login accounts." />
      <TabList tabs={TABS} active={tab} onChange={setTab} label="Settings sections" />
      <TabPanel id={tab}>
        {tab === 'tenant' ? <TenantTab /> : null}
        {tab === 'entities' ? (
          <div className="flex flex-col gap-5">
            <div role="group" aria-label="Structure type" className="flex flex-wrap gap-2">
              {REF_CONFIG.map((c) => (
                <FilterChip key={c.kind} active={c.kind === ref} onClick={() => setRef(c.kind)}>
                  {c.title}
                </FilterChip>
              ))}
            </div>
            {cfg.kind === 'departments' ? <DepartmentsPanel key={cfg.kind} /> : <RefSection key={cfg.kind} cfg={cfg} />}
          </div>
        ) : null}
        {tab === 'roles' ? <RolesTab /> : null}
        {tab === 'users' ? <UsersTab /> : null}
      </TabPanel>
    </div>
  );
}
