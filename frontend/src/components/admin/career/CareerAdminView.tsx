'use client';

import { useState } from 'react';
import { Card, PageHeader } from '@/components/ui';
import { TabBar, TabPanel } from '@/components/admin/ops/TabBar';
import { CoveragePanel } from './CoveragePanel';
import { LaddersPanel } from './LaddersPanel';
import { PeoplePanel } from './PeoplePanel';

export function CareerAdminView() {
  const [tab, setTab] = useState('ladders');
  return (
    <div data-testid="page-admin-career" className="space-y-6">
      <PageHeader
        title="Career and growth"
        description="Set up job families and levels, place people on a ladder and see how plans are going. Readiness is advice only and changes no pay or title."
      />
      <Card padded={false}>
        <div className="px-4 pt-2">
          <TabBar
            idPrefix="career"
            label="Career sections"
            active={tab}
            onChange={setTab}
            tabs={[
              { key: 'ladders', label: 'Ladders' },
              { key: 'people', label: 'People' },
              { key: 'coverage', label: 'Coverage' },
            ]}
          />
        </div>
        <div className="p-6">
          <TabPanel idPrefix="career" name="ladders" active={tab}>
            <LaddersPanel />
          </TabPanel>
          <TabPanel idPrefix="career" name="people" active={tab}>
            <PeoplePanel />
          </TabPanel>
          <TabPanel idPrefix="career" name="coverage" active={tab}>
            <CoveragePanel />
          </TabPanel>
        </div>
      </Card>
    </div>
  );
}
