import { http, HttpResponse, type HttpHandler } from 'msw';

const API = '*/api/v1';

export const PEOPLE = [
  ['e1', 'Kwame Mensah', 'Engineering', 120000000],
  ['e2', 'Tunde Bello', 'Operations', 64000000],
  ['e3', 'Chidi Eze', 'Engineering', 98000000],
  ['e4', 'Esi Adjei', 'Compliance', 76000000],
  ['e5', 'Wanjiru Kamau', 'Customer care', 52000000],
  ['e6', 'Amina Okafor', 'People', 105000000],
] as const;

export const ENTITIES = [
  { id: 'ent-1', name: 'GPay Instant Solutions', currency: 'NGN' },
  { id: 'ent-2', name: 'Bloc MFB', currency: 'NGN' },
];

/**
 * Lookups the payroll, benefits and recruitment screens need (entities, people search).
 * Registered last in `moduleHandlers` so a module that owns these endpoints wins.
 */
export const workflowSupportHandlers: HttpHandler[] = [
  http.get(`${API}/admin/entities`, () =>
    HttpResponse.json({ data: ENTITIES, page: { total: ENTITIES.length } }),
  ),
  http.get(`${API}/admin/people`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
    const data = PEOPLE.filter((p) => p[1].toLowerCase().includes(q)).map((p) => ({
      id: p[0],
      name: p[1],
      department: p[2],
    }));
    return HttpResponse.json({ data, page: { total: data.length } });
  }),
];
