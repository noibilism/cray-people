import { z } from 'zod';
import { str } from '../common';

export const taskSchema = z
  .object({
    id: z.string(),
    title: z.string(),
    owner: str,
    done: z.boolean().default(false),
    completed_at: str,
    due_at: str,
  })
  .passthrough();
export type Task = z.infer<typeof taskSchema>;

export const provisionItemSchema = z
  .object({
    id: str,
    activity_id: str,
    provider: z.string(),
    name: str,
    detail: str,
    status: z.string().default('scheduled'),
    scheduled_for: str,
    error: str,
    retryable: z.boolean().nullish(),
  })
  .passthrough();
export type ProvisionItem = z.infer<typeof provisionItemSchema>;

export const onboardingCaseSchema = z
  .object({
    id: z.string(),
    employee_id: str,
    employee_name: z.string().default(''),
    job_title: str,
    entity_name: str,
    start_date: str,
    status: str,
    pack: str,
    tasks_done: z.number().default(0),
    tasks_total: z.number().default(0),
    badges: z.array(z.string()).default([]),
  })
  .passthrough();
export type OnboardingCase = z.infer<typeof onboardingCaseSchema>;

export const onboardingDetailSchema = onboardingCaseSchema
  .extend({
    tasks: z.array(taskSchema).default([]),
    provisioning: z.array(provisionItemSchema).default([]),
    activation_at: str,
    create_accounts_at: str,
  })
  .passthrough();
export type OnboardingDetail = z.infer<typeof onboardingDetailSchema>;

const assetSchema = z
  .object({ id: z.string(), name: z.string(), tag: str, status: str, returned_at: str })
  .passthrough();

export const offboardingSchema = z
  .object({
    id: z.string(),
    employee_id: str,
    employee_name: z.string().default(''),
    job_title: str,
    entity_name: str,
    reason: str,
    last_day: str,
    status: str,
    access_status: z.string().default('scheduled'),
    tasks: z.array(taskSchema).default([]),
    access: z.array(provisionItemSchema).default([]),
    handover: z.array(z.object({ label: z.string(), value: z.string() })).default([]),
    assets: z.array(assetSchema).default([]),
    final_pay: z
      .object({
        status: str,
        currency: str,
        amount: z.number().nullish(),
        notes: str,
      })
      .passthrough()
      .nullish(),
    exit_interview: z.object({ status: str, scheduled_at: str, notes: str }).passthrough().nullish(),
  })
  .passthrough();
export type Offboarding = z.infer<typeof offboardingSchema>;

export const ACCESS_DONE = /revok|suspend|remov|deactiv|delet/i;
