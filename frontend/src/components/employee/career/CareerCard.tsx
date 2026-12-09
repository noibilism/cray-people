'use client';

import Link from 'next/link';
import { Progress } from '@/components/ui/Progress';
import { formatDate } from '@/lib/format';
import { useCheckins, useMyCareer } from '@/features/career/hooks';
import { planDueApplies } from '@/components/career/PlanDueBanner';

/** Short "Your career" card for Home. Hidden until HR has mapped the person, and while loading or on error. */
export function CareerCard() {
  const q = useMyCareer();
  const c = q.data;
  const checkins = useCheckins({ kind: 'me' });
  const current = checkins.data?.[0];
  const checkinOpen = Boolean(current && (current.status === 'open' || current.status === 'waiting_for_employee'));
  if (!c || !c.mapped) return null;
  const goals = c.plan?.goals ?? [];
  const done = goals.filter((g) => g.status === 'done').length;
  return (
    <section data-testid="career-card" aria-label="Your career" className="rounded-card border border-line bg-white p-5 shadow-card">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <p className="text-[17px] font-extrabold">Your career</p>
          <p data-testid="career-card-level" className="mt-0.5 text-[13px] text-muted">
            {[c.level, c.grade && `Grade ${c.grade}`].filter(Boolean).join(' · ')}
          </p>
          <p data-testid="career-card-plan" className="mt-0.5 text-[13px] text-muted">
            {c.plan ? `${done} of ${goals.length} plan goals done` : 'No development plan yet'}
          </p>
          {planDueApplies(c) ? (
            <p
              data-testid={c.planOverdue ? 'career-card-overdue' : 'career-card-due'}
              className={`mt-0.5 text-[13px] font-bold ${c.planOverdue ? 'text-bad' : 'text-warn'}`}
            >
              {c.planOverdue
                ? 'Your development plan is overdue'
                : `Your development plan is due by ${formatDate(c.planDue)}`}
            </p>
          ) : null}
          {checkinOpen ? (
            <p data-testid="career-card-checkin" className="mt-0.5 text-[13px] font-bold text-royal">
              Open check-in: confirm this quarter
            </p>
          ) : null}
        </div>
        <Link
          href="/career"
          className="inline-flex h-10 items-center rounded-ctl bg-navy px-4 text-sm font-extrabold text-white hover:brightness-110"
        >
          {c.plan ? 'Open my plan' : 'Start my plan'}
        </Link>
      </div>
      {c.plan && goals.length > 0 ? <Progress value={done} max={goals.length} label="Plan goals done" className="mt-3" /> : null}
    </section>
  );
}
