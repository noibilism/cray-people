import { z } from 'zod';
import { str } from '../common';

export const tenantSchema = z
  .object({
    id: z.string().optional(),
    slug: str,
    name: z.string(),
    status: str,
    plan: str,
    default_currency: str,
    country: str,
    branding: z.object({ logo_url: str, primary_color: str, accent_color: str }).passthrough().nullish(),
    settings: z
      .object({
        mfa_policy: str,
        retention_days: z.number().nullish(),
        working_week: z.array(z.string()).nullish(),
        fiscal_year_start: str,
        currencies: z.array(z.string()).nullish(),
        email_sender: str,
        careers_slug: str,
      })
      .passthrough()
      .nullish(),
    modules: z.union([z.array(z.string()), z.record(z.string(), z.unknown())]).nullish(),
    allow_support_access: z.boolean().nullish(),
  })
  .passthrough();
export type Tenant = z.infer<typeof tenantSchema>;

export const roleSchema = z
  .object({
    id: z.string(),
    key: z.string(),
    name: z.string(),
    description: str,
    system: z.boolean().default(false),
    permissions: z.array(z.string()).default([]),
    user_count: z.number().default(0),
  })
  .passthrough();
export type Role = z.infer<typeof roleSchema>;

export const permissionSchema = z
  .object({
    key: z.string(),
    module: z.string(),
    description: str,
    admin: z.boolean().nullish(),
    sensitive: z.boolean().nullish(),
  })
  .passthrough();
export type Permission = z.infer<typeof permissionSchema>;

export const userSchema = z
  .object({
    id: z.string(),
    email: z.string(),
    name: z.string(),
    status: z.string(),
    roles: z.array(z.string()).default([]),
    mfa_enabled: z.boolean().default(false),
    locked: z.boolean().default(false),
    last_login_at: str,
    entity_id: str,
  })
  .passthrough();
export type AdminUser = z.infer<typeof userSchema>;

export type RefKind = 'entities' | 'departments' | 'grades' | 'locations' | 'cost-centres';

export const MFA_POLICIES = [
  { value: 'optional', label: 'Optional for employees (always required for admins)' },
  { value: 'required', label: 'Required for everyone' },
];

export const roleKeyFrom = (name: string): string => {
  const k = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 40);
  return /^[a-z]/.test(k) ? k : `r_${k}`.slice(0, 41);
};
