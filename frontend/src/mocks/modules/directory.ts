import { http, HttpResponse } from 'msw';

const API = '*/api/v1';

export interface MockPerson {
  id: string;
  name: string;
  title: string;
  department: string;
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
  department: string,
  location: string,
  entity: string,
  manager: [string, string] | null,
): MockPerson => ({
  id,
  name,
  title,
  department,
  location,
  entity,
  email: `${name.toLowerCase().replace(/[^a-z]+/g, '.')}@cray.test`,
  manager_id: manager?.[0] ?? null,
  manager_name: manager?.[1] ?? null,
});

const CEO: [string, string] = ['p-oa', 'Olusayo Adeyemi'];
export const PEOPLE: MockPerson[] = [
  P('p-oa', 'Olusayo Adeyemi', 'Chief Executive Officer', 'Executive', 'Lagos', 'Cray Group', null),
  P('p-km', 'Kwame Mensah', 'Senior Payments Engineer', 'Engineering', 'Lagos', 'GPay Instant', CEO),
  P('p-ea', 'Esi Adjei', 'Compliance Manager', 'Compliance', 'Accra', 'Bloc MFB', CEO),
  P('p-ao', 'Amina Okafor', 'Head of People', 'People', 'Lagos', 'Cray Group', CEO),
  P('p-wk', 'Wanjiru Kamau', 'Customer Care Lead', 'Operations', 'Nairobi', 'Mamlaka', CEO),
  P('p-tb', 'Tunde Bello', 'Operations Associate', 'Operations', 'Lagos', 'ERL Payments', [
    'p-wk',
    'Wanjiru Kamau',
  ]),
  P('p-ce', 'Chidi Eze', 'Backend Engineer', 'Engineering', 'Lagos', 'GPay Instant', [
    'p-km',
    'Kwame Mensah',
  ]),
  P('p-ib', 'Ife Balogun', 'Payroll Officer', 'People', 'Lagos', 'Cray Group', ['p-ao', 'Amina Okafor']),
  P('p-lo', 'Linda Osei', 'Compliance Analyst', 'Compliance', 'Accra', 'Global Accelerex', [
    'p-ea',
    'Esi Adjei',
  ]),
  P('p-da', 'Daniel Asante', 'Backend Engineer', 'Engineering', 'Lagos', 'GPay Instant', [
    'p-km',
    'Kwame Mensah',
  ]),
  P('p-md', 'Musa Danjuma', 'Payments Ops', 'Operations', 'Abuja', 'ERL Payments', ['p-wk', 'Wanjiru Kamau']),
  P('p-fn', 'Fatima Nwosu', 'Product Manager', 'Product', 'Toronto', 'UVA Global', CEO),
];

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
    const location = u.searchParams.get('location');
    const rows = PEOPLE.filter(
      (p) =>
        (!q || `${p.name} ${p.title} ${p.department} ${p.email}`.toLowerCase().includes(q)) &&
        (!entity || p.entity === entity) &&
        (!dept || p.department === dept) &&
        (!location || p.location === location),
    ).map(toPublic);
    const uniq = (f: (p: MockPerson) => string) => [...new Set(PEOPLE.map(f))].sort();
    return HttpResponse.json({
      data: rows,
      page: { total: rows.length, next_cursor: null },
      facets: {
        entities: uniq((p) => p.entity),
        departments: uniq((p) => p.department),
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
