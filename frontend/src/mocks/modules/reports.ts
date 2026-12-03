import { http, HttpResponse } from 'msw';
import { API, mockErr, mockId, mockPage } from './ops-util';

const library = [
  {
    id: 'rp-1',
    name: 'Payroll register',
    category: 'Payroll',
    last_run_at: '2026-12-03T08:10:00Z',
    owner: 'Amina Okafor',
    formats: ['xlsx', 'csv', 'pdf'],
  },
  {
    id: 'rp-2',
    name: 'Headcount and movement',
    category: 'People',
    last_run_at: '2026-12-03T07:00:00Z',
    owner: 'Scheduled',
    formats: ['xlsx', 'csv'],
  },
  {
    id: 'rp-3',
    name: 'Expense ledger',
    category: 'Expenses',
    last_run_at: null,
    owner: 'Finance team',
    formats: ['csv'],
  },
];
interface Run {
  id: string;
  report_name: string;
  actor: string;
  at: string;
  format: string;
  status: string;
  sensitive?: boolean;
}
const runs: Run[] = [
  {
    id: 'run-0',
    report_name: 'Audit log, November',
    actor: 'Amina Okafor',
    at: '2026-12-01T10:00:00Z',
    format: 'csv',
    status: 'completed',
  },
];
const schedules = [
  {
    id: 'sc-1',
    report_name: 'Headcount and movement',
    frequency: 'daily',
    time: '07:00',
    recipients: ['people@cray.test'],
    next_run_at: '2026-12-04T06:00:00Z',
  },
];

const datasets = [
  {
    id: 'employees',
    label: 'Employees',
    columns: [
      { key: 'name', label: 'Employee' },
      { key: 'department', label: 'Department' },
      { key: 'entity', label: 'Entity' },
      { key: 'salary', label: 'Salary', sensitive: true },
      { key: 'bank_account', label: 'Bank account', sensitive: true },
    ],
  },
  {
    id: 'assets',
    label: 'Assets',
    columns: [
      { key: 'tag', label: 'Tag' },
      { key: 'model', label: 'Model' },
    ],
  },
];

export const reportsHandlers = [
  http.get(`${API}/admin/reports/library`, () => mockPage(library)),
  http.post(`${API}/admin/reports/run`, async ({ request }) => {
    const b = (await request.json()) as { report_id?: string; definition?: unknown };
    const rep = library.find((l) => l.id === b.report_id);
    const r: Run = {
      id: mockId('run'),
      report_name: rep?.name ?? 'Custom report',
      actor: 'Amina Okafor',
      at: new Date().toISOString(),
      format: 'csv',
      status: 'completed',
    };
    runs.unshift(r);
    return HttpResponse.json({ data: { ...r, row_count: 120 } }, { status: 201 });
  }),
  http.get(`${API}/admin/reports/runs/:id/download`, ({ request }) => {
    const fmt = new URL(request.url).searchParams.get('format') ?? 'csv';
    return new HttpResponse('a,b\n1,2\n', {
      headers: { 'Content-Type': 'text/csv', 'Content-Disposition': `attachment; filename="x.${fmt}"` },
    });
  }),
  http.get(`${API}/admin/reports/runs`, () => mockPage(runs)),
  http.get(`${API}/admin/reports/schedules`, () => mockPage(schedules)),
  http.post(`${API}/admin/reports/schedules`, async ({ request }) => {
    const b = (await request.json()) as { frequency: string; recipients: string[] };
    if (!b.recipients?.length)
      return mockErr(422, 'validation_failed', 'Invalid', { fields: { recipients: 'is required' } });
    const s = {
      id: mockId('sc'),
      report_name: 'New schedule',
      frequency: b.frequency,
      time: '08:00',
      recipients: b.recipients,
      next_run_at: null,
    };
    schedules.push(s as never);
    return HttpResponse.json({ data: s }, { status: 201 });
  }),
  http.delete(`${API}/admin/reports/schedules/:id`, ({ params }) => {
    const i = schedules.findIndex((x) => x.id === params.id);
    if (i >= 0) schedules.splice(i, 1);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${API}/admin/reports/datasets`, () => mockPage(datasets)),
  http.post(`${API}/admin/reports/preview`, () =>
    HttpResponse.json({
      columns: [
        { key: 'name', label: 'Employee' },
        { key: 'department', label: 'Department' },
      ],
      rows: [
        { name: 'Kwame Mensah', department: 'Engineering' },
        { name: 'Esi Adjei', department: 'Compliance' },
      ],
      total: 268,
    }),
  ),
  http.post(`${API}/admin/reports/definitions`, () =>
    HttpResponse.json({ data: { id: mockId('def') } }, { status: 201 }),
  ),

  // audit
  http.get(`${API}/admin/audit/verify`, () => HttpResponse.json({ valid: true, checked: 48210 })),
  http.get(
    `${API}/admin/audit/export`,
    () => new HttpResponse('when,actor\n', { headers: { 'Content-Type': 'text/csv' } }),
  ),
  http.get(`${API}/admin/audit`, ({ request }) => {
    const u = new URL(request.url);
    const sens = u.searchParams.get('sensitive') === 'true';
    const rows = [
      {
        id: 'au-1',
        at: '2026-12-03T12:41:00Z',
        actor: 'Amina Okafor',
        action: 'export.run',
        object: 'Payroll register Nov 2026',
        entity: 'GPay',
        ip: '102.89.4.18',
        result: 'Logged',
        sensitive: true,
        before: null,
        after: { rows: 92 },
      },
      {
        id: 'au-2',
        at: '2026-12-03T11:20:00Z',
        actor: 'Tunde Bello',
        action: 'bank.change',
        object: 'Employee CRY-0231',
        entity: 'GPay',
        ip: '102.89.4.77',
        result: 'Awaiting approval',
        before: { bank: '****1111' },
        after: { bank: '****2222' },
      },
      {
        id: 'au-3',
        at: '2026-12-02T09:00:00Z',
        actor: 'System',
        action: 'login',
        object: 'Admin console',
        entity: 'Group',
        result: 'MFA passed',
      },
    ];
    const a = u.searchParams.get('action');
    const out = rows.filter((r) => (!sens || r.sensitive) && (!a || r.action.includes(a)));
    return HttpResponse.json({ data: out, page: { total: out.length, next_cursor: null } });
  }),

  // payroll history + expenses history
  http.get(
    `${API}/admin/payroll/runs/:id/files/:kind`,
    () => new HttpResponse('x', { headers: { 'Content-Type': 'text/csv' } }),
  ),
  http.get(`${API}/admin/payroll/runs`, () =>
    mockPage([
      {
        id: 'pr-1',
        period: '2026-11',
        entity: { id: 'e1', name: 'GPay Instant Solutions' },
        people: 90,
        currency: 'NGN',
        gross: 14490000000,
        deductions: 3080000000,
        net: 11410000000,
        employer_cost: 16760000000,
        status: 'paid',
        approved_by: 'Amina Okafor',
        paid_at: '2026-11-25',
      },
      {
        id: 'pr-2',
        period: '2026-11',
        entity: { id: 'e3', name: 'Mamlaka' },
        people: 47,
        currency: 'KES',
        gross: { amount: 600100000, currency: 'KES' },
        deductions: 90000000,
        net: 510100000,
        employer_cost: 686000000,
        status: 'paid',
        approved_by: 'Wanjiru Kamau',
        paid_at: '2026-11-24',
      },
      {
        id: 'pr-3',
        period: '2026-12',
        entity: { id: 'e1', name: 'GPay Instant Solutions' },
        people: 92,
        currency: 'NGN',
        gross: 14820000000,
        deductions: 3160000000,
        net: 11660000000,
        employer_cost: 17140000000,
        status: 'draft',
      },
    ]),
  ),
  http.get(`${API}/admin/expenses/stats`, () =>
    HttpResponse.json({
      currency: 'NGN',
      total_claims: 1284,
      claims_this_month: 112,
      paid_total: 3820000000,
      avg_claim: 2970000,
      avg_approval_days: 1.8,
      sla_days: 2,
      flagged: 31,
      flagged_pct: 2.4,
      by_category: [
        { category: 'Travel', amount: 1500000000 },
        { category: 'Software', amount: 900000000 },
      ],
      by_month: [
        { month: 'Oct', amount: 300000000 },
        { month: 'Nov', amount: 420000000 },
      ],
    }),
  ),
  http.get(`${API}/admin/expenses/history`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
    const all = [
      {
        id: 'x1',
        number: 'EXP-2291',
        date: '2026-12-02',
        employee_name: 'Tunde Bello',
        entity: 'GPay',
        category: 'Travel',
        description: 'Lagos to Abuja',
        amount: 18450000,
        currency: 'NGN',
        status: 'submitted',
        approver: 'Wanjiru Kamau',
      },
      {
        id: 'x2',
        number: 'EXP-2290',
        date: '2026-12-02',
        employee_name: 'Ngozi Amadi',
        entity: 'ERL',
        category: 'Software',
        description: 'Figma seats',
        amount: 61200000,
        currency: 'NGN',
        status: 'submitted',
        flagged: true,
        approver: 'Esi Adjei',
      },
    ];
    return mockPage(all.filter((c) => !q || `${c.number} ${c.employee_name}`.toLowerCase().includes(q)));
  }),
];
