import { z } from 'zod';
import { oneOf } from '@/lib/schemas';
import { listOf, statusKey, titleCase } from '@/features/workflow/util';
import type { ChipKind } from '@/components/ui/Chip';

const n = z.number().nullish();
const s = z.string().nullish();

export const planSchema = z.object({
  id: z.string(),
  name: z.string(),
  provider_id: s,
  provider_name: s,
  currency: s,
  premium_minor: n,
  employer_premium_minor: n,
  enrolled_count: n,
  active: z.boolean().nullish(),
  description: s,
});
export type BenefitPlan = z.infer<typeof planSchema>;
export const planList = listOf(planSchema);
export const planResponse = oneOf(planSchema);

export const providerSchema = z.object({
  id: z.string(),
  name: z.string(),
  type: s,
  contact_email: s,
  phone: s,
  plans_count: n,
  enrolled_count: n,
  active: z.boolean().nullish(),
});
export type BenefitProvider = z.infer<typeof providerSchema>;
export const providerList = listOf(providerSchema);

export const enrolmentSchema = z.object({
  id: z.string(),
  employee_name: z.string(),
  department: s,
  department_path: s,
  plan_id: s,
  plan_name: s,
  provider_name: s,
  dependants_count: n,
  documents_missing: n,
  status: z.string(),
  effective_date: s,
});
export type Enrolment = z.infer<typeof enrolmentSchema>;
export const enrolmentList = listOf(enrolmentSchema);

export const premiumSchema = z.object({
  provider_name: s,
  plan_name: z.string(),
  enrolled_count: n,
  employee_total_minor: n,
  employer_total_minor: n,
  total_minor: n,
  currency: s,
});
export type PremiumRow = z.infer<typeof premiumSchema>;
export const premiumResponse = z.preprocess(
  (v) => (Array.isArray(v) ? { data: v } : v),
  z.object({
    data: z.array(premiumSchema),
    summary: z
      .object({ total_minor: n, employer_minor: n, employee_minor: n, currency: s, period: s })
      .nullish(),
  }),
);

export const openEnrolmentSchema = z.object({
  id: s,
  name: z.string(),
  opens_on: s,
  closes_on: s,
  status: s,
  enrolled_pct: n,
  dependants_verified_pct: n,
  not_chosen_count: n,
});
export type OpenEnrolment = z.infer<typeof openEnrolmentSchema>;
export const openEnrolmentResponse = z.preprocess(
  (v) => (Array.isArray(v) ? (v[0] ?? null) : v),
  z.union([oneOf(openEnrolmentSchema), z.null()]),
);

export function enrolmentStatus(raw: string): { label: string; kind: ChipKind } {
  const k = statusKey(raw);
  switch (k) {
    case 'enrolled':
    case 'active':
    case 'confirmed':
      return { label: 'Enrolled', kind: 'good' };
    case 'pending':
    case 'awaiting_choice':
      return { label: 'Pending', kind: 'warn' };
    case 'needs_documents':
    case 'documents_missing':
      return { label: 'Needs documents', kind: 'warn' };
    case 'waived':
    case 'declined':
      return { label: 'Waived', kind: 'neutral' };
    default:
      return { label: titleCase(k || 'unknown'), kind: 'neutral' };
  }
}
