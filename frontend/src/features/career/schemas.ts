import { z } from 'zod';

/** Max goals on one development plan (the API enforces it too). */
export const MAX_GOALS = 4;

const str = z.string().nullish();

// ---- admin: ladders ----

export const familySchema = z
  .object({
    id: z.string(),
    name: z.string(),
    code: str,
    description: str,
    active: z.boolean().nullish(),
    sort: z.number().nullish(),
  })
  .transform((f) => ({
    id: f.id,
    name: f.name,
    code: f.code ?? '',
    description: f.description ?? '',
    active: f.active !== false,
    sort: f.sort ?? 0,
  }));
export type Family = z.infer<typeof familySchema>;

export const levelSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    rank: z.number().nullish(),
    active: z.boolean().nullish(),
    /** The one-line note for the family being viewed, when the API sends it with the level. */
    note: str,
  })
  .transform((l) => ({ id: l.id, title: l.title, rank: l.rank ?? 0, active: l.active !== false, note: l.note ?? '' }));
export type Level = z.infer<typeof levelSchema>;

export const gradeLevelsSchema = z
  .object({
    grade_id: z.string(),
    grade_name: str,
    levels: z.array(levelSchema).nullish(),
  })
  .transform((g) => ({
    gradeId: g.grade_id,
    gradeName: g.grade_name ?? g.grade_id,
    levels: [...(g.levels ?? [])].sort((a, b) => a.rank - b.rank),
  }));
export type GradeLevels = z.infer<typeof gradeLevelsSchema>;

/** One note per family and level: what makes this title different. */
export const levelNoteSchema = z
  .object({ family_id: z.string(), level_id: z.string(), note: str })
  .transform((n) => ({ familyId: n.family_id, levelId: n.level_id, note: n.note ?? '' }));
export type LevelNote = z.infer<typeof levelNoteSchema>;

export const competencySchema = z
  .object({
    id: z.string(),
    family_id: str,
    grade_id: str,
    entity_id: str,
    title: z.string(),
    description: str,
    example_behaviour: str,
    sort: z.number().nullish(),
  })
  .transform((c) => ({
    id: c.id,
    familyId: c.family_id ?? '',
    gradeId: c.grade_id ?? '',
    entityId: c.entity_id ?? null,
    title: c.title,
    description: c.description ?? '',
    exampleBehaviour: c.example_behaviour ?? '',
    sort: c.sort ?? 0,
  }));
export type Competency = z.infer<typeof competencySchema>;

export const familyForm = z.object({
  name: z.string().trim().min(1, 'Enter a name').max(80, 'Keep it under 80 characters'),
  code: z
    .string()
    .trim()
    .min(1, 'Enter a short code')
    .max(20, 'Keep it under 20 characters')
    .regex(/^[A-Za-z0-9_-]+$/, 'Use letters, numbers, - and _ only'),
  description: z.string().trim().max(300, 'Keep it under 300 characters'),
});

export const levelForm = z.object({
  title: z.string().trim().min(1, 'Enter a title').max(80, 'Keep it under 80 characters'),
  rank: z.string().trim().regex(/^\d{1,3}$/, 'Enter a whole number, such as 1'),
});

export const competencyForm = z.object({
  title: z.string().trim().min(1, 'Enter a title').max(120, 'Keep it under 120 characters'),
  description: z.string().trim().max(600, 'Keep it under 600 characters'),
  example_behaviour: z.string().trim().max(600, 'Keep it under 600 characters'),
});

// ---- admin: people and coverage ----

/** A name that may arrive as a plain string or as `{name}` / `{title}`. */
const named = z
  .union([z.string(), z.object({ name: str, title: str }).passthrough()])
  .nullish()
  .transform((v) => (v == null ? null : typeof v === 'string' ? v : (v.name ?? v.title ?? null)));

export const careerPersonSchema = z
  .object({
    employee_id: z.string(),
    name: z.string(),
    entity: str,
    entity_name: str,
    grade: named,
    family: named,
    level: named,
    level_grade: named,
    grade_differs: z.boolean().nullish(),
    plan_status: str,
    plan_overdue: z.boolean().nullish(),
    plan_due: str,
  })
  .transform((p) => ({
    id: p.employee_id,
    name: p.name,
    entity: p.entity_name ?? p.entity ?? '',
    grade: p.grade ?? '',
    family: p.family,
    level: p.level,
    levelGrade: p.level_grade,
    gradeDiffers: p.grade_differs === true,
    planStatus: p.plan_status ?? null,
    planOverdue: p.plan_overdue === true,
    planDue: p.plan_due ?? null,
  }));
export type CareerPerson = z.infer<typeof careerPersonSchema>;

export const mapResultSchema = z
  .object({ employee_id: z.string(), name: str, result: z.string(), warning: str })
  .transform((r) => ({ employeeId: r.employee_id, name: r.name ?? null, result: r.result, warning: r.warning ?? null }));
export type MapResult = z.infer<typeof mapResultSchema>;
/** The API answers `{data: {results, summary}}`; a bare array is accepted too. */
export const mapResponseSchema = z.union([
  z.array(mapResultSchema),
  z.object({ results: z.array(mapResultSchema) }).transform((x) => x.results),
]);

export const MAP_RESULT: Record<string, { label: string; kind: 'good' | 'warn' | 'bad' | 'neutral' }> = {
  mapped: { label: 'Mapped', kind: 'good' },
  updated: { label: 'Updated', kind: 'good' },
  unchanged: { label: 'No change', kind: 'neutral' },
  skipped: { label: 'Skipped', kind: 'neutral' },
  not_found: { label: 'Not found', kind: 'bad' },
  error: { label: 'Failed', kind: 'bad' },
};

export const coverageSchema = z
  .object({
    entity_id: str,
    entity: str,
    entity_name: str,
    employees: z.number().nullish(),
    mapped: z.number().nullish(),
    with_active_plan: z.number().nullish(),
    goals_total: z.number().nullish(),
    goals_with_course: z.number().nullish(),
    goals_done: z.number().nullish(),
    courses_completed_from_plans: z.number().nullish(),
    with_plan_overdue: z.number().nullish(),
  })
  .transform((c) => ({
    entityId: c.entity_id ?? c.entity_name ?? c.entity ?? '',
    entity: c.entity_name ?? c.entity ?? 'Entity',
    employees: c.employees ?? 0,
    mapped: c.mapped ?? 0,
    withActivePlan: c.with_active_plan ?? 0,
    goalsTotal: c.goals_total ?? 0,
    goalsWithCourse: c.goals_with_course ?? 0,
    goalsDone: c.goals_done ?? 0,
    coursesCompleted: c.courses_completed_from_plans ?? 0,
    withPlanOverdue: c.with_plan_overdue ?? 0,
  }));
export type CoverageRow = z.infer<typeof coverageSchema>;

// ---- employee, manager and HR view of one person's career ----

const ladderStep = z
  .object({ id: z.string(), title: z.string(), grade: named, rank: z.number().nullish(), current: z.boolean().nullish() })
  .transform((s) => ({ id: s.id, title: s.title, grade: s.grade ?? '', rank: s.rank ?? 0, current: s.current === true }));

const competencyView = z
  .object({
    id: z.string().nullish(),
    title: z.string(),
    description: str,
    example_behaviour: str,
  })
  .transform((c) => ({
    id: c.id ?? c.title,
    title: c.title,
    description: c.description ?? '',
    exampleBehaviour: c.example_behaviour ?? '',
  }));

const commentSchema = z
  .object({ id: z.string(), author: named, author_name: str, body: z.string(), at: str, created_at: str })
  .transform((c) => ({
    id: c.id,
    author: c.author ?? c.author_name ?? 'Someone',
    body: c.body,
    at: c.at ?? c.created_at ?? null,
  }));
export type GoalComment = z.infer<typeof commentSchema>;

export const GOAL_STATUS = {
  not_started: { label: 'Not started', kind: 'neutral' },
  in_progress: { label: 'In progress', kind: 'info' },
  done: { label: 'Done', kind: 'good' },
} as const;
export type GoalStatus = keyof typeof GOAL_STATUS;
export const GOAL_STATUS_OPTIONS = (Object.keys(GOAL_STATUS) as GoalStatus[]).map((k) => ({
  value: k,
  label: GOAL_STATUS[k].label,
}));

export const goalSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    description: str,
    target_date: str,
    status: str,
    course: z
      .object({ id: z.string(), title: z.string(), progress_pct: z.number().nullish() })
      .nullish(),
    perf_goal: z.object({ id: z.string(), title: z.string() }).nullish(),
    proposed_by: str,
    agreed: z.boolean().nullish(),
    comments: z.array(commentSchema).nullish(),
  })
  .transform((g) => {
    const proposedBy = g.proposed_by === 'manager' ? ('manager' as const) : ('employee' as const);
    return {
      id: g.id,
      title: g.title,
      description: g.description ?? '',
      targetDate: g.target_date ?? null,
      status: (g.status ?? 'not_started') as string,
      course: g.course
        ? { id: g.course.id, title: g.course.title, progress: Math.max(0, Math.min(100, g.course.progress_pct ?? 0)) }
        : null,
      perfGoal: g.perf_goal ?? null,
      proposedBy,
      // A manager's own proposal counts as agreed on their side.
      agreed: g.agreed === true || proposedBy === 'manager',
      comments: g.comments ?? [],
    };
  });
export type Goal = z.infer<typeof goalSchema>;

export const planSchema = z
  .object({
    id: z.string(),
    status: str,
    goals: z.array(goalSchema).nullish(),
    goal_limit: z.number().nullish(),
    can_add_goal: z.boolean().nullish(),
  })
  .transform((p) => {
    const goals = p.goals ?? [];
    const limit = p.goal_limit ?? MAX_GOALS;
    return {
      id: p.id,
      status: p.status ?? 'active',
      goals,
      goalLimit: limit,
      canAddGoal: p.can_add_goal ?? goals.length < limit,
    };
  });
export type Plan = z.infer<typeof planSchema>;

export const READINESS = {
  not_enough_data: { label: 'Not enough data', kind: 'neutral' },
  building: { label: 'Building', kind: 'info' },
  ready_to_discuss: { label: 'Ready to discuss', kind: 'good' },
} as const;
export type ReadinessState = keyof typeof READINESS;

export const readinessSchema = z
  .object({ state: str, reasons: z.array(z.string()).nullish() })
  .transform((r) => {
    const key = (r.state ?? '').toLowerCase().replace(/[\s-]+/g, '_');
    const state: ReadinessState = key in READINESS ? (key as ReadinessState) : 'not_enough_data';
    return { state, reasons: r.reasons ?? [] };
  });
export type Readiness = z.infer<typeof readinessSchema>;

/** A level that may be a title or an object with its one line note. */
const levelView = z
  .union([z.string(), z.object({ id: str, title: z.string(), note: str }).passthrough()])
  .nullish()
  .transform((v) => (v == null ? null : typeof v === 'string' ? { title: v, note: '' } : { title: v.title, note: v.note ?? '' }));

const careerBase = z.object({
  mapped: z.boolean().nullish(),
  name: str,
  employee: z.object({ name: str }).passthrough().nullish(),
  family: named,
  grade: named,
  level: levelView,
  ladder: z.array(ladderStep).nullish(),
  next_level: levelView,
  competencies_current: z.array(competencyView).nullish(),
  competencies_next: z.array(competencyView).nullish(),
  level_note_next: str,
  plan: planSchema.nullish(),
  readiness: readinessSchema.nullish(),
  plan_due: str,
  plan_overdue: z.boolean().nullish(),
});

export const careerSchema = careerBase.transform((c) => ({
  // The API says "not mapped" with a null family and level; an explicit flag wins when sent.
  mapped: c.mapped ?? (c.family != null && c.level != null),
  name: c.name ?? c.employee?.name ?? '',
  family: c.family,
  grade: c.grade,
  level: c.level?.title ?? null,
  levelNote: c.level?.note ?? '',
  ladder: [...(c.ladder ?? [])].sort((a, b) => a.rank - b.rank),
  nextLevel: c.next_level?.title ?? null,
  competenciesCurrent: c.competencies_current ?? [],
  competenciesNext: c.competencies_next ?? [],
  levelNoteNext: c.level_note_next ?? c.next_level?.note ?? '',
  plan: c.plan ?? null,
  readiness: c.readiness ?? null,
  planDue: c.plan_due ?? null,
  planOverdue: c.plan_overdue === true,
}));
export type Career = z.infer<typeof careerSchema>;

export const teamMemberSchema = z
  .object({
    employee_id: z.string(),
    name: z.string(),
    job_title: str,
    level: named,
    grade: named,
    plan_status: str,
    goals_total: z.number().nullish(),
    goals_done: z.number().nullish(),
    goals: z.object({ total: z.number().nullish(), done: z.number().nullish() }).nullish(),
    readiness: readinessSchema.nullish(),
    plan_overdue: z.boolean().nullish(),
    plan_due: str,
    /** open | waiting_for_employee | waiting_for_manager | confirmed, null without an active plan. */
    checkin_status: str,
    checkin: z.object({ status: str }).passthrough().nullish(),
  })
  .transform((m) => ({
    id: m.employee_id,
    name: m.name,
    jobTitle: m.job_title ?? '',
    level: m.level,
    grade: m.grade,
    planStatus: m.plan_status ?? null,
    goalsTotal: m.goals_total ?? m.goals?.total ?? 0,
    goalsDone: m.goals_done ?? m.goals?.done ?? 0,
    readiness: m.readiness ?? { state: 'not_enough_data' as const, reasons: [] as string[] },
    planOverdue: m.plan_overdue === true,
    planDue: m.plan_due ?? null,
    checkinStatus: checkinStatusOf(m.checkin_status ?? m.checkin?.status),
    /** True when the API sent the field at all: then null means "no active plan", not "unknown". */
    checkinKnown: m.checkin_status !== undefined || m.checkin != null,
  }));
export type TeamMember = z.infer<typeof teamMemberSchema>;

// ---- quarterly check-ins and the plan due date ----

export const CHECKIN_STATUSES = ['open', 'waiting_for_employee', 'waiting_for_manager', 'confirmed'] as const;
export type CheckinStatus = (typeof CHECKIN_STATUSES)[number];
export type CheckinViewer = 'employee' | 'manager' | 'hr';

function checkinStatusOf(v: string | null | undefined): CheckinStatus | null {
  const k = (v ?? '').toLowerCase().replace(/[\s-]+/g, '_');
  return (CHECKIN_STATUSES as readonly string[]).includes(k) ? (k as CheckinStatus) : null;
}

/** Plain label and chip colour for a check-in status, worded for whoever is looking. */
export function checkinStatusView(
  status: CheckinStatus,
  viewer: CheckinViewer,
): { label: string; kind: 'neutral' | 'info' | 'warn' | 'good' } {
  switch (status) {
    case 'confirmed':
      return { label: 'Confirmed', kind: 'good' };
    case 'waiting_for_employee':
      return { label: viewer === 'employee' ? 'Waiting for you' : 'Waiting for the employee', kind: 'warn' };
    case 'waiting_for_manager':
      return { label: viewer === 'manager' ? 'Waiting for you' : viewer === 'employee' ? 'Waiting for your manager' : 'Waiting for the manager', kind: 'warn' };
    default:
      return { label: 'Open', kind: 'info' };
  }
}

const side = z
  .object({
    confirmed: z.boolean().nullish(),
    confirmed_at: str,
    by_name: str,
    note: str,
  })
  .nullish()
  .transform((s) => ({
    confirmed: s?.confirmed === true,
    confirmedAt: s?.confirmed_at ?? null,
    byName: s?.by_name ?? null,
    note: s?.note ?? '',
  }));
export type CheckinSide = z.infer<typeof side>;

export const checkinSchema = z
  .object({
    id: str,
    period: z.string(),
    period_start: str,
    period_end: str,
    status: str,
    employee: side,
    manager: side,
    hr: side,
  })
  .transform((c) => ({
    id: c.id ?? null,
    period: c.period,
    periodStart: c.period_start ?? null,
    periodEnd: c.period_end ?? null,
    status: checkinStatusOf(c.status) ?? ('open' as CheckinStatus),
    employee: c.employee,
    manager: c.manager,
    hr: c.hr,
  }));
export type Checkin = z.infer<typeof checkinSchema>;

/** "2026-Q4" reads as "Q4 2026". Anything else is shown as sent. */
export const periodLabel = (period: string): string => {
  const m = /^(\d{4})-Q([1-4])$/.exec(period);
  return m ? `Q${m[2]} ${m[1]}` : period;
};

export const careerSettingsSchema = z
  .object({
    plan_due_date: str,
    updated_by_name: str,
    updated_at: str,
  })
  .transform((s) => ({
    planDueDate: s.plan_due_date ? s.plan_due_date.slice(0, 10) : null,
    updatedBy: s.updated_by_name ?? null,
    updatedAt: s.updated_at ?? null,
  }));
export type CareerSettings = z.infer<typeof careerSettingsSchema>;

export const CHECKIN_NOTE_MAX = 1000;
export const checkinNoteForm = z.object({
  note: z.string().trim().max(CHECKIN_NOTE_MAX, `Keep it under ${CHECKIN_NOTE_MAX} characters`),
});

// ---- forms ----

export const goalForm = z.object({
  title: z.string().trim().min(1, 'Enter a goal title').max(120, 'Keep it under 120 characters'),
  description: z.string().trim().max(600, 'Keep it under 600 characters'),
  target_date: z.string().refine((v) => v === '' || /^\d{4}-\d{2}-\d{2}$/.test(v), 'Enter a valid date'),
  status: z.string(),
  course_id: z.string(),
  perf_goal_id: z.string(),
});

export const commentForm = z.object({
  body: z.string().trim().min(1, 'Write a comment first').max(1000, 'Keep it under 1000 characters'),
});

/** Plain label for a plan status token. */
export const planStatusLabel = (s: string | null | undefined): string =>
  !s ? 'No plan' : ({ active: 'Active', draft: 'Draft', done: 'Complete', completed: 'Complete' } as Record<string, string>)[s] ?? s.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase());
