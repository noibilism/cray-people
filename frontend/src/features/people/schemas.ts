import { z } from 'zod';
import { str } from '../common';

/** Row of GET /admin/people. Unknown fields are kept (passthrough) so backend additions do not break the UI. */
export const personSchema = z
  .object({
    id: z.string(),
    employee_no: str,
    first_name: z.string().default(''),
    last_name: z.string().default(''),
    name: str,
    email: str,
    job_title: str,
    department: str,
    department_path: str,
    entity_id: str,
    entity_name: str,
    location: str,
    country: str,
    status: str,
    start_date: str,
    last_day: str,
    manager_id: str,
    manager_name: str,
    /** Onboarding steps that failed at hire and still need attention (create response only). */
    incomplete_steps: z.array(z.string()).optional(),
    avatar_url: str,
  })
  .passthrough();
export type Person = z.infer<typeof personSchema>;

export const personName = (p: Pick<Person, 'name' | 'first_name' | 'last_name'>): string =>
  p.name?.trim() || `${p.first_name} ${p.last_name}`.trim() || 'Unnamed';

const doc = z
  .object({
    id: z.string(),
    name: z.string(),
    type: str,
    status: str,
    verification: str,
    expiry_status: str,
    expires_at: str,
    url: str,
    reason: str,
    uploaded_at: str,
    size_bytes: z.number().nullish(),
  })
  .passthrough();
const device = z
  .object({ id: z.string(), name: z.string(), tag: str, issued_at: str, status: str })
  .passthrough();
const historyItem = z
  .object({
    id: z.string().optional(),
    kind: str,
    state: str,
    reason: str,
    effective_at: str,
    at: str,
    change: str,
    description: str,
    field: str,
    action: str,
    by: str,
    actor: str,
    approved_by: str,
  })
  .passthrough();
const access = z
  .object({ provider: z.string(), name: str, status: str, detail: str, last_sync_at: str })
  .passthrough();

const loginAccess = z
  .object({
    status: z.enum(['none', 'invited', 'active', 'disabled']).catch('none'),
    user_id: str,
    email: str,
    locked: z.boolean().nullish(),
    mfa_enabled: z.boolean().nullish(),
    last_login_at: str,
    invite_expires_at: str,
    invite_expired: z.boolean().nullish(),
  })
  .passthrough();

export const inviteLinkSchema = z
  .object({ invite_link: z.string().optional(), sent_to: z.string().optional(), expires_at: z.string(), user_id: z.string() })
  .passthrough();

export const personDetailSchema = personSchema
  .extend({
    probation_end: str,
    grade: str,
    grade_id: str,
    cost_centre: str,
    cost_centre_id: str,
    location_id: str,
    department_id: str,
    employment_type: str,
    overview: z
      .object({
        legal_name: str,
        date_of_birth: str,
        work_email: str,
        phone: str,
        home_address: str,
        personal_email: str,
        date_of_birth_masked: str,
        emergency_contact: str,
        emergency_contact_name: str,
        emergency_contact_phone: str,
        emergency_contact_relationship: str,
        national_id_masked: str,
        tax_id_masked: str,
        gender: str,
        marital_status: str,
        nationality: str,
        state_of_origin: str,
        lga: str,
        blood_group: str,
        genotype: str,
        alternate_phone: str,
        city: str,
        state: str,
        country_of_residence: str,
        next_of_kin_name: str,
        next_of_kin_relationship: str,
        next_of_kin_phone: str,
        next_of_kin_address: str,
      })
      .passthrough()
      .nullish(),
    job: z
      .object({
        job_title: str,
        department: str,
        department_path: str,
        grade: str,
        cost_centre: str,
        location: str,
        manager_name: str,
        manager_id: str,
        employment_type: str,
        start_date: str,
        probation_end: str,
      })
      .passthrough()
      .nullish(),
    pay: z
      .object({
        currency: str,
        base_salary: z.number().nullish(),
        pay_group: str,
        pay_frequency: str,
        bank_name: str,
        bank_account_masked: str,
        account_name: str,
        bank_effective_from: str,
        bank_on_hold: z.boolean().nullish(),
        bank_history: z
          .array(
            z
              .object({
                bank_name: str,
                account_number_masked: str,
                status: str,
                source: str,
                from: str,
                to: str,
              })
              .passthrough(),
          )
          .default([]),
        payroll_link: str,
        tax_id_masked: str,
        pension_pin_masked: str,
      })
      .passthrough()
      .nullish(),
    documents: z.array(doc).default([]),
    dependants: z
      .array(z.object({ id: z.string(), full_name: z.string(), relationship: z.string(), date_of_birth: str, gender: str }))
      .default([]),
    time_off: z
      .object({
        balances: z
          .array(z.object({ type: z.string(), balance: z.number(), unit: str }).passthrough())
          .default([]),
        requests: z
          .array(z.object({ id: z.string(), type: str, from: str, to: str, status: str }).passthrough())
          .default([]),
      })
      .nullish(),
    devices: z.array(device).default([]),
    learning: z
      .object({
        done: z.number().default(0),
        total: z.number().default(0),
        next_due: str,
        items: z.array(z.object({ title: z.string(), status: str, due: str }).passthrough()).default([]),
      })
      .nullish(),
    performance: z
      .object({
        cycle: str,
        rating: str,
        goals_progress: z.number().nullish(),
        reviews: z.array(z.object({ cycle: str, status: str, rating: str }).passthrough()).default([]),
      })
      .nullish(),
    access: z.array(access).default([]),
    login: loginAccess.nullish(),
    history: z.array(historyItem).default([]),
    offboarding_id: str,
  })
  .passthrough();
export type PersonDetail = z.infer<typeof personDetailSchema>;

export const changeRequestSchema = z
  .object({
    id: z.string(),
    employee_id: str,
    employee_name: str,
    field: z.string(),
    label: str,
    current: str,
    requested: str,
    status: z.string().default('pending'),
    created_at: str,
    reason: str,
  })
  .passthrough();
export type ChangeRequest = z.infer<typeof changeRequestSchema>;

export const importSummarySchema = z
  .object({
    created: z.number().default(0),
    updated: z.number().nullish(),
    skipped: z.number().nullish(),
    failed: z.number().nullish(),
    /** False when rows failed and the import is all-or-nothing: nothing was saved. */
    committed: z.boolean().nullish(),
    errors: z
      .array(z.object({ row: z.number().nullish(), field: z.string().nullish(), message: z.string() }))
      .default([]),
  })
  .passthrough();
export type ImportSummary = z.infer<typeof importSummarySchema>;

export const revealSchema = z.object({ field: z.string(), value: z.string() }).passthrough();

export const refItemSchema = z
  .object({ id: z.string(), name: z.string(), code: str, entity_id: str })
  .passthrough();
export type RefItem = z.infer<typeof refItemSchema>;

export const PEOPLE_STATUSES = [
  { value: 'active', label: 'Active' },
  { value: 'probation', label: 'Probation' },
  { value: 'on_leave', label: 'On leave' },
  { value: 'pre_hire', label: 'Pre-hire' },
  { value: 'leaving', label: 'Leaving' },
  { value: 'terminated', label: 'Terminated' },
];

export const EXIT_REASONS = [
  { value: 'resignation', label: 'Resignation' },
  { value: 'dismissal', label: 'Dismissal' },
  { value: 'redundancy', label: 'Redundancy' },
  { value: 'end_of_contract', label: 'End of contract' },
  { value: 'retirement', label: 'Retirement' },
  { value: 'other', label: 'Other' },
];

export const newPersonSchema = z.object({
  first_name: z.string().trim().min(1, 'First name is required').max(80),
  last_name: z.string().trim().min(1, 'Last name is required').max(80),
  email: z.string().trim().min(1, 'Email is required').email('Enter a valid email address'),
  entity_id: z.string().optional(),
  job_title: z.string().trim().max(120).optional(),
  department: z.string().trim().max(120).optional(),
  start_date: z.string().optional(),
});
export type NewPerson = z.infer<typeof newPersonSchema>;
/** The same form when the system creates the work email, so no address is typed. */
export const newPersonNoEmailSchema = newPersonSchema.omit({ email: true });

export const workEmailSuggestionSchema = z.object({
  connected: z.boolean(),
  domain: z.string().default(''),
  options: z
    .array(z.object({ email: z.string(), available: z.boolean(), reason: z.string().nullish() }))
    .default([]),
});
export type WorkEmailSuggestion = z.infer<typeof workEmailSuggestionSchema>;

export const bankSchema = z
  .object({
    bank_name: str,
    account_name: str,
    account_number_masked: str,
    currency: str,
    effective_from: str,
    on_hold: z.boolean().nullish(),
  })
  .passthrough();

export const loginUserSchema = z
  .object({ id: z.string(), email: z.string(), name: str, status: z.string(), roles: z.array(z.string()).default([]) })
  .passthrough();
