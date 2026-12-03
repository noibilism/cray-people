'use client';

import { Funnel } from '@/components/charts';
import { Panel } from '@/components/ui/Card';
import { useFunnel } from '@/features/admin-recruitment/hooks';
import { STAGES } from '@/features/admin-recruitment/schemas';
import { QueryState } from '@/components/admin/workflow/QueryState';

const COLORS = ['#0B2E66', '#1E498F', '#6F9AD6', '#F6CD58', '#B4CDED'];

export function FunnelPanel({ vacancy }: { vacancy: string }) {
  const q = useFunnel(vacancy);
  const f = q.data;
  const stages = STAGES.map((s, i) => ({
    name: s.label,
    value: f?.stages.find((x) => x.stage === s.key)?.count ?? 0,
    color: COLORS[i] ?? '#B4CDED',
  }));
  const empty = !f || f.stages.every((s) => s.count === 0);
  return (
    <Panel
      title="Hiring funnel"
      description="Candidates at each stage, with the share that moved on from the stage before."
    >
      <QueryState query={q} isEmpty={empty} empty={{ title: 'No candidates yet' }}>
        <div className="grid items-start gap-6 md:grid-cols-[minmax(0,1fr)_260px]">
          <div data-testid="chart-funnel">
            <Funnel stages={stages} width={520} label="Hiring funnel" />
          </div>
          <dl className="space-y-3 text-sm">
            <div>
              <dt className="text-muted">Time to hire</dt>
              <dd className="text-xl font-extrabold">
                {f?.time_to_hire_days != null ? `${f.time_to_hire_days} days` : '-'}
              </dd>
              {f?.target_days ? <dd className="text-xs text-muted">Target {f.target_days}</dd> : null}
            </div>
            <div>
              <dt className="text-muted">Offer acceptance</dt>
              <dd className="text-xl font-extrabold">
                {f?.offer_acceptance_pct != null ? `${f.offer_acceptance_pct}%` : '-'}
              </dd>
            </div>
            {f?.slowest_stage ? (
              <div>
                <dt className="text-muted">Slowest stage</dt>
                <dd className="font-bold">{f.slowest_stage}</dd>
              </div>
            ) : null}
          </dl>
        </div>
      </QueryState>
    </Panel>
  );
}
