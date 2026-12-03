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
  /** The API nests colours under `branding`; the flat fields stay for older payloads and mocks. */
  branding: z
    .object({
      primary_color: z.string().nullish(),
      accent_color: z.string().nullish(),
      logo_url: z.string().nullish(),
    })
    .nullish(),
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
  must_change_password: z.boolean().optional(),
  is_manager: z.boolean().optional(),
});
export type User = z.infer<typeof userSchema>;

/** Response of POST /auth/login (no MFA) and GET /auth/me */
export const sessionSchema = z.object({
  user: userSchema,
  permissions: z.array(z.string()).default([]),
  tenant: tenantRefSchema,
  /** GET /auth/me only. `impersonating` is true for a read-only support session. */
  session: z
    .object({
      impersonating: z.boolean().optional(),
      is_admin: z.boolean().optional(),
      mfa_verified: z.boolean().optional(),
      session_id: z.string().optional(),
    })
    .nullish(),
});
export type SessionData = z.infer<typeof sessionSchema>;

/**
 * Login answers, all at the top level (no `data` envelope): a session body, `{mfa_required:true, mfa_token}`, or
 * `{mfa_enrol_required:true, mfa_token}` when an admin must enrol an authenticator first. The enrolment form is
 * normalised to `mfa_required:true, mfa_enroll_required:true`.
 */
const mfaStepSchema = z
  .object({
    mfa_required: z.boolean().optional(),
    mfa_enrol_required: z.boolean().optional(),
    mfa_enroll_required: z.boolean().optional(),
    mfa_token: z.string(),
  })
  .transform((x) => ({
    mfa_required: true as const,
    mfa_token: x.mfa_token,
    mfa_enroll_required: Boolean(x.mfa_enrol_required ?? x.mfa_enroll_required),
  }));
export const loginResponseSchema = z.union([
  mfaStepSchema,
  sessionSchema.extend({ mfa_required: z.literal(false).optional() }),
]);
export type LoginResponse = z.infer<typeof loginResponseSchema>;

export const platformAdminSchema = z.object({
  id: idSchema,
  email: z.string(),
  name: z.string(),
  role: z.string().nullish(),
  mfa_verified: z.boolean().optional(),
});
export type PlatformAdmin = z.infer<typeof platformAdminSchema>;
export const platformSessionSchema = z.object({ admin: platformAdminSchema });
export type PlatformSessionData = z.infer<typeof platformSessionSchema>;
export const platformLoginResponseSchema = z.union([
  mfaStepSchema,
  platformSessionSchema.extend({ mfa_required: z.literal(false).optional() }),
]);

export const authSessionItemSchema = z
  .object({
  id: idSchema,
  device: z.string().nullish(),
  ip: z.string().nullish(),
  user_agent: z.string().nullish(),
  location: z.string().nullish(),
  created_at: isoDate,
  last_seen_at: isoDate.nullish(),
  /** API name for last_seen_at */
  last_used_at: isoDate.nullish(),
  kind: z.string().nullish(),
  current: z.boolean().default(false),
}).transform((x) => ({ ...x, last_seen_at: x.last_seen_at ?? x.last_used_at ?? null }));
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

/** Limits as the API stores them (`storage_mb`); the UI works in GB. */
export const tenantLimitsSchema = z
  .object({
    max_employees: z.number().int().nullish(),
    max_users: z.number().int().nullish(),
    max_entities: z.number().int().nullish(),
    storage_mb: z.number().nullish(),
    storage_gb: z.number().nullish(),
  })
  .transform(({ storage_mb, storage_gb, ...rest }) => ({
    ...rest,
    storage_gb: storage_gb ?? (storage_mb != null ? storage_mb / 1024 : undefined),
  }));
export type TenantLimits = z.infer<typeof tenantLimitsSchema>;

/** UI limits to the request body: integers only, unset keys omitted, GB to MB. */
export function limitsToApi(l: {
  max_employees?: number | null;
  max_users?: number | null;
  max_entities?: number | null;
  storage_gb?: number | null;
}): Record<string, number> {
  const out: Record<string, number> = {};
  if (l.max_employees != null) out.max_employees = l.max_employees;
  if (l.max_users != null) out.max_users = l.max_users;
  if (l.max_entities != null) out.max_entities = l.max_entities;
  if (l.storage_gb != null) out.storage_mb = Math.round(l.storage_gb * 1024);
  return out;
}

/**
 * Platform tenant as the API sends it (`plan_id`, `allow_support_access`, `deletion_scheduled_at`) mapped onto the
 * names the screens use (`plan`, `impersonation_allowed`, `deletion_scheduled_for`).
 */
export const platformTenantSchema = z
  .object({
    id: idSchema,
    slug: z.string(),
    name: z.string(),
    status: tenantStatusSchema,
    plan_id: z.string().nullish(),
    plan: z.string().nullish(),
    country: z.string().nullish(),
    default_currency: z.string().nullish(),
    modules: z.array(z.string()).nullish(),
    limits: tenantLimitsSchema.nullish(),
    branding: z
      .object({
        logo_url: z.string().nullish(),
        primary_color: z.string().nullish(),
        accent_color: z.string().nullish(),
      })
      .nullish(),
    allow_support_access: z.boolean().optional(),
    impersonation_allowed: z.boolean().optional(),
    suspended_at: isoDate.nullish(),
    suspend_reason: z.string().nullish(),
    employees: z.number().int().nullish(),
    active_users: z.number().int().nullish(),
    entities: z.number().int().nullish(),
    last_activity_at: isoDate.nullish(),
    created_at: isoDate,
    deletion_scheduled_at: isoDate.nullish(),
    deletion_scheduled_for: isoDate.nullish(),
  })
  .transform((t) => ({
    ...t,
    plan: t.plan ?? t.plan_id ?? '',
    modules: t.modules ?? [],
    limits: (t.limits ?? {}) as TenantLimits,
    branding: t.branding ?? {},
    impersonation_allowed: t.allow_support_access ?? t.impersonation_allowed ?? false,
    deletion_scheduled_for: t.deletion_scheduled_at ?? t.deletion_scheduled_for ?? null,
  }));
export type PlatformTenant = z.infer<typeof platformTenantSchema>;

export const tenantUsageSchema = z.object({
  employees: z.number().int().default(0),
  active_users: z.number().int().default(0),
  entities: z.number().int().nullish(),
  /** null until the storage meter exists */
  storage_bytes: z.number().nonnegative().nullish(),
  last_activity_at: isoDate.nullish(),
  logins_30d: z.array(z.number()).optional(),
});
export type TenantUsage = z.infer<typeof tenantUsageSchema>;

/** Plan: the API's id is the plan code; limits live in `limits`. There is no price in the API. */
export const planSchema = z
  .object({
    id: idSchema,
    code: z.string().optional(),
    name: z.string(),
    limits: tenantLimitsSchema.nullish(),
    modules: z.array(z.string()).default([]),
    tenants: z.number().int().nullish(),
    active: z.boolean().default(true),
  })
  .transform((p) => ({
    id: p.id,
    code: p.code ?? p.id,
    name: p.name,
    max_employees: p.limits?.max_employees ?? null,
    max_entities: p.limits?.max_entities ?? null,
    storage_gb: p.limits?.storage_gb ?? null,
    modules: p.modules,
    tenants: p.tenants ?? null,
    active: p.active,
  }));
export type Plan = z.infer<typeof planSchema>;

/** Platform audit row: API names (`occurred_at`, `actor_label`, `object_type`) mapped to the table's columns. */
export const auditEventSchema = z
  .object({
    id: idSchema,
    seq: z.number().optional(),
    occurred_at: isoDate.optional(),
    at: isoDate.optional(),
    actor_label: z.string().nullish(),
    actor: z.string().nullish(),
    action: z.string(),
    object_type: z.string().nullish(),
    object_id: z.string().nullish(),
    object: z.string().nullish(),
    tenant: z.string().nullish(),
    tenant_id: z.string().nullish(),
    ip: z.string().nullish(),
    result: z.string().nullish(),
    request_id: z.string().nullish(),
  })
  .transform((e) => ({
    id: e.id,
    at: e.occurred_at ?? e.at ?? '',
    actor: e.actor_label ?? e.actor ?? 'system',
    action: e.action,
    object: e.object ?? ([e.object_type, e.object_id].filter(Boolean).join(' ') || null),
    tenant: e.tenant ?? e.tenant_id ?? null,
    ip: e.ip ?? null,
    result: e.result ?? null,
    request_id: e.request_id ?? null,
  }));
export type AuditEvent = z.infer<typeof auditEventSchema>;

/** GET /platform/health. `tenants` is a count per status; `job_lag` is per tenant once queues exist. */
export const healthSchema = z
  .object({
    db: z.object({ status: z.string(), latency_ms: z.number().nullish() }),
    queue: z
      .object({
        status: z.string(),
        depth: z.number().nullish(),
        oldest_job_age_s: z.number().nullish(),
      })
      .default({ status: 'unknown' }),
    migrations: z.object({ version: z.number().nullish(), pending: z.number().nullish() }).nullish(),
    pool: z
      .object({
        open: z.number().nullish(),
        in_use: z.number().nullish(),
        idle: z.number().nullish(),
        wait_count: z.number().nullish(),
      })
      .nullish(),
    version: z.string().nullish(),
    tenants: z.union([z.record(z.string(), z.number()), z.array(z.unknown())]).nullish(),
    job_lag: z
      .array(z.object({ tenant: z.string(), job_lag_s: z.number(), failed_jobs: z.number().default(0) }))
      .default([]),
  })
  .transform((h) => ({
    ...h,
    tenantCounts: Array.isArray(h.tenants) ? {} : (h.tenants ?? {}),
    // legacy mock shape: tenants was the lag list
    job_lag:
      h.job_lag.length === 0 && Array.isArray(h.tenants)
        ? (h.tenants as { tenant: string; job_lag_s: number; failed_jobs?: number }[]).map((x) => ({
            tenant: x.tenant,
            job_lag_s: x.job_lag_s,
            failed_jobs: x.failed_jobs ?? 0,
          }))
        : h.job_lag,
  }));
export type Health = z.infer<typeof healthSchema>;

/** POST /platform/tenants/{id}/impersonate: a short lived read-only token for the tenant realm. */
export const impersonationSchema = z.object({
  expires_at: isoDate,
  /** Read-only tenant token; keep in memory only. */
  access_token: z.string().nullish(),
  read_only: z.boolean().optional(),
  as_user: z.object({ id: z.string().optional(), email: z.string().optional() }).nullish(),
  tenant: z.object({ id: z.string().optional(), slug: z.string().optional() }).nullish(),
  session_id: z.string().nullish(),
  url: z.string().nullish(),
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
