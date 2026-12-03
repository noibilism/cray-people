import type { z } from 'zod';
import type {
  auditEventSchema,
  authSessionItemSchema,
  healthSchema,
  planSchema,
  platformTenantSchema,
  SessionData,
} from '@/lib/schemas';

/** Wire shapes (what the API sends), not the UI models the schemas transform them into. */
type RawTenant = z.input<typeof platformTenantSchema> & { employees?: number; active_users?: number; entities?: number; last_activity_at?: string };
type RawPlan = z.input<typeof planSchema>;
type RawAudit = z.input<typeof auditEventSchema>;
type RawHealth = z.input<typeof healthSchema>;
type RawSession = z.input<typeof authSessionItemSchema>;

export const MOCK_PASSWORD = 'CrayPeople#2026';
export const MOCK_MFA_CODE = '123456';

export interface MockAccount {
  key: string;
  password: string;
  mfa: boolean;
  session: SessionData;
}

const cray = {
  id: 't-cray',
  slug: 'cray',
  name: 'Cray Group',
  default_currency: 'NGN',
  country: 'NG',
  modules: ['people', 'payroll', 'timeoff'],
};

export const ACCOUNTS: MockAccount[] = [
  {
    key: 'amina',
    password: MOCK_PASSWORD,
    mfa: true,
    session: {
      user: {
        id: 'u-amina',
        email: 'amina.okafor@cray.test',
        name: 'Amina Okafor',
        title: 'HR administrator',
        roles: ['hr_admin'],
        entity_name: 'GPay Instant Solutions',
      },
      permissions: [
        'dashboard:read',
        'people:read',
        'people:write',
        'payroll:read',
        'payroll:run',
        'benefits:manage',
        'expenses:approve',
        'recruit:read',
        'performance:manage',
        'learning:manage',
        'surveys:manage',
        'assets:manage',
        'content:manage',
        'integrations:manage',
        'reports:read',
        'audit:read',
        'lifecycle:manage',
        'settings:manage',
        'timeoff:manage',
      ],
      tenant: cray,
    },
  },
  {
    key: 'tunde',
    password: MOCK_PASSWORD,
    mfa: false,
    session: {
      user: {
        id: 'u-tunde',
        email: 'tunde.bello@cray.test',
        name: 'Tunde Bello',
        title: 'Software engineer',
        roles: ['employee'],
        entity_name: 'Bloc MFB',
      },
      permissions: [],
      tenant: cray,
    },
  },
];

export const PLATFORM_ADMIN = {
  id: 'pa-1',
  email: 'super@cray-platform.test',
  name: 'Super Admin',
  role: 'owner',
};

const iso = (daysAgo: number) => new Date(Date.now() - daysAgo * 86_400_000).toISOString();
const ALL = [
  'people',
  'timeoff',
  'payroll',
  'benefits',
  'expenses',
  'recruitment',
  'performance',
  'learning',
  'surveys',
  'assets',
  'integrations',
  'lifecycle',
  'content',
  'reports',
];

/** Usage numbers live on /usage, not on the list (the API tenant object has no headcount). */
export const tenantStats: Record<string, { employees: number; active_users: number; entities: number }> = {
  't-cray': { employees: 268, active_users: 231, entities: 6 },
  't-acme': { employees: 12, active_users: 9, entities: 2 },
  't-zeta': { employees: 74, active_users: 0, entities: 1 },
  't-nova': { employees: 21, active_users: 0, entities: 1 },
};

export const tenants: RawTenant[] = [
  {
    id: 't-cray',
    slug: 'cray',
    name: 'Cray Group',
    status: 'active',
    plan_id: 'enterprise',
    country: 'NG',
    default_currency: 'NGN',
    modules: ALL,
    limits: { max_employees: 500, max_entities: 10, storage_mb: 200 * 1024 },
    branding: { primary_color: '#0B2E66', accent_color: '#F6CD58' },
    allow_support_access: true,
    suspended_at: null,
    deletion_scheduled_at: null,
    created_at: iso(420),
  },
  {
    id: 't-acme',
    slug: 'acme',
    name: 'Acme Holdings',
    status: 'trial',
    plan_id: 'growth',
    country: 'GH',
    default_currency: 'GHS',
    modules: ALL.slice(0, 8),
    limits: { max_employees: 50, max_entities: 2, storage_mb: 20 * 1024 },
    branding: {},
    allow_support_access: false,
    suspended_at: null,
    deletion_scheduled_at: null,
    created_at: iso(30),
  },
  {
    id: 't-zeta',
    slug: 'zeta-logistics',
    name: 'Zeta Logistics',
    status: 'suspended',
    plan_id: 'growth',
    country: 'KE',
    default_currency: 'KES',
    modules: ALL.slice(0, 6),
    limits: { max_employees: 100 },
    branding: {},
    allow_support_access: true,
    suspended_at: iso(40),
    deletion_scheduled_at: null,
    created_at: iso(200),
  },
  {
    id: 't-nova',
    slug: 'nova-health',
    name: 'Nova Health',
    status: 'pending_deletion',
    plan_id: 'starter',
    country: 'NG',
    default_currency: 'NGN',
    modules: ALL.slice(0, 4),
    limits: { max_employees: 25 },
    branding: {},
    allow_support_access: false,
    suspended_at: null,
    created_at: iso(300),
    deletion_scheduled_at: new Date(Date.now() + 12 * 86_400_000).toISOString(),
  },
];

export const plans: RawPlan[] = [
  { id: 'starter', name: 'Starter', limits: { max_employees: 25, max_entities: 1, storage_mb: 5 * 1024 }, modules: ALL.slice(0, 5), tenants: 1, active: true },
  { id: 'growth', name: 'Growth', limits: { max_employees: 100, max_entities: 3, storage_mb: 50 * 1024 }, modules: ALL.slice(0, 10), tenants: 2, active: true },
  { id: 'enterprise', name: 'Enterprise', limits: { storage_mb: 500 * 1024 }, modules: ALL, tenants: 1, active: true },
];

export const audit: RawAudit[] = Array.from({ length: 60 }, (_, i) => ({
  id: `a-${i}`,
  seq: 60 - i,
  occurred_at: iso(i / 4),
  actor_label: i % 3 === 0 ? 'super@cray-platform.test' : 'ops@cray-platform.test',
  action: ['tenant.create', 'tenant.update', 'tenant.suspend', 'plan.update', 'tenant.invite_admin'][
    i % 5
  ] as string,
  object_type: 'tenant',
  object_id: tenants[i % tenants.length]?.id ?? '',
  tenant: tenants[i % tenants.length]?.slug ?? null,
  ip: `102.89.${i % 200}.${(i * 7) % 250}`,
  result: i % 17 === 0 ? 'denied' : 'success',
}));

export const health: RawHealth = {
  db: { status: 'ok', latency_ms: 4 },
  queue: { status: 'not_configured' },
  migrations: { version: 960, pending: 0 },
  pool: { open: 4, in_use: 0, idle: 4, wait_count: 0 },
  tenants: { active: 2, suspended: 1, pending_deletion: 1 },
  job_lag: [],
};

export const sessions: RawSession[] = [
  {
    id: 's-1',
    kind: 'user',
    user_agent: 'Chrome on macOS',
    ip: '102.89.34.12',
    created_at: iso(1),
    last_used_at: iso(0),
    current: true,
  },
  {
    id: 's-2',
    kind: 'user',
    user_agent: 'Safari on iPhone',
    ip: '102.89.34.99',
    created_at: iso(6),
    last_used_at: iso(2),
    current: false,
  },
];
