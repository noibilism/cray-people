import { z } from 'zod';

const minor = z.coerce.number();

export const planSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    tier: z.string().nullish(),
    provider: z.string().nullish(),
    description: z.string().nullish(),
    currency: z.string().length(3),
    employee_premium_minor: minor.nullish(),
    employer_premium_minor: minor.nullish(),
    premium_employee_minor: minor.nullish(),
    premium_employer_minor: minor.nullish(),
    employee_share_minor: minor.nullish(),
    employer_share_minor: minor.nullish(),
    max_dependants: z.coerce.number().nullish(),
    recommended: z.boolean().nullish(),
    features: z.array(z.string()).nullish(),
  })
  .transform((p) => ({
    id: p.id,
    name: p.name,
    tier: p.tier ?? null,
    provider: p.provider ?? null,
    description: p.description ?? null,
    currency: p.currency,
    employee: p.employee_premium_minor ?? p.premium_employee_minor ?? p.employee_share_minor ?? 0,
    employer: p.employer_premium_minor ?? p.premium_employer_minor ?? p.employer_share_minor ?? 0,
    maxDependants: p.max_dependants ?? null,
    recommended: p.recommended ?? false,
    features: p.features ?? [],
  }));
export type BenefitPlan = z.infer<typeof planSchema>;

export const enrolmentSchema = z
  .object({
    id: z.string().nullish(),
    plan_id: z.string(),
    plan_name: z.string().nullish(),
    status: z.string(),
    effective_date: z.string().nullish(),
    dependant_ids: z.array(z.string()).nullish(),
  })
  .transform((e) => ({
    id: e.id ?? null,
    planId: e.plan_id,
    planName: e.plan_name ?? null,
    status: e.status,
    effectiveDate: e.effective_date ?? null,
    dependantIds: e.dependant_ids ?? [],
  }));
export type Enrolment = z.infer<typeof enrolmentSchema>;

export const otherBenefitSchema = z.object({
  id: z.string().nullish(),
  name: z.string(),
  description: z.string().nullish(),
  status: z.string().nullish(),
});

export const benefitsSchema = z
  .object({
    plans: z.array(planSchema).default([]),
    enrolment: enrolmentSchema.nullish(),
    open_enrolment: z
      .object({
        open: z.boolean().nullish(),
        closes_at: z.string().nullish(),
        effective_date: z.string().nullish(),
      })
      .nullish(),
    other_benefits: z.array(otherBenefitSchema).default([]),
  })
  .transform((b) => ({
    plans: b.plans,
    enrolment: b.enrolment ?? null,
    openEnrolment: b.open_enrolment
      ? {
          open: b.open_enrolment.open ?? true,
          closesAt: b.open_enrolment.closes_at ?? null,
          effectiveDate: b.open_enrolment.effective_date ?? null,
        }
      : null,
    other: b.other_benefits,
  }));
export type BenefitsData = z.infer<typeof benefitsSchema>;

export const dependantSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    relationship: z.string(),
    dob: z.string().nullish(),
    document_status: z.string().nullish(),
  })
  .transform((d) => ({ ...d, dob: d.dob ?? null, document_status: d.document_status ?? null }));
export type Dependant = z.infer<typeof dependantSchema>;

export const RELATIONSHIPS = [
  { value: 'spouse', label: 'Spouse' },
  { value: 'child', label: 'Child' },
  { value: 'parent', label: 'Parent' },
  { value: 'other', label: 'Other' },
] as const;

export const dependantFormSchema = z.object({
  name: z.string().trim().min(2, 'Enter the full name'),
  relationship: z.string().min(1, 'Choose a relationship'),
  dob: z
    .string()
    .min(1, 'Enter the date of birth')
    .refine((v) => v <= new Date().toISOString().slice(0, 10), 'Date of birth cannot be in the future'),
});
export type DependantForm = z.infer<typeof dependantFormSchema>;

export const ENROL_STATUS: Record<
  string,
  { label: string; kind: 'good' | 'warn' | 'bad' | 'info' | 'neutral' }
> = {
  enrolled: { label: 'Enrolled', kind: 'good' },
  active: { label: 'Active', kind: 'good' },
  pending: { label: 'Pending approval', kind: 'warn' },
  pending_provider: { label: 'Pending provider', kind: 'warn' },
  not_enrolled: { label: 'Not enrolled', kind: 'neutral' },
  terminated: { label: 'Ended', kind: 'neutral' },
};
