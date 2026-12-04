import { http, HttpResponse, type HttpHandler } from 'msw';

const API = '*/api/v1';
const err = (status: number, code: string, message: string, fields: Record<string, string> = {}) =>
  HttpResponse.json({ error: { code, message, details: { fields }, request_id: 'req_mock_scales' } }, { status });

interface Scale {
  id: string;
  grade_id: string;
  grade_code: string;
  grade_name: string;
  grade_level: number;
  department_id: string | null;
  department_name: string | null;
  scope: 'global' | 'department';
  currency: string;
  gross_minor: number;
  structure: string | null;
  structure_name: string | null;
  status: 'active' | 'archived';
}
interface Profile {
  id: string;
  employee_id: string;
  employee_name: string;
  currency: string;
  gross_minor: number;
  pay_source: 'scale' | 'manual';
  scale_id: string | null;
  status: string;
}

let scales: Scale[] = [];
let profiles = new Map<string, Profile>();

export function resetPayScaleMock() {
  scales = [
    {
      id: 'ps-1',
      grade_id: 'g-3',
      grade_code: 'G3',
      grade_name: 'Associate',
      grade_level: 3,
      department_id: null,
      department_name: null,
      scope: 'global',
      currency: 'NGN',
      gross_minor: 52000000,
      structure: null,
      structure_name: null,
      status: 'active',
    },
    {
      id: 'ps-2',
      grade_id: 'g-3',
      grade_code: 'G3',
      grade_name: 'Associate',
      grade_level: 3,
      department_id: 'd-fin',
      department_name: 'Finance',
      scope: 'department',
      currency: 'NGN',
      gross_minor: 57000000,
      structure: null,
      structure_name: null,
      status: 'active',
    },
  ];
  profiles = new Map([
    [
      'p-2',
      {
        id: 'pp-p-2',
        employee_id: 'p-2',
        employee_name: 'Test Person',
        currency: 'NGN',
        gross_minor: 61000000,
        pay_source: 'manual',
        scale_id: null,
        status: 'active',
      },
    ],
  ]);
}
resetPayScaleMock();

const active = () => scales.filter((s) => s.status === 'active');

export const payScaleHandlers: HttpHandler[] = [
  http.get(`${API}/admin/payroll/pay-scales/resolve`, () => {
    const s = active().find((x) => x.scope === 'global');
    return HttpResponse.json({
      data: s
        ? { found: true, currency: s.currency, gross_minor: s.gross_minor, scale: s }
        : { found: false, reason: 'no_match', currency: 'NGN', gross_minor: 0, scale: null },
    });
  }),
  http.get(`${API}/admin/payroll/pay-scales`, () => HttpResponse.json({ data: active() })),
  http.post(`${API}/admin/payroll/pay-scales`, async ({ request }) => {
    const b = (await request.json()) as { grade?: string; department?: string; currency?: string; gross_minor?: number };
    if (!b.grade) return err(422, 'validation_failed', 'Invalid', { grade: 'Choose a level' });
    if (active().some((s) => s.grade_id === b.grade && (s.department_id ?? '') === (b.department ?? '') && s.currency === b.currency))
      return err(409, 'conflict', 'this level already has a pay structure for that department and currency; edit it instead');
    const row: Scale = {
      id: `ps-${scales.length + 1}`,
      grade_id: b.grade,
      grade_code: 'G?',
      grade_name: 'Level',
      grade_level: 0,
      department_id: b.department || null,
      department_name: b.department ? 'Department' : null,
      scope: b.department ? 'department' : 'global',
      currency: b.currency ?? 'NGN',
      gross_minor: b.gross_minor ?? 0,
      structure: null,
      structure_name: null,
      status: 'active',
    };
    scales.push(row);
    return HttpResponse.json({ data: row }, { status: 201 });
  }),
  http.patch(`${API}/admin/payroll/pay-scales/:id`, async ({ params, request }) => {
    const row = scales.find((s) => s.id === params.id);
    if (!row) return err(404, 'not_found', 'Pay structure not found');
    const b = (await request.json()) as { gross_minor?: number; status?: 'active' | 'archived' };
    if (b.gross_minor !== undefined) row.gross_minor = b.gross_minor;
    if (b.status) row.status = b.status;
    return HttpResponse.json({ data: row });
  }),
  http.get(`${API}/admin/payroll/profiles/:employee`, ({ params }) => {
    const p = profiles.get(String(params.employee));
    return p ? HttpResponse.json({ data: p }) : err(404, 'not_found', 'Pay profile not found');
  }),
  http.put(`${API}/admin/payroll/profiles/:employee`, async ({ params, request }) => {
    const id = String(params.employee);
    const b = (await request.json()) as { gross_minor?: number; apply_scale?: boolean };
    const g = active().find((x) => x.scope === 'global');
    if (b.apply_scale && !g) return err(422, 'validation_failed', 'Invalid', { apply_scale: 'no pay structure matches this level and department in NGN' });
    if (!b.apply_scale && !b.gross_minor) return err(422, 'validation_failed', 'Invalid', { gross_minor: 'is required' });
    const created = !profiles.has(id);
    const row: Profile = {
      id: `pp-${id}`,
      employee_id: id,
      employee_name: 'Test Person',
      currency: 'NGN',
      gross_minor: b.apply_scale && g ? g.gross_minor : (b.gross_minor ?? 0),
      pay_source: b.apply_scale ? 'scale' : 'manual',
      scale_id: b.apply_scale && g ? g.id : null,
      status: 'active',
    };
    profiles.set(id, row);
    return HttpResponse.json({ data: row }, { status: created ? 201 : 200 });
  }),
];
