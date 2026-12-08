'use client';

import { useEffect, useMemo, useState } from 'react';
import { Input, SearchableSelect, Select, Textarea, useToast } from '@/components/ui';
import { FormDialog } from '@/components/employee/selfservice/Dialogs';
import { SField, errProps } from '@/components/employee/selfservice/SField';
import { errorMessage, isApiError } from '@/lib/errors';
import { useCatalogue } from '@/features/learning/hooks';
import { usePerformance } from '@/features/performance/me-hooks';
import { goalBody, usePlanActions, type PlanScope } from '@/features/career/hooks';
import { GOAL_STATUS_OPTIONS, goalForm, type Goal } from '@/features/career/schemas';

export interface GoalDialogProps {
  open: boolean;
  onClose: () => void;
  scope: PlanScope;
  /** Goal being edited (employee only). `null` adds a new one. */
  goal: Goal | null;
}

/** Add or edit a plan goal. A manager proposing a goal gets the same form without status and performance link. */
export default function GoalDialog({ open, onClose, scope, goal }: GoalDialogProps) {
  const manager = scope.kind === 'team';
  const toast = useToast();
  const { saveGoal } = usePlanActions(scope);
  const courses = useCatalogue();
  const perf = usePerformance();
  const [v, setV] = useState({ title: '', description: '', target_date: '', status: 'not_started', course_id: '', perf_goal_id: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setV({
      title: goal?.title ?? '',
      description: goal?.description ?? '',
      target_date: goal?.targetDate?.slice(0, 10) ?? '',
      status: goal?.status ?? 'not_started',
      course_id: goal?.course?.id ?? '',
      perf_goal_id: goal?.perfGoal?.id ?? '',
    });
    setErrors({});
    setFormError(null);
  }, [open, goal]);

  const courseOptions = useMemo(
    () => (courses.data ?? []).map((c) => ({ value: c.id, label: c.title, hint: c.enrolled ? `${Math.round(c.progress)}%` : undefined })),
    [courses.data],
  );
  const perfOptions = useMemo(
    () => (perf.data?.goals ?? []).map((g) => ({ value: g.id, label: g.title })),
    [perf.data],
  );
  const set = (k: keyof typeof v) => (x: string) => setV((s) => ({ ...s, [k]: x }));

  function submit() {
    const p = goalForm.safeParse(v);
    if (!p.success) {
      const out: Record<string, string> = {};
      for (const i of p.error.issues) out[String(i.path[0])] ??= i.message;
      return setErrors(out);
    }
    setErrors({});
    const body = goalBody({ ...p.data, ...(goal && !manager ? {} : { status: '' }) });
    saveGoal.mutate(
      { id: goal?.id, body: manager ? { ...body, perf_goal_id: null } : body },
      {
        onSuccess: () => {
          toast.success(goal ? 'Goal saved' : manager ? 'Goal proposed' : 'Goal added');
          onClose();
        },
        onError: (e) => {
          if (isApiError(e)) setErrors(e.fieldErrors);
          setFormError(errorMessage(e));
        },
      },
    );
  }

  return (
    <FormDialog
      name="career-goal"
      open={open}
      title={goal ? 'Edit goal' : manager ? 'Propose a goal' : 'Add a goal'}
      description={manager ? 'The goal is agreed on your side. Your report can comment on it.' : 'Your manager will see this goal and can agree to it.'}
      onClose={onClose}
      onSubmit={submit}
      submitLabel={goal ? 'Save goal' : manager ? 'Propose goal' : 'Add goal'}
      loading={saveGoal.isPending}
      error={formError}
    >
      <SField name="title" label="Goal" required error={errors.title}>
        <Input data-testid="field-title" value={v.title} onChange={(e) => set('title')(e.target.value)} {...errProps('title', errors.title)} />
      </SField>
      <SField name="description" label="What does done look like?" error={errors.description}>
        <Textarea data-testid="field-description" rows={3} value={v.description} onChange={(e) => set('description')(e.target.value)} {...errProps('description', errors.description)} />
      </SField>
      <div className="grid gap-4 sm:grid-cols-2">
        <SField name="target_date" label="Target date" error={errors.target_date}>
          <Input type="date" data-testid="field-target_date" value={v.target_date} onChange={(e) => set('target_date')(e.target.value)} {...errProps('target_date', errors.target_date)} />
        </SField>
        {goal && !manager ? (
          <SField name="status" label="Status" error={errors.status}>
            <Select data-testid="field-status" value={v.status} onChange={(e) => set('status')(e.target.value)}>
              {GOAL_STATUS_OPTIONS.map((o) => (
                <option key={o.value} value={o.value}>
                  {o.label}
                </option>
              ))}
            </Select>
          </SField>
        ) : null}
      </div>
      <SField name="course_id" label="Course from the library" hint="Optional. Your progress shows on the goal." error={errors.course_id}>
        <SearchableSelect
          name="course_id"
          data-testid="field-course"
          aria-label="Course from the library"
          options={courseOptions}
          value={v.course_id}
          onChange={set('course_id')}
          emptyLabel="No course"
          placeholder="Choose a course"
          noResultsLabel="No matching course"
          loading={courses.isLoading}
        />
      </SField>
      {!manager ? (
        <SField name="perf_goal_id" label="Performance goal" hint="Optional. Link a goal from your performance page." error={errors.perf_goal_id}>
          <SearchableSelect
            name="perf_goal_id"
            data-testid="field-perf-goal"
            aria-label="Performance goal"
            options={perfOptions}
            value={v.perf_goal_id}
            onChange={set('perf_goal_id')}
            emptyLabel="No linked goal"
            placeholder="Choose a goal"
            noResultsLabel="No matching goal"
            loading={perf.isLoading}
          />
        </SField>
      ) : null}
    </FormDialog>
  );
}
