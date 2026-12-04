import { z } from 'zod';
import { oneOf } from '@/lib/schemas';
import { fullName, listOf, statusKey, titleCase } from '@/features/workflow/util';
import type { ChipKind } from '@/components/ui/Chip';

const n = z.number().nullish();
const s = z.string().nullish();

export const vacancySchema = z.object({
  id: z.string(),
  title: z.string(),
  department: s,
  department_id: s,
  department_path: s,
  location: s,
  entity_id: s,
  entity_name: s,
  employment_type: s,
  work_mode: s,
  description: s,
  requirements: s,
  status: z.string(),
  applicants_count: n,
  posted_at: s,
  closes_at: s,
});
export type Vacancy = z.infer<typeof vacancySchema>;
export const vacancyList = listOf(vacancySchema);
export const vacancyResponse = oneOf(vacancySchema);

export const applicationSchema = z.object({
  id: z.string(),
  vacancy_id: s,
  vacancy_title: s,
  first_name: s,
  last_name: s,
  candidate_name: s,
  email: s,
  phone: s,
  location: s,
  stage: z.string(),
  applied_at: s,
  score: n,
  scorecard_due: z.boolean().nullish(),
  cv_url: s,
  next_step: s,
});
export type Application = z.infer<typeof applicationSchema>;
export const applicationList = listOf(applicationSchema);

export const noteSchema = z.object({ id: s, author_name: s, body: z.string(), created_at: s });
export const scorecardSchema = z.object({
  id: s,
  author_name: s,
  recommendation: s,
  comment: s,
  ratings: z.array(z.object({ criterion: z.string(), score: z.number() })).nullish(),
  created_at: s,
});
export const interviewSchema = z.object({
  id: s,
  starts_at: z.string(),
  type: s,
  panel: s,
  location: s,
  status: s,
});
export const offerSchema = z.object({
  salary_minor: n,
  currency: s,
  start_date: s,
  expires_at: s,
  status: s,
});
export const applicationDetailSchema = applicationSchema.extend({
  notes: z.array(noteSchema).nullish(),
  scorecards: z.array(scorecardSchema).nullish(),
  interviews: z.array(interviewSchema).nullish(),
  offer: offerSchema.nullish(),
});
export type ApplicationDetail = z.infer<typeof applicationDetailSchema>;
export const applicationDetailResponse = oneOf(applicationDetailSchema);

export const funnelSchema = z.object({
  stages: z.array(z.object({ stage: z.string(), count: z.number() })),
  time_to_hire_days: n,
  target_days: n,
  slowest_stage: s,
  offer_acceptance_pct: n,
  active_candidates: n,
  offers_out: n,
});
export type Funnel = z.infer<typeof funnelSchema>;
export const funnelResponse = oneOf(funnelSchema);

export const compareSchema = z.object({
  id: z.string(),
  name: z.string(),
  stage: s,
  score: n,
  recommendation: s,
  ratings: z.array(z.object({ criterion: z.string(), score: z.number() })).nullish(),
});
export type CompareRow = z.infer<typeof compareSchema>;
export const compareList = listOf(compareSchema);

export const STAGES = [
  { key: 'applied', label: 'Applied' },
  { key: 'screening', label: 'Screening' },
  { key: 'interview', label: 'Interview' },
  { key: 'offer', label: 'Offer' },
  { key: 'hired', label: 'Hired' },
] as const;
export type StageKey = (typeof STAGES)[number]['key'] | 'rejected';

export const stageKey = (raw: string): string => statusKey(raw);
export const stageLabel = (raw: string): string => {
  const k = stageKey(raw);
  return STAGES.find((x) => x.key === k)?.label ?? titleCase(k);
};
export const stageKind = (raw: string): ChipKind => {
  const k = stageKey(raw);
  if (k === 'hired') return 'good';
  if (k === 'rejected') return 'bad';
  if (k === 'offer') return 'yellow';
  if (k === 'interview' || k === 'screening') return 'info';
  return 'neutral';
};

export function vacancyStatus(raw: string): { key: string; label: string; kind: ChipKind } {
  const k = statusKey(raw);
  switch (k) {
    case 'published':
      return { key: k, label: 'Published', kind: 'good' };
    case 'open':
      return { key: k, label: 'Open', kind: 'good' };
    case 'draft':
      return { key: k, label: 'Draft', kind: 'neutral' };
    case 'awaiting_approval':
    case 'pending_approval':
      return { key: k, label: 'Awaiting approval', kind: 'warn' };
    case 'closed':
    case 'filled':
      return { key: k, label: 'Closed', kind: 'neutral' };
    default:
      return { key: k, label: titleCase(k || 'unknown'), kind: 'neutral' };
  }
}
export const isLive = (status: string) => ['published', 'open'].includes(statusKey(status));

export const candidateName = (a: Pick<Application, 'first_name' | 'last_name' | 'candidate_name'>) =>
  fullName({ first_name: a.first_name, last_name: a.last_name, name: a.candidate_name });

export const RECOMMENDATIONS = [
  { value: 'strong_yes', label: 'Strong yes' },
  { value: 'yes', label: 'Yes' },
  { value: 'no', label: 'No' },
  { value: 'strong_no', label: 'Strong no' },
] as const;
export const CRITERIA = ['Technical skill', 'Communication', 'Culture add'] as const;
