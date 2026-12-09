'use client';

import { useState } from 'react';
import { Button, Chip, EmptyState, Panel, Progress, Textarea, useToast } from '@/components/ui';
import { ConfirmDialog } from '@/components/employee/selfservice/Dialogs';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatRelative } from '@/lib/format';
import { usePlanActions, type PlanScope } from '@/features/career/hooks';
import { GOAL_STATUS, MAX_GOALS, commentForm, planStatusLabel, type Goal, type Plan } from '@/features/career/schemas';
import { GoalDialog } from './GoalDialog.lazy';

export type Viewer = 'employee' | 'manager' | 'hr';

function agreement(g: Goal, viewer: Viewer): { label: string; kind: 'good' | 'warn' | 'info' } {
  if (viewer === 'employee')
    return g.agreed ? { label: 'Agreed by your manager', kind: 'good' } : { label: 'Waiting for your manager', kind: 'warn' };
  if (viewer === 'manager') {
    if (g.proposedBy === 'manager') return { label: 'Proposed by you', kind: 'info' };
    return g.agreed ? { label: 'Agreed by you', kind: 'good' } : { label: 'Waiting for you', kind: 'warn' };
  }
  return g.agreed ? { label: 'Agreed by manager', kind: 'good' } : { label: 'Waiting for manager', kind: 'warn' };
}

function Comments({ goal, scope, readOnly }: { goal: Goal; scope: PlanScope; readOnly: boolean }) {
  const { comment } = usePlanActions(scope);
  const [open, setOpen] = useState(false);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  function post() {
    const p = commentForm.safeParse({ body: text });
    if (!p.success) return setError(p.error.issues[0]?.message ?? 'Write a comment first');
    setError('');
    comment.mutate(
      { id: goal.id, body: p.data.body },
      { onSuccess: () => setText(''), onError: (e) => setError(errorMessage(e)) },
    );
  }
  return (
    <div className="mt-3">
      <button
        type="button"
        data-testid="btn-comments"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="min-h-9 text-[13px] font-bold text-royal hover:underline"
      >
        {open ? 'Hide comments' : `Comments (${goal.comments.length})`}
      </button>
      {open ? (
        <div className="mt-2 space-y-3" data-testid="goal-comments">
          {goal.comments.length === 0 ? <p className="text-[13px] text-muted">No comments yet.</p> : null}
          <ul className="space-y-2">
            {goal.comments.map((c) => (
              <li key={c.id} data-testid="comment" className="rounded-ctl bg-page px-3 py-2">
                <p className="text-xs font-bold">
                  {c.author}
                  {c.at ? <span className="ml-2 font-normal text-muted">{formatRelative(c.at)}</span> : null}
                </p>
                <p className="mt-0.5 break-words text-sm">{c.body}</p>
              </li>
            ))}
          </ul>
          {readOnly ? null : (
            <div className="space-y-2">
              <label htmlFor={`cm-${goal.id}`} className="sr-only">
                Add a comment on {goal.title}
              </label>
              <Textarea
                id={`cm-${goal.id}`}
                data-testid="field-comment"
                rows={2}
                value={text}
                onChange={(e) => setText(e.target.value)}
                aria-invalid={error ? true : undefined}
                placeholder="Write a comment"
              />
              {error ? (
                <p role="alert" data-testid="error-comment" className="text-xs font-semibold text-bad">
                  {error}
                </p>
              ) : null}
              <Button size="sm" variant="outline" data-testid="btn-post-comment" loading={comment.isPending} onClick={post}>
                Post comment
              </Button>
            </div>
          )}
        </div>
      ) : null}
    </div>
  );
}

function GoalCard({
  goal,
  viewer,
  scope,
  onEdit,
  onRemove,
}: {
  goal: Goal;
  viewer: Viewer;
  scope: PlanScope;
  onEdit: (g: Goal) => void;
  onRemove: (g: Goal) => void;
}) {
  const { agreeGoal } = usePlanActions(scope);
  const toast = useToast();
  const st = (GOAL_STATUS as Record<string, { label: string; kind: 'neutral' | 'info' | 'good' }>)[goal.status] ?? {
    label: goal.status.replace(/_/g, ' '),
    kind: 'info' as const,
  };
  const ag = agreement(goal, viewer);
  return (
    <li data-testid="row-career-goal" className="py-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1 basis-56">
          <p className="break-words text-[15px] font-extrabold">{goal.title}</p>
          {goal.description ? <p className="mt-0.5 break-words text-sm text-muted">{goal.description}</p> : null}
          {goal.targetDate ? <p className="mt-0.5 text-[13px] text-muted">Target {formatDate(goal.targetDate)}</p> : null}
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <Chip kind={st.kind} data-testid="goal-status">{st.label}</Chip>
          <Chip kind={ag.kind} data-testid="goal-agreement">{ag.label}</Chip>
        </div>
      </div>
      {goal.course ? (
        <div data-testid="goal-course" className="mt-3 rounded-ctl border border-line px-3 py-2">
          <p className="text-[13px] font-bold">Course: {goal.course.title}</p>
          <div className="mt-1.5 flex items-center gap-3">
            <Progress value={goal.course.progress} label={`Progress on ${goal.course.title}`} />
            <span className="w-10 flex-none text-right text-xs tabular-nums text-muted">{Math.round(goal.course.progress)}%</span>
          </div>
        </div>
      ) : null}
      {goal.perfGoal ? (
        <p data-testid="goal-perf" className="mt-2 text-[13px] text-muted">
          Linked performance goal: <span className="font-bold text-navy">{goal.perfGoal.title}</span>
        </p>
      ) : null}
      <div className="mt-2 flex flex-wrap items-center gap-2">
        {viewer === 'manager' && goal.proposedBy === 'employee' && !goal.agreed ? (
          <Button
            size="sm"
            data-testid="btn-agree"
            loading={agreeGoal.isPending && agreeGoal.variables === goal.id}
            onClick={() =>
              agreeGoal.mutate(goal.id, {
                onSuccess: () => toast.success('Goal agreed', goal.title),
                onError: (e) => toast.error('Could not agree to the goal', errorMessage(e)),
              })
            }
          >
            Agree to this goal
          </Button>
        ) : null}
        {viewer === 'employee' ? (
          <>
            <Button size="sm" variant="outline" data-testid="btn-edit-goal" aria-label={`Edit ${goal.title}`} onClick={() => onEdit(goal)}>
              Edit
            </Button>
            {goal.agreed ? null : (
              <Button size="sm" variant="ghost" data-testid="btn-remove-goal" aria-label={`Remove ${goal.title}`} onClick={() => onRemove(goal)}>
                Remove
              </Button>
            )}
          </>
        ) : null}
      </div>
      <Comments goal={goal} scope={scope} readOnly={viewer === 'hr'} />
    </li>
  );
}

/** The development plan: employee edits, manager proposes and agrees, HR reads. */
export function PlanSection({ plan, viewer, scope }: { plan: Plan | null; viewer: Viewer; scope: PlanScope }) {
  const toast = useToast();
  const { createPlan, removeGoal, activatePlan } = usePlanActions(scope);
  const [dialog, setDialog] = useState<{ open: boolean; goal: Goal | null }>({ open: false, goal: null });
  const [removing, setRemoving] = useState<Goal | null>(null);
  const limit = plan?.goalLimit ?? MAX_GOALS;
  const atCap = plan ? !plan.canAddGoal || plan.goals.length >= limit : false;
  const canAdd = viewer !== 'hr' && (viewer === 'manager' || plan !== null);
  const title = viewer === 'employee' ? 'Your development plan' : 'Development plan';

  return (
    <Panel
      title={title}
      description={plan ? `${planStatusLabel(plan.status)}. Up to ${limit} goals.` : `Up to ${limit} goals.`}
      actions={
        canAdd ? (
          <Button
            size="sm"
            icon="plus"
            data-testid="btn-add-career-goal"
            disabled={atCap}
            onClick={() => setDialog({ open: true, goal: null })}
          >
            {viewer === 'manager' ? 'Propose a goal' : 'Add goal'}
          </Button>
        ) : null
      }
    >
      <div data-testid="plan-section">
        {atCap && canAdd ? (
          <p data-testid="goal-cap" role="status" className="mb-3 rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn">
            {viewer === 'manager'
              ? `A plan holds up to ${limit} goals. Ask them to finish or remove one first.`
              : `You can have up to ${limit} goals at a time. Finish or remove one to add another.`}
          </p>
        ) : null}
        {plan?.status === 'draft' && viewer === 'employee' ? (
          <div data-testid="plan-draft" className="mb-3 flex flex-wrap items-center justify-between gap-3 rounded-ctl bg-tint px-3 py-2.5">
            <p className="min-w-0 flex-1 basis-56 text-[13px] font-semibold text-royal">
              Your plan is a draft. Quarterly check-ins with your manager start once it is active.
            </p>
            <Button
              size="sm"
              data-testid="btn-activate-plan"
              loading={activatePlan.isPending}
              onClick={() =>
                activatePlan.mutate(undefined, {
                  onSuccess: () => toast.success('Plan is active'),
                  onError: (e) => toast.error('Could not activate your plan', errorMessage(e)),
                })
              }
            >
              Activate my plan
            </Button>
          </div>
        ) : null}
        {!plan ? (
          viewer === 'employee' ? (
            <EmptyState
              icon="flag"
              title="You do not have a plan yet"
              description="A plan holds the few things you want to grow in over the next months. Start one, then add your first goal."
              action={
                <Button
                  data-testid="btn-create-plan"
                  loading={createPlan.isPending}
                  onClick={() =>
                    createPlan.mutate(undefined, {
                      onSuccess: () => toast.success('Plan started'),
                      onError: (e) => toast.error('Could not start your plan', errorMessage(e)),
                    })
                  }
                >
                  Start my plan
                </Button>
              }
            />
          ) : (
            <EmptyState icon="flag" title="No plan yet" description={viewer === 'manager' ? 'Propose a goal to start one.' : 'This person has not started a plan.'} />
          )
        ) : plan.goals.length === 0 ? (
          <EmptyState
            icon="flag"
            title="No goals yet"
            description={viewer === 'employee' ? 'Add one to three goals. Link a course if it helps.' : 'No goals on this plan yet.'}
          />
        ) : (
          <ul data-testid="list-career-goals" className="divide-y divide-soft">
            {plan.goals.map((g) => (
              <GoalCard
                key={g.id}
                goal={g}
                viewer={viewer}
                scope={scope}
                onEdit={(goal) => setDialog({ open: true, goal })}
                onRemove={setRemoving}
              />
            ))}
          </ul>
        )}
      </div>
      <GoalDialog open={dialog.open} goal={dialog.goal} scope={scope} onClose={() => setDialog((d) => ({ ...d, open: false }))} />
      <ConfirmDialog
        open={removing !== null}
        title="Remove this goal?"
        message={<>This removes {removing?.title} and its comments from your plan.</>}
        confirmLabel="Remove goal"
        danger
        loading={removeGoal.isPending}
        onClose={() => setRemoving(null)}
        onConfirm={() =>
          removing &&
          removeGoal.mutate(removing.id, {
            onSuccess: () => {
              toast.success('Goal removed');
              setRemoving(null);
            },
            onError: (e) => toast.error('Could not remove the goal', errorMessage(e)),
          })
        }
      />
    </Panel>
  );
}
