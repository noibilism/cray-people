'use client';

import { useState } from 'react';
import { Button, Chip, EmptyState, PageHeader, Panel } from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { CareerDetail } from '@/components/career/CareerDetail';
import { READINESS_NOTE, ReadinessChip } from '@/components/career/Readiness';
import { useCheckins, useTeamCareer, useTeamMemberCareer } from '@/features/career/hooks';
import { checkinStatusView, planStatusLabel, type TeamMember } from '@/features/career/schemas';

function Person({ id, name, onBack }: { id: string; name: string; onBack: () => void }) {
  const q = useTeamMemberCareer(id);
  return (
    <div data-testid="team-career-person" className="space-y-4">
      <Button variant="ghost" size="sm" icon="chevronLeft" data-testid="btn-back" onClick={onBack}>
        Back to my team
      </Button>
      <Async query={q} rows={5}>
        {(c) => <CareerDetail career={c} viewer="manager" employeeId={id} name={c.name || name} />}
      </Async>
    </div>
  );
}

/** The report's current check-in. Uses the list row if the API sends it, else asks for that person's check-ins. */
function CheckinChip({ m }: { m: TeamMember }) {
  const q = useCheckins({ kind: 'team', employeeId: m.id }, m.checkinStatus === null && !m.checkinKnown);
  const status = m.checkinStatus ?? q.data?.[0]?.status ?? null;
  if (!status) return <span data-testid="team-checkin" className="text-[13px] text-muted">Check-in: {m.checkinKnown ? 'None' : q.isError ? 'Unavailable' : q.isLoading ? '...' : 'None'}</span>;
  const v = checkinStatusView(status, 'manager');
  return (
    <Chip kind={v.kind} data-testid="team-checkin">
      Check-in: {v.label}
    </Chip>
  );
}

function Row({ m, onOpen }: { m: TeamMember; onOpen: (m: TeamMember) => void }) {
  return (
    <li data-testid="row-team-career" className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3.5">
      <div className="min-w-0 flex-1 basis-48">
        <p className="break-words text-sm font-extrabold">{m.name}</p>
        <p className="text-[13px] text-muted">{[m.level, m.grade && `Grade ${m.grade}`].filter(Boolean).join(' · ') || 'No level set'}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-[13px]">
        <Chip kind={m.planStatus ? 'info' : 'neutral'} data-testid="team-plan-status">
          Plan: {planStatusLabel(m.planStatus)}
        </Chip>
        {m.planOverdue ? (
          <Chip kind="bad" data-testid="team-plan-overdue">
            Plan overdue
          </Chip>
        ) : null}
        <CheckinChip m={m} />
        <span data-testid="team-goals" className="text-muted">
          {m.goalsDone} of {m.goalsTotal} goals done
        </span>
      </div>
      <div className="basis-full sm:basis-auto">
        <ReadinessChip readiness={m.readiness} />
      </div>
      <Button size="sm" variant="outline" data-testid="btn-open-person" aria-label={`Open ${m.name}`} onClick={() => onOpen(m)}>
        Open
      </Button>
    </li>
  );
}

export function TeamCareerView({ embedded = false }: { embedded?: boolean }) {
  const q = useTeamCareer();
  const [open, setOpen] = useState<{ id: string; name: string } | null>(null);
  return (
    <div data-testid="page-team-career" className="space-y-5">
      {embedded ? null : (
        <PageHeader title="My team" description="Career levels, plans and goals for the people who report to you." />
      )}
      {open ? (
        <Person id={open.id} name={open.name} onBack={() => setOpen(null)} />
      ) : (
        <Panel title="Your reports" description={READINESS_NOTE}>
          <Async query={q} rows={4}>
            {(rows) =>
              rows.length === 0 ? (
                <EmptyState icon="people" title="No reports to show" description="People who report to you appear here once HR sets their level." />
              ) : (
                <ul data-testid="list-team-career" className="divide-y divide-soft">
                  {rows.map((m) => (
                    <Row key={m.id} m={m} onOpen={(x) => setOpen({ id: x.id, name: x.name })} />
                  ))}
                </ul>
              )
            }
          </Async>
        </Panel>
      )}
    </div>
  );
}
