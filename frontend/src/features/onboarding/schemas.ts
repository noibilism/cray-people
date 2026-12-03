import { z } from 'zod';

const id = z.union([z.string(), z.number()]).transform(String);

export const onboardingTaskSchema = z
  .object({
    id,
    title: z.string().nullish(),
    name: z.string().nullish(),
    description: z.string().nullish(),
    category: z.string().nullish(),
    due_date: z.string().nullish(),
    complete: z.boolean().nullish(),
    completed: z.boolean().nullish(),
    status: z.string().nullish(),
    completed_at: z.string().nullish(),
    owner: z.string().nullish(),
    href: z.string().nullish(),
  })
  .transform((t) => ({
    id: t.id,
    title: t.title ?? t.name ?? 'Task',
    description: t.description ?? null,
    category: t.category ?? null,
    due_date: t.due_date ?? null,
    owner: t.owner ?? null,
    href: t.href ?? null,
    complete:
      t.complete ??
      t.completed ??
      (t.status ? /^(done|complete|completed)$/i.test(t.status) : Boolean(t.completed_at)),
    completed_at: t.completed_at ?? null,
  }));
export type OnboardingTask = z.infer<typeof onboardingTaskSchema>;

/** {data:[...]}, {tasks:[...]}, {data:{tasks:[...]}} or a bare array. */
export const onboardingSchema = z.union([
  z.array(onboardingTaskSchema).transform((tasks) => ({ tasks, start_date: null as string | null })),
  z
    .object({ data: z.array(onboardingTaskSchema), start_date: z.string().nullish() })
    .transform((r) => ({ tasks: r.data, start_date: r.start_date ?? null })),
  z
    .object({ tasks: z.array(onboardingTaskSchema), start_date: z.string().nullish() })
    .transform((r) => ({ tasks: r.tasks, start_date: r.start_date ?? null })),
  z
    .object({ data: z.object({ tasks: z.array(onboardingTaskSchema), start_date: z.string().nullish() }) })
    .transform((r) => ({ tasks: r.data.tasks, start_date: r.data.start_date ?? null })),
]);
export type Onboarding = z.infer<typeof onboardingSchema>;
