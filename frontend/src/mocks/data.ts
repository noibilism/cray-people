import type { AuditEvent, AuthSessionItem, Health, Plan, PlatformTenant, SessionData } from '@/lib/schemas';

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

export const tenants: PlatformTenant[] = [
  {
    id: 't-cray',
    slug: 'cray',
    name: 'Cray Group',
    status: 'active',
    plan: 'enterprise',
    country: 'NG',
    default_currency: 'NGN',
    modules: ALL,
    limits: { max_employees: 500, max_entities: 10, storage_gb: 200 },
    branding: { primary_color: '#0B2E66', accent_color: '#F6CD58' },
    impersonation_allowed: true,
    employees: 268,
    active_users: 231,
    entities: 6,
    last_activity_at: iso(0),
    created_at: iso(420),
  },
  {
    id: 't-acme',
    slug: 'acme',
    name: 'Acme Holdings',
    status: 'trial',
    plan: 'growth',
    country: 'GH',
    default_currency: 'GHS',
    modules: ALL.slice(0, 8),
    limits: { max_employees: 50, max_entities: 2, storage_gb: 20 },
    branding: {},
    impersonation_allowed: false,
    employees: 12,
    active_users: 9,
    entities: 2,
    last_activity_at: iso(1),
    created_at: iso(30),
  },
  {
    id: 't-zeta',
    slug: 'zeta-logistics',
    name: 'Zeta Logistics',
    status: 'suspended',
    plan: 'growth',
    country: 'KE',
    default_currency: 'KES',
    modules: ALL.slice(0, 6),
    limits: { max_employees: 100 },
    branding: {},
    impersonation_allowed: true,
    employees: 74,
    active_users: 0,
    entities: 1,
    last_activity_at: iso(40),
    created_at: iso(200),
  },
  {
    id: 't-nova',
    slug: 'nova-health',
    name: 'Nova Health',
    status: 'pending_deletion',
    plan: 'starter',
    country: 'NG',
    default_currency: 'NGN',
    modules: ALL.slice(0, 4),
    limits: { max_employees: 25 },
    branding: {},
    impersonation_allowed: false,
    employees: 21,
    active_users: 0,
    entities: 1,
    last_activity_at: iso(60),
    created_at: iso(300),
    deletion_scheduled_for: new Date(Date.now() + 12 * 86_400_000).toISOString(),
  },
];

export const plans: Plan[] = [
  {
    id: 'p-starter',
    code: 'starter',
    name: 'Starter',
    price_minor: 4900_00,
    currency: 'USD',
    max_employees: 25,
    max_entities: 1,
    storage_gb: 5,
    modules: ALL.slice(0, 5),
    tenants: 1,
    active: true,
  },
  {
    id: 'p-growth',
    code: 'growth',
    name: 'Growth',
    price_minor: 19900_00,
    currency: 'USD',
    max_employees: 100,
    max_entities: 3,
    storage_gb: 50,
    modules: ALL.slice(0, 10),
    tenants: 2,
    active: true,
  },
  {
    id: 'p-enterprise',
    code: 'enterprise',
    name: 'Enterprise',
    price_minor: null,
    currency: 'USD',
    max_employees: null,
    max_entities: null,
    storage_gb: 500,
    modules: ALL,
    tenants: 1,
    active: true,
  },
];

export const audit: AuditEvent[] = Array.from({ length: 60 }, (_, i) => ({
  id: `a-${i}`,
  at: iso(i / 4),
  actor: i % 3 === 0 ? 'super@cray-platform.test' : 'ops@cray-platform.test',
  action: ['tenant.create', 'tenant.update', 'tenant.suspend', 'plan.update', 'tenant.invite_admin'][
    i % 5
  ] as string,
  object: tenants[i % tenants.length]?.id ?? null,
  tenant: tenants[i % tenants.length]?.slug ?? null,
  ip: `102.89.${i % 200}.${(i * 7) % 250}`,
  result: i % 17 === 0 ? 'denied' : 'success',
  request_id: `req_${(100000 + i * 37).toString(36)}`,
}));

export const health: Health = {
  db: { status: 'ok', latency_ms: 4 },
  queue: { status: 'ok', depth: 12, oldest_job_age_s: 3 },
  version: '0.1.0',
  tenants: [
    { tenant: 'cray', job_lag_s: 2, failed_jobs: 0 },
    { tenant: 'acme', job_lag_s: 1, failed_jobs: 0 },
    { tenant: 'zeta-logistics', job_lag_s: 95, failed_jobs: 3 },
  ],
};

export const sessions: AuthSessionItem[] = [
  {
    id: 's-1',
    device: 'Chrome on macOS',
    ip: '102.89.34.12',
    location: 'Lagos, NG',
    created_at: iso(1),
    last_seen_at: iso(0),
    current: true,
  },
  {
    id: 's-2',
    device: 'Safari on iPhone',
    ip: '102.89.34.99',
    location: 'Lagos, NG',
    created_at: iso(6),
    last_seen_at: iso(2),
    current: false,
  },
];
