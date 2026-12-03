import { http, HttpResponse, type HttpHandler } from 'msw';

import { ENTITIES, PEOPLE } from './workflow-support';

const API = '*/api/v1';
const err = (status: number, code: string, message: string, details: Record<string, unknown> = {}) =>
  HttpResponse.json({ error: { code, message, details, request_id: 'req_mock_payroll' } }, { status });

interface MockRun {
  id: string;
  entity: string;
  entity_name: string;
  period: string;
  pay_group: string;
  pay_group_name: string;
  status: string;
  currency: string;
  created_by: string;
  created_by_name: string;
  created_at: string;
  pay_date: string | null;
  employee_count: number | null;
  total_gross_minor: number | null;
  total_net_minor: number | null;
  total_deductions_minor: number | null;
  employer_cost_minor: number | null;
  provider: string | null;
  reject_reason: string | null;
  approved_by_name: string | null;
  inputs: Record<string, unknown>[];
}

const GROUPS = [
  {
    id: 'pg-1',
    name: 'Monthly staff',
    frequency: 'monthly',
    pay_day: 25,
    currency: 'NGN',
    employee_count: 6,
  },
  { id: 'pg-2', name: 'Contractors', frequency: 'monthly', pay_day: 28, currency: 'NGN', employee_count: 2 },
];

function totals(count: number) {
  const gross = PEOPLE.slice(0, count).reduce((a, p) => a + p[3], 0);
  const net = Math.round(gross * 0.76);
  return { gross, net, ded: gross - net, cost: Math.round(gross * 1.12) };
}

function seedRuns(): MockRun[] {
  const out: MockRun[] = [];
  let n = 0;
  for (const period of ['2026-10', '2026-11', '2025-12', '2025-06', '2024-12', '2024-06']) {
    const t = totals(PEOPLE.length);
    out.push({
      id: `run-${++n}`,
      entity: 'ent-1',
      entity_name: 'GPay Instant Solutions',
      period,
      pay_group: 'pg-1',
      pay_group_name: 'Monthly staff',
      status: 'paid',
      currency: 'NGN',
      created_by: 'u-ife',
      created_by_name: 'Ife Balogun',
      created_at: `${period}-15T09:00:00Z`,
      pay_date: `${period}-25`,
      employee_count: PEOPLE.length,
      total_gross_minor: t.gross,
      total_net_minor: t.net,
      total_deductions_minor: t.ded,
      employer_cost_minor: t.cost,
      provider: 'mock',
      reject_reason: null,
      approved_by_name: 'Finance checker',
      inputs: [],
    });
  }
  return out;
}

function lineFor(i: number) {
  const p = PEOPLE[i % PEOPLE.length]!;
  const gross = p[3];
  const tax = Math.round(gross * 0.12);
  const pension = Math.round(gross * 0.08);
  const nhf = Math.round(gross * 0.025);
  const loans = i === 4 ? 2000000 : 0;
  const net = gross - tax - pension - nhf - loans;
  return {
    id: `line-${i}`,
    employee_id: p[0],
    employee_name: p[1],
    department: p[2],
    basic_minor: Math.round(gross * 0.6),
    allowances_minor: Math.round(gross * 0.4),
    bonus_minor: 0,
    gross_minor: gross,
    tax_minor: tax,
    pension_employee_minor: pension,
    pension_employer_minor: Math.round(gross * 0.1),
    nhf_minor: nhf,
    statutory_other_minor: 0,
    loans_minor: loans,
    other_deductions_minor: 0,
    net_minor: net,
    employer_cost_minor: Math.round(gross * 1.12),
    change_note: i === 1 ? 'Unpaid leave, 3 days' : i === 4 ? 'Loan instalment added' : null,
  };
}

/** Stateful in-memory payroll API. `createPayrollHandlers()` gives a fresh store (tests); the default export is shared. */
export function createPayrollHandlers(actor: { id: string } = { id: 'u-amina' }): HttpHandler[] {
  /** Acting user: the mock session cookie when present (mock-api), else the test-controlled actor. */
  const who = (request: Request) => {
    const m = /cray_at=mock-([a-z]+)/.exec(request.headers.get('cookie') ?? '');
    return m ? `u-${m[1]}` : actor.id;
  };
  const runs = seedRuns();
  const groups = [...GROUPS];
  const config: Record<string, Record<string, unknown>[]> = {
    structures: [
      {
        id: 'st-1',
        name: 'Standard',
        description: 'Basic 60, allowances 40',
        basic_percent: 60,
        allowances_percent: 40,
        employee_count: 6,
      },
    ],
    bonuses: [
      {
        id: 'bo-1',
        name: 'Performance bonus',
        code: 'BON-PF',
        type: 'one_off',
        amount_minor: 5000000,
        currency: 'NGN',
      },
    ],
    loans: [
      {
        id: 'lo-1',
        employee_name: 'Wanjiru Kamau',
        principal_minor: 12000000,
        instalment_minor: 2000000,
        balance_minor: 8000000,
        currency: 'NGN',
        status: 'active',
      },
    ],
    deductions: [
      {
        id: 'de-1',
        name: 'Cooperative',
        code: 'DED-COOP',
        method: 'fixed',
        amount_minor: 1000000,
        currency: 'NGN',
      },
    ],
  };
  const find = (id: string) => runs.find((r) => r.id === id);
  const step = (id: string, fn: (r: MockRun) => Response | void) => {
    const r = find(id);
    if (!r) return err(404, 'not_found', 'Run not found');
    return fn(r) ?? HttpResponse.json({ data: r });
  };
  const conflict = (m: string) => err(409, 'conflict', m);

  return [
    http.get(`${API}/admin/payroll/runs`, ({ request }) => {
      const u = new URL(request.url).searchParams;
      let data = runs.slice().sort((a, b) => b.period.localeCompare(a.period));
      if (u.get('year')) data = data.filter((r) => r.period.startsWith(u.get('year') as string));
      if (u.get('status')) data = data.filter((r) => r.status === u.get('status'));
      if (u.get('entity')) data = data.filter((r) => r.entity === u.get('entity'));
      return HttpResponse.json({ data, page: { total: data.length } });
    }),
    http.post(`${API}/admin/payroll/runs`, async ({ request }) => {
      const b = (await request.json()) as { entity?: string; period?: string; pay_group?: string };
      if (!b.entity || !b.period || !b.pay_group)
        return err(422, 'validation_failed', 'Invalid run', { fields: { period: 'required' } });
      if (runs.some((r) => r.period === b.period && r.entity === b.entity && r.pay_group === b.pay_group))
        return err(409, 'conflict', 'A run for that period already exists');
      const ent = ENTITIES.find((e) => e.id === b.entity);
      const run: MockRun = {
        id: `run-${runs.length + 1}`,
        entity: b.entity,
        entity_name: ent?.name ?? 'Entity',
        period: b.period,
        pay_group: b.pay_group,
        pay_group_name: groups.find((g) => g.id === b.pay_group)?.name ?? 'Group',
        status: 'draft',
        currency: ent?.currency ?? 'NGN',
        created_by: who(request),
        created_by_name: who(request) === 'u-amina' ? 'Amina Okafor' : 'Preparer',
        created_at: new Date().toISOString(),
        pay_date: null,
        employee_count: null,
        total_gross_minor: null,
        total_net_minor: null,
        total_deductions_minor: null,
        employer_cost_minor: null,
        provider: null,
        reject_reason: null,
        approved_by_name: null,
        inputs: [],
      };
      runs.push(run);
      return HttpResponse.json({ data: run }, { status: 201 });
    }),
    http.get(`${API}/admin/payroll/runs/:id`, ({ params }) => {
      const r = find(String(params.id));
      return r ? HttpResponse.json({ data: r }) : err(404, 'not_found', 'Run not found');
    }),
    http.get(`${API}/admin/payroll/runs/:id/lines`, ({ params, request }) => {
      const r = find(String(params.id));
      if (!r) return err(404, 'not_found', 'Run not found');
      const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
      if (r.status === 'draft') return HttpResponse.json({ data: [], page: { total: 0 } });
      const data = PEOPLE.map((_, i) => lineFor(i)).filter((l) => l.employee_name.toLowerCase().includes(q));
      return HttpResponse.json({ data, page: { total: data.length, next_cursor: null } });
    }),
    http.get(`${API}/admin/payroll/runs/:id/variance`, () =>
      HttpResponse.json({
        data: [
          {
            employee_id: 'e2',
            employee_name: 'Tunde Bello',
            previous_net_minor: 57000000,
            net_minor: 50880000,
            delta_minor: -6120000,
            delta_pct: -10.7,
            reason: 'Unpaid leave, 3 days',
          },
          {
            employee_id: 'e1',
            employee_name: 'Kwame Mensah',
            previous_net_minor: 91350000,
            net_minor: 91350000,
            delta_minor: 0,
            delta_pct: 0,
          },
        ],
      }),
    ),
    http.post(`${API}/admin/payroll/runs/:id/calculate`, ({ params }) =>
      step(String(params.id), (r) => {
        if (!['draft', 'calculated', 'rejected'].includes(r.status)) return conflict('Run is locked');
        const t = totals(PEOPLE.length);
        Object.assign(r, {
          status: 'calculated',
          employee_count: PEOPLE.length,
          total_gross_minor: t.gross,
          total_net_minor: t.net,
          total_deductions_minor: t.ded,
          employer_cost_minor: t.cost,
          pay_date: `${r.period}-25`,
        });
      }),
    ),
    http.post(`${API}/admin/payroll/runs/:id/submit`, ({ params }) =>
      step(String(params.id), (r) => {
        if (r.status !== 'calculated') return conflict('Calculate first');
        r.status = 'pending_approval';
      }),
    ),
    http.post(`${API}/admin/payroll/runs/:id/approve`, ({ params, request }) =>
      step(String(params.id), (r) => {
        if (r.status !== 'pending_approval') return conflict('Not pending approval');
        if (r.created_by === who(request))
          return err(403, 'forbidden', 'The preparer cannot approve their own run');
        Object.assign(r, { status: 'approved', approved_by_name: 'Finance checker' });
      }),
    ),
    http.post(`${API}/admin/payroll/runs/:id/reject`, async ({ params, request }) => {
      const b = (await request.json().catch(() => ({}))) as { reason?: string };
      if (!b.reason)
        return err(422, 'validation_failed', 'Reason required', { fields: { reason: 'Reason is required' } });
      return step(String(params.id), (r) => {
        if (r.status !== 'pending_approval') return conflict('Not pending approval');
        Object.assign(r, { status: 'rejected', reject_reason: b.reason });
      });
    }),
    http.post(`${API}/admin/payroll/runs/:id/pay`, ({ params }) =>
      step(String(params.id), (r) => {
        if (r.status !== 'approved') return conflict('Only approved runs can be paid');
        Object.assign(r, { status: 'paid', provider: 'mock' });
      }),
    ),
    http.post(`${API}/admin/payroll/runs/:id/reverse`, ({ params }) =>
      step(String(params.id), (r) => {
        if (r.status !== 'paid') return conflict('Only paid runs can be reversed');
        r.status = 'reversed';
      }),
    ),
    http.post(`${API}/admin/payroll/runs/:id/inputs`, async ({ params, request }) => {
      const b = (await request.json()) as Record<string, unknown>;
      return step(String(params.id), (r) => {
        r.inputs.push({
          id: `in-${r.inputs.length + 1}`,
          employee_name: PEOPLE.find((p) => p[0] === b.employee_id)?.[1],
          ...b,
        });
      });
    }),
    http.get(
      `${API}/admin/payroll/runs/:id/files/:kind`,
      ({ params }) =>
        new HttpResponse(`mock ${String(params.kind)} file\n`, { headers: { 'Content-Type': 'text/csv' } }),
    ),
    http.get(`${API}/admin/payroll/pay-groups`, () =>
      HttpResponse.json({ data: groups, page: { total: groups.length } }),
    ),
    http.post(`${API}/admin/payroll/pay-groups`, async ({ request }) => {
      const b = (await request.json()) as Record<string, unknown>;
      if (!b.name) return err(422, 'validation_failed', 'Invalid', { fields: { name: 'Name is required' } });
      const g = {
        id: `pg-${groups.length + 1}`,
        currency: 'NGN',
        employee_count: 0,
        ...b,
      } as (typeof groups)[number];
      groups.push(g);
      return HttpResponse.json({ data: g }, { status: 201 });
    }),
    ...(['structures', 'bonuses', 'loans', 'deductions'] as const).flatMap((kind) => [
      http.get(`${API}/admin/payroll/${kind}`, () =>
        HttpResponse.json({ data: config[kind], page: { total: config[kind]!.length } }),
      ),
      http.post(`${API}/admin/payroll/${kind}`, async ({ request }) => {
        const b = (await request.json()) as Record<string, unknown>;
        const item = { id: `${kind}-${config[kind]!.length + 1}`, ...b };
        config[kind]!.push(item);
        return HttpResponse.json({ data: item }, { status: 201 });
      }),
    ]),
    http.get(`${API}/admin/payroll/statutory-config`, () =>
      HttpResponse.json({
        data: [
          {
            code: 'paye',
            name: 'PAYE',
            country: 'Nigeria',
            employee_rate: null,
            employer_rate: null,
            due_day: '10th',
            description: 'Progressive bands, state revenue service',
          },
          {
            code: 'pension',
            name: 'Pension',
            country: 'Nigeria',
            employee_rate: 8,
            employer_rate: 10,
            due_day: '10th',
            description: 'PenCom contributory scheme',
          },
          {
            code: 'nhf',
            name: 'NHF',
            country: 'Nigeria',
            employee_rate: 2.5,
            employer_rate: null,
            due_day: '10th',
            description: 'National Housing Fund',
          },
        ],
      }),
    ),
  ];
}

export const adminPayrollHandlers = createPayrollHandlers();
