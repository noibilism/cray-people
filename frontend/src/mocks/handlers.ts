import { http, HttpResponse, type HttpHandler } from 'msw';
import { moduleHandlers } from './modules';
import {
  ACCOUNTS,
  MOCK_MFA_CODE,
  MOCK_PASSWORD,
  PLATFORM_ADMIN,
  audit,
  health,
  plans,
  sessions,
  tenantStats,
  tenants,
} from './data';

const API = '*/api/v1';
const err = (status: number, code: string, message: string, details?: Record<string, unknown>) =>
  HttpResponse.json(
    {
      error: {
        code,
        message,
        details: details ?? {},
        request_id: `req_mock_${Math.random().toString(36).slice(2, 8)}`,
      },
    },
    { status },
  );

const cookieHeaders = (pairs: Record<string, string | null>): Headers => {
  const h = new Headers();
  for (const [k, v] of Object.entries(pairs)) {
    h.append(
      'Set-Cookie',
      v === null
        ? `${k}=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax`
        : `${k}=${v}; Path=/; ${k === 'cray_csrf' ? '' : 'HttpOnly; '}SameSite=Lax`,
    );
  }
  return h;
};

const accountByCookie = (cookies: Record<string, string>) =>
  ACCOUNTS.find((a) => `mock-${a.key}` === cookies.cray_at);
const mfaTokens = new Map<string, { kind: 'tenant' | 'platform'; key: string }>();

/** Handlers shared by Vitest, the browser worker and `npm run mock-api`. Page agents add their own below. */
export const handlers: HttpHandler[] = [
  // ---- tenant auth ----
  http.post(`${API}/auth/login`, async ({ request }) => {
    const body = (await request.json()) as { email?: string; password?: string };
    const acc = ACCOUNTS.find((a) => a.session.user.email === body.email?.toLowerCase());
    if (!acc || body.password !== MOCK_PASSWORD)
      return err(401, 'unauthenticated', 'Invalid email or password');
    if (acc.mfa) {
      const token = `mfa-${acc.key}-${Math.random().toString(36).slice(2)}`;
      mfaTokens.set(token, { kind: 'tenant', key: acc.key });
      return HttpResponse.json({ mfa_required: true, mfa_token: token });
    }
    return HttpResponse.json(acc.session, {
      headers: cookieHeaders({
        cray_at: `mock-${acc.key}`,
        cray_rt: `mock-rt-${acc.key}`,
        cray_csrf: 'csrf-mock',
      }),
    });
  }),
  http.post(`${API}/auth/mfa/verify`, async ({ request }) => {
    const body = (await request.json()) as { mfa_token?: string; code?: string; recovery_code?: string };
    const t = body.mfa_token ? mfaTokens.get(body.mfa_token) : undefined;
    if (!t || t.kind !== 'tenant') return err(401, 'unauthenticated', 'Challenge expired');
    if (body.code !== MOCK_MFA_CODE && body.recovery_code !== 'RECOVERY-1234')
      return err(401, 'unauthenticated', 'Invalid code');
    mfaTokens.delete(body.mfa_token as string);
    const acc = ACCOUNTS.find((a) => a.key === t.key)!;
    return HttpResponse.json(acc.session, {
      headers: cookieHeaders({
        cray_at: `mock-${acc.key}`,
        cray_rt: `mock-rt-${acc.key}`,
        cray_csrf: 'csrf-mock',
      }),
    });
  }),
  http.get(`${API}/auth/me`, ({ cookies }) => {
    const acc = accountByCookie(cookies);
    return acc ? HttpResponse.json(acc.session) : err(401, 'unauthenticated', 'Not signed in');
  }),
  http.post(`${API}/auth/refresh`, ({ cookies }) => {
    const m = /^mock-rt-(.+)$/.exec(cookies.cray_rt ?? '');
    return m
      ? new HttpResponse(null, { status: 204, headers: cookieHeaders({ cray_at: `mock-${m[1]}` }) })
      : err(401, 'unauthenticated', 'Refresh expired');
  }),
  http.post(
    `${API}/auth/logout`,
    () =>
      new HttpResponse(null, {
        status: 204,
        headers: cookieHeaders({ cray_at: null, cray_rt: null, cray_csrf: null }),
      }),
  ),
  http.post(`${API}/auth/password/forgot`, () => new HttpResponse(null, { status: 204 })),
  http.post(`${API}/auth/password/reset`, async ({ request }) => {
    const b = (await request.json()) as { token?: string };
    return b.token === 'expired'
      ? err(400, 'bad_request', 'Link expired')
      : new HttpResponse(null, { status: 204 });
  }),
  http.post(`${API}/auth/password/change`, async ({ request }) => {
    const b = (await request.json()) as { current_password?: string };
    return b.current_password === MOCK_PASSWORD
      ? new HttpResponse(null, { status: 204 })
      : err(422, 'validation_failed', 'Current password is incorrect', {
          fields: { current_password: 'Incorrect' },
        });
  }),
  http.get(`${API}/auth/sessions`, () =>
    HttpResponse.json({ data: sessions, page: { total: sessions.length } }),
  ),
  http.delete(`${API}/auth/sessions/:id`, () => new HttpResponse(null, { status: 204 })),
  http.get(`${API}/me/notifications`, () =>
    HttpResponse.json({
      data: [
        {
          id: 'n1',
          title: 'Your leave request was approved',
          body: '14 to 18 Dec',
          read: false,
          created_at: new Date().toISOString(),
        },
      ],
      page: { total: 1 },
    }),
  ),
  http.post(`${API}/me/notifications/:id/read`, () => new HttpResponse(null, { status: 204 })),

  // ---- platform auth ----
  http.post(`${API}/platform/auth/login`, async ({ request }) => {
    const b = (await request.json()) as { email?: string; password?: string };
    if (b.email?.toLowerCase() !== PLATFORM_ADMIN.email || b.password !== MOCK_PASSWORD)
      return err(401, 'unauthenticated', 'Invalid email or password');
    const token = `pmfa-${Math.random().toString(36).slice(2)}`;
    mfaTokens.set(token, { kind: 'platform', key: 'platform' });
    return HttpResponse.json({ mfa_required: true, mfa_token: token });
  }),
  http.post(`${API}/platform/auth/mfa/verify`, async ({ request }) => {
    const b = (await request.json()) as { mfa_token?: string; code?: string };
    const t = b.mfa_token ? mfaTokens.get(b.mfa_token) : undefined;
    if (!t || t.kind !== 'platform') return err(401, 'unauthenticated', 'Challenge expired');
    if (b.code !== MOCK_MFA_CODE) return err(401, 'unauthenticated', 'Invalid code');
    return HttpResponse.json(
      { admin: PLATFORM_ADMIN },
      { headers: cookieHeaders({ cray_pat: 'mock-platform', cray_csrf: 'csrf-mock' }) },
    );
  }),
  http.get(`${API}/platform/auth/me`, ({ cookies }) =>
    cookies.cray_pat
      ? HttpResponse.json({ admin: PLATFORM_ADMIN })
      : err(401, 'unauthenticated', 'Not signed in'),
  ),
  http.post(`${API}/platform/auth/refresh`, () => err(401, 'unauthenticated', 'Refresh expired')),
  http.post(
    `${API}/platform/auth/logout`,
    () => new HttpResponse(null, { status: 204, headers: cookieHeaders({ cray_pat: null }) }),
  ),

  // ---- platform console ----
  http.get(`${API}/platform/tenants`, ({ request }) => {
    const u = new URL(request.url);
    const q = (u.searchParams.get('q') ?? '').toLowerCase();
    const status = u.searchParams.get('status');
    const page = Number(u.searchParams.get('page') ?? 1);
    const limit = Number(u.searchParams.get('limit') ?? 25);
    const rows = tenants.filter(
      (t) => (!q || `${t.name} ${t.slug}`.toLowerCase().includes(q)) && (!status || t.status === status),
    );
    return HttpResponse.json({
      data: rows.slice((page - 1) * limit, page * limit),
      page: { total: rows.length },
    });
  }),
  http.post(`${API}/platform/tenants`, async ({ request }) => {
    const b = (await request.json()) as {
      name: string;
      slug: string;
      plan_id: string;
      country?: string;
      default_currency?: string;
      modules?: string[];
      limits?: object;
    };
    if (tenants.some((t) => t.slug === b.slug)) return err(409, 'conflict', 'Slug already taken');
    const t = {
      id: `t-${b.slug}`,
      slug: b.slug,
      name: b.name,
      status: 'active' as const,
      plan_id: b.plan_id,
      country: b.country ?? null,
      default_currency: b.default_currency ?? null,
      modules: b.modules ?? [],
      limits: b.limits ?? {},
      branding: {},
      allow_support_access: false,
      suspended_at: null,
      deletion_scheduled_at: null,
      created_at: new Date().toISOString(),
    };
    tenantStats[t.id] = { employees: 0, active_users: 0, entities: 0 };
    tenants.push(t as never);
    return HttpResponse.json({ data: t }, { status: 201 });
  }),
  http.get(`${API}/platform/tenants/:id`, ({ params }) => {
    const t = tenants.find((x) => x.id === params.id);
    return t ? HttpResponse.json({ data: t }) : err(404, 'not_found', 'Tenant not found');
  }),
  http.patch(`${API}/platform/tenants/:id`, async ({ params, request }) => {
    const t = tenants.find((x) => x.id === params.id);
    if (!t) return err(404, 'not_found', 'Tenant not found');
    Object.assign(t, await request.json());
    return HttpResponse.json({ data: t });
  }),
  http.post(`${API}/platform/tenants/:id/:action`, async ({ params, request }) => {
    const t = tenants.find((x) => x.id === params.id);
    if (!t) return err(404, 'not_found', 'Tenant not found');
    const body = (await request.json().catch(() => ({}))) as {
      minutes?: number;
      reason?: string;
      days?: number;
    };
    const needReason = (min: number) =>
      (body.reason ?? '').trim().length < min
        ? err(422, 'validation_failed', 'Validation failed', {
            fields: { reason: `Enter at least ${min} characters` },
          })
        : null;
    switch (params.action) {
      case 'suspend': {
        const bad = needReason(5);
        if (bad) return bad;
        t.status = 'suspended';
        t.suspended_at = new Date().toISOString();
        break;
      }
      case 'reactivate':
        t.status = 'active';
        t.suspended_at = null;
        break;
      case 'schedule-deletion': {
        const bad = needReason(5);
        if (bad) return bad;
        t.status = 'pending_deletion';
        t.deletion_scheduled_at = new Date(Date.now() + (body.days ?? 30) * 86_400_000).toISOString();
        break;
      }
      case 'cancel-deletion':
        t.status = 'active';
        t.deletion_scheduled_at = null;
        break;
      case 'invite-admin':
        return HttpResponse.json({ data: { invited: true } }, { status: 201 });
      case 'impersonate': {
        if (!t.allow_support_access) return err(403, 'forbidden', 'Tenant has not allowed support access');
        const bad = needReason(10);
        if (bad) return bad;
        if (!body.minutes || body.minutes > 30)
          return err(422, 'validation_failed', 'Validation failed', {
            fields: { minutes: 'Must be between 1 and 30' },
          });
        return HttpResponse.json({
          data: {
            access_token: 'mock-impersonation-token',
            as_user: { id: 'u-owner', email: `owner@${t.slug}.test` },
            expires_at: new Date(Date.now() + body.minutes * 60_000).toISOString(),
            read_only: true,
            session_id: 'mock-session',
            tenant: { id: t.id, slug: t.slug },
          },
        });
      }
      default:
        return err(404, 'not_found', 'Unknown action');
    }
    return HttpResponse.json({ data: t });
  }),
  http.get(`${API}/platform/tenants/:id/usage`, ({ params }) => {
    const t = tenants.find((x) => x.id === params.id);
    const st = t ? tenantStats[t.id] : undefined;
    return t && st
      ? HttpResponse.json({
          data: {
            ...st,
            users: st.active_users,
            audit_events: 12,
            limits: t.limits,
            modules: t.modules,
            plan_id: t.plan_id,
            status: t.status,
            storage_bytes: null,
            tenant_id: t.id,
            last_activity_at: new Date().toISOString(),
          },
        })
      : err(404, 'not_found', 'Tenant not found');
  }),
  http.get(`${API}/platform/plans`, () => HttpResponse.json({ data: plans, page: { total: plans.length } })),
  http.post(`${API}/platform/plans`, async ({ request }) => {
    const body = (await request.json()) as Record<string, unknown>;
    const p = { id: `p-${Date.now()}`, tenants: 0, ...body } as never;
    plans.push(p);
    return HttpResponse.json({ data: p }, { status: 201 });
  }),
  http.patch(`${API}/platform/plans/:id`, async ({ params, request }) => {
    const p = plans.find((x) => x.id === params.id);
    if (!p) return err(404, 'not_found', 'Plan not found');
    Object.assign(p, await request.json());
    return HttpResponse.json({ data: p });
  }),
  http.get(`${API}/platform/audit`, ({ request }) => {
    const u = new URL(request.url);
    const q = (u.searchParams.get('q') ?? '').toLowerCase();
    const tenant = u.searchParams.get('tenant');
    const limit = Number(u.searchParams.get('limit') ?? 50);
    const page = Number(u.searchParams.get('page') ?? 1);
    const tSlug = tenants.find((t) => t.id === tenant)?.slug;
    const rows = audit.filter(
      (a) =>
        (!q || `${a.actor_label} ${a.action} ${a.tenant}`.toLowerCase().includes(q)) &&
        (!tSlug || a.tenant === tSlug),
    );
    return HttpResponse.json({
      data: rows.slice((page - 1) * limit, page * limit),
      page: { total: rows.length },
    });
  }),
  http.get(`${API}/platform/health`, () => HttpResponse.json({ data: health })),
  http.get(`${API}/healthz`, () => HttpResponse.json({ status: 'ok' })),

  // ---- module handlers (owned by page agents) ----
  ...moduleHandlers,
];
