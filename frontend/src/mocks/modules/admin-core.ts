import { payScaleHandlers, resetPayScaleMock } from './pay-scales';
import { http, HttpResponse, type HttpHandler } from 'msw';
import { departmentHandlers, mockDepartmentLabel, mockDepartmentSubtree, resetDepartmentsMock } from './departments';
import { API, mockErr, mockId, mockPage } from './ops-util';

/**
 * MSW handlers for admin part A: dashboard, people, onboarding/offboarding, settings.
 * State is module-level and resettable with `resetAdminCoreMock()` (used by the tests).
 */

const ENTITIES = [
  { id: 'e-gpay', code: 'GPAY', name: 'GPay Instant Solutions', country: 'NG', currency: 'NGN', status: 'active' },
  { id: 'e-bloc', code: 'BLOC', name: 'Bloc MFB', country: 'NG', currency: 'NGN', status: 'active' },
  { id: 'e-mamlaka', code: 'MAML', name: 'Mamlaka', country: 'KE', currency: 'KES', status: 'active' },
];

interface P {
  id: string;
  employee_no: string;
  first_name: string;
  last_name: string;
  email: string;
  job_title: string;
  department: string;
  department_id?: string;
  entity_id: string;
  entity_name: string;
  location: string;
  country: string;
  status: string;
  start_date: string;
  last_day?: string;
  history: { id: string; at: string; change: string; by: string }[];
  offboarding_id?: string;
  /** Record tab state: overlays on top of the static detail blocks. */
  ov?: Record<string, unknown>;
  payx?: Record<string, unknown>;
  docs?: Record<string, unknown>[];
  banks?: Record<string, unknown>[];
  notes?: Record<string, unknown>[];
  /** Id of the login in `users` (people without one show the invited default). */
  loginUser?: string;
  devs?: Record<string, unknown>[];
  deps?: Record<string, unknown>[];
}

let people: P[] = [];
let cr: { id: string; employee_id: string; field: string; label: string; current: string; requested: string; status: string }[] = [];
let refs: Record<string, Record<string, unknown>[]> = {};
let roles: Record<string, unknown>[] = [];
let users: Record<string, unknown>[] = [];
let onboarding: { id: string; employee_id: string; employee_name: string; start_date: string; tasks: { id: string; title: string; owner: string; done: boolean }[]; provisioning: Record<string, unknown>[] }[] = [];
let offboarding: Record<string, unknown>[] = [];
let tenant: Record<string, unknown> = {};

export function resetAdminCoreMock() {
  resetDepartmentsMock();
  resetPayScaleMock();
  const mk = (i: number, f: string, l: string, e: (typeof ENTITIES)[number], status = 'active'): P => ({
    id: `p-${i}`,
    employee_no: `CRY-${String(100 + i).padStart(4, '0')}`,
    first_name: f,
    last_name: l,
    email: `${f}.${l}@cray.test`.toLowerCase(),
    job_title: i % 2 ? 'Backend Engineer' : 'Operations Associate',
    department: i % 2 ? 'Engineering' : 'Operations',
    department_id: i % 2 ? 'd1' : 'd-ops',
    entity_id: e.id,
    entity_name: e.name,
    location: 'Lagos',
    country: e.country,
    status,
    start_date: '2025-01-09',
    history: [{ id: `h-${i}`, at: '2025-01-09T09:00:00Z', change: 'Joined on probation', by: 'System, on hire' }],
  });
  people = [
    mk(1, 'Tunde', 'Bello', ENTITIES[0]!),
    mk(2, 'Esi', 'Adjei', ENTITIES[1]!, 'probation'),
    { ...mk(3, 'Wanjiru', 'Kamau', ENTITIES[2]!, 'on_leave'), department: 'Platform', department_id: 'd-plt', loginUser: 'u-wanjiru' },
  ];
  cr = [{ id: 'cr-1', employee_id: 'p-1', field: 'bank_account', label: 'Bank detail change', current: '****1234', requested: '****9876', status: 'pending' }];
  refs = {
    grades: [{ id: 'g1', code: 'L5', name: 'Senior', level: 5, active: true }],
    locations: [{ id: 'l1', code: 'LOS', name: 'Lagos HQ', city: 'Lagos', country: 'NG', active: true }],
    'cost-centres': [],
    entities: ENTITIES.map((e) => ({ ...e })),
  };
  roles = [
    { id: 'r1', key: 'hr_admin', name: 'HR admin', description: 'HR operations', system: true, permissions: ['people:read', 'people:write'], user_count: 1 },
    { id: 'r2', key: 'employee', name: 'Employee', description: '', system: true, permissions: ['me:access'], user_count: 268 },
  ];
  users = [
    { id: 'u-amina', email: 'amina.okafor@cray.test', name: 'Amina Okafor', status: 'active', roles: ['hr_admin', 'employee'], mfa_enabled: true, locked: false, last_login_at: '2026-12-02T08:00:00Z' },
    { id: 'u-tunde', email: 'tunde.bello@cray.test', name: 'Tunde Bello', status: 'active', roles: ['employee'], mfa_enabled: false, locked: false, last_login_at: null },
    { id: 'u-wanjiru', email: 'wanjiru.kamau@cray.test', name: 'Wanjiru Kamau', status: 'active', roles: ['employee'], mfa_enabled: false, locked: false, last_login_at: null },
  ];
  onboarding = [
    {
      id: 'on-1',
      employee_id: 'p-2',
      employee_name: 'Esi Adjei',
      start_date: new Date(Date.now() + 5 * 86_400_000).toISOString().slice(0, 10),
      tasks: [
        { id: 't1', title: 'Sign employment contract', owner: 'HR', done: false },
        { id: 't2', title: 'Create email and SSO account', owner: 'IT', done: true },
      ],
      provisioning: [
        { id: 'a1', provider: 'google_workspace', name: 'Google Workspace', detail: 'Mailbox, suspended until day 1', status: 'created' },
        { id: 'a2', provider: 'gitlab', name: 'GitLab', detail: 'Group cray/internal', status: 'failed', error: 'Token expired' },
      ],
    },
  ];
  offboarding = [
    {
      id: 'off-1',
      employee_id: 'p-1',
      employee_name: 'Tunde Bello',
      job_title: 'Operations Associate',
      entity_name: 'GPay Instant Solutions',
      reason: 'resignation',
      last_day: '2026-12-18',
      status: 'in_progress',
      access_status: 'scheduled',
      tasks: [{ id: 'x1', title: 'Exit interview booked', owner: 'HR', done: false }],
      access: [{ id: 'ac1', provider: 'slack', name: 'Slack', detail: 'Deactivate, sign out everywhere', status: 'scheduled' }],
      handover: [{ label: 'Drive files owner', value: 'Olusayo Adeyemi' }],
      assets: [{ id: 'as1', name: 'Laptop CRY-LT-0418', tag: 'CRY-LT-0418', status: 'assigned' }],
      final_pay: { status: 'pending', currency: 'NGN', amount: 25000000 },
      exit_interview: { status: 'not_booked' },
    },
  ];
  tenant = {
    id: 't-cray', slug: 'cray', name: 'Cray Group', status: 'active', plan: 'enterprise', default_currency: 'NGN', country: 'NG',
    branding: { logo_url: '', primary_color: '#0B2E66', accent_color: '#F6CD58' },
    settings: { mfa_policy: 'optional', retention_days: 365, working_week: ['mon', 'tue', 'wed', 'thu', 'fri'], email_sender: 'people@cray.test' },
    modules: ['people', 'payroll', 'timeoff'], allow_support_access: false,
  };
}
resetAdminCoreMock();

/** Attrition groups by department path, cut to the first `level` levels (`dept_level`; 0 = the full path). */
function attritionRows(level: number) {
  const leaves = [
    { path: 'Operations', value: 14 },
    { path: 'Engineering / Platform', value: 10 },
    { path: 'Engineering / Mobile', value: 8 },
    { path: 'Finance / Accounts / Accounts Payable', value: 6 },
  ];
  const grouped = new Map<string, { sum: number; n: number }>();
  for (const l of leaves) {
    const key = level > 0 ? l.path.split(' / ').slice(0, level).join(' / ') : l.path;
    const g = grouped.get(key) ?? { sum: 0, n: 0 };
    grouped.set(key, { sum: g.sum + l.value, n: g.n + 1 });
  }
  return [...grouped].map(([name, g]) => ({ name, value: Math.round(g.sum / g.n) }));
}

const dashboard = (entity: string | null, deptLevel = 1) => {
  const scale = entity ? 0.3 : 1;
  const n = (x: number) => Math.round(x * scale);
  return {
    updated_at: '2026-12-03T07:42:00Z',
    currency: entity ? (ENTITIES.find((e) => e.id === entity)?.currency ?? 'NGN') : 'NGN',
    entity_count: entity ? 1 : 6,
    kpis: {
      headcount: { value: n(268), delta: 7.6, sub: '+19 vs Dec 2025', spark: [240, 246, 250, 255, 262, n(268)] },
      payroll_cost: { value: n(41_200_000_000), delta: 4.1, sub: 'Dec projected', spark: [38, 39, 39.5, 40, 41, 41.2] },
      attrition: { value: 11.4, delta: -1.2, sub: 'Target under 12%', spark: [13, 12.6, 12.2, 11.9, 11.4] },
      open_vacancies: { value: 14, delta: 3, sub: '4 in final stage', spark: [9, 10, 11, 12, 14] },
      time_to_hire: { value: 31, delta: -5, sub: 'Target 30 d', spark: [38, 36, 34, 33, 31] },
      compliance: { value: 82, delta: 6, sub: 'Training and docs', spark: [70, 74, 78, 80, 82] },
    },
    headcount: { labels: ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun'], values: [240, 246, 250, 255, 262, n(268)], hires: [4, 8, 5, 7, 9, 6], exits: [2, 2, 1, 2, 2, 3] },
    headcount_by_entity: ENTITIES.map((e, i) => ({ name: e.name, value: [92, 61, 48][i]! })),
    payroll_by_entity: { labels: ['Oct', 'Nov', 'Dec'], series: [{ name: 'GPay', values: [1.4e10, 1.5e10, 1.5e10] }, { name: 'Bloc', values: [9e9, 9.2e9, 9.4e9] }] },
    attrition_by_department: { target: 12, rows: attritionRows(deptLevel) },
    funnel: [{ name: 'Applied', value: 420 }, { name: 'Screened', value: 190 }, { name: 'Interview', value: 64 }, { name: 'Offer', value: 14 }, { name: 'Hired', value: 11 }],
    approvals: {
      total: 9,
      breached: 1,
      items: [{ id: 'ap1', type: 'Bank detail change', employee: 'Tunde Bello', department: 'Operations', entity: 'GPay Instant Solutions', waiting: '2 days', href: '/admin/people/p-1' }],
    },
    payroll_run: { title: 'December payroll run', subtitle: 'Nigeria · 188 people', current: 1, steps: [{ label: 'Inputs lock', date: '15 Dec' }, { label: 'Calculate', date: '18 Dec' }, { label: 'Approve', date: '21 Dec' }, { label: 'Pay', date: '25 Dec' }], href: '/admin/payroll' },
    compliance: { rows: ['Customer care', 'Engineering'], cols: ['AML', 'Data', 'InfoSec'], values: [[96, 88, 71], [88, 90, 94]] },
    attention: [{ key: 'ids', label: 'ID documents expiring', detail: '4 within 30 days', count: 4, href: '/admin/people' }],
    provisioning: [{ provider: 'google_workspace', name: 'Google Workspace', status: 'healthy', detail: 'Healthy' }, { provider: 'jira', name: 'Jira', status: 'failed', detail: '2 failed syncs' }],
    upcoming: [{ date: 'Mon 7 Dec', title: '6 joiners', detail: 'GPay 3 · Bloc 2 · Mamlaka 1', count: 6, kind: 'onboarding' }],
  };
};

const detail = (p: P) => ({
  ...p,
  ...(mockDepartmentLabel(p.department_id) ?? {}),
  overview: { legal_name: `${p.first_name} Kofi ${p.last_name}`, work_email: p.email, phone: '+234 801 000 0000', national_id_masked: '****4821', tax_id_masked: '****0099', ...p.ov },
  job: { job_title: p.job_title, department: p.department, department_path: mockDepartmentLabel(p.department_id)?.department_path ?? p.department, location: p.location, start_date: p.start_date },
  pay: {
    currency: p.country === 'KE' ? 'KES' : 'NGN', base_salary: 45_000_000, pay_group: 'Monthly', bank_name: 'Access Bank', account_name: `${p.first_name} ${p.last_name}`, bank_account_masked: '****1234', tax_id_masked: '****0099',
    payroll_link: `/admin/payroll?employee=${p.id}`, bank_history: p.banks ?? [], ...p.payx,
  },
  dependants: p.deps ?? [],
  documents: p.docs ?? [{ id: 'd1', name: 'Employment contract', type: 'contract', status: 'verified', verification: 'verified', expires_at: null }],
  devices: p.devs ?? [{ id: 'dv1', name: 'Laptop CRY-LT-0418', tag: 'CRY-LT-0418', issued_at: '2025-01-09', status: 'Acknowledged' }],
  access: [{ provider: 'slack', name: 'Slack', status: 'active' }],
  login: (() => {
    const u = users.find((x) => x.id === p.loginUser);
    return u ? { status: u.status, user_id: u.id, email: u.email, last_login_at: u.last_login_at ?? null } : { status: 'invited', invite_expires_at: null, invite_expired: false };
  })(),
  history: [...(p.notes ?? []), ...p.history],
});

const body = async (req: Request) => (await req.json().catch(() => ({}))) as Record<string, unknown>;

export const adminCoreHandlers: HttpHandler[] = [
  ...departmentHandlers,
  ...payScaleHandlers,
  http.get(`${API}/admin/dashboard`, ({ request }) => HttpResponse.json({ data: dashboard(new URL(request.url).searchParams.get('entity'), Number(new URL(request.url).searchParams.get('dept_level') ?? 1)) })),
  http.get(`${API}/admin/entities`, () => mockPage(refs.entities ?? [])),
  http.post(`${API}/admin/entities`, async ({ request }) => {
    const b = await body(request);
    const row = { id: mockId('e'), status: 'active', ...b };
    refs.entities = [...(refs.entities ?? []), row];
    return HttpResponse.json({ data: row }, { status: 201 });
  }),
  http.patch(`${API}/admin/:kind/:id`, async ({ params, request }) => {
    const kind = String(params.kind);
    if (!['entities', 'grades', 'locations', 'cost-centres'].includes(kind)) return;
    const b = await body(request);
    refs[kind] = (refs[kind] ?? []).map((r) => (r.id === params.id ? { ...r, ...b } : r));
    return HttpResponse.json({ data: refs[kind]!.find((r) => r.id === params.id) });
  }),
  ...['grades', 'locations', 'cost-centres'].flatMap((k) => [
    http.get(`${API}/admin/${k}`, () => mockPage(refs[k] ?? [])),
    http.post(`${API}/admin/${k}`, async ({ request }) => {
      const b = await body(request);
      if (!b.code) return mockErr(422, 'validation_failed', 'Invalid', { fields: { code: 'is required' } });
      const row = { id: mockId(k), active: true, ...b };
      refs[k] = [...(refs[k] ?? []), row];
      return HttpResponse.json({ data: row }, { status: 201 });
    }),
  ]),

  http.get(`${API}/admin/people/export`, () => new HttpResponse('first_name,last_name\nA,B\n', { headers: { 'Content-Type': 'text/csv' } })),
  http.post(`${API}/admin/people/import`, () => HttpResponse.json({ data: { created: 1, updated: 0, skipped: 0, errors: [] } })),
  http.get(`${API}/admin/people`, ({ request }) => {
    const u = new URL(request.url).searchParams;
    const q = (u.get('q') ?? '').toLowerCase();
    const rows = people.filter(
      (p) =>
        (!q || `${p.first_name} ${p.last_name} ${p.email}`.toLowerCase().includes(q)) &&
        (!u.get('entity') || p.entity_id === u.get('entity')) &&
        (!u.get('status') || p.status === u.get('status')) &&
        (!u.get('country') || p.country === u.get('country')) &&
        (!u.get('department') ||
          (u.get('include_descendants') === 'false'
            ? p.department_id === u.get('department')
            : mockDepartmentSubtree(u.get('department')!).includes(p.department_id ?? ''))),
    );
    return mockPage(rows.map((r) => ({ ...r, ...(mockDepartmentLabel(r.department_id) ?? {}), history: undefined })), rows.length);
  }),
  http.post(`${API}/admin/people`, async ({ request }) => {
    const b = await body(request);
    const errs: Record<string, string> = {};
    if (people.some((p) => p.email === String(b.email).toLowerCase())) errs.email = 'is already in use';
    if (!b.entity_id) errs.entity = 'is required';
    if (Object.keys(errs).length) return mockErr(422, 'validation_failed', 'Validation failed', { fields: errs });
    const ent = ENTITIES.find((e) => e.id === b.entity_id) ?? ENTITIES[0]!;
    const p: P = {
      id: mockId('p'), employee_no: 'CRY-9999', first_name: String(b.first_name), last_name: String(b.last_name), email: String(b.email).toLowerCase(),
      job_title: String(b.job_title ?? ''), department: String(b.department ?? ''), entity_id: ent.id, entity_name: ent.name, location: 'Lagos', country: ent.country,
      status: 'pre_hire', start_date: String(b.start_date ?? ''), history: [{ id: mockId('h'), at: new Date().toISOString(), change: 'Created', by: 'Amina Okafor' }],
    };
    people = [p, ...people];
    return HttpResponse.json({ data: p }, { status: 201 });
  }),
  http.patch(`${API}/admin/people/:id/profile`, async ({ params, request }) => {
    const b = await body(request);
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    const phone = b.emergency_contact_phone;
    if (typeof phone === 'string' && phone && !/^\+?[0-9][0-9 ()-]{5,30}$/.test(phone)) return mockErr(422, 'validation_failed', 'Invalid', { fields: { emergency_contact_phone: 'must be a valid phone number' } });
    if (typeof b.national_id === 'string' && b.national_id.length < 4) return mockErr(422, 'validation_failed', 'Invalid', { fields: { national_id: 'must be 4 to 40 characters' } });
    const ov: Record<string, unknown> = { ...p.ov };
    for (const [k, v] of Object.entries(b)) {
      if (k === 'address') ov.home_address = v;
      else if (k === 'national_id') ov.national_id_masked = `****${String(v).slice(-4)}`;
      else if (k === 'tax_id') p.payx = { ...p.payx, tax_id_masked: `****${String(v).slice(-4)}` };
      else if (k === 'pension_pin') p.payx = { ...p.payx, pension_pin_masked: `****${String(v).slice(-4)}` };
      else if (k === 'date_of_birth') ov.date_of_birth_masked = '****';
      else ov[k] = v;
    }
    p.ov = ov;
    return HttpResponse.json({ data: { employee_id: p.id, changed_fields: Object.keys(b) } });
  }),
  http.post(`${API}/admin/people/:id/dependants`, async ({ params, request }) => {
    const b = await body(request);
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    if (!b.full_name) return mockErr(422, 'validation_failed', 'Invalid', { fields: { full_name: 'is required' } });
    const d = { id: mockId('dep'), full_name: String(b.full_name), relationship: String(b.relationship ?? 'other'), date_of_birth: (b.date_of_birth as string) ?? null, gender: (b.gender as string) ?? null };
    p.deps = [...(p.deps ?? []), d];
    return HttpResponse.json({ data: d }, { status: 201 });
  }),
  http.delete(`${API}/admin/people/:id/dependants/:depId`, ({ params }) => {
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    p.deps = (p.deps ?? []).filter((d) => d.id !== params.depId);
    return HttpResponse.json({ data: { ok: true } });
  }),
  http.put(`${API}/admin/people/:id/bank`, async ({ params, request }) => {
    const b = await body(request);
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    if (!String(b.account_name ?? '').toLowerCase().includes(p.last_name.toLowerCase())) return mockErr(422, 'validation_failed', 'Invalid', { fields: { account_name: `does not match the employee's name (${p.first_name} ${p.last_name})` } });
    const eff = '2026-12-09';
    p.banks = [{ bank_name: p.payx?.bank_name ?? 'Access Bank', account_number_masked: String(p.payx?.bank_account_masked ?? '****1234'), status: 'superseded', source: 'hr', from: '2025-01-09T00:00:00Z' }, ...(p.banks ?? [])];
    p.banks = [{ bank_name: String(b.bank_name), account_number_masked: `****${String(b.account_number).slice(-4)}`, status: 'active', source: 'hr', from: new Date().toISOString() }, ...p.banks.slice(1)];
    p.payx = { ...p.payx, bank_name: b.bank_name, account_name: b.account_name, bank_account_masked: `****${String(b.account_number).slice(-4)}`, bank_on_hold: true, bank_effective_from: eff };
    return HttpResponse.json({ data: { bank_name: b.bank_name, account_name: b.account_name, account_number_masked: `****${String(b.account_number).slice(-4)}`, effective_from: eff, on_hold: true } });
  }),
  http.post(`${API}/admin/people/:id/documents`, async ({ params, request }) => {
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    const fd = await request.formData();
    const doc = { id: mockId('doc'), name: String(fd.get('name') || (fd.get('file') as File).name), type: String(fd.get('type')), status: 'verified', verification: 'verified', expires_at: fd.get('expires_at') ? String(fd.get('expires_at')) : null };
    p.docs = [doc, ...(p.docs ?? [{ id: 'd1', name: 'Employment contract', type: 'contract', status: 'verified', verification: 'verified', expires_at: null }])];
    return HttpResponse.json({ data: doc }, { status: 201 });
  }),
  http.delete(`${API}/admin/people/:id/documents/:docId`, ({ params }) => {
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    p.docs = (p.docs ?? [{ id: 'd1', name: 'Employment contract', type: 'contract', status: 'verified', verification: 'verified', expires_at: null }]).filter((d) => d.id !== params.docId);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${API}/admin/people/:id/documents/:docId/:decision`, async ({ params, request }) => {
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    const b = await body(request);
    if (params.decision === 'reject' && !String(b.reason ?? '').trim()) return mockErr(422, 'validation_failed', 'Invalid', { fields: { reason: 'is required' } });
    const st = params.decision === 'verify' ? 'verified' : 'rejected';
    p.docs = (p.docs ?? []).map((d) => (d.id === params.docId ? { ...d, status: st, verification: st, reason: b.reason ?? null } : d));
    return HttpResponse.json({ data: { id: params.docId, status: st } });
  }),
  http.post(`${API}/admin/people/:id/history`, async ({ params, request }) => {
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    const b = await body(request);
    const e = { id: mockId('h'), kind: 'note', state: 'applied', effective_at: String(b.effective ?? '2026-12-04'), at: new Date().toISOString(), change: String(b.note), by: 'Amina Okafor' };
    p.notes = [e, ...(p.notes ?? [])];
    return HttpResponse.json({ data: e }, { status: 201 });
  }),
  http.get(`${API}/admin/leave/types`, () => mockPage([{ id: 'lt1', code: 'annual', name: 'Annual leave', active: true }, { id: 'lt2', code: 'sick', name: 'Sick leave', active: true }])),
  http.post(`${API}/admin/leave/adjust`, async ({ request }) => {
    const b = await body(request);
    if (!String(b.reason ?? '').trim()) return mockErr(422, 'validation_failed', 'Invalid', { fields: { reason: 'is required' } });
    return HttpResponse.json({ data: { ok: true } }, { status: 201 });
  }),
  http.get(`${API}/admin/assets`, () => mockPage([{ id: 'as-9', asset_tag: 'CRY-LT-0999', type: 'laptop', make: 'Lenovo', model: 'T14', status: 'in_stock' }])),
  http.post(`${API}/admin/assets/:id/assign`, async ({ request }) => {
    const b = await body(request);
    const p = people.find((x) => x.id === b.employee_id);
    if (p) p.devs = [...(p.devs ?? []), { id: 'dv-new', name: 'Lenovo T14', tag: 'CRY-LT-0999', issued_at: '2026-12-04', status: 'Pending acknowledgement' }];
    return HttpResponse.json({ data: { ok: true } });
  }),
  http.get(`${API}/admin/learning/courses`, () => mockPage([{ id: 'c1', title: 'AML basics', status: 'published' }, { id: 'c2', title: 'Draft course', status: 'draft' }])),
  http.post(`${API}/admin/learning/assignments`, () => HttpResponse.json({ data: { ok: true } }, { status: 202 })),
  http.patch(`${API}/admin/users/:id`, async ({ params, request }) => {
    const b = await body(request);
    users = users.map((u) => (u.id === params.id ? { ...u, ...b } : u));
    return HttpResponse.json({ data: users.find((u) => u.id === params.id) });
  }),
  http.get(`${API}/admin/people/:id`, ({ params }) => {
    const p = people.find((x) => x.id === params.id);
    return p ? HttpResponse.json({ data: detail(p) }) : mockErr(404, 'not_found', 'Employee not found');
  }),
  http.patch(`${API}/admin/people/:id`, async ({ params, request }) => {
    const b = await body(request);
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    Object.assign(p, b);
    if (b.job_title) p.history.unshift({ id: mockId('h'), at: new Date().toISOString(), change: `Job title changed to ${String(b.job_title)}`, by: 'Amina Okafor' });
    return HttpResponse.json({ data: detail(p) });
  }),
  http.post(`${API}/admin/people/:id/invite`, ({ params }) =>
    HttpResponse.json({
      data: { user_id: 'u-new', invite_link: `http://localhost:3001/accept-invite?token=v1.t.${String(params.id)}.secret`, expires_at: new Date(Date.now() + 7 * 864e5).toISOString() },
    }),
  ),
  http.post(`${API}/admin/people/:id/promote`, async ({ params, request }) => {
    const b = await body(request);
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    p.job_title = String(b.job_title);
    p.history.unshift({ id: mockId('h'), at: new Date().toISOString(), change: `Promoted to ${p.job_title}`, by: 'Amina Okafor' });
    return HttpResponse.json({ data: detail(p) });
  }),
  http.post(`${API}/admin/people/:id/transfer`, async ({ params }) => {
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    p.history.unshift({ id: mockId('h'), at: new Date().toISOString(), change: 'Transferred', by: 'Amina Okafor' });
    return HttpResponse.json({ data: detail(p) });
  }),
  http.post(`${API}/admin/people/:id/terminate`, async ({ params, request }) => {
    const b = await body(request);
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Employee not found');
    p.status = 'leaving';
    p.last_day = String(b.last_day);
    p.offboarding_id = 'off-1';
    return HttpResponse.json({ data: detail(p) });
  }),
  http.post(`${API}/admin/people/:id/reveal`, async ({ request }) => {
    const b = await body(request);
    if (b.mfa_code !== '123456') return mockErr(403, 'forbidden', 'Invalid authenticator code');
    return HttpResponse.json({ data: { field: b.field, value: '0123451234' } });
  }),
  http.get(`${API}/admin/change-requests`, ({ request }) => {
    const e = new URL(request.url).searchParams.get('employee_id');
    return mockPage(cr.filter((c) => c.status === 'pending' && (!e || c.employee_id === e)));
  }),
  http.post(`${API}/admin/change-requests/:id/:decision`, ({ params }) => {
    cr = cr.map((c) => (c.id === params.id ? { ...c, status: String(params.decision) === 'approve' ? 'approved' : 'rejected' } : c));
    return new HttpResponse(null, { status: 204 });
  }),

  http.get(`${API}/admin/onboarding`, () =>
    mockPage(onboarding.map((o) => ({ id: o.id, employee_id: o.employee_id, employee_name: o.employee_name, start_date: o.start_date, tasks_done: o.tasks.filter((t) => t.done).length, tasks_total: o.tasks.length, job_title: 'Backend Engineer', entity_name: 'Bloc MFB' }))),
  ),
  http.get(`${API}/admin/onboarding/:id`, ({ params }) => {
    const o = onboarding.find((x) => x.id === params.id);
    return o ? HttpResponse.json({ data: { ...o, tasks_done: o.tasks.filter((t) => t.done).length, tasks_total: o.tasks.length } }) : mockErr(404, 'not_found', 'Not found');
  }),
  http.post(`${API}/admin/:kind/:id/tasks/:taskId/complete`, ({ params }) => {
    const kind = String(params.kind);
    if (kind === 'onboarding') {
      const o = onboarding.find((x) => x.id === params.id);
      o?.tasks.forEach((t) => {
        if (t.id === params.taskId) t.done = true;
      });
    } else if (kind === 'offboarding') {
      const o = offboarding.find((x) => x.id === params.id) as { tasks: { id: string; done: boolean }[] } | undefined;
      o?.tasks.forEach((t) => {
        if (t.id === params.taskId) t.done = true;
      });
    } else return;
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${API}/admin/integrations/activity/:id/retry`, ({ params }) => {
    onboarding.forEach((o) => o.provisioning.forEach((p) => { if (p.id === params.id) p.status = 'scheduled'; }));
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${API}/admin/offboarding`, async ({ request }) => {
    const b = await body(request);
    if (!b.employee_id) return mockErr(422, 'validation_failed', 'Invalid', { fields: { employee_id: 'is required' } });
    return HttpResponse.json({ data: { id: 'off-1' } }, { status: 201 });
  }),
  http.get(`${API}/admin/offboarding/:id`, ({ params }) => {
    const o = offboarding.find((x) => x.id === params.id);
    return o ? HttpResponse.json({ data: o }) : mockErr(404, 'not_found', 'Not found');
  }),
  http.post(`${API}/admin/offboarding/:id/revoke-access`, ({ params }) => {
    const o = offboarding.find((x) => x.id === params.id) as { access_status: string; access: { status: string }[] } | undefined;
    if (o) {
      o.access_status = 'revoked';
      o.access.forEach((a) => (a.status = 'revoked'));
    }
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${API}/admin/assets/:id/return`, () => new HttpResponse(null, { status: 204 })),

  http.get(`${API}/admin/tenant`, () => HttpResponse.json({ data: tenant })),
  http.patch(`${API}/admin/tenant`, async ({ request }) => {
    const b = await body(request);
    const br = b.branding as Record<string, string> | undefined;
    if (br?.primary_color && !/^#[0-9a-fA-F]{6}$/.test(br.primary_color)) return mockErr(422, 'validation_failed', 'Invalid', { fields: { 'branding.primary_color': 'must be a hex colour' } });
    tenant = { ...tenant, ...b, branding: { ...(tenant.branding as object), ...br }, settings: { ...(tenant.settings as object), ...(b.settings as object) } };
    return HttpResponse.json({ data: tenant });
  }),
  http.get(`${API}/admin/permissions`, () =>
    HttpResponse.json({
      data: [
        { key: 'people:read', module: 'people', description: 'View employee records', admin: true },
        { key: 'people:write', module: 'people', description: 'Edit employee records', admin: true },
        { key: 'payroll:read', module: 'payroll', description: 'View payroll', admin: true, sensitive: true },
        { key: 'me:access', module: 'core', description: 'Use the portal', admin: false },
      ],
    }),
  ),
  http.get(`${API}/admin/roles`, () => HttpResponse.json({ data: roles })),
  http.post(`${API}/admin/roles`, async ({ request }) => {
    const b = await body(request);
    if (roles.some((r) => r.key === b.key)) return mockErr(409, 'conflict', 'A role with this key already exists');
    const r = { id: mockId('r'), system: false, user_count: 0, description: '', ...b };
    roles = [...roles, r];
    return HttpResponse.json({ data: r }, { status: 201 });
  }),
  http.patch(`${API}/admin/roles/:id`, async ({ params, request }) => {
    const b = await body(request);
    roles = roles.map((r) => (r.id === params.id ? { ...r, ...b } : r));
    return HttpResponse.json({ data: roles.find((r) => r.id === params.id) });
  }),
  http.get(`${API}/admin/users`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
    return mockPage(users.filter((u) => !q || `${u.name} ${u.email}`.toLowerCase().includes(q)));
  }),
  http.post(`${API}/admin/users/:id/roles`, async ({ params, request }) => {
    const b = (await body(request)) as { roles: { role: string }[] };
    users = users.map((u) => (u.id === params.id ? { ...u, roles: ['employee', ...b.roles.map((r) => r.role)] } : u));
    return HttpResponse.json({ data: users.find((u) => u.id === params.id) });
  }),
  http.post(`${API}/admin/users/:id/:action`, ({ params }) => {
    const a = String(params.action);
    users = users.map((u) => (u.id === params.id ? { ...u, locked: a === 'lock' ? true : a === 'unlock' ? false : u.locked, mfa_enabled: a === 'reset-mfa' ? false : u.mfa_enabled } : u));
    return new HttpResponse(null, { status: 204 });
  }),
];
