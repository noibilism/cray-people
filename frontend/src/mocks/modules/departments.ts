import { http, HttpResponse, type HttpHandler } from 'msw';
import { API, mockErr, mockId } from './ops-util';

/**
 * Hierarchical departments, behaving like the real API (docs/API-CONTRACT.md "Departments (hierarchy)"):
 * flat list with path/depth/counts, tree with `q` keeping ancestors and `match` flags, moves with 422 reasons
 * (self_parent, cycle, parent_not_found, parent_inactive, max_depth) and deletes with 409 blockers or `reassign_to`.
 */

const MAX_DEPTH = 8;

export interface MockDept {
  id: string;
  code: string;
  name: string;
  entity_id: string | null;
  parent_id: string | null;
  active: boolean;
  created_at: string;
  updated_at: string;
}

let depts: MockDept[] = [];
let employees: Record<string, number> = {};
let usage: Record<string, Record<string, number>> = {};
/** Every write the mock saw, so tests can assert what the client sent. */
export const departmentWrites: { method: string; id?: string; body?: Record<string, unknown>; query?: Record<string, string> }[] = [];

const d = (id: string, code: string, name: string, parent: string | null, active = true, entity: string | null = null): MockDept => ({
  id, code, name, parent_id: parent, active, entity_id: entity, created_at: '2025-01-01T00:00:00Z', updated_at: '2025-01-01T00:00:00Z',
});

export function resetDepartmentsMock() {
  depts = [
    d('d1', 'ENG', 'Engineering', null, true, 'e-gpay'),
    d('d-plt', 'ENG-PLT', 'Platform', 'd1'),
    d('d-mob', 'ENG-MOB', 'Mobile', 'd1'),
    d('d-fin', 'FIN', 'Finance', null, true, 'e-bloc'),
    d('d-acc', 'FIN-ACC', 'Accounts', 'd-fin'),
    d('d-ap', 'FIN-AP', 'Accounts Payable', 'd-acc'),
    d('d-set', 'FIN-SET', 'Settlements', 'd-fin'),
    d('d-ops', 'OPS', 'Operations', null),
    d('d-old', 'OLD', 'Legacy', null, false),
  ];
  employees = { d1: 1, 'd-plt': 6, 'd-mob': 4, 'd-fin': 2, 'd-acc': 3, 'd-ap': 5, 'd-set': 7, 'd-ops': 9 };
  usage = {};
  departmentWrites.length = 0;
}
resetDepartmentsMock();

/** Name and path of a department id, for other mocks that denormalise them onto their records. */
export function mockDepartmentLabel(id: unknown): { department: string; department_path: string } | null {
  const x = byId(typeof id === 'string' ? id : null);
  return x ? { department: x.name, department_path: pathOf(x).path } : null;
}

/** The department and every department below it. */
export const mockDepartmentSubtree = (id: string): string[] => (byId(id) ? subtree(id) : []);

/** Test hooks. */
export const departmentMock = {
  setEmployees: (id: string, n: number) => void (employees[id] = n),
  setUsage: (id: string, u: Record<string, number>) => void (usage[id] = u),
  all: () => depts,
  employees: () => employees,
};

const byId = (id: string | null | undefined) => depts.find((x) => x.id === id);
const children = (id: string) => depts.filter((x) => x.parent_id === id);
const subtree = (id: string): string[] => [id, ...children(id).flatMap((c) => subtree(c.id))];
function pathOf(x: MockDept): { path: string; depth: number } {
  const names: string[] = [];
  for (let c: MockDept | undefined = x, n = 0; c && n < 20; c = byId(c.parent_id), n++) names.unshift(c.name);
  return { path: names.join(' / '), depth: names.length };
}
const heightOf = (id: string): number => 1 + Math.max(0, ...children(id).map((c) => heightOf(c.id)));
const totalEmployees = (id: string) => subtree(id).reduce((n, x) => n + (employees[x] ?? 0), 0);

function view(x: MockDept) {
  return {
    ...x,
    ...pathOf(x),
    child_count: children(x.id).length,
    employee_count: employees[x.id] ?? 0,
    employee_count_total: totalEmployees(x.id),
  };
}

type View = ReturnType<typeof view> & { match?: boolean; children?: View[] };

function filtered(u: URLSearchParams): MockDept[] {
  const q = (u.get('q') ?? '').toLowerCase();
  const active = u.get('active');
  return depts.filter((x) => {
    if (active === 'true' && !x.active) return false;
    if (active === 'false' && x.active) return false;
    if (u.get('entity_id') && x.entity_id !== u.get('entity_id')) return false;
    if (q && !`${x.name} ${x.code} ${pathOf(x).path}`.toLowerCase().includes(q)) return false;
    return true;
  });
}

function tree(u: URLSearchParams): View[] {
  const q = (u.get('q') ?? '').toLowerCase();
  const hits = new Set(filtered(u).map((x) => x.id));
  const keep = new Set<string>();
  if (!q && !u.get('entity_id') && !u.get('active')) depts.forEach((x) => keep.add(x.id));
  else for (const id of hits) for (let c = byId(id); c; c = byId(c.parent_id)) keep.add(c.id);
  const build = (parent: string | null): View[] =>
    depts
      .filter((x) => x.parent_id === parent && keep.has(x.id))
      .sort((a, b) => a.name.localeCompare(b.name))
      .map((x) => {
        const kids = build(x.id);
        return { ...view(x), ...(q ? { match: hits.has(x.id) } : {}), ...(kids.length ? { children: kids } : {}) };
      });
  return build(null);
}

function parentCheck(self: string | null, parentId: string | null) {
  if (!parentId) return null;
  if (parentId === self) return 'self_parent';
  const p = byId(parentId);
  if (!p) return 'parent_not_found';
  if (self && subtree(self).includes(parentId)) return 'cycle';
  if (!p.active) return 'parent_inactive';
  if (pathOf(p).depth + (self ? heightOf(self) : 1) > MAX_DEPTH) return 'max_depth';
  return null;
}
const parentErr = (reason: string) =>
  mockErr(422, 'validation_failed', 'Validation failed', { fields: { parent_id: reason }, reason });

async function body(r: Request): Promise<Record<string, unknown>> {
  return ((await r.json().catch(() => ({}))) as Record<string, unknown>) ?? {};
}

export const departmentHandlers: HttpHandler[] = [
  http.get(`${API}/admin/departments/tree`, ({ request }) => HttpResponse.json({ data: tree(new URL(request.url).searchParams) })),
  http.get(`${API}/admin/departments`, ({ request }) => {
    const u = new URL(request.url).searchParams;
    let rows = filtered(u).map(view);
    const parent = u.get('parent_id');
    if (parent) rows = rows.filter((r) => (parent === 'root' ? r.parent_id === null : r.parent_id === parent));
    const sortKey = u.get('sort') ?? 'name';
    rows.sort((a, b) => (sortKey === 'path' ? a.path.localeCompare(b.path) : a.name.localeCompare(b.name)));
    const limit = Number(u.get('limit') ?? 25);
    const page = Number(u.get('page') ?? 1);
    return HttpResponse.json({ data: rows.slice((page - 1) * limit, page * limit), page: { total: rows.length, page, limit } });
  }),
  http.get(`${API}/admin/departments/:id`, ({ params }) => {
    const x = byId(String(params.id));
    return x ? HttpResponse.json({ data: view(x) }) : mockErr(404, 'not_found', 'Department not found');
  }),
  http.post(`${API}/admin/departments`, async ({ request }) => {
    const b = await body(request);
    departmentWrites.push({ method: 'POST', body: b });
    const code = String(b.code ?? '').trim();
    const name = String(b.name ?? '').trim();
    if (!code || !name) return mockErr(422, 'validation_failed', 'Validation failed', { fields: { [!code ? 'code' : 'name']: 'is required' } });
    if (depts.some((x) => x.code.toLowerCase() === code.toLowerCase())) return mockErr(409, 'conflict', 'Code already in use', { fields: { code: 'already in use' } });
    const parent = (b.parent_id as string | null | undefined) ?? null;
    const bad = parentCheck(null, parent);
    if (bad) return parentErr(bad);
    const now = new Date().toISOString();
    const row: MockDept = { id: mockId('d'), code, name, entity_id: (b.entity_id as string) ?? null, parent_id: parent, active: b.active !== false, created_at: now, updated_at: now };
    depts.push(row);
    return HttpResponse.json({ data: view(row) }, { status: 201 });
  }),
  http.patch(`${API}/admin/departments/:id`, async ({ params, request }) => {
    const id = String(params.id);
    const b = await body(request);
    departmentWrites.push({ method: 'PATCH', id, body: b });
    const x = byId(id);
    if (!x) return mockErr(404, 'not_found', 'Department not found');
    if ('parent_id' in b) {
      const bad = parentCheck(id, (b.parent_id as string | null) ?? null);
      if (bad) return parentErr(bad);
      x.parent_id = (b.parent_id as string | null) ?? null;
    }
    if (typeof b.name === 'string') x.name = b.name;
    if (typeof b.code === 'string') x.code = b.code;
    if ('entity_id' in b) x.entity_id = (b.entity_id as string | null) ?? null;
    if (typeof b.active === 'boolean') x.active = b.active;
    return HttpResponse.json({ data: view(x) });
  }),
  http.delete(`${API}/admin/departments/:id`, ({ params, request }) => {
    const id = String(params.id);
    const reassign = new URL(request.url).searchParams.get('reassign_to') ?? undefined;
    departmentWrites.push({ method: 'DELETE', id, ...(reassign ? { query: { reassign_to: reassign } } : {}) });
    const x = byId(id);
    if (!x) return mockErr(404, 'not_found', 'Department not found');
    const used = Object.fromEntries(Object.entries(usage[id] ?? {}).filter(([, n]) => n > 0));
    if (Object.keys(used).length) return mockErr(409, 'conflict', 'Department is in use', { reason: 'in_use', usage: used, deactivate: true });
    const kids = children(id).length;
    const emps = totalEmployees(id);
    if (!reassign && (kids || emps)) {
      return mockErr(409, 'conflict', 'Department has children or employees', {
        reason: kids && emps ? 'has_children_and_employees' : kids ? 'has_children' : 'has_employees',
        children: kids,
        employees: emps,
        reassign_param: 'reassign_to',
      });
    }
    if (reassign) {
      const t = byId(reassign);
      if (!t || reassign === id || !t.active || subtree(id).includes(reassign)) {
        return mockErr(422, 'validation_failed', 'Validation failed', { fields: { reassign_to: 'choose an active department outside this one' } });
      }
      children(id).forEach((c) => (c.parent_id = reassign));
      employees[reassign] = (employees[reassign] ?? 0) + (employees[id] ?? 0);
    }
    depts = depts.filter((y) => y.id !== id);
    delete employees[id];
    return new HttpResponse(null, { status: 204 });
  }),
];
