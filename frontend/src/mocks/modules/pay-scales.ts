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
  lines: LineOut[];
  structure: string | null;
  structure_name: string | null;
  status: 'active' | 'archived';
}
interface Comp {
  id: string;
  entity_id: string | null;
  entity_name: string | null;
  code: string;
  name: string;
  kind: 'earning' | 'deduction';
  calc: 'fixed' | 'percent_basic' | 'percent_gross';
  default_minor: number;
  default_bp: number;
  is_basic: boolean;
  taxable: boolean;
  pensionable: boolean;
  pre_tax: boolean;
  prorate: boolean;
  sort_order: number;
  status: 'active' | 'archived';
}
interface Line {
  component: string;
  amount_minor: number;
  percent_bp: number;
}
interface LineOut extends Line {
  code: string;
  name: string;
  kind: string;
  calc: string;
  is_basic: boolean;
  computed_minor: number;
  status: string;
}
interface Profile {
  id: string;
  employee_id: string;
  employee_name: string;
  currency: string;
  gross_minor: number;
  entity_id: string;
  lines: LineOut[];
  pay_source: 'scale' | 'manual';
  scale_id: string | null;
  status: string;
  pension?: { employee_bp: number | null; employer_bp: number | null; opt_out: boolean };
}

const comp = (id: string, code: string, name: string, kind: Comp['kind'], calc: Comp['calc'], sort: number, extra: Partial<Comp> = {}): Comp => ({
  id,
  entity_id: null,
  entity_name: null,
  code,
  name,
  kind,
  calc,
  default_minor: 0,
  default_bp: 0,
  is_basic: false,
  taxable: kind === 'earning',
  pensionable: false,
  pre_tax: false,
  prorate: true,
  sort_order: sort,
  status: 'active',
  ...extra,
});
const standard = (): Comp[] => [
  comp('c-basic', 'BASIC', 'Basic salary', 'earning', 'fixed', 10, { is_basic: true, pensionable: true }),
  comp('c-housing', 'HOUSING', 'Housing allowance', 'earning', 'fixed', 20, { pensionable: true }),
  comp('c-transport', 'TRANSPORT', 'Transport allowance', 'earning', 'fixed', 30, { pensionable: true }),
  comp('c-union', 'UNION', 'Union dues', 'deduction', 'percent_basic', 110, { default_bp: 100 }),
];
let comps: Comp[] = standard();

/** What lines work out to (mirrors the server). */
function work(lines: Line[]): { out: LineOut[]; gross: number } {
  const by = new Map(comps.map((c) => [c.id, c]));
  const basic = lines.find((l) => by.get(l.component)?.is_basic)?.amount_minor ?? 0;
  let gross = basic;
  const out: LineOut[] = [];
  for (const l of lines) {
    const c = by.get(l.component);
    if (!c) continue;
    let m = l.amount_minor;
    if (c.is_basic) m = basic;
    else if (c.calc === 'percent_basic') m = Math.floor((basic * l.percent_bp) / 10000);
    else if (c.calc === 'percent_gross') m = 0;
    if (c.kind === 'earning') gross += c.is_basic ? 0 : m;
    out.push({ ...l, code: c.code, name: c.name, kind: c.kind, calc: c.calc, is_basic: c.is_basic, computed_minor: m, status: c.status });
  }
  return { out, gross };
}
const lineOf = (c: Comp, amount: number, bp = 0): Line => ({ component: c.id, amount_minor: amount, percent_bp: bp });

let scales: Scale[] = [];
let profiles = new Map<string, Profile>();

export function resetPayScaleMock() {
  comps = standard();
  const l1 = work([lineOf(comps[0]!, 30000000), lineOf(comps[1]!, 14000000), lineOf(comps[2]!, 8000000), lineOf(comps[3]!, 0, 100)]);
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
      gross_minor: l1.gross,
      lines: l1.out,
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
      lines: [],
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
        entity_id: 'e-bloc',
        lines: [],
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
  http.get(`${API}/admin/payroll/components`, ({ request }) => {
    const st = new URL(request.url).searchParams.get('status') ?? 'active';
    return HttpResponse.json({ data: comps.filter((c) => c.status === st) });
  }),
  http.post(`${API}/admin/payroll/components/standard`, () => {
    const had = comps.length;
    if (had === 0) comps = standard();
    return HttpResponse.json({ data: { added: comps.length - had } }, { status: 201 });
  }),
  http.post(`${API}/admin/payroll/components`, async ({ request }) => {
    const b = (await request.json()) as Partial<Comp> & { entity?: string };
    if (comps.some((c) => c.code.toUpperCase() === String(b.code).toUpperCase()))
      return err(409, 'conflict', 'a component with this code already exists, or this scope already has basic pay');
    const row = comp(`c-${comps.length + 1}`, String(b.code).toUpperCase(), String(b.name), b.kind ?? 'earning', b.calc ?? 'fixed', 100, {
      default_minor: b.default_minor ?? 0,
      default_bp: b.default_bp ?? 0,
      taxable: b.taxable ?? b.kind !== 'deduction',
      pensionable: b.pensionable ?? false,
      pre_tax: b.pre_tax ?? false,
      prorate: b.prorate ?? true,
    });
    comps.push(row);
    return HttpResponse.json({ data: row }, { status: 201 });
  }),
  http.patch(`${API}/admin/payroll/components/:id`, async ({ params, request }) => {
    const row = comps.find((c) => c.id === params.id);
    if (!row) return err(404, 'not_found', 'Component not found');
    const b = (await request.json()) as Partial<Comp>;
    if (b.status === 'archived' && row.is_basic) return err(422, 'validation_failed', 'Invalid', { status: 'basic pay cannot be archived' });
    Object.assign(row, b);
    return HttpResponse.json({ data: row });
  }),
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
    const b = (await request.json()) as { grade?: string; department?: string; currency?: string; gross_minor?: number; lines?: Line[]; structure?: string };
    if (!b.grade) return err(422, 'validation_failed', 'Invalid', { grade: 'Choose a level' });
    if (active().some((s) => s.grade_id === b.grade && (s.department_id ?? '') === (b.department ?? '') && s.currency === b.currency))
      return err(409, 'conflict', 'this level already has a pay structure for that department and currency; edit it instead');
    const w = work(b.lines ?? []);
    if (b.lines && !b.lines.some((l) => comps.find((c) => c.id === l.component)?.is_basic && l.amount_minor > 0))
      return err(422, 'validation_failed', 'Invalid', { lines: 'basic pay is required and must be above zero' });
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
      gross_minor: b.lines ? w.gross : (b.gross_minor ?? 0),
      lines: w.out,
      structure: b.structure ?? null,
      structure_name: b.structure ? 'Standard' : null,
      status: 'active',
    };
    scales.push(row);
    return HttpResponse.json({ data: row }, { status: 201 });
  }),
  http.patch(`${API}/admin/payroll/pay-scales/:id`, async ({ params, request }) => {
    const row = scales.find((s) => s.id === params.id);
    if (!row) return err(404, 'not_found', 'Pay structure not found');
    const b = (await request.json()) as { gross_minor?: number; lines?: Line[]; status?: 'active' | 'archived' };
    if (b.gross_minor !== undefined) row.gross_minor = b.gross_minor;
    if (b.lines) {
      const w = work(b.lines);
      row.lines = w.out;
      row.gross_minor = w.gross;
    }
    if (b.status) row.status = b.status;
    return HttpResponse.json({ data: row });
  }),
  http.get(`${API}/admin/payroll/profiles/:employee`, ({ params }) => {
    const p = profiles.get(String(params.employee));
    return p ? HttpResponse.json({ data: p }) : err(404, 'not_found', 'Pay profile not found');
  }),
  http.put(`${API}/admin/payroll/profiles/:employee/pension`, async ({ params, request }) => {
    const row = profiles.get(String(params.employee));
    if (!row) return err(422, 'validation_failed', 'Invalid', { pension: "set this employee's pay first" });
    const b = (await request.json()) as { employee_bp?: number; employer_bp?: number; opt_out?: boolean; reason?: string };
    if (b.opt_out && (b.reason ?? '').trim().length < 5)
      return err(422, 'validation_failed', 'Invalid', { reason: 'give a reason of at least 5 characters for the opt out' });
    if (b.opt_out && (b.employee_bp !== undefined || b.employer_bp !== undefined))
      return err(422, 'validation_failed', 'Invalid', { opt_out: 'send either an opt out or rates, not both' });
    if (b.employee_bp !== undefined && b.employee_bp < 800)
      return err(422, 'validation_failed', 'Invalid', { employee_bp: 'cannot be below the statutory minimum of 8%' });
    if (b.employer_bp !== undefined && b.employer_bp < 1000)
      return err(422, 'validation_failed', 'Invalid', { employer_bp: 'cannot be below the statutory minimum of 10%' });
    row.pension = { employee_bp: b.employee_bp ?? null, employer_bp: b.employer_bp ?? null, opt_out: Boolean(b.opt_out) };
    return HttpResponse.json({ data: row });
  }),
  http.put(`${API}/admin/payroll/profiles/:employee`, async ({ params, request }) => {
    const id = String(params.employee);
    const b = (await request.json()) as { gross_minor?: number; lines?: Line[]; apply_scale?: boolean };
    const g = active().find((x) => x.scope === 'global');
    const w = b.lines ? work(b.lines) : null;
    if (b.lines && !b.lines.some((l) => comps.find((c) => c.id === l.component)?.is_basic && l.amount_minor > 0))
      return err(422, 'validation_failed', 'Invalid', { lines: 'basic pay is required and must be above zero' });
    if (b.apply_scale && !g) return err(422, 'validation_failed', 'Invalid', { apply_scale: 'no pay structure matches this level and department in NGN' });
    if (!b.apply_scale && !b.gross_minor && !b.lines) return err(422, 'validation_failed', 'Invalid', { lines: 'add the pay components, starting with basic pay' });
    const created = !profiles.has(id);
    const row: Profile = {
      id: `pp-${id}`,
      employee_id: id,
      employee_name: 'Test Person',
      currency: 'NGN',
      gross_minor: b.apply_scale && g ? g.gross_minor : w ? w.gross : (b.gross_minor ?? 0),
      entity_id: 'e-bloc',
      lines: b.apply_scale && g ? g.lines : (w?.out ?? []),
      pay_source: b.apply_scale ? 'scale' : 'manual',
      scale_id: b.apply_scale && g ? g.id : null,
      status: 'active',
      pension: profiles.get(id)?.pension ?? { employee_bp: null, employer_bp: null, opt_out: false },
    };
    profiles.set(id, row);
    return HttpResponse.json({ data: row }, { status: created ? 201 : 200 });
  }),
];
