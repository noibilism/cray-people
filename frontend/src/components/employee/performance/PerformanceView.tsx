'use client';

import { useEffect, useState } from 'react';
import {
  Button,
  Chip,
  EmptyState,
  Input,
  PageHeader,
  Panel,
  Person,
  Progress,
  Select,
  Textarea,
  useToast,
} from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { FormDialog } from '@/components/employee/selfservice/Dialogs';
import { SField, errProps } from '@/components/employee/selfservice/SField';
import { TabBar, TabPanel } from '@/components/employee/selfservice/TabBar';
import { useIsManager } from '@/features/selfservice/hooks';
import {
  resolvePerson,
  useDirectorySearch,
  useFeedback,
  useGiveFeedback,
  useManagerReview,
  usePerformance,
  useSaveGoal,
  useSelfReview,
  useTeamReviews,
} from '@/features/performance/me-hooks';
import {
  GOAL_STATUS,
  feedbackFormSchema,
  goalFormSchema,
  managerReviewSchema,
  selfReviewSchema,
  type Goal,
  type PerformanceData,
  type TeamReview,
} from '@/features/performance/me-schemas';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate, formatNumber, formatRelative } from '@/lib/format';

const issues = (p: { error: { issues: { path: PropertyKey[]; message: string }[] } }) => {
  const out: Record<string, string> = {};
  for (const i of p.error.issues) out[String(i.path[0])] ??= i.message;
  return out;
};

export function PerformanceView() {
  const [tab, setTab] = useState('mine');
  const isManager = useIsManager('/team/reviews', 'performance');
  const q = usePerformance();
  const [goalOpen, setGoalOpen] = useState(false);
  const [editing, setEditing] = useState<Goal | null>(null);
  const [fbOpen, setFbOpen] = useState(false);
  const [selfOpen, setSelfOpen] = useState(false);
  const tabs = [
    { id: 'mine', label: 'My performance' },
    ...(isManager ? [{ id: 'team-reviews', label: 'Team reviews' }] : []),
  ];

  return (
    <div data-testid="page-performance" className="space-y-5">
      <PageHeader title="My performance" description="Your reviews, goals and feedback." />
      <TabBar tabs={tabs} active={tab} onChange={setTab} label="Performance sections" />
      <TabPanel id="mine" active={tab}>
        <Async query={q} rows={5}>
          {(p) => (
            <div className="grid gap-5 lg:grid-cols-[1fr_360px]">
              <div className="min-w-0 space-y-5">
                <Panel
                  title="My goals"
                  description={p.cycle?.name}
                  actions={
                    <Button
                      size="sm"
                      icon="plus"
                      data-testid="btn-add-goal"
                      onClick={() => setGoalOpen(true)}
                    >
                      Add goal
                    </Button>
                  }
                >
                  {p.goals.length === 0 ? (
                    <EmptyState
                      icon="flag"
                      title="No goals yet"
                      description="Add two or three goals your manager can see."
                    />
                  ) : (
                    <ul data-testid="list-goals" className="divide-y divide-soft">
                      {p.goals.map((g) => {
                        const st = GOAL_STATUS[g.status] ?? {
                          label: g.status.replace(/_/g, ' '),
                          kind: 'info' as const,
                        };
                        const pct = g.target ? Math.min(100, (g.progress / g.target) * 100) : g.progress;
                        return (
                          <li key={g.id} data-testid="row-goals" className="py-3">
                            <div className="flex flex-wrap items-start justify-between gap-2">
                              <div className="min-w-0">
                                <p className="break-words text-sm font-bold">{g.title}</p>
                                <p className="text-[13px] text-muted">
                                  {g.linkedTo ? `Linked to company goal: ${g.linkedTo}. ` : ''}
                                  {g.dueDate ? `Due ${formatDate(g.dueDate)}` : ''}
                                </p>
                              </div>
                              <div className="flex items-center gap-2">
                                <Chip kind={st.kind}>{st.label}</Chip>
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  data-testid="btn-edit"
                                  aria-label={`Update ${g.title}`}
                                  onClick={() => setEditing(g)}
                                >
                                  Update
                                </Button>
                              </div>
                            </div>
                            <div className="mt-2 flex items-center gap-3">
                              <Progress value={pct} label={`Progress on ${g.title}`} />
                              <span className="w-24 flex-none text-right text-xs tabular-nums text-muted">
                                {g.target
                                  ? `${formatNumber(g.progress)} / ${formatNumber(g.target)}${g.unit ? ` ${g.unit}` : ''}`
                                  : `${Math.round(pct)}%`}
                              </span>
                            </div>
                          </li>
                        );
                      })}
                    </ul>
                  )}
                </Panel>
                <FeedbackPanel onGive={() => setFbOpen(true)} />
              </div>
              <ReviewGuide p={p} onStart={() => setSelfOpen(true)} />
            </div>
          )}
        </Async>
      </TabPanel>
      <TabPanel id="team-reviews" active={tab}>
        <TeamReviews />
      </TabPanel>
      <GoalDialog
        open={goalOpen || editing !== null}
        goal={editing}
        onClose={() => {
          setGoalOpen(false);
          setEditing(null);
        }}
      />
      <FeedbackDialog open={fbOpen} onClose={() => setFbOpen(false)} />
      <SelfReviewDialog
        open={selfOpen}
        reviewId={q.data?.review?.id ?? null}
        onClose={() => setSelfOpen(false)}
      />
    </div>
  );
}

function ReviewGuide({ p, onStart }: { p: PerformanceData; onStart: () => void }) {
  const r = p.review;
  const submitted =
    Boolean(r?.selfSubmittedAt) ||
    ['self_submitted', 'manager_review', 'submitted', 'complete', 'completed'].includes(r?.status ?? '');
  const due = r?.selfDue ?? p.cycle?.selfDue ?? null;
  const steps = p.cycle?.steps.length
    ? p.cycle.steps
    : [
        {
          label: 'Self review',
          date: due ? `Open until ${formatDate(due)}` : null,
          state: submitted ? 'done' : 'current',
        },
        { label: 'Peer feedback', date: null, state: null },
        { label: 'Manager review', date: null, state: null },
        { label: 'Calibration', date: null, state: null },
        { label: 'Results', date: null, state: null },
      ];
  return (
    <Panel title={p.cycle?.name ?? 'Review cycle'} description="Review guide">
      <p
        data-testid="review-status"
        className="mb-3 rounded-ctl bg-tint px-3 py-2 text-[13px] font-bold text-royal"
      >
        {!p.cycle
          ? 'No review cycle is open right now.'
          : !r
            ? 'Your review has not started yet.'
            : submitted
              ? 'Self review submitted. Waiting for your manager.'
              : due
                ? `Self review due ${formatDate(due)}`
                : 'Self review open'}
      </p>
      <ol className="space-y-3">
        {steps.map((s, i) => (
          <li key={`${s.label}-${i}`} className="flex items-center justify-between gap-3 text-sm">
            <span className={s.state === 'current' ? 'font-extrabold' : 'font-semibold'}>{s.label}</span>
            <span className="text-[13px] text-muted">{s.state === 'done' ? 'Done' : (s.date ?? '')}</span>
          </li>
        ))}
      </ol>
      {r && !submitted ? (
        <Button className="mt-4 w-full" data-testid="btn-start-self-review" onClick={onStart}>
          Start self review
        </Button>
      ) : null}
    </Panel>
  );
}

function FeedbackPanel({ onGive }: { onGive: () => void }) {
  const q = useFeedback();
  return (
    <Panel
      title="Recent feedback"
      actions={
        <Button size="sm" variant="outline" data-testid="btn-give-feedback" onClick={onGive}>
          Give feedback
        </Button>
      }
    >
      <Async query={q} rows={2}>
        {(f) =>
          f.received.length === 0 ? (
            <EmptyState
              icon="star"
              title="No feedback yet"
              description="Notes from colleagues appear here."
            />
          ) : (
            <ul className="space-y-4" data-testid="list-feedback">
              {f.received.map((i) => (
                <li key={i.id}>
                  <Person name={i.from ?? 'A colleague'} sub={i.at ? formatRelative(i.at) : null} size={32} />
                  <p className="mt-1.5 break-words pl-11 text-sm">{i.message}</p>
                </li>
              ))}
            </ul>
          )
        }
      </Async>
    </Panel>
  );
}

function GoalDialog({ open, goal, onClose }: { open: boolean; goal: Goal | null; onClose: () => void }) {
  const toast = useToast();
  const save = useSaveGoal();
  const [title, setTitle] = useState('');
  const [target, setTarget] = useState('');
  const [due, setDue] = useState('');
  const [desc, setDesc] = useState('');
  const [progress, setProgress] = useState('');
  const [status, setStatus] = useState('on_track');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (!open) return;
    setTitle(goal?.title ?? '');
    setTarget(goal?.target != null ? String(goal.target) : '');
    setDue(goal?.dueDate?.slice(0, 10) ?? '');
    setDesc(goal?.description ?? '');
    setProgress(goal ? String(goal.progress) : '');
    setStatus(goal?.status ?? 'on_track');
    setErrors({});
    setFormError(null);
  }, [open, goal]);
  return (
    <FormDialog
      name="goal"
      open={open}
      title={goal ? 'Update goal' : 'Add a goal'}
      onClose={onClose}
      submitLabel={goal ? 'Save goal' : 'Add goal'}
      loading={save.isPending}
      error={formError}
      onSubmit={() => {
        const p = goalFormSchema.safeParse({ title, target, due_date: due, description: desc });
        const out = p.success ? {} : issues(p);
        if (goal && progress && !/^\d+(\.\d+)?$/.test(progress)) out.progress = 'Progress must be a number';
        if (!p.success || Object.keys(out).length) return setErrors(out);
        setErrors({});
        const body: Record<string, unknown> = { title: p.data.title };
        if (p.data.target) body.target = Number(p.data.target);
        if (p.data.due_date) body.due_date = p.data.due_date;
        if (p.data.description) body.description = p.data.description;
        if (goal) {
          if (progress) body.progress = Number(progress);
          body.status = status;
        }
        save.mutate(
          { id: goal?.id, body },
          {
            onSuccess: () => {
              toast.success(goal ? 'Goal updated' : 'Goal added');
              onClose();
            },
            onError: (e) => {
              if (isApiError(e)) setErrors(e.fieldErrors);
              setFormError(errorMessage(e));
            },
          },
        );
      }}
    >
      <SField name="title" label="Goal" error={errors.title} required>
        <Input
          data-testid="field-title"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          {...errProps('title', errors.title)}
        />
      </SField>
      <div className="grid gap-4 sm:grid-cols-2">
        <SField
          name="target"
          label="Target"
          hint="A number to measure against, such as 100."
          error={errors.target}
        >
          <Input
            inputMode="decimal"
            data-testid="field-target"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            {...errProps('target', errors.target)}
          />
        </SField>
        <SField name="due_date" label="Due date" error={errors.due_date}>
          <Input
            type="date"
            data-testid="field-due_date"
            value={due}
            onChange={(e) => setDue(e.target.value)}
            {...errProps('due_date', errors.due_date)}
          />
        </SField>
      </div>
      {goal ? (
        <div className="grid gap-4 sm:grid-cols-2">
          <SField name="progress" label="Progress so far" error={errors.progress}>
            <Input
              inputMode="decimal"
              data-testid="field-progress"
              value={progress}
              onChange={(e) => setProgress(e.target.value)}
              {...errProps('progress', errors.progress)}
            />
          </SField>
          <SField name="status" label="Status">
            <Select data-testid="field-status" value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="on_track">On track</option>
              <option value="at_risk">At risk</option>
              <option value="off_track">Off track</option>
              <option value="done">Done</option>
            </Select>
          </SField>
        </div>
      ) : null}
      <SField name="description" label="Notes" error={errors.description}>
        <Textarea
          data-testid="field-description"
          rows={3}
          value={desc}
          onChange={(e) => setDesc(e.target.value)}
          {...errProps('description', errors.description)}
        />
      </SField>
    </FormDialog>
  );
}

function FeedbackDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const give = useGiveFeedback();
  const [to, setTo] = useState('');
  const [message, setMessage] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const suggestions = useDirectorySearch(to);
  useEffect(() => {
    if (open) {
      setTo('');
      setMessage('');
      setErrors({});
      setFormError(null);
    }
  }, [open]);
  return (
    <FormDialog
      name="feedback"
      open={open}
      title="Give feedback"
      description="Specific and kind is the most useful."
      onClose={onClose}
      submitLabel="Send feedback"
      loading={give.isPending || busy}
      error={formError}
      onSubmit={async () => {
        setFormError(null);
        const p = feedbackFormSchema.safeParse({ to, message });
        if (!p.success) return setErrors(issues(p));
        setErrors({});
        setBusy(true);
        try {
          const person = await resolvePerson(p.data.to);
          if (!person) {
            setErrors({ to: 'No colleague found with that name.' });
            return;
          }
          give.mutate(
            { to: person.id, to_employee_id: person.id, message: p.data.message },
            {
              onSuccess: () => {
                toast.success('Feedback sent', `${person.name} will see it.`);
                onClose();
              },
              onError: (e) => {
                if (isApiError(e)) setErrors(e.fieldErrors);
                setFormError(errorMessage(e));
              },
            },
          );
        } catch (e) {
          setFormError(errorMessage(e));
        } finally {
          setBusy(false);
        }
      }}
    >
      <SField name="to" label="To" error={errors.to} required>
        <Input
          data-testid="field-to"
          list="feedback-people"
          autoComplete="off"
          placeholder="Start typing a name"
          value={to}
          onChange={(e) => setTo(e.target.value)}
          {...errProps('to', errors.to)}
        />
        <datalist id="feedback-people">
          {(suggestions.data ?? []).map((s) => (
            <option key={s.id} value={s.name} />
          ))}
        </datalist>
      </SField>
      <SField name="message" label="Your feedback" error={errors.message} required>
        <Textarea
          data-testid="field-message"
          rows={4}
          value={message}
          onChange={(e) => setMessage(e.target.value)}
          {...errProps('message', errors.message)}
        />
      </SField>
    </FormDialog>
  );
}

function SelfReviewDialog({
  open,
  reviewId,
  onClose,
}: {
  open: boolean;
  reviewId: string | null;
  onClose: () => void;
}) {
  const toast = useToast();
  const submit = useSelfReview();
  const [summary, setSummary] = useState('');
  const [strengths, setStrengths] = useState('');
  const [improvements, setImprovements] = useState('');
  const [rating, setRating] = useState<'' | '1' | '2' | '3' | '4' | '5'>('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (open) {
      setSummary('');
      setStrengths('');
      setImprovements('');
      setRating('');
      setErrors({});
      setFormError(null);
    }
  }, [open]);
  return (
    <FormDialog
      name="self-review"
      open={open && reviewId !== null}
      title="Self review"
      description="Your manager sees this once you submit."
      onClose={onClose}
      submitLabel="Submit self review"
      loading={submit.isPending}
      error={formError}
      onSubmit={() => {
        if (!reviewId) return;
        const p = selfReviewSchema.safeParse({ summary, strengths, improvements, rating });
        if (!p.success) return setErrors(issues(p));
        setErrors({});
        submit.mutate(
          {
            id: reviewId,
            body: {
              summary: p.data.summary,
              strengths: p.data.strengths,
              improvements: p.data.improvements,
              ...(p.data.rating ? { rating: Number(p.data.rating) } : {}),
            },
          },
          {
            onSuccess: () => {
              toast.success('Self review submitted');
              onClose();
            },
            onError: (e) => {
              if (isApiError(e)) setErrors(e.fieldErrors);
              setFormError(errorMessage(e));
            },
          },
        );
      }}
    >
      <SField name="summary" label="How did this half go?" error={errors.summary} required>
        <Textarea
          data-testid="field-summary"
          rows={4}
          value={summary}
          onChange={(e) => setSummary(e.target.value)}
          {...errProps('summary', errors.summary)}
        />
      </SField>
      <SField name="strengths" label="What went well" error={errors.strengths}>
        <Textarea
          data-testid="field-strengths"
          rows={3}
          value={strengths}
          onChange={(e) => setStrengths(e.target.value)}
        />
      </SField>
      <SField name="improvements" label="What to improve" error={errors.improvements}>
        <Textarea
          data-testid="field-improvements"
          rows={3}
          value={improvements}
          onChange={(e) => setImprovements(e.target.value)}
        />
      </SField>
      <SField
        name="rating"
        label="Your own rating"
        hint="Optional. 1 is below expectations, 5 is outstanding."
        error={errors.rating}
      >
        <Select
          data-testid="field-rating"
          value={rating}
          onChange={(e) => setRating(e.target.value as typeof rating)}
        >
          <option value="">No rating</option>
          {[1, 2, 3, 4, 5].map((n) => (
            <option key={n} value={String(n)}>
              {n}
            </option>
          ))}
        </Select>
      </SField>
    </FormDialog>
  );
}

function TeamReviews() {
  const q = useTeamReviews(true);
  const [target, setTarget] = useState<TeamReview | null>(null);
  return (
    <Panel title="Team reviews" description="Reviews waiting for your assessment.">
      <Async query={q}>
        {(rows) =>
          rows.length === 0 ? (
            <EmptyState icon="check" title="No reviews waiting" />
          ) : (
            <ul data-testid="list-team-reviews" className="divide-y divide-soft">
              {rows.map((r) => (
                <li
                  key={r.id}
                  data-testid="row-team-reviews"
                  className="flex flex-wrap items-center justify-between gap-3 py-3"
                >
                  <div className="min-w-0">
                    <p className="text-sm font-bold">{r.employee}</p>
                    {r.selfSummary ? (
                      <p className="line-clamp-2 text-[13px] text-muted">{r.selfSummary}</p>
                    ) : null}
                  </div>
                  <div className="flex items-center gap-2">
                    <Chip kind={r.status === 'complete' || r.status === 'completed' ? 'good' : 'warn'}>
                      {r.status.replace(/_/g, ' ')}
                    </Chip>
                    <Button size="sm" data-testid="btn-review" onClick={() => setTarget(r)}>
                      Review
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )
        }
      </Async>
      <ManagerDialog review={target} onClose={() => setTarget(null)} />
    </Panel>
  );
}

function ManagerDialog({ review, onClose }: { review: TeamReview | null; onClose: () => void }) {
  const toast = useToast();
  const m = useManagerReview();
  const [rating, setRating] = useState('');
  const [comment, setComment] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (review) {
      setRating('');
      setComment('');
      setErrors({});
      setFormError(null);
    }
  }, [review]);
  return (
    <FormDialog
      name="manager-review"
      open={review !== null}
      title={review ? `Review ${review.employee}` : 'Review'}
      onClose={onClose}
      submitLabel="Submit review"
      loading={m.isPending}
      error={formError}
      onSubmit={() => {
        if (!review) return;
        const p = managerReviewSchema.safeParse({ rating, comment });
        if (!p.success) return setErrors(issues(p));
        setErrors({});
        m.mutate(
          { id: review.id, body: { rating: Number(p.data.rating), comment: p.data.comment } },
          {
            onSuccess: () => {
              toast.success('Review submitted');
              onClose();
            },
            onError: (e) => setFormError(errorMessage(e)),
          },
        );
      }}
    >
      {review?.selfSummary ? (
        <p className="rounded-ctl bg-page p-3 text-[13px]">{review.selfSummary}</p>
      ) : null}
      <SField name="rating" label="Rating" error={errors.rating} required>
        <Select
          data-testid="field-rating"
          value={rating}
          onChange={(e) => setRating(e.target.value)}
          {...errProps('rating', errors.rating)}
        >
          <option value="">Choose</option>
          {[1, 2, 3, 4, 5].map((n) => (
            <option key={n} value={String(n)}>
              {n}
            </option>
          ))}
        </Select>
      </SField>
      <SField name="comment" label="Assessment" error={errors.comment} required>
        <Textarea
          data-testid="field-comment"
          rows={4}
          value={comment}
          onChange={(e) => setComment(e.target.value)}
          {...errProps('comment', errors.comment)}
        />
      </SField>
    </FormDialog>
  );
}
