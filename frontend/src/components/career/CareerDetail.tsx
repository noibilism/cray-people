'use client';

import { Chip, EmptyState, Panel } from '@/components/ui';
import { LadderStepper, NextLevelAsks } from '@/components/career/LadderView';
import { CheckinPanel } from '@/components/career/CheckinPanel';
import { PlanSection, type Viewer } from '@/components/career/PlanSection';
import { READINESS_NOTE, ReadinessChip } from '@/components/career/Readiness';
import type { Career } from '@/features/career/schemas';

/** One person's career as a manager or HR sees it: level, advisory readiness, ladder, next level and plan. */
export function CareerDetail({
  career,
  viewer,
  employeeId,
  name,
}: {
  career: Career;
  viewer: Exclude<Viewer, 'employee'>;
  employeeId: string;
  name: string;
}) {
  if (!career.mapped)
    return (
      <Panel title={name}>
        <div data-testid="career-unmapped">
          <EmptyState
            icon="star"
            title="Not on a ladder yet"
            description={
              viewer === 'hr'
                ? 'Map this person to a family and level from the People tab of Career and growth.'
                : 'HR has not set a level for this person yet.'
            }
          />
        </div>
      </Panel>
    );
  return (
    <div data-testid="career-detail" className="space-y-5">
      <Panel title={name} description={[career.family, career.grade && `Grade ${career.grade}`, career.level].filter(Boolean).join(' · ')}>
        <div className="flex flex-wrap items-start gap-3">
          {career.planOverdue ? (
            <Chip kind="bad" data-testid="plan-overdue-chip">
              Plan overdue
            </Chip>
          ) : null}
          {career.readiness ? <ReadinessChip readiness={career.readiness} expandable={false} /> : null}
          <p data-testid="readiness-note" className="min-w-0 flex-1 text-[13px] text-muted">
            {READINESS_NOTE}
          </p>
        </div>
        {career.readiness && career.readiness.reasons.length > 0 ? (
          <ul data-testid="readiness-reasons" className="mt-3 list-disc space-y-0.5 pl-5 text-sm text-muted">
            {career.readiness.reasons.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
        ) : null}
      </Panel>
      <div className="grid gap-5 lg:grid-cols-[320px_minmax(0,1fr)]">
        <LadderStepper career={career} title="Ladder" label="Levels in the ladder" />
        <NextLevelAsks career={career} />
      </div>
      <PlanSection plan={career.plan} viewer={viewer} scope={{ kind: 'team', employeeId }} />
      <CheckinPanel viewer={viewer} scope={viewer === 'hr' ? { kind: 'hr', employeeId } : { kind: 'team', employeeId }} />
    </div>
  );
}
