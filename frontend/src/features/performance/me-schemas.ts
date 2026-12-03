import { z } from 'zod';

export const goalSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    description: z.string().nullish(),
    target: z.coerce.number().nullish(),
    progress: z.coerce.number().nullish(),
    unit: z.string().nullish(),
    status: z.string().nullish(),
    due_date: z.string().nullish(),
    linked_to: z.string().nullish(),
  })
  .transform((g) => ({
    id: g.id,
    title: g.title,
    description: g.description ?? null,
    target: g.target ?? null,
    progress: g.progress ?? 0,
    unit: g.unit ?? null,
    status: (g.status ?? 'on_track').toLowerCase(),
    dueDate: g.due_date ?? null,
    linkedTo: g.linked_to ?? null,
  }));
export type Goal = z.infer<typeof goalSchema>;

const stepSchema = z.object({
  key: z.string().nullish(),
  label: z.string(),
  date: z.string().nullish(),
  state: z.string().nullish(),
});

export const reviewSchema = z
  .object({
    id: z.string(),
    status: z.string(),
    self_review_due: z.string().nullish(),
    self_submitted_at: z.string().nullish(),
    manager_name: z.string().nullish(),
    rating: z.coerce.number().nullish(),
  })
  .transform((r) => ({
    id: r.id,
    status: r.status.toLowerCase(),
    selfDue: r.self_review_due ?? null,
    selfSubmittedAt: r.self_submitted_at ?? null,
    managerName: r.manager_name ?? null,
    rating: r.rating ?? null,
  }));
export type Review = z.infer<typeof reviewSchema>;

export const performanceSchema = z
  .object({
    cycle: z
      .object({
        id: z.string().nullish(),
        name: z.string(),
        status: z.string().nullish(),
        self_review_due: z.string().nullish(),
        steps: z.array(stepSchema).nullish(),
      })
      .nullish(),
    goals: z.array(goalSchema).default([]),
    review: reviewSchema.nullish(),
  })
  .transform((p) => ({
    cycle: p.cycle
      ? {
          id: p.cycle.id ?? null,
          name: p.cycle.name,
          status: (p.cycle.status ?? 'open').toLowerCase(),
          selfDue: p.cycle.self_review_due ?? null,
          steps: p.cycle.steps ?? [],
        }
      : null,
    goals: p.goals,
    review: p.review ?? null,
  }));
export type PerformanceData = z.infer<typeof performanceSchema>;

export const feedbackItemSchema = z
  .object({
    id: z.string().nullish(),
    from_name: z.string().nullish(),
    from: z.string().nullish(),
    to_name: z.string().nullish(),
    message: z.string(),
    created_at: z.string().nullish(),
  })
  .transform((f) => ({
    id: f.id ?? `${f.created_at}-${f.message.slice(0, 8)}`,
    from: f.from_name ?? f.from ?? null,
    to: f.to_name ?? null,
    message: f.message,
    at: f.created_at ?? null,
  }));
export type FeedbackItem = z.infer<typeof feedbackItemSchema>;

export const teamReviewSchema = z
  .object({
    id: z.string(),
    employee_name: z.string(),
    status: z.string(),
    self_summary: z.string().nullish(),
    due: z.string().nullish(),
  })
  .transform((r) => ({
    id: r.id,
    employee: r.employee_name,
    status: r.status.toLowerCase(),
    selfSummary: r.self_summary ?? null,
    due: r.due ?? null,
  }));
export type TeamReview = z.infer<typeof teamReviewSchema>;

export const directoryPersonSchema = z
  .object({
    id: z.string(),
    name: z.string().nullish(),
    full_name: z.string().nullish(),
    first_name: z.string().nullish(),
    last_name: z.string().nullish(),
  })
  .transform((p) => ({
    id: p.id,
    name: p.name ?? p.full_name ?? [p.first_name, p.last_name].filter(Boolean).join(' '),
  }));
export type DirectoryPerson = z.infer<typeof directoryPersonSchema>;

export const GOAL_STATUS: Record<
  string,
  { label: string; kind: 'good' | 'warn' | 'bad' | 'info' | 'neutral' }
> = {
  on_track: { label: 'On track', kind: 'good' },
  at_risk: { label: 'At risk', kind: 'warn' },
  off_track: { label: 'Off track', kind: 'bad' },
  done: { label: 'Done', kind: 'neutral' },
  completed: { label: 'Done', kind: 'neutral' },
};

export const goalFormSchema = z.object({
  title: z
    .string()
    .trim()
    .min(3, 'Give the goal a clear title')
    .max(160, 'Keep the title under 160 characters'),
  target: z
    .string()
    .trim()
    .refine(
      (v) => v === '' || (/^\d+(\.\d+)?$/.test(v) && Number(v) > 0),
      'Target must be a positive number',
    ),
  due_date: z.string().optional(),
  description: z.string().max(1000, 'Keep it under 1000 characters').optional(),
});

export const feedbackFormSchema = z.object({
  to: z.string().trim().min(2, 'Who is this for?'),
  message: z.string().trim().min(5, 'Write a short note').max(1500, 'Keep it under 1500 characters'),
});

export const selfReviewSchema = z.object({
  summary: z.string().trim().min(20, 'Tell us a bit more: at least 20 characters'),
  strengths: z.string().max(2000).optional(),
  improvements: z.string().max(2000).optional(),
  rating: z.enum(['', '1', '2', '3', '4', '5']),
});

export const managerReviewSchema = z.object({
  rating: z.enum(['1', '2', '3', '4', '5'], { message: 'Choose a rating' }),
  comment: z.string().trim().min(10, 'Write at least a sentence'),
});
