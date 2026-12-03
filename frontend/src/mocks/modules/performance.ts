import { http, HttpResponse } from 'msw';
import { API, mockErr, mockPage } from './ops-util';

interface Cycle {
  id: string;
  name: string;
  start_date: string;
  end_date: string;
  status: string;
}
const cycles: Cycle[] = [
  { id: 'cy-1', name: 'H2 2026', start_date: '2026-07-01', end_date: '2026-12-18', status: 'open' },
  { id: 'cy-0', name: 'H1 2026', start_date: '2026-01-01', end_date: '2026-06-30', status: 'closed' },
];
const people = [
  { id: 'p1', name: 'Kwame Mensah', department: 'Engineering', rating: 'meets' },
  { id: 'p2', name: 'Esi Adjei', department: 'Compliance', rating: 'exceeds' },
  { id: 'p3', name: 'Tunde Bello', department: 'Operations', rating: null },
  { id: 'p4', name: 'Ngozi Amadi', department: 'Finance', rating: 'needs_improvement' },
];

export const performanceHandlers = [
  http.get(`${API}/admin/performance/cycles`, () => mockPage(cycles)),
  http.post(`${API}/admin/performance/cycles`, async ({ request }) => {
    const b = (await request.json()) as { name?: string; start_date?: string; end_date?: string };
    if (!b.name) return mockErr(422, 'validation_failed', 'Invalid', { fields: { name: 'is required' } });
    const c: Cycle = {
      id: `cy-${cycles.length + 5}`,
      name: b.name,
      start_date: b.start_date ?? '',
      end_date: b.end_date ?? '',
      status: 'draft',
    };
    cycles.unshift(c);
    return HttpResponse.json({ data: c }, { status: 201 });
  }),
  http.post(`${API}/admin/performance/cycles/:id/:action`, ({ params }) => {
    const c = cycles.find((x) => x.id === params.id);
    if (!c) return mockErr(404, 'not_found', 'Cycle not found');
    c.status = params.action === 'open' ? 'open' : 'closed';
    return HttpResponse.json({ data: c });
  }),
  http.get(`${API}/admin/performance/completion`, () =>
    HttpResponse.json({
      cycle_name: 'H2 2026',
      self_review_pct: 61,
      self_review_due: '2026-12-12',
      manager_review_pct: 18,
      manager_review_open: '2026-12-14',
      goals_pct: 88,
      goals_count: 2140,
      feedback_count: 412,
      by_department: [
        { department: 'Engineering', pct: 74 },
        { department: 'Compliance', pct: 68 },
        { department: 'Operations', pct: 49 },
        { department: 'Customer care', pct: 38 },
        { department: 'People', pct: 90 },
      ],
    }),
  ),
  http.get(`${API}/admin/performance/calibration`, () => HttpResponse.json({ data: people, targets: null })),
  http.post(`${API}/admin/performance/calibration/:id/rating`, async ({ params, request }) => {
    const b = (await request.json()) as { rating: string };
    const p = people.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Not found');
    p.rating = b.rating;
    return HttpResponse.json({ data: p });
  }),
];
