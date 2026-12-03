import { z } from 'zod';

export const surveyListItemSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    description: z.string().nullish(),
    anonymous: z.boolean().nullish(),
    responded: z.boolean().nullish(),
    answered: z.boolean().nullish(), // the API field; `responded` is the older mock shape
    status: z.string().nullish(),
    question_count: z.coerce.number().nullish(),
    questions_count: z.coerce.number().nullish(),
    closes_at: z.string().nullish(),
    due_at: z.string().nullish(),
  })
  .transform((s) => ({
    id: s.id,
    title: s.title,
    description: s.description ?? null,
    anonymous: s.anonymous ?? false,
    responded: s.answered ?? s.responded ?? s.status?.toLowerCase() === 'completed',
    status: (s.status ?? 'open').toLowerCase(),
    questions: s.question_count ?? s.questions_count ?? null,
    closesAt: s.closes_at ?? s.due_at ?? null,
  }));
export type SurveyListItem = z.infer<typeof surveyListItemSchema>;

const questionSchema = z
  .object({
    id: z.string(),
    type: z.string().nullish(),
    kind: z.string().nullish(),
    prompt: z.string().nullish(),
    text: z.string().nullish(),
    title: z.string().nullish(),
    required: z.boolean().nullish(),
    scale_min: z.coerce.number().nullish(),
    scale_max: z.coerce.number().nullish(),
    min: z.coerce.number().nullish(),
    max: z.coerce.number().nullish(),
    min_label: z.string().nullish(),
    max_label: z.string().nullish(),
    options: z
      .array(
        z.union([
          z.string(),
          z.object({ id: z.string().nullish(), value: z.string().nullish(), label: z.string() }),
        ]),
      )
      .nullish(),
  })
  .transform((q) => {
    const raw = (q.type ?? q.kind ?? 'scale').toLowerCase();
    const type: 'scale' | 'text' | 'choice' = /text|open|free/.test(raw)
      ? 'text'
      : /choice|single|select|radio/.test(raw)
        ? 'choice'
        : 'scale';
    return {
      id: q.id,
      type,
      prompt: q.prompt ?? q.text ?? q.title ?? '',
      required: q.required ?? type !== 'text',
      min: q.scale_min ?? q.min ?? (raw === 'nps' ? 0 : 1),
      max: q.scale_max ?? q.max ?? (raw === 'nps' ? 10 : 5),
      minLabel: q.min_label ?? null,
      maxLabel: q.max_label ?? null,
      options: (q.options ?? []).map((o) =>
        typeof o === 'string'
          ? { value: o, label: o }
          : { value: o.value ?? o.id ?? o.label, label: o.label },
      ),
    };
  });
export type SurveyQuestion = z.infer<typeof questionSchema>;

export const surveyDetailSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    description: z.string().nullish(),
    anonymous: z.boolean().nullish(),
    responded: z.boolean().nullish(),
    answered: z.boolean().nullish(),
    min_cohort: z.coerce.number().nullish(),
    questions: z.array(questionSchema).default([]),
  })
  .transform((s) => ({
    id: s.id,
    title: s.title,
    description: s.description ?? null,
    anonymous: s.anonymous ?? false,
    responded: s.answered ?? s.responded ?? false,
    minCohort: s.min_cohort ?? 5,
    questions: s.questions,
  }));
export type SurveyDetail = z.infer<typeof surveyDetailSchema>;

export type AnswerValue = string | number;
