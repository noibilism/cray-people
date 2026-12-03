import { z } from 'zod';

export const idSchema = z.string().min(1);
export const isoDate = z.string();

export const tenantRefSchema = z.object({
  id: idSchema,
  slug: z.string(),
  name: z.string(),
  logo_url: z.string().nullish(),
  primary_color: z.string().nullish(),
  default_currency: z.string().nullish(),
  country: z.string().nullish(),
  modules: z.array(z.string()).nullish(),
});
export type TenantRef = z.infer<typeof tenantRefSchema>;

export const userSchema = z.object({
  id: idSchema,
  email: z.string(),
  name: z.string(),
  title: z.string().nullish(),
  avatar_url: z.string().nullish(),
  entity_id: z.string().nullish(),
  entity_name: z.string().nullish(),
  employee_id: z.string().nullish(),
  roles: z.array(z.string()).default([]),
  mfa_enabled: z.boolean().optional(),
  is_manager: z.boolean().optional(),
});
export type User = z.infer<typeof userSchema>;

/** Response of POST /auth/login (no MFA) and GET /auth/me */
export const sessionSchema = z.object({
  user: userSchema,
  permissions: z.array(z.string()).default([]),
  tenant: tenantRefSchema,
});
export type SessionData = z.infer<typeof sessionSchema>;

export const loginResponseSchema = z.union([
  z.object({
    mfa_required: z.literal(true),
    mfa_token: z.string(),
    mfa_enroll_required: z.boolean().optional(),
  }),
  sessionSchema.extend({ mfa_required: z.literal(false).optional() }),
]);
export type LoginResponse = z.infer<typeof loginResponseSchema>;

export const platformAdminSchema = z.object({
  id: idSchema,
  email: z.string(),
  name: z.string(),
  role: z.string().nullish(),
});
export type PlatformAdmin = z.infer<typeof platformAdminSchema>;
export const platformSessionSchema = z.object({ admin: platformAdminSchema });
export type PlatformSessionData = z.infer<typeof platformSessionSchema>;
export const platformLoginResponseSchema = z.union([
  z.object({
    mfa_required: z.literal(true),
    mfa_token: z.string(),
    mfa_enroll_required: z.boolean().optional(),
  }),
  platformSessionSchema.extend({ mfa_required: z.literal(false).optional() }),
]);

export const authSessionItemSchema = z.object({
  id: idSchema,
  device: z.string().nullish(),
  ip: z.string().nullish(),
  user_agent: z.string().nullish(),
  location: z.string().nullish(),
  created_at: isoDate,
  last_seen_at: isoDate.nullish(),
  current: z.boolean().default(false),
});
export type AuthSessionItem = z.infer<typeof authSessionItemSchema>;

export const pageMetaSchema = z.object({ next_cursor: z.string().nullish(), total: z.number().nullish() });
export function pageOf<T extends z.ZodType>(item: T) {
  return z.object({ data: z.array(item), page: pageMetaSchema.default({}) });
}
export function dataOf<T extends z.ZodType>(item: T) {
  return z.object({ data: item });
}

export const moneySchema = z.object({ amount: z.number().int(), currency: z.string().length(3) });
export type Money = z.infer<typeof moneySchema>;

export const tenantStatusSchema = z.enum(['active', 'trial', 'suspended', 'pending_deletion', 'deleted']);
export type TenantStatus = z.infer<typeof tenantStatusSchema>;

export const tenantLimitsSchema = z.object({
  max_employees: z.number().int().nullish(),
  max_entities: z.number().int().nullish(),
  storage_gb: z.number().nullish(),
});

export const platformTenantSchema = z.object({
  id: idSchema,
  slug: z.string(),
  name: z.string(),
  status: tenantStatusSchema,
  plan: z.string(),
  country: z.string().nullish(),
  default_currency: z.string().nullish(),
  modules: z.array(z.string()).default([]),
  limits: tenantLimitsSchema.default({}),
  branding: z
    .object({
      logo_url: z.string().nullish(),
      primary_color: z.string().nullish(),
      accent_color: z.string().nullish(),
    })
    .default({}),
  impersonation_allowed: z.boolean().optional(),
  employees: z.number().int().nullish(),
  active_users: z.number().int().nullish(),
  entities: z.number().int().nullish(),
  last_activity_at: isoDate.nullish(),
  created_at: isoDate,
  deletion_scheduled_for: isoDate.nullish(),
});
export type PlatformTenant = z.infer<typeof platformTenantSchema>;

export const tenantUsageSchema = z.object({
  employees: z.number().int(),
  active_users: z.number().int(),
  entities: z.number().int().optional(),
  storage_bytes: z.number().nonnegative(),
  last_activity_at: isoDate.nullish(),
  logins_30d: z.array(z.number()).optional(),
});
export type TenantUsage = z.infer<typeof tenantUsageSchema>;

export const planSchema = z.object({
  id: idSchema,
  code: z.string(),
  name: z.string(),
  price_minor: z.number().int().nullish(),
  currency: z.string().nullish(),
  max_employees: z.number().int().nullish(),
  max_entities: z.number().int().nullish(),
  storage_gb: z.number().nullish(),
  modules: z.array(z.string()).default([]),
  tenants: z.number().int().nullish(),
  active: z.boolean().default(true),
});
export type Plan = z.infer<typeof planSchema>;

export const auditEventSchema = z.object({
  id: idSchema,
  at: isoDate,
  actor: z.string(),
  action: z.string(),
  object: z.string().nullish(),
  tenant: z.string().nullish(),
  ip: z.string().nullish(),
  result: z.string().nullish(),
  request_id: z.string().nullish(),
});
export type AuditEvent = z.infer<typeof auditEventSchema>;

export const healthSchema = z.object({
  db: z.object({ status: z.string(), latency_ms: z.number().nullish() }),
  queue: z.object({
    status: z.string(),
    depth: z.number().nullish(),
    oldest_job_age_s: z.number().nullish(),
  }),
  version: z.string().nullish(),
  tenants: z
    .array(z.object({ tenant: z.string(), job_lag_s: z.number(), failed_jobs: z.number().default(0) }))
    .default([]),
});
export type Health = z.infer<typeof healthSchema>;

export const impersonationSchema = z.object({
  expires_at: isoDate,
  url: z.string().nullish(),
  token: z.string().nullish(),
});

/** Single resources may arrive bare or wrapped as {data: ...}; accept both. */
export function oneOf<T extends z.ZodType>(item: T): z.ZodType<z.infer<T>> {
  const wrapped = z.object({ data: item }).transform((x) => (x as { data: z.infer<T> }).data);
  return z.union([wrapped, item]) as unknown as z.ZodType<z.infer<T>>;
}

export const PLATFORM_MODULES = [
  { key: 'people', label: 'People' },
  { key: 'timeoff', label: 'Time off' },
  { key: 'payroll', label: 'Payroll' },
  { key: 'benefits', label: 'Benefits and HMO' },
  { key: 'expenses', label: 'Expenses' },
  { key: 'recruitment', label: 'Recruitment' },
  { key: 'performance', label: 'Performance' },
  { key: 'learning', label: 'Learning' },
  { key: 'surveys', label: 'Surveys' },
  { key: 'assets', label: 'Assets' },
  { key: 'integrations', label: 'Integrations' },
  { key: 'lifecycle', label: 'Onboarding and offboarding' },
  { key: 'content', label: 'News and policies' },
  { key: 'reports', label: 'Reports' },
] as const;

export const COUNTRIES = [
  { code: 'NG', name: 'Nigeria', currency: 'NGN' },
  { code: 'GH', name: 'Ghana', currency: 'GHS' },
  { code: 'KE', name: 'Kenya', currency: 'KES' },
  { code: 'CA', name: 'Canada', currency: 'CAD' },
  { code: 'ZA', name: 'South Africa', currency: 'ZAR' },
  { code: 'GB', name: 'United Kingdom', currency: 'GBP' },
  { code: 'US', name: 'United States', currency: 'USD' },
] as const;
