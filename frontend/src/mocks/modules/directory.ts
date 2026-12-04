import { http, HttpResponse } from 'msw';

const API = '*/api/v1';

export interface MockPerson {
  id: string;
  name: string;
  title: string;
  department: string;
  department_path: string;
  location: string;
  entity: string;
  email: string;
  manager_id: string | null;
  manager_name: string | null;
}

const P = (
  id: string,
  name: string,
  title: string,
  path: string,
  location: string,
  entity: string,
  manager: [string, string] | null,
): MockPerson => ({
  id,
  name,
  title,
  department: path.split(' / ').pop()!,
  department_path: path,
  location,
  entity,
  email: `${name.toLowerCase().replace(/[^a-z]+/g, '.')}@cray.test`,
  manager_id: manager?.[0] ?? null,
  manager_name: manager?.[1] ?? null,
});

const CEO: [string, string] = ['p-oa', 'Olusayo Adeyemi'];
export const PEOPLE: MockPerson[] = [
  P('p-oa', 'Olusayo Adeyemi', 'Chief Executive Officer', 'Executive', 'Lagos', 'Cray Group', null),
  P('p-km', 'Kwame Mensah', 'Senior Payments Engineer', 'Engineering / Platform', 'Lagos', 'GPay Instant', CEO),
  P('p-ea', 'Esi Adjei', 'Compliance Manager', 'Compliance', 'Accra', 'Bloc MFB', CEO),
  P('p-ao', 'Amina Okafor', 'Head of People', 'People', 'Lagos', 'Cray Group', CEO),
  P('p-wk', 'Wanjiru Kamau', 'Customer Care Lead', 'Operations', 'Nairobi', 'Mamlaka', CEO),
  P('p-tb', 'Tunde Bello', 'Operations Associate', 'Operations', 'Lagos', 'ERL Payments', [
    'p-wk',
    'Wanjiru Kamau',
  ]),
  P('p-ce', 'Chidi Eze', 'Backend Engineer', 'Engineering / Platform', 'Lagos', 'GPay Instant', [
    'p-km',
    'Kwame Mensah',
  ]),
  P('p-ib', 'Ife Balogun', 'Payroll Officer', 'People', 'Lagos', 'Cray Group', ['p-ao', 'Amina Okafor']),
  P('p-lo', 'Linda Osei', 'Compliance Analyst', 'Compliance', 'Accra', 'Global Accelerex', [
    'p-ea',
    'Esi Adjei',
  ]),
  P('p-da', 'Daniel Asante', 'Backend Engineer', 'Engineering / Mobile', 'Lagos', 'GPay Instant', [
    'p-km',
    'Kwame Mensah',
  ]),
  P('p-md', 'Musa Danjuma', 'Payments Ops', 'Operations', 'Abuja', 'ERL Payments', ['p-wk', 'Wanjiru Kamau']),
  P('p-fn', 'Fatima Nwosu', 'Product Manager', 'Product', 'Toronto', 'UVA Global', CEO),
];

/** Active departments as the API reports them in `facets.departments`, sorted by path. */
const DEPT_FACETS = [
  ['dir-comp', 'COMP', 'Compliance'],
  ['dir-eng', 'ENG', 'Engineering'],
  ['dir-mob', 'ENG-MOB', 'Engineering / Mobile', 'dir-eng'],
  ['dir-plt', 'ENG-PLT', 'Engineering / Platform', 'dir-eng'],
  ['dir-exec', 'EXEC', 'Executive'],
  ['dir-ops', 'OPS', 'Operations'],
  ['dir-ppl', 'PPL', 'People'],
  ['dir-prod', 'PROD', 'Product'],
].map(([id, code, path, parent]) => ({
  id,
  name: path!.split(' / ').pop(),
  code,
  path,
  depth: path!.split(' / ').length,
  parent_id: parent ?? null,
}));

/** `dept` takes an id, code, path or name and, unless include_descendants=false, matches everything below it too. */
function inDepartment(p: MockPerson, dept: string, include: boolean): boolean {
  const hit = DEPT_FACETS.find((d) => [d.id, d.code, d.path, d.name].includes(dept));
  if (!hit) return false;
  return include ? p.department_path === hit.path || p.department_path.startsWith(`${hit.path} / `) : p.department_path === hit.path;
}

const toPublic = (p: MockPerson) => ({ ...p });

function orgNode(id: string): Record<string, unknown> | null {
  const p = PEOPLE.find((x) => x.id === id);
  if (!p) return null;
  return {
    id: p.id,
    name: p.name,
    title: p.title,
    manager_id: p.manager_id,
    reports: PEOPLE.filter((x) => x.manager_id === p.id).map((x) => orgNode(x.id)),
  };
}

export const directoryHandlers = [
  http.get(`${API}/directory`, ({ request }) => {
    const u = new URL(request.url);
    const q = (u.searchParams.get('q') ?? '').toLowerCase();
    const entity = u.searchParams.get('entity');
    const dept = u.searchParams.get('dept');
    const include = u.searchParams.get('include_descendants') !== 'false';
    const location = u.searchParams.get('location');
    const rows = PEOPLE.filter(
      (p) =>
        (!q || `${p.name} ${p.title} ${p.department} ${p.email}`.toLowerCase().includes(q)) &&
        (!entity || p.entity === entity) &&
        (!dept || inDepartment(p, dept, include)) &&
        (!location || p.location === location),
    ).map(toPublic);
    const uniq = (f: (p: MockPerson) => string) => [...new Set(PEOPLE.map(f))].sort();
    return HttpResponse.json({
      data: rows,
      page: { total: rows.length, next_cursor: null },
      facets: {
        entities: uniq((p) => p.entity),
        departments: DEPT_FACETS,
        locations: uniq((p) => p.location),
      },
    });
  }),
  http.get(`${API}/directory/:id`, ({ params }) => {
    const p = PEOPLE.find((x) => x.id === params.id);
    return p
      ? HttpResponse.json({ data: { ...toPublic(p), phone: '+234 801 000 0000', start_date: '2024-03-04' } })
      : HttpResponse.json(
          {
            error: {
              code: 'not_found',
              message: 'Person not found',
              details: {},
              request_id: 'req_mock_dir',
            },
          },
          { status: 404 },
        );
  }),
  http.get(`${API}/org-chart`, ({ request }) => {
    const root = new URL(request.url).searchParams.get('root') ?? 'p-oa';
    const node = orgNode(root);
    return node
      ? HttpResponse.json({ data: node })
      : HttpResponse.json(
          {
            error: { code: 'not_found', message: 'Root not found', details: {}, request_id: 'req_mock_org' },
          },
          { status: 404 },
        );
  }),
];
