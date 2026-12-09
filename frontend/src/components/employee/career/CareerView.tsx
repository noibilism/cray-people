'use client';

import { useState } from 'react';
import { EmptyState, PageHeader, Panel } from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { TabBar, TabPanel } from '@/components/employee/selfservice/TabBar';
import { LadderStepper, NextLevelAsks } from '@/components/career/LadderView';
import { CheckinPanel } from '@/components/career/CheckinPanel';
import { PlanDueBanner } from '@/components/career/PlanDueBanner';
import { PlanSection } from '@/components/career/PlanSection';
import { useIsManager } from '@/features/selfservice/hooks';
import { useMyCareer } from '@/features/career/hooks';
import type { Career } from '@/features/career/schemas';
import { TeamCareerView } from './TeamCareerView';

function Summary({ c }: { c: Career }) {
  const items = [
    { k: 'Family', v: c.family },
    { k: 'Grade', v: c.grade },
    { k: 'Level', v: c.level },
  ];
  return (
    <dl data-testid="career-summary" className="grid grid-cols-3 gap-px overflow-hidden rounded-card border border-line bg-line shadow-card">
      {items.map((i) => (
        <div key={i.k} className="bg-white px-4 py-3.5">
          <dt className="text-[11px] font-bold uppercase tracking-wider text-muted">{i.k}</dt>
          <dd data-testid={`career-${i.k.toLowerCase()}`} className="mt-1 break-words text-[15px] font-extrabold">
            {i.v ?? 'Not set'}
          </dd>
        </div>
      ))}
    </dl>
  );
}

export function MyCareerPanel() {
  const q = useMyCareer();
  return (
    <Async query={q} rows={5}>
      {(c) =>
        !c.mapped ? (
          <Panel title="Your level">
            <div data-testid="career-unmapped">
              <EmptyState
                icon="star"
                title="HR has not set your level yet"
                description="Once HR places you on a career ladder, you will see your level, what the next one asks and can plan your growth here. Ask HR if you think this is a mistake."
              />
            </div>
          </Panel>
        ) : (
          <div data-testid="career-mapped" className="space-y-5">
            <PlanDueBanner career={c} />
            <Summary c={c} />
            <div className="grid gap-5 lg:grid-cols-[320px_minmax(0,1fr)]">
              <LadderStepper career={c} />
              <NextLevelAsks career={c} />
            </div>
            <PlanSection plan={c.plan} viewer="employee" scope={{ kind: 'me' }} />
            <CheckinPanel viewer="employee" scope={{ kind: 'me' }} />
          </div>
        )
      }
    </Async>
  );
}

export function CareerView() {
  const [tab, setTab] = useState('mine');
  const isManager = useIsManager('/team/career', 'career');
  const tabs = [{ id: 'mine', label: 'My career' }, ...(isManager ? [{ id: 'team', label: 'My team' }] : [])];
  return (
    <div data-testid="page-career" className="space-y-5">
      <PageHeader title="Career" description="Where you are, what the next level asks and how you plan to grow." />
      {tabs.length > 1 ? <TabBar tabs={tabs} active={tab} onChange={setTab} label="Career sections" /> : null}
      <TabPanel id="mine" active={tab}>
        <MyCareerPanel />
      </TabPanel>
      <TabPanel id="team" active={tab}>
        <TeamCareerView embedded />
      </TabPanel>
    </div>
  );
}
