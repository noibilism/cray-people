import { z } from 'zod';

const n = z.coerce.number();

export const courseSummarySchema = z
  .object({
    id: z.string(),
    title: z.string(),
    summary: z.string().nullish(),
    description: z.string().nullish(),
    category: z.string().nullish(),
    level: z.string().nullish(),
    duration_minutes: n.nullish(),
    mandatory: z.boolean().nullish(),
    due_date: z.string().nullish(),
    enrolled: z.boolean().nullish(),
    progress: n.nullish(),
    status: z.string().nullish(),
    lessons_count: n.nullish(),
    lessons_done: n.nullish(),
    certificate_id: z.string().nullish(),
    has_quiz: z.boolean().nullish(),
  })
  .transform((c) => {
    const progress = Math.max(0, Math.min(100, c.progress ?? 0));
    const status = (
      c.status ??
      (progress >= 100 ? 'completed' : progress > 0 ? 'in_progress' : c.enrolled ? 'enrolled' : 'not_started')
    ).toLowerCase();
    return {
      id: c.id,
      title: c.title,
      summary: c.summary ?? c.description ?? null,
      category: c.category ?? null,
      level: c.level ?? null,
      minutes: c.duration_minutes ?? null,
      mandatory: c.mandatory ?? false,
      dueDate: c.due_date ?? null,
      enrolled: c.enrolled ?? (progress > 0 || status !== 'not_started'),
      progress,
      status,
      lessons: c.lessons_count ?? null,
      lessonsDone: c.lessons_done ?? null,
      certificateId: c.certificate_id ?? null,
    };
  });
export type CourseSummary = z.infer<typeof courseSummarySchema>;

export const certificateSchema = z
  .object({
    id: z.string(),
    course_id: z.string().nullish(),
    course_title: z.string().nullish(),
    title: z.string().nullish(),
    issued_at: z.string().nullish(),
    expires_at: z.string().nullish(),
  })
  .transform((c) => ({
    id: c.id,
    courseId: c.course_id ?? null,
    title: c.course_title ?? c.title ?? 'Certificate',
    issuedAt: c.issued_at ?? null,
    expiresAt: c.expires_at ?? null,
  }));
export type Certificate = z.infer<typeof certificateSchema>;

export const myLearningSchema = z
  .object({
    assigned: z.array(courseSummarySchema).default([]),
    in_progress: z.array(courseSummarySchema).default([]),
    completed: z.array(courseSummarySchema).default([]),
    certificates: z.array(certificateSchema).default([]),
    stats: z
      .object({
        mandatory_done: n.nullish(),
        mandatory_total: n.nullish(),
        hours: n.nullish(),
        group_average_hours: n.nullish(),
      })
      .nullish(),
  })
  .transform((l) => {
    const mandatory = [...l.assigned, ...l.in_progress, ...l.completed].filter((c) => c.mandatory);
    const seen = new Set<string>();
    const uniq = mandatory.filter((c) => (seen.has(c.id) ? false : (seen.add(c.id), true)));
    return {
      assigned: l.assigned,
      inProgress: l.in_progress,
      completed: l.completed,
      certificates: l.certificates,
      mandatoryDone: l.stats?.mandatory_done ?? uniq.filter((c) => c.status === 'completed').length,
      mandatoryTotal: l.stats?.mandatory_total ?? uniq.length,
      hours: l.stats?.hours ?? null,
      groupHours: l.stats?.group_average_hours ?? null,
    };
  });
export type MyLearning = z.infer<typeof myLearningSchema>;

const lessonSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    type: z.string().nullish(),
    duration_minutes: n.nullish(),
    complete: z.boolean().nullish(),
    completed: z.boolean().nullish(),
    content_url: z.string().nullish(),
    url: z.string().nullish(),
    body: z.string().nullish(),
  })
  .transform((l) => {
    const t = (l.type ?? 'document').toLowerCase();
    return {
      id: l.id,
      title: l.title,
      type: (t.includes('video') ? 'video' : 'document') as 'video' | 'document',
      minutes: l.duration_minutes ?? null,
      complete: l.complete ?? l.completed ?? false,
      url: l.content_url ?? l.url ?? null,
      body: l.body ?? null,
    };
  });
export type Lesson = z.infer<typeof lessonSchema>;

const quizSchema = z
  .object({
    id: z.string(),
    title: z.string().nullish(),
    pass_mark: n.nullish(),
    questions: z
      .array(
        z.object({
          id: z.string(),
          prompt: z.string().nullish(),
          text: z.string().nullish(),
          multiple: z.boolean().nullish(),
          options: z
            .array(z.object({ id: z.string(), label: z.string().nullish(), text: z.string().nullish() }))
            .default([]),
        }),
      )
      .default([]),
  })
  .transform((q) => ({
    id: q.id,
    title: q.title ?? 'Quiz',
    passMark: q.pass_mark ?? 70,
    questions: q.questions.map((x) => ({
      id: x.id,
      prompt: x.prompt ?? x.text ?? '',
      multiple: x.multiple ?? false,
      options: x.options.map((o) => ({ id: o.id, label: o.label ?? o.text ?? o.id })),
    })),
  }));
export type Quiz = z.infer<typeof quizSchema>;

export const courseDetailSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    summary: z.string().nullish(),
    description: z.string().nullish(),
    category: z.string().nullish(),
    duration_minutes: n.nullish(),
    mandatory: z.boolean().nullish(),
    due_date: z.string().nullish(),
    enrolled: z.boolean().nullish(),
    progress: n.nullish(),
    status: z.string().nullish(),
    lessons: z.array(lessonSchema).default([]),
    quiz: quizSchema.nullish(),
    certificate_id: z.string().nullish(),
    passed: z.boolean().nullish(),
  })
  .transform((c) => {
    const done = c.lessons.filter((l) => l.complete).length;
    const progress = Math.max(
      0,
      Math.min(100, c.progress ?? (c.lessons.length ? (done / c.lessons.length) * 100 : 0)),
    );
    return {
      id: c.id,
      title: c.title,
      summary: c.summary ?? c.description ?? null,
      category: c.category ?? null,
      minutes: c.duration_minutes ?? null,
      mandatory: c.mandatory ?? false,
      dueDate: c.due_date ?? null,
      enrolled: c.enrolled ?? (progress > 0 || c.status === 'enrolled' || c.status === 'in_progress'),
      progress,
      status: (c.status ?? '').toLowerCase(),
      lessons: c.lessons,
      quiz: c.quiz ?? null,
      certificateId: c.certificate_id ?? null,
      passed: c.passed ?? false,
    };
  });
export type CourseDetail = z.infer<typeof courseDetailSchema>;

export const quizResultSchema = z
  .object({
    score: n.nullish(),
    passed: z.boolean(),
    pass_mark: n.nullish(),
    certificate_id: z.string().nullish(),
    attempts_left: n.nullish(),
  })
  .transform((r) => ({
    score: r.score ?? null,
    passed: r.passed,
    passMark: r.pass_mark ?? null,
    certificateId: r.certificate_id ?? null,
    attemptsLeft: r.attempts_left ?? null,
  }));
export type QuizResult = z.infer<typeof quizResultSchema>;
