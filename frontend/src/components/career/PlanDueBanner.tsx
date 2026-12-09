'use client';

import { Button, useToast } from '@/components/ui';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { usePlanActions } from '@/features/career/hooks';
import type { Career } from '@/features/career/schemas';

/** True while HR's due date applies to this person: a date is set and no goal exists on the plan yet. */
export const planDueApplies = (c: Pick<Career, 'planDue' | 'planOverdue' | 'plan'>) =>
  (c.planDue !== null || c.planOverdue) && !(c.plan && c.plan.goals.length > 0);

/** Employee banner: the plan is due by a date, or it is overdue. Gone once the plan has a goal. */
export function PlanDueBanner({ career }: { career: Career }) {
  const toast = useToast();
  const { createPlan } = usePlanActions({ kind: 'me' });
  if (!planDueApplies(career)) return null;
  const overdue = career.planOverdue;
  const date = career.planDue ? formatDate(career.planDue) : '';
  return (
    <div
      role={overdue ? 'alert' : 'status'}
      data-testid={overdue ? 'plan-overdue-banner' : 'plan-due-banner'}
      className={
        overdue
          ? 'flex flex-wrap items-center justify-between gap-3 rounded-card border border-bad bg-bad-bg px-4 py-3 text-bad'
          : 'flex flex-wrap items-center justify-between gap-3 rounded-card border border-line bg-warn-bg px-4 py-3 text-warn'
      }
    >
      <div className="min-w-0">
        <p className="text-[15px] font-extrabold">
          {overdue ? 'Your development plan is overdue' : `Your development plan is due by ${date}`}
        </p>
        <p className="text-[13px] font-semibold">
          {overdue
            ? `It was due ${date ? `by ${date}` : 'already'}. Add at least one goal to catch up.`
            : 'Add at least one goal and agree it with your manager.'}
        </p>
      </div>
      {career.plan ? null : (
        <Button
          size="sm"
          variant={overdue ? 'danger' : 'primary'}
          data-testid="btn-banner-create-plan"
          loading={createPlan.isPending}
          onClick={() =>
            createPlan.mutate(undefined, {
              onSuccess: () => toast.success('Plan started'),
              onError: (e) => toast.error('Could not start your plan', errorMessage(e)),
            })
          }
        >
          Create my plan
        </Button>
      )}
    </div>
  );
}
