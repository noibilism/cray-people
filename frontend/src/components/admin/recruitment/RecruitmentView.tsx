'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader } from '@/components/ui/Card';
import { FilterBar } from '@/components/ui/FilterBar';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { formatNumber } from '@/lib/format';
import { useFunnel, useVacancies } from '@/features/admin-recruitment/hooks';
import { candidateName, isLive, type ApplicationDetail } from '@/features/admin-recruitment/schemas';
import { TabBar, TabPanel } from '@/components/admin/workflow/TabBar';
import { CandidateDrawer } from './CandidateDrawer';
import { FunnelPanel } from './FunnelPanel';
import { PipelineBoard, VacancyFilter } from './PipelineBoard';
import { CompareDialog, HireDialog } from './RecruitDialogs';
import { VacanciesPanel } from './VacanciesPanel';

export function RecruitmentView() {
  const [tab, setTab] = useState('vacancies');
  const [vacancy, setVacancy] = useState('');
  const [open, setOpen] = useState<string | null>(null);
  const [hire, setHire] = useState<{ id: string; name: string } | null>(null);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [compare, setCompare] = useState(false);
  const vacancies = useVacancies();
  const funnel = useFunnel('');
  const liveCount = (vacancies.data?.data ?? []).filter((v) => isLive(v.status)).length;
  const f = funnel.data;
  const togglePick = (id: string) =>
    setPicked((p) => {
      const n = new Set(p);
      if (n.has(id)) n.delete(id);
      else if (n.size < 4) n.add(id);
      return n;
    });
  const onHire = (a: ApplicationDetail) => setHire({ id: a.id, name: candidateName(a) });

  return (
    <div data-testid="page-admin-recruitment" className="space-y-5">
      <PageHeader title="Recruitment" description="Vacancies, candidates and hiring across the group." />
      <KpiGrid>
        <Kpi
          label="Open vacancies"
          value={vacancies.isLoading ? '-' : formatNumber(liveCount)}
          sub="published now"
        />
        <Kpi
          label="Active candidates"
          value={f?.active_candidates != null ? formatNumber(f.active_candidates) : '-'}
        />
        <Kpi label="Offers out" value={f?.offers_out != null ? formatNumber(f.offers_out) : '-'} />
        <Kpi
          label="Offer acceptance"
          value={f?.offer_acceptance_pct != null ? `${f.offer_acceptance_pct}%` : '-'}
        />
      </KpiGrid>
      <TabBar
        label="Recruitment sections"
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'vacancies', label: 'Vacancies' },
          { id: 'pipeline', label: 'Pipeline' },
          { id: 'funnel', label: 'Funnel' },
        ]}
      />
      <TabPanel id="vacancies" active={tab}>
        <VacanciesPanel />
      </TabPanel>
      <TabPanel id="pipeline" active={tab}>
        <Card>
          <FilterBar
            className="mb-4"
            actions={
              <Button
                variant="outline"
                size="sm"
                icon="people"
                disabled={picked.size < 2}
                data-testid="btn-compare"
                onClick={() => setCompare(true)}
              >
                Compare candidates{picked.size ? ` (${picked.size})` : ''}
              </Button>
            }
          >
            <VacancyFilter value={vacancy} onChange={setVacancy} />
          </FilterBar>
          <PipelineBoard vacancy={vacancy} onOpen={setOpen} picked={picked} onPick={togglePick} />
        </Card>
      </TabPanel>
      <TabPanel id="funnel" active={tab}>
        <FilterBar className="mb-4">
          <VacancyFilter value={vacancy} onChange={setVacancy} />
        </FilterBar>
        <FunnelPanel vacancy={vacancy} />
      </TabPanel>
      <CandidateDrawer id={open} onClose={() => setOpen(null)} onHire={onHire} />
      <HireDialog target={hire} onClose={() => setHire(null)} onHired={() => setOpen(null)} />
      <CompareDialog ids={[...picked]} open={compare} onClose={() => setCompare(false)} />
    </div>
  );
}
